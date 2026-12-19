// @file reconcile.go
// @description Makes Samba match the shares: generates yard.conf, checks it with testparm before it goes live, includes it from smb.conf through Yard's marked block, enables and starts smbd and wsdd2, reloads the config, and announces the shares to Macs.
// Used by: Service (service.go) after every change, and the 60 s loop in Run.
//
// Order matters for safety. The candidate file is checked on its own (`testparm -s`), so a bad file never replaces a
// good one and smbd is never pointed at a config it cannot start with. The include goes into smb.conf last, in a
// `# BEGIN yard` block: Yard never rewrites the person's own smb.conf (AGENTS.md). Nothing here opens SMB beyond the
// home network and the tailnet: hosts allow and the interface list are part of the generated file.
package shares

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"slices"
	"strings"
	"time"

	"yard/internal/hostexec"
	"yard/internal/network"
	"yard/internal/sysbus"
)

// Paths on the host.
const (
	ConfPath      = "/etc/samba/yard.conf"
	candidatePath = "/etc/samba/yard.conf.new"
	smbConfPath   = "/etc/samba/smb.conf"
	includeLine   = "include = " + ConfPath

	smbUnit  = "smbd.service"
	wsddUnit = "wsdd2.service"
)

type state struct {
	setup       string
	setupErr    string
	setupJob    string
	setupFailed time.Time

	lastErr      string
	applied      time.Time
	discoveryErr string
	servicesKey  string
	interfaces   []string
}

// Status is what the Shares screen shows besides the shares.
type Status struct {
	Setup SetupStatus `json:"setup"`
	// Host is the name Windows and Macs reach the box by.
	Host string `json:"host"`
	// Error is why the last attempt to apply the shares failed, "" when it worked.
	Error string `json:"error"`
	// DiscoveryError is why the shares are not announced to Macs, "" when they are.
	DiscoveryError string    `json:"discoveryError"`
	Applied        time.Time `json:"applied"`
	Interfaces     []string  `json:"interfaces"`
}

// Status reports the state of Samba and discovery.
func (s *Service) Status(ctx context.Context) Status {
	host, _ := s.opts.HostName(ctx)
	s.stateMu.RLock()
	defer s.stateMu.RUnlock()
	st := s.state
	return Status{
		Setup: SetupStatus{State: st.setup, Error: st.setupErr, Job: st.setupJob},
		Host:  host, Error: st.lastErr, DiscoveryError: st.discoveryErr, Applied: st.applied, Interfaces: slices.Clone(st.interfaces),
	}
}

func (s *Service) setState(f func(*state)) {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	f(&s.state)
}

