// @file status.go
// @description The one state of the server's NVIDIA card (GET /api/yard/host/graphics): none, too old, set up by hand (not Ubuntu), driver or toolkit missing, a driver that is too old or did not start, restart needed, ready; with one plain sentence, whether Yard can set it up, and the setup that runs or failed. gather reads the facts, decide is a pure function on them.
// Used by: api.go, setup.go, internal/server (what Compass runs on).
//
// When the card can be used. Docker hands a card over through its "nvidia" device driver, which the daemon registers
// when it starts and finds the toolkit's nvidia-container-runtime-hook; an "nvidia" runtime in daemon.json is not
// needed for it and does not prove it, because a reload adds the runtime and not the device driver. The engine has no
// call that lists its device drivers. So the card is ready when the driver runs and has the card, the hook is
// installed, and Docker started after Yard installed it. A toolkit somebody installed by hand under a running Docker
// shows at the first refused start: Compass reports it (Refused) and runs on the processor until Docker restarted.
package graphics

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"yard/internal/hostupdates"
	"yard/internal/jobs"
)

// State is where the card is.
type State string

// The states, in the order a card goes through them.
const (
	// None: no NVIDIA card.
	None State = "none"
	// TooOld: the card is from before Turing.
	TooOld State = "tooOld"
	// Unsupported: something is missing and this is not Ubuntu, so it is installed by hand.
	Unsupported State = "unsupported"
	// DriverOld: a driver older than MinBranch, which Yard does not replace.
	DriverOld State = "driverOld"
	// DriverMissing: no NVIDIA driver is installed.
	DriverMissing State = "driverMissing"
	// ToolkitMissing: the driver is there, the container toolkit is not.
	ToolkitMissing State = "toolkitMissing"
	// NotRunning: installed before the last start, and still the driver does not run.
	NotRunning State = "notRunning"
	// Restart: installed; the server must restart.
	Restart State = "restart"
	// Ready: apps can use the card.
	Ready State = "ready"
)

// Driver is the NVIDIA driver on the server.
type Driver struct {
	// Running is the version the kernel has loaded for the card, "" when none.
	Running string `json:"running"`
	// Installed is the version of the installed package, "" when none (or installed without a package).
	Installed string `json:"installed"`
}

// JobRef is the setup that is queued, running or failed.
type JobRef struct {
	ID string `json:"id"`
	// Status is queued, running, failed or cancelled.
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
}

// Status is the answer of GET /api/yard/host/graphics.
type Status struct {
	State State `json:"state"`
	// Message says the state in a sentence or two, "" for no card.
	Message string `json:"message"`
	Card    *Card  `json:"card"`
	Driver  Driver `json:"driver"`
	// Toolkit is true when the NVIDIA container toolkit is installed.
	Toolkit bool `json:"toolkit"`
	// CanSetUp is true when "Set up graphics card" has something to do.
	CanSetUp bool    `json:"canSetUp"`
	Job      *JobRef `json:"job"`
}

// facts are what the state follows from.
type facts struct {
	card      *Card
	ubuntu    bool
	running   string // the running driver, only when it has the card
	installed installedDriver
	toolkit   bool
	// changed is when the driver's packages last changed, booted when the server started, docker when the daemon did.
	changed, booted, docker time.Time
	// dockerAfter is the moment Docker must have started after: Yard's last setup, or a refused start.
	dockerAfter time.Time
}

const (
	statusFile = "/var/lib/dpkg/status"
	osRelease  = "/etc/os-release"
	hookFile   = "/usr/bin/nvidia-container-runtime-hook"
	pciIDs     = "/usr/share/misc/pci.ids"
)

// Status reads the state now. What cannot be read counts as missing: the card is then not used.
func (s *Service) Status(ctx context.Context) Status {
	f := s.gather(ctx)
	st := Status{Card: f.card, Driver: Driver{Running: f.running, Installed: f.installed.Version}, Toolkit: f.toolkit}
	st.State, st.Message = decide(f)
	st.Job = s.currentJob()
	if st.Job != nil && st.Job.Status != string(jobs.Queued) && st.Job.Status != string(jobs.Running) && !setUpStates[st.State] {
		// The card moved on since that setup failed (set up by hand, or taken out).
		st.Job = nil
	}
	busy := st.Job != nil && (st.Job.Status == string(jobs.Queued) || st.Job.Status == string(jobs.Running))
	st.CanSetUp = !busy && setUpStates[st.State] && (st.State != NotRunning || f.installed.Server)
	return st
}

// setUpStates are the states the setup can do something about.
var setUpStates = map[State]bool{DriverMissing: true, ToolkitMissing: true, NotRunning: true}

