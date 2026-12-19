// @file netinfo.go
// @description Network interfaces, read only: addresses, how each is configured (DHCP or static), DNS servers and the default route. No change endpoints and no network tool on the allowlist.
// Used by: hostsys.go routes.
package hostsys

import (
	"bufio"
	"bytes"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/netip"
	"path"
	"slices"
	"strconv"
	"strings"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/auth"
	"yard/internal/metrics"
)

// NetInterface is what the kernel says about an interface (the standard library in production).
type NetInterface struct {
	Name      string
	MAC       string
	MTU       int
	Up        bool
	Loopback  bool
	Addresses []string // CIDR, "192.168.1.20/24"
}

// StdNet lists the host's interfaces with the standard library. The container shares the host's network namespace.
func StdNet() ([]NetInterface, error) {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil, fmt.Errorf("list interfaces: %w", err)
	}
	out := make([]NetInterface, 0, len(ifs))
	for _, i := range ifs {
		ni := NetInterface{Name: i.Name, MAC: i.HardwareAddr.String(), MTU: i.MTU, Up: i.Flags&net.FlagUp != 0, Loopback: i.Flags&net.FlagLoopback != 0, Addresses: []string{}}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			ni.Addresses = append(ni.Addresses, a.String())
		}
		out = append(out, ni)
	}
	return out, nil
}

// Interface is one interface in the network view.
type Interface struct {
	Name string `json:"name"`
	// Kind is ethernet, wifi, bridge, tailscale or loopback.
	Kind      string       `json:"kind"`
	State     string       `json:"state"` // up or down
	MAC       string       `json:"mac"`
	MTU       int          `json:"mtu"`
	SpeedMbps int          `json:"speedMbps"`
	Addresses []string     `json:"addresses"`
	Config    *IfaceConfig `json:"config"` // null when no configuration file names this interface (Docker's, or unmanaged)
	Default   bool         `json:"default"`
}

// Route is a default route.
type Route struct {
	Family    string `json:"family"` // ipv4 or ipv6
	Gateway   string `json:"gateway"`
	Interface string `json:"interface"`
}

// Network is GET /api/yard/host/network.
type Network struct {
	Interfaces []Interface `json:"interfaces"`
	DNS        []string    `json:"dns"`
	// DNSSource is where the servers came from: systemd-resolved, or resolv.conf.
	DNSSource string  `json:"dnsSource"`
	Routes    []Route `json:"defaultRoutes"`
	// ReadOnly is always true in this version: Yard shows the network, it does not change it.
	ReadOnly bool `json:"readOnly"`
}

func (s *Service) getNetwork(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	v, err := s.network()
	if err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusOK, v)
}

func (s *Service) network() (Network, error) {
	v := Network{Interfaces: []Interface{}, DNS: []string{}, Routes: []Route{}, ReadOnly: true}
	ifs, err := s.opts.Net()
	if err != nil {
		return v, err
	}
	if s.opts.Proc != nil {
		v.Routes = ParseDefaultRoutes(readOr(s.opts.Proc, "net/route"), readOr(s.opts.Proc, "net/ipv6_route"))
	}
	var cfgs map[string]IfaceConfig
	if s.opts.Root != nil {
		cfgs = ReadNetConfig(s.opts.Root)
		v.DNS, v.DNSSource = ReadDNS(s.opts.Root)
	}
	for _, i := range ifs {
		if strings.HasPrefix(i.Name, "veth") { // one per container; noise
			continue
		}
		it := Interface{Name: i.Name, Kind: ifaceKind(s.opts.Sys, i), State: "down", MAC: i.MAC, MTU: i.MTU, Addresses: nonNil(i.Addresses)}
		if i.Up {
			it.State = "up"
		}
		if s.opts.Sys != nil {
			it.SpeedMbps = metrics.ParseSpeed(readOr(s.opts.Sys, path.Join("class/net", i.Name, "speed")))
		}
		if c, ok := cfgs[i.Name]; ok {
			it.Config = &c
		}
		for _, r := range v.Routes {
			it.Default = it.Default || r.Interface == i.Name
		}
		v.Interfaces = append(v.Interfaces, it)
	}
	return v, nil
}

// readHost reads a file under the host's root and follows symbolic links inside that root. os.DirFS would follow an
// absolute link on Yard's own filesystem instead, which is wrong here: WSL links /etc/resolv.conf to /mnt/wsl/resolv.conf,
// and Debian links it to /run/systemd/resolve/stub-resolv.conf, neither of which exists in the container.
func readHost(root fs.FS, name string) []byte {
	for range 8 {
		target, err := fs.ReadLink(root, name)
		if err != nil { // not a link
			break
		}
		if path.IsAbs(target) {
			name = strings.TrimPrefix(path.Clean(target), "/")
		} else {
			name = path.Join(path.Dir(name), target)
		}
	}
	return readOr(root, name)
}

