// @file service.go
// @description The host updates service: its dependencies, the stored state and settings, and the helpers every part shares.
// Used by: internal/server (wiring), api.go, scheduler.go.
//
// Everything that touches the box goes through a gateway: apt-get and apt-mark through hostexec (argv only, env
// DEBIAN_FRONTEND=noninteractive), /etc/apt/apt.conf.d/52yard through hostfs, the reboot through sysbus. The package
// state is one record in `host_updates`; the Docker engine update has its own record per run in `docker_updates`.
// check, install, restart, unattended and the Docker update all run as jobs on one lane (`host:updates`), so apt is
// never run twice at once.
package hostupdates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/types"

	"yard/internal/confirm"
	"yard/internal/docker"
	"yard/internal/hostexec"
	"yard/internal/hostfs"
	"yard/internal/jobs"
	"yard/internal/sysbus"
)

// Collections, as migrations 019 and 020 create them.
const (
	ColState  = "host_updates"
	ColDocker = "docker_updates"
)

// Job kinds in the jobs table, and the lane they share.
const (
	KindCheck      = "host.updates.check"
	KindInstall    = "host.updates.install"
	KindUnattended = "host.updates.unattended"
	KindRestart    = "host.restart"
	KindDocker     = "host.docker.update"
	Lane           = "host:updates"
)

// Paths on the host.
const (
	rebootRequired     = "/run/reboot-required"
	rebootRequiredPkgs = "/run/reboot-required.pkgs"
	runningKernel      = "/proc/sys/kernel/osrelease"
	dpkgStatus         = "/var/lib/dpkg/status"
	osRelease          = "/etc/os-release"
	// ConfFile is Yard's own apt configuration. The person's 50unattended-upgrades is never touched.
	ConfFile = "/etc/apt/apt.conf.d/52yard"
)

var aptEnv = []string{"DEBIAN_FRONTEND=noninteractive"}

// AppInfo is an app as the update procedures need it.
type AppInfo struct {
	Slug string
	Name string
	// Running is true while any container runs. Healthy is true when every running container is up without a failing or pending health check.
	Running bool
	Healthy bool
}

// AppControl starts and stops whole apps, in dependency order inside each app. internal/server adapts internal/apps to it.
type AppControl interface {
	List(ctx context.Context) ([]AppInfo, error)
	Stop(ctx context.Context, slug, actor string) error
	Start(ctx context.Context, slug, actor string) error
}

// Options are what the service needs.
type Options struct {
	App    core.App
	Exec   hostexec.Runner
	FS     *hostfs.FS
	Bus    sysbus.Bus
	Docker docker.Engine
	Jobs   *jobs.Runner
	Apps   AppControl
	// Confirm issues the token sysbus asks for before a reboot. The person's typed confirmation (or the auto-restart setting) comes first.
	Confirm *confirm.Store
	// Restarter does the clean restart (power.Service); set with SetRestarter when power is created after this service.
	Restarter Restarter
	Now       func() time.Time

	// Timing, for tests; zero values mean the defaults below.
	BackupPoll     time.Duration // how often a scheduled install looks for running backups; default 20 s
	WarnDelay      time.Duration // the wait between the share warning and the restart; default 10 minutes
	HealthTimeout  time.Duration // how long each app gets to become healthy after a start; default 3 minutes
	EngineTimeout  time.Duration // how long to wait for the Docker engine after an upgrade or a boot; default 5 minutes
	UpgradeTimeout time.Duration // how long to wait for the Docker upgrade unit to finish; default 30 minutes
	Poll           time.Duration // the step of those waits; default 2 s
}

// Service checks, installs, restarts and updates Docker.
type Service struct {
	o   Options
	now func() time.Time
	mu  sync.Mutex // read-modify-write of the state record
}

// New returns a service.
func New(o Options) *Service {
	s := &Service{o: o, now: o.Now}
	if s.now == nil {
		s.now = time.Now
	}
	if s.o.BackupPoll <= 0 {
		s.o.BackupPoll = 20 * time.Second
	}
	if s.o.WarnDelay <= 0 {
		s.o.WarnDelay = 10 * time.Minute
	}
	if s.o.HealthTimeout <= 0 {
		s.o.HealthTimeout = 3 * time.Minute
	}
	if s.o.EngineTimeout <= 0 {
		s.o.EngineTimeout = 5 * time.Minute
	}
	if s.o.UpgradeTimeout <= 0 {
		s.o.UpgradeTimeout = 30 * time.Minute
	}
	if s.o.Poll <= 0 {
		s.o.Poll = 2 * time.Second
	}
	return s
}

