// @file setup.go
// @description Installs and starts avahi-daemon the first time a .local name has to be published.
// Used by: internal/mdns (Publisher), internal/server (wiring).
//
// Why a job and not an inline install: apt can take a minute, and Reconcile runs under a lock and in request
// handlers. Publish starts the job and returns; when the job succeeds it calls OnReady so the names are published at
// once instead of at the next 30 s tick. A failed install is reported as an error from Publish (so the network page
// shows it) and retried only after a pause, so a box without internet does not run apt every tick.
//
// Only avahi-daemon is installed. avahi-utils and libnss-mdns are client tools: nss-mdns only changes how this box
// resolves .local names itself, which Yard does not need (it asks avahi over D-Bus).
package mdns

import (
	"context"
	"fmt"
	"strings"
	"time"

	"yard/internal/hostexec"
	"yard/internal/jobs"
)

// Unit is the avahi service.
const Unit = "avahi-daemon.service"

// SetupKind is the kind of the job that sets avahi up.
const SetupKind = "avahi.setup"

// retryAfter is how long a failed setup waits before the next Publish tries again.
const retryAfter = 10 * time.Minute

// Setup states, as the network status reports them.
const (
	StateReady     = "ready"
	StateSettingUp = "settingUp"
	StateFailed    = "failed"
)

// Starter runs a long job (jobs.Runner in production).
type Starter interface {
	Start(actor, kind, resource string, fn jobs.Func) (*jobs.Job, error)
}

// SetupOptions turn on the avahi install. Exec and Jobs are required; OnReady may be nil.
type SetupOptions struct {
	Exec hostexec.Runner
	Jobs Starter
	// OnReady runs after avahi was installed and started, to publish the names without waiting.
	OnReady func()
	Now     func() time.Time
}

type setup struct {
	SetupOptions
	state  string
	err    string
	job    string
	failed time.Time
}

// WithSetup makes Publish install and start avahi-daemon when it is missing or stopped. It returns p.
func (p *Publisher) WithSetup(o SetupOptions) *Publisher {
	if o.Now == nil {
		o.Now = time.Now
	}
	p.setup = &setup{SetupOptions: o}
	return p
}

// SetupState reports the state of the avahi install for the network page: "" until a name was first published.
func (p *Publisher) SetupState() (state, errMsg, job string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.setup == nil {
		return "", "", ""
	}
	return p.setup.state, p.setup.err, p.setup.job
}

// EnsureReady installs and starts avahi-daemon now, even with no app names to publish yet: avahi itself answers the
// box's own <host>.local, which is how people reach Yard. Only an explicit "Set up local name" calls it; the 30 s
// reconcile does not, so Yard installs no package nobody asked for. It returns at once; the job runs in the background
// and SetupState reports it. Without setup options (tests, the fake host) it does nothing.
func (p *Publisher) EnsureReady(ctx context.Context, actor string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	_, err := p.ensureAvahi(ctx, actor)
	return err
}

func (p *Publisher) avahiRunning(ctx context.Context) (loaded, running bool, err error) {
	u, err := p.bus.UnitStatus(ctx, Unit)
	if err != nil {
		return false, false, fmt.Errorf("avahi-daemon status: %w", err)
	}
	return u.LoadState == "loaded", u.LoadState == "loaded" && u.ActiveState == "active", nil
}

// ensureAvahi reports whether names can be published now. When avahi is missing it starts the setup job (once) and
// returns false; a failed setup is returned as an error. p.mu must be held.
func (p *Publisher) ensureAvahi(ctx context.Context, actor string) (bool, error) {
	s := p.setup
	if s == nil {
		return true, nil
	}
	loaded, running, err := p.avahiRunning(ctx)
	if err != nil {
		return false, err
	}
	if running {
		s.state, s.err = StateReady, ""
		return true, nil
	}
	switch {
	case s.state == StateSettingUp:
		return false, nil
	case s.state == StateFailed && s.Now().Sub(s.failed) < retryAfter:
		return false, fmt.Errorf("set up .local names: %s", s.err)
	}
	j, err := s.Jobs.Start(actor, SetupKind, "host:apt", func(ctx context.Context, j *jobs.Job) error {
		return p.runSetup(ctx, actor, j, loaded)
	})
	if err != nil {
		return false, fmt.Errorf("set up .local names: %w", err)
	}
	s.state, s.err, s.job = StateSettingUp, "", j.ID
	return false, nil
}

func (p *Publisher) runSetup(ctx context.Context, actor string, j *jobs.Job, loaded bool) (err error) {
	defer func() {
		p.mu.Lock()
		s := p.setup
		if err != nil {
			s.state, s.err, s.failed = StateFailed, err.Error(), s.Now()
		} else {
			s.state, s.err = StateReady, ""
		}
		p.mu.Unlock()
		if err == nil && s.OnReady != nil {
			go s.OnReady()
		}
	}()
	s := p.setup
	if !loaded {
		env := []string{"DEBIAN_FRONTEND=noninteractive"}
		j.Progress(10, "Reading the package list")
		// A stale list is not fatal: the install may still work from the cache, and its own error is the one shown.
		if uerr := p.run(ctx, j, s, hostexec.Cmd{Name: "apt-get", Actor: actor, Env: env, Args: []string{"update"}}); uerr != nil {
			j.Logf("apt-get update failed (%v); trying the install anyway.", uerr)
		}
		j.Progress(40, "Installing avahi-daemon")
		if err := p.run(ctx, j, s, hostexec.Cmd{Name: "apt-get", Actor: actor, Env: env,
			Args: []string{"install", "-y", "--no-install-recommends", "avahi-daemon"}}); err != nil {
			return fmt.Errorf("install avahi-daemon: %w", err)
		}
	} else {
		j.Logf("avahi-daemon is installed but not running.")
	}
	j.Progress(80, "Starting avahi-daemon")
	// Enable first: a package that leaves its unit disabled would not come back after a reboot.
	if err := p.bus.EnableUnit(ctx, actor, Unit); err != nil {
		return fmt.Errorf("enable avahi-daemon: %w", err)
	}
	if err := p.bus.StartUnit(ctx, actor, Unit); err != nil {
		return fmt.Errorf("start avahi-daemon: %w", err)
	}
	j.Progress(100, "Ready")
	return nil
}

// run executes a command and copies its output to the job log.
func (p *Publisher) run(ctx context.Context, j *jobs.Job, s *setup, c hostexec.Cmd) error {
	j.Logf("$ %s", c.Line())
	res, err := s.Exec.Run(ctx, c)
	for _, out := range []string{string(res.Stdout), string(res.Stderr)} {
		if out = strings.TrimSpace(out); out != "" {
			if len(out) > 4000 {
				out = "…" + out[len(out)-4000:]
			}
			j.Logf("%s", out)
		}
	}
	return err
}