// LANInterfaces lists the interfaces smbd may listen on: loopback, and every up interface that has a home-network or
// tailnet address. Container bridges are left out, and so is anything with only public addresses.
func LANInterfaces() []string {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []string
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 {
			continue
		}
		if i.Flags&net.FlagLoopback != 0 {
			out = append(out, i.Name)
			continue
		}
		if strings.HasPrefix(i.Name, "docker") || strings.HasPrefix(i.Name, "br-") || strings.HasPrefix(i.Name, "veth") || strings.HasPrefix(i.Name, "virbr") {
			continue
		}
		addrs, err := i.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			if ipn, ok := a.(*net.IPNet); ok && !network.IsPublic(ipn.IP.String()) && !ipn.IP.IsLoopback() {
				out = append(out, i.Name)
				break
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// HomeHosts are the ranges `hosts allow` lists: the home network and the tailnet.
func HomeHosts() []string {
	return network.HomeAndTailnet()
}

// hosts is the allowed ranges for this run: the live list when the server gave HostsFunc, so a changed IPv6 prefix reaches yard.conf.
func (s *Service) hosts() []string {
	if s.opts.HostsFunc != nil {
		return s.opts.HostsFunc()
	}
	return s.opts.Hosts
}

// installed reports whether Samba is on the host.
func (s *Service) installed(ctx context.Context) (bool, error) {
	u, err := s.opts.Bus.UnitStatus(ctx, smbUnit)
	if err != nil {
		return false, fmt.Errorf("smbd status: %w", err)
	}
	return u.LoadState == "loaded", nil
}

// Reconcile makes the host match the shares. It returns an error when the shares are saved but Samba could not be
// updated; "Samba is being installed" is not an error (see Status).
func (s *Service) Reconcile(ctx context.Context, actor string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	err := s.reconcile(ctx, actor)
	s.setState(func(st *state) {
		st.lastErr = ""
		if err != nil {
			st.lastErr = err.Error()
		} else {
			st.applied = s.opts.Now()
		}
	})
	return err
}

func (s *Service) confShares(ctx context.Context) ([]ConfShare, []View, error) {
	views, err := s.List(ctx)
	if err != nil {
		return nil, nil, err
	}
	var out []ConfShare
	for _, v := range views {
		if v.Problem != "" {
			continue // a share without its folder is not served
		}
		c := ConfShare{Name: v.Name, Path: v.FolderPath, Guests: v.Guests, Browseable: v.Browseable,
			RecycleDays: v.RecycleDays, TimeMachine: v.TimeMachine, TMQuotaGB: v.TMQuotaGB}
		for _, a := range v.Access {
			if !sambaReady(a.Samba) {
				continue // no Samba user yet: the access is kept, and applies once the person has one
			}
			if a.Level == LevelWrite {
				c.Write = append(c.Write, a.SambaName)
			} else {
				c.Read = append(c.Read, a.SambaName)
			}
		}
		out = append(out, c)
	}
	return out, views, nil
}

func (s *Service) reconcile(ctx context.Context, actor string) error {
	// Who has a Samba user follows who has access to a share: the people feature makes the hidden share account of
	// a person who was just given a share, and turns off the one of a person who has none left.
	if sync, ok := s.opts.People.(interface{ SyncShareAccounts(context.Context, string) }); ok {
		sync.SyncShareAccounts(ctx, actor)
	}
	shares, views, err := s.confShares(ctx)
	if err != nil {
		return err
	}
	ok, err := s.installed(ctx)
	if err != nil {
		return err
	}
	if !ok {
		if len(views) == 0 {
			return nil // nothing to share: Samba is installed when the first share is made
		}
		return s.ensureSetup(ctx, actor)
	}

	// Samba can be there before the first share (the people feature installs it for the Samba users): the wsdd2 and
	// avahi-daemon part of the first-share setup must still happen once.
	if len(views) > 0 {
		s.completeSetup(ctx, actor)
	}
	s.prepareFolders(ctx, actor, shares)
	ifaces := s.opts.Interfaces()
	userMap := userMapOf(views)
	conf, err := Generate(ConfInput{Shares: shares, Hosts: s.hosts(), Interfaces: ifaces, UserMap: userMap})
	if err != nil {
		return fmt.Errorf("generate the Samba settings: %w", err)
	}
	mapText, err := GenerateUserMap(userMap)
	if err != nil {
		return fmt.Errorf("generate the Samba user map: %w", err)
	}
	mapChanged, err := s.writeUserMap(actor, mapText, len(userMap) > 0)
	if err != nil {
		return err
	}
	changed, first, err := s.activate(ctx, actor, conf)
	changed = changed || mapChanged
	if err != nil {
		return err
	}
	s.setState(func(st *state) { st.interfaces = ifaces })

	smbRunning, err := s.ensureUnits(ctx, actor)
	if err != nil {
		return err
	}
	if first && smbRunning {
		// smbd started with the package's own settings (the deb starts it) and registered itself over mDNS; a reload does
		// not undo that, so the first time smb.conf includes yard.conf it is restarted.
		if err := s.opts.Bus.RestartUnit(ctx, actor, smbUnit); err != nil {
			return fmt.Errorf("restart Samba: %w", err)
		}
	} else if changed && smbRunning {
		if _, err := s.opts.Exec.Run(ctx, hostexec.Cmd{Name: "smbcontrol", Actor: actor, Args: []string{"all", "reload-config"}}); err != nil {
			return fmt.Errorf("reload Samba: %w", err)
		}
	}
	s.discover(ctx, actor, shares)
	return nil
}

// userMapOf lists the people whose Samba user is not the name they type: the hidden share account yp-<name> of a member
// is served to <name>.
func userMapOf(views []View) []UserMapEntry {
	seen := map[string]bool{}
	var out []UserMapEntry
	for _, v := range views {
		for _, a := range v.Access {
			if a.SambaName == "" || a.SambaName == a.LinuxName || !sambaReady(a.Samba) || seen[a.SambaName] {
				continue
			}
			seen[a.SambaName] = true
			out = append(out, UserMapEntry{Unix: a.SambaName, Name: a.LinuxName})
		}
	}
	return out
}

// writeUserMap writes Yard's map file when it changed. With nothing to map the file is only rewritten when one is there,
// so a box without members never gets it. It reports whether the file changed.
func (s *Service) writeUserMap(actor string, text []byte, wanted bool) (bool, error) {
	old, err := s.opts.Files.ReadFile(UserMapPath)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	if (err != nil && !wanted) || bytes.Equal(old, text) {
		return false, nil
	}
	if _, err := s.opts.Files.MkdirAll(actor, "/etc/samba", 0o755, nil); err != nil {
		return false, err
	}
	if err := s.opts.Files.WriteFile(actor, UserMapPath, text, 0o644, nil); err != nil {
		return false, fmt.Errorf("write the Samba user map: %w", err)
	}
	return true, nil
}

// activate writes yard.conf after testparm accepted it, and includes it from smb.conf. It reports whether anything
// Samba reads changed, and whether smb.conf got its include of yard.conf just now (first).
func (s *Service) activate(ctx context.Context, actor string, conf []byte) (changed, first bool, err error) {
	files := s.opts.Files
	if _, err := files.MkdirAll(actor, "/etc/samba", 0o755, nil); err != nil {
		return false, false, err
	}
	old, err := files.ReadFile(ConfPath)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, false, err
	}
	changed = !bytes.Equal(old, conf)
	if changed {
		if err := files.WriteFile(actor, candidatePath, conf, 0o644, nil); err != nil {
			return false, false, err
		}
		_, terr := s.opts.Exec.Run(ctx, hostexec.Cmd{Name: "testparm", Actor: actor, Args: []string{"-s", candidatePath}})
		// The candidate is only a test file; it never stays.
		rmErr := files.Remove(actor, candidatePath)
		if terr != nil {
			return false, false, fmt.Errorf("Samba rejected the share settings, nothing was changed: %w", terr)
		}
		if rmErr != nil {
			return false, false, rmErr
		}
		if err := files.WriteFile(actor, ConfPath, conf, 0o644, nil); err != nil {
			return false, false, err
		}
	}
	blockChanged, err := files.SetBlock(actor, smbConfPath, []string{includeLine})
	if err != nil {
		return false, false, fmt.Errorf("include yard.conf from smb.conf: %w", err)
	}
	return changed || blockChanged, blockChanged, nil
}

// completeSetup runs the setup job once per start when Samba is installed but wsdd2 is not (the package may be missing
// from a release; the job then finds that out again, which costs one apt run). Shares work meanwhile; a failure here
// is shown in the setup status and does not stop the apply.
func (s *Service) completeSetup(ctx context.Context, actor string) {
	s.stateMu.RLock()
	setup := s.state.setup
	s.stateMu.RUnlock()
	if setup != "" {
		return
	}
	u, err := s.opts.Bus.UnitStatus(ctx, wsddUnit)
	if err != nil || (u.LoadState == "loaded" && !s.vfsMissing()) {
		return
	}
	_ = s.ensureSetup(ctx, actor)
}

// ensureUnits enables and starts smbd and, when installed, wsdd2. It reports whether smbd was already running (a
// freshly started smbd reads the config itself).
func (s *Service) ensureUnits(ctx context.Context, actor string) (smbWasRunning bool, err error) {
	for _, unit := range []string{smbUnit, wsddUnit} {
		u, err := s.opts.Bus.UnitStatus(ctx, unit)
		if err != nil {
			return false, err
		}
		if u.LoadState != "loaded" {
			continue // wsdd2 is optional: some releases don't have the package
		}
		if u.UnitFileState == "disabled" {
			if err := s.opts.Bus.EnableUnit(ctx, actor, unit); err != nil {
				return false, err
			}
		}
		if u.ActiveState != "active" {
			if err := s.opts.Bus.StartUnit(ctx, actor, unit); err != nil {
				return false, err
			}
		} else if unit == smbUnit {
			smbWasRunning = true
		}
	}
	return smbWasRunning, nil
}

// discover announces the shares to Macs; a failure is reported in Status and never fails the shares themselves.
func (s *Service) discover(ctx context.Context, actor string, shares []ConfShare) {
	var services []sysbus.Service
	if len(shares) > 0 {
		host, err := s.opts.HostName(ctx)
		if err != nil || host == "" {
			s.setState(func(st *state) { st.discoveryErr = "Yard does not know the host name." })
			return
		}
		services = discoveryServices(host, shares)
	}
	key := sysbus.ServiceKey(services)
	s.stateMu.RLock()
	same := key == s.state.servicesKey
	s.stateMu.RUnlock()
	if same {
		// Unchanged, but a restart of avahi-daemon (an upgrade) drops the announcements: publish again when it did.
		live, err := s.opts.Bus.ServicesPublished(ctx)
		if err != nil {
			s.setState(func(st *state) {
				st.discoveryErr = "Yard cannot tell whether Macs still find the shares: " + err.Error()
			})
			return
		}
		if live {
			s.setState(func(st *state) { st.discoveryErr = "" }) // a failed check before this one
			return
		}
	}
	err := s.opts.Bus.PublishServices(ctx, actor, services)
	s.setState(func(st *state) {
		if err != nil {
			st.discoveryErr = "Macs cannot find the shares by name yet: " + err.Error()
			return
		}
		st.discoveryErr, st.servicesKey = "", key
	})
}

// discoveryServices are the DNS-SD records: the SMB service Finder lists, the device icon, and Time Machine targets.
func discoveryServices(host string, shares []ConfShare) []sysbus.Service {
	out := []sysbus.Service{
		{Name: host, Type: sysbus.ServiceSMB, Port: 445},
		// port 0: this record only carries the model, which gives Finder a server icon.
		{Name: host, Type: sysbus.ServiceDeviceInfo, Port: 0, Text: []string{"model=Xserve"}},
	}
	var tm []string
	for _, sh := range shares {
		if sh.TimeMachine {
			tm = append(tm, sh.Name)
		}
	}
	if len(tm) > 0 {
		slices.Sort(tm)
		text := []string{"sys=waMa=0,adVF=0x100"}
		for i, name := range tm {
			text = append(text, fmt.Sprintf("dk%d=adVN=%s,adVF=0x82", i, name))
		}
		out = append(out, sysbus.Service{Name: host, Type: sysbus.ServiceTimeMachine, Port: 9, Text: text})
	}
	return out
}

// vfsMissing reports whether dpkg says the Samba VFS modules are not installed. An unreadable dpkg database counts as
// installed: guessing wrong would only run an install that is not needed.
func (s *Service) vfsMissing() bool {
	b, err := s.opts.Files.ReadFile("/var/lib/dpkg/status")
	if err != nil {
		return false
	}
	return !bytes.Contains(b, []byte("Package: "+vfsPackage+"\nStatus: install ok installed"))
}