// Settings are what a person can change.
type Settings struct {
	// AutoRestart lets Yard restart the server by itself in the install window when an update needs it. Off by default.
	AutoRestart bool `json:"autoRestart"`
	// Unattended turns on automatic security updates. On by default; they never restart the server.
	Unattended bool     `json:"unattended"`
	Schedule   Schedule `json:"schedule"`
}

// Schedule says when Yard installs updates by itself.
type Schedule struct {
	// Mode is "off" (install only when asked) or "nightly".
	Mode string `json:"mode"`
	// Time is "HH:MM" in the box's time zone. The default sits after the default 02:00 backup, and a scheduled run also waits for backups that are still running.
	Time string `json:"time"`
	// At is a one-off install a person scheduled, or null.
	At *time.Time `json:"at"`
}

var timeOfDay = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)

// Validate returns a message for the person, or "".
func (s Settings) Validate() string {
	if s.Schedule.Mode != "off" && s.Schedule.Mode != "nightly" {
		return `The schedule mode must be "off" or "nightly".`
	}
	if !timeOfDay.MatchString(s.Schedule.Time) {
		return "The install time must look like 03:30."
	}
	return ""
}

// state returns the single record, creating it with the defaults when a restored database lacks it.
func (s *Service) state() (*core.Record, error) {
	rec, err := s.o.App.FindFirstRecordByFilter(ColState, "id != ''")
	if err == nil {
		return rec, nil
	}
	col, cerr := s.o.App.FindCollectionByNameOrId(ColState)
	if cerr != nil {
		return nil, fmt.Errorf("host updates: %w", cerr)
	}
	rec = core.NewRecord(col)
	rec.Set("unattended", true)
	rec.Set("installMode", "off")
	rec.Set("installTime", "03:30")
	return rec, nil
}

// update changes the state record under the lock.
func (s *Service) update(fn func(rec *core.Record)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, err := s.state()
	if err != nil {
		return err
	}
	fn(rec)
	if err := s.o.App.Save(rec); err != nil {
		return fmt.Errorf("save host updates: %w", err)
	}
	return nil
}

// Settings reads the stored settings.
func (s *Service) Settings() (Settings, error) {
	rec, err := s.state()
	if err != nil {
		return Settings{}, err
	}
	return settingsOf(rec), nil
}

func settingsOf(rec *core.Record) Settings {
	st := Settings{AutoRestart: rec.GetBool("autoRestart"), Unattended: rec.GetBool("unattended"),
		Schedule: Schedule{Mode: rec.GetString("installMode"), Time: rec.GetString("installTime")}}
	if st.Schedule.Mode == "" {
		st.Schedule.Mode = "off"
	}
	if st.Schedule.Time == "" {
		st.Schedule.Time = "03:30"
	}
	if at := rec.GetDateTime("scheduledAt"); !at.IsZero() {
		t := at.Time()
		st.Schedule.At = &t
	}
	return st
}

// SaveSettings stores new settings; the one-off schedule is kept apart (SetOneOff).
func (s *Service) SaveSettings(st Settings) error {
	return s.update(func(rec *core.Record) {
		rec.Set("autoRestart", st.AutoRestart)
		rec.Set("unattended", st.Unattended)
		rec.Set("installMode", st.Schedule.Mode)
		rec.Set("installTime", st.Schedule.Time)
	})
}

// SetOneOff schedules one install at a time, or clears it with nil.
func (s *Service) SetOneOff(at *time.Time) error {
	return s.update(func(rec *core.Record) {
		if at == nil {
			rec.Set("scheduledAt", nil)
			return
		}
		rec.Set("scheduledAt", dateTime(*at))
	})
}

// location is the box's time zone, which decides what "03:30" means. The container's own may be UTC.
func (s *Service) location(ctx context.Context) *time.Location {
	if s.o.Bus != nil {
		if tz, err := s.o.Bus.Timezone(ctx); err == nil && tz != "" {
			if loc, err := time.LoadLocation(tz); err == nil {
				return loc
			}
		}
	}
	return time.Local
}