func readOr(fsys fs.FS, name string) []byte {
	b, _ := fs.ReadFile(fsys, name)
	return b
}

func ifaceKind(sys fs.FS, i NetInterface) string {
	switch {
	case i.Loopback:
		return "loopback"
	case strings.HasPrefix(i.Name, "tailscale"):
		return "tailscale"
	case strings.HasPrefix(i.Name, "docker") || strings.HasPrefix(i.Name, "br-") || strings.HasPrefix(i.Name, "virbr"):
		return "bridge"
	}
	if sys != nil {
		for dir, kind := range map[string]string{"wireless": "wifi", "bridge": "bridge"} {
			if _, err := fs.Stat(sys, path.Join("class/net", i.Name, dir)); err == nil {
				return kind
			}
		}
	}
	return "ethernet"
}

// ReadDNS returns the DNS servers the host uses. With systemd-resolved, /etc/resolv.conf only names the local stub
// (127.0.0.53), so the real upstream servers are read from resolved's own file.
func ReadDNS(root fs.FS) (servers []string, source string) {
	servers = ParseResolvConf(readHost(root, "etc/resolv.conf"))
	source = "resolv.conf"
	if len(servers) == 1 && (servers[0] == "127.0.0.53" || servers[0] == "127.0.0.54") {
		if up := ParseResolvConf(readHost(root, "run/systemd/resolve/resolv.conf")); len(up) > 0 {
			return up, "systemd-resolved"
		}
		return servers, "systemd-resolved"
	}
	if servers == nil {
		servers = []string{}
	}
	return servers, source
}

// ParseResolvConf returns the nameserver lines of a resolv.conf.
func ParseResolvConf(data []byte) []string {
	var out []string
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) >= 2 && f[0] == "nameserver" {
			if _, err := netip.ParseAddr(strings.SplitN(f[1], "%", 2)[0]); err == nil {
				out = append(out, f[1])
			}
		}
	}
	return out
}

// ParseDefaultRoutes reads the default routes from /proc/net/route (IPv4, addresses are little-endian hex) and
// /proc/net/ipv6_route. Lower metrics come first.
func ParseDefaultRoutes(v4, v6 []byte) []Route {
	type cand struct {
		r      Route
		metric uint64
	}
	var cs []cand
	sc := bufio.NewScanner(bytes.NewReader(v4))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 8 || f[1] != "00000000" || f[7] != "00000000" {
			continue
		}
		gw, err := strconv.ParseUint(f[2], 16, 32)
		m, merr := strconv.ParseUint(f[6], 10, 64)
		if err != nil || merr != nil {
			continue
		}
		cs = append(cs, cand{Route{Family: "ipv4", Gateway: net.IPv4(byte(gw), byte(gw>>8), byte(gw>>16), byte(gw>>24)).String(), Interface: f[0]}, m})
	}
	sc = bufio.NewScanner(bytes.NewReader(v6))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		// dest destPrefix src srcPrefix nexthop metric refcnt use flags iface
		if len(f) < 10 || f[0] != strings.Repeat("0", 32) || f[1] != "00" || f[4] == strings.Repeat("0", 32) {
			continue
		}
		raw, err := hexBytes(f[4])
		m, merr := strconv.ParseUint(f[5], 16, 64)
		if err != nil || merr != nil || len(raw) != 16 {
			continue
		}
		cs = append(cs, cand{Route{Family: "ipv6", Gateway: net.IP(raw).String(), Interface: f[9]}, m})
	}
	slices.SortStableFunc(cs, func(a, b cand) int {
		switch {
		case a.metric < b.metric:
			return -1
		case a.metric > b.metric:
			return 1
		}
		return 0
	})
	out := make([]Route, 0, len(cs))
	for _, c := range cs {
		out = append(out, c.r)
	}
	return out
}

func hexBytes(s string) ([]byte, error) {
	if len(s)%2 != 0 {
		return nil, fmt.Errorf("odd hex length")
	}
	out := make([]byte, len(s)/2)
	for i := range out {
		n, err := strconv.ParseUint(s[2*i:2*i+2], 16, 8)
		if err != nil {
			return nil, err
		}
		out[i] = byte(n)
	}
	return out, nil
}