func (s *Service) gather(ctx context.Context) facts {
	var f facts
	card, ok := findCard(s.o.Sys)
	if !ok {
		return f
	}
	if v := runningDriver(s.o.Proc); v != "" {
		if model, has := driverModel(s.o.Proc, card.Slot); has {
			f.running, card.Name = v, model
		}
	}
	if card.Name == "" {
		card.Name = s.cardName(card.DeviceID)
	}
	f.card = &card
	f.ubuntu = s.distribution() == "ubuntu"
	pkgs := s.packages()
	f.installed = findDriver(pkgs)
	for _, p := range f.installed.Packages {
		if fi, err := s.o.FS.Stat("/var/lib/dpkg/info/" + p + ".list"); err == nil && fi.ModTime().After(f.changed) {
			f.changed = fi.ModTime()
		}
	}
	_, err := s.o.FS.Stat(hookFile)
	f.toolkit = err == nil
	if info, err := s.o.Bus.SystemInfo(ctx); err == nil {
		f.booted = info.BootTime
	}
	// Docker started at the earliest with the server, which is what is known when systemd gives no time for it.
	f.docker = f.booted
	if u, err := s.o.Bus.UnitStatus(ctx, "docker.service"); err == nil && u.Since.After(f.docker) {
		f.docker = u.Since
	}
	f.dockerAfter = s.dockerAfter()
	return f
}

// decide names the state and says it in words.
func decide(f facts) (State, string) {
	if f.card == nil {
		return None, ""
	}
	if f.card.tooOld {
		return TooOld, "This card is too old. Compass needs an NVIDIA GTX 16 or RTX card, or newer, so it runs on the processor."
	}
	version := f.running
	if version == "" {
		version = f.installed.Version
	}
	if version != "" && branch(version) < MinBranch {
		return DriverOld, fmt.Sprintf("The NVIDIA driver on this server is version %d, and Compass needs %d or newer. Yard does not replace a driver it did not install: update or remove it yourself, then come back here.", branch(version), MinBranch)
	}
	switch {
	case version == "" && !f.ubuntu:
		return Unsupported, fmt.Sprintf("Yard sets up graphics cards on Ubuntu only. Here, install the NVIDIA driver (%d or newer) and the NVIDIA Container Toolkit from NVIDIA's own package sources, then restart the server.", MinBranch)
	case version == "":
		return DriverMissing, "The card is not used yet: this server has no NVIDIA driver."
	case !f.toolkit && !f.ubuntu:
		return Unsupported, "The driver is here. Yard sets up the rest on Ubuntu only: install the NVIDIA Container Toolkit from NVIDIA's package source yourself, then restart the server."
	case !f.toolkit:
		return ToolkitMissing, "The driver is here, but the NVIDIA Container Toolkit, which hands the card to apps, is missing."
	case f.running == "" && !f.changed.After(f.booted):
		return NotRunning, "The driver is installed, but it did not start with the server. Set the card up again. If that does not help, look for NVRM in Host › Logs."
	case f.running == "":
		return Restart, "The driver is installed. Restart the server to start using the card."
	case f.installed.Version != "" && f.installed.Version != f.running:
		return Restart, "The NVIDIA driver was updated. Restart the server to keep using the card."
	case f.dockerAfter.After(f.docker):
		return Restart, "The driver runs, but Docker must start again before it can hand over the card. Restart the server."
	}
	return Ready, "Apps can use the card."
}

// Refused records that Docker refused to hand over the card: it started before the toolkit was installed.
func (s *Service) Refused() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refusedAt = s.o.Now()
}

// dockerAfter is the later of Yard's last finished setup and the last refused start; zero when there is neither.
func (s *Service) dockerAfter() time.Time {
	s.mu.Lock()
	at := s.refusedAt
	s.mu.Unlock()
	recs, err := s.o.App.FindRecordsByFilter(jobs.Collection, "kind = {:k} && status = {:s}", "-finished", 1, 0, map[string]any{"k": JobSetup, "s": string(jobs.Succeeded)})
	if err == nil && len(recs) > 0 {
		if done := recs[0].GetDateTime("finished").Time(); done.After(at) {
			at = done
		}
	}
	return at
}

// currentJob is the newest setup, unless it succeeded.
func (s *Service) currentJob() *JobRef {
	recs, err := s.o.App.FindRecordsByFilter(jobs.Collection, "kind = {:k}", "-created", 1, 0, map[string]any{"k": JobSetup})
	if err != nil || len(recs) == 0 || recs[0].GetString("status") == string(jobs.Succeeded) {
		return nil
	}
	return &JobRef{ID: recs[0].Id, Status: recs[0].GetString("status"), Error: recs[0].GetString("error")}
}

// cardName is the card's name in the host's pci.ids, read once per card.
func (s *Service) cardName(deviceID string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	name, ok := s.names[deviceID]
	if !ok {
		if b, err := s.o.FS.ReadFile(pciIDs); err == nil {
			name = pciName(b, deviceID)
		}
		if name == "" {
			name = "NVIDIA graphics card"
		}
		s.names[deviceID] = name
	}
	return name
}

// distribution is ID in the host's os-release ("ubuntu", "debian").
func (s *Service) distribution() string {
	b, err := s.o.FS.ReadFile(osRelease)
	if err != nil {
		return ""
	}
	lines := strings.Split(string(b), "\n")
	i := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(l, "ID=") })
	if i < 0 {
		return ""
	}
	return strings.Trim(strings.TrimSpace(strings.TrimPrefix(lines[i], "ID=")), `"'`)
}

func (s *Service) packages() []hostupdates.Installed {
	b, err := s.o.FS.ReadFile(statusFile)
	if err != nil {
		return nil
	}
	return hostupdates.ParseDpkgStatus(b)
}