// run runs an apt command, logging its output into the job as it arrives. The job context stops it.
func (s *Service) run(ctx context.Context, j *jobs.Job, actor, name string, args ...string) (hostexec.Result, error) {
	cmd := hostexec.Cmd{Name: name, Args: args, Env: aptEnv, Actor: actor}
	if j != nil {
		j.Logf("$ %s", cmd.Line())
		cmd.OnStdoutLine = func(line []byte) { j.Logf("%s", line) }
	}
	res, err := s.o.Exec.Run(ctx, cmd)
	if j != nil && len(res.Stderr) > 0 {
		j.Logf("%s", strings.TrimRight(string(res.Stderr), "\n"))
	}
	return res, err
}

// installed reads the installed packages from the host's dpkg status.
func (s *Service) installed() ([]Installed, error) {
	data, err := s.o.FS.ReadFile(dpkgStatus)
	if err != nil {
		return nil, fmt.Errorf("read dpkg status: %w", err)
	}
	return ParseDpkgStatus(data), nil
}

// dockerInstalled lists the Docker packages the host has, in the allowlist's order, with their versions.
func dockerInstalled(inst []Installed) []Installed {
	var out []Installed
	for _, name := range hostexec.DockerPackages {
		for _, p := range inst {
			if p.Name == name {
				out = append(out, p)
			}
		}
	}
	return out
}

func names(ps []Installed) []string {
	out := make([]string, 0, len(ps))
	for _, p := range ps {
		out = append(out, p.Name)
	}
	return out
}

// ensureDockerHeld holds every installed Docker package that is not held yet, so no apt command here upgrades the
// engine behind the person's back. A box set up by hand, without the install script, may not hold it.
func (s *Service) ensureDockerHeld(ctx context.Context, j *jobs.Job, actor string) error {
	inst, err := s.installed()
	if err != nil {
		return err
	}
	have := names(dockerInstalled(inst))
	if len(have) == 0 {
		return nil
	}
	res, err := s.o.Exec.Run(ctx, hostexec.Cmd{Name: "apt-mark", Args: []string{"showhold"}, Actor: actor})
	if err != nil {
		return fmt.Errorf("list held packages: %w", err)
	}
	held := map[string]bool{}
	for _, l := range strings.Fields(string(res.Stdout)) {
		held[l] = true
	}
	var missing []string
	for _, n := range have {
		if !held[n] {
			missing = append(missing, n)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	if j != nil {
		j.Logf("Holding %s so apt leaves Docker to Yard's own Docker update.", strings.Join(missing, ", "))
	}
	if _, err := s.run(ctx, j, actor, "apt-mark", append([]string{"hold"}, missing...)...); err != nil {
		return fmt.Errorf("hold docker packages: %w", err)
	}
	return nil
}

// ErrBusy: an update, restart or Docker update is already running.
var ErrBusy = errors.New("another host update job is running")

// busy is true while a job on the lane is queued or running.
func (s *Service) busy() bool {
	recs, err := s.o.App.FindRecordsByFilter(jobs.Collection, "resource = {:r} && (status = 'queued' || status = 'running')", "", 1, 0, map[string]any{"r": Lane})
	return err == nil && len(recs) > 0
}

// backupsRunning is true while a backup, restore or integrity check job is queued or running (updates wait for them).
func (s *Service) backupsRunning() bool {
	recs, err := s.o.App.FindRecordsByFilter(jobs.Collection, "kind ~ 'backup.' && (status = 'queued' || status = 'running')", "", 1, 0, nil)
	return err == nil && len(recs) > 0
}

// start runs fn as a job on the lane, refusing when another job holds it so a double click cannot queue two installs.
func (s *Service) start(actor, kind string, fn jobs.Func) (*jobs.Job, error) {
	if s.busy() {
		return nil, ErrBusy
	}
	return s.o.Jobs.Start(actor, kind, Lane, fn)
}

// jsonField decodes a JSON field of a record into out; a missing or malformed value leaves out untouched.
func jsonField(rec *core.Record, name string, out any) {
	raw, err := json.Marshal(rec.Get(name))
	if err != nil {
		return
	}
	_ = json.Unmarshal(raw, out)
}

// dateTime converts a time for a date field.
func dateTime(t time.Time) types.DateTime {
	dt, _ := types.ParseDateTime(t)
	return dt
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", one)
	}
	return fmt.Sprintf("%d %s", n, many)
}
