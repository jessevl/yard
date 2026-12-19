// @file setup.go
// @description Installs Samba, wsdd2 and avahi-daemon the first time a share is made, then enables and starts them.
// Used by: Service.Reconcile.
//
// Same pattern as internal/mdns/setup.go: a job, because apt can take a minute and Reconcile runs inside request
// handlers; the state is reported to the screen; a failure is retried only after a pause, so a box without internet
// does not run apt every tick. Samba is the only fatal part: wsdd2 (Windows discovery) is missing from some releases
// and avahi may already run, so their trouble is logged and the shares still work.
//
// While the Samba package installs, the distribution's own smb.conf is live for a few seconds. It has no shares of its
// own that open without a password, and Reconcile writes the Yard config (with hosts allow) as soon as the job ends.
package shares

import (
	"context"
	"fmt"
	"strings"
	"time"

	"yard/internal/hostexec"
	"yard/internal/jobs"
)

// SetupKind is the kind of the job that sets file sharing up.
const SetupKind = "samba.setup"

// avahiUnit is checked here only to install it with Samba when it is missing (macOS discovery needs it).
const avahiUnit = "avahi-daemon.service"

// vfsPackage holds recycle.so and the fruit modules.
const vfsPackage = "samba-vfs-modules"

// retryAfter is how long a failed setup waits before the next Reconcile tries again.
const retryAfter = 10 * time.Minute

// Setup states, as the screen reports them.
const (
	SetupReady     = "ready"
	SetupSettingUp = "settingUp"
	SetupFailed    = "failed"
)

// SetupStatus is the state of the Samba install; State is "" until the first share needed it.
type SetupStatus struct {
	State string `json:"state"`
	Error string `json:"error"`
	Job   string `json:"job"`
}

// ensureSetup starts the install job once. It returns nil while the job runs (the screen shows its state) and an error
// for a failure that is still within the retry pause. s.mu is held.
func (s *Service) ensureSetup(ctx context.Context, actor string) error {
	s.stateMu.RLock()
	st := s.state
	s.stateMu.RUnlock()
	switch {
	case st.setup == SetupSettingUp:
		return nil
	case st.setup == SetupFailed && s.opts.Now().Sub(st.setupFailed) < retryAfter:
		return fmt.Errorf("set up file sharing: %s", st.setupErr)
	}
	avahi, err := s.opts.Bus.UnitStatus(ctx, avahiUnit)
	if err != nil {
		return err
	}
	needAvahi := avahi.LoadState != "loaded"
	j, err := s.opts.Jobs.Start(actor, SetupKind, "host:apt", func(ctx context.Context, j *jobs.Job) error {
		return s.runSetup(ctx, actor, j, needAvahi)
	})
	if err != nil {
		return fmt.Errorf("set up file sharing: %w", err)
	}
	s.setState(func(st *state) { st.setup, st.setupErr, st.setupJob = SetupSettingUp, "", j.ID })
	return nil
}

func (s *Service) runSetup(ctx context.Context, actor string, j *jobs.Job, needAvahi bool) (err error) {
	defer func() {
		s.setState(func(st *state) {
			if err != nil {
				st.setup, st.setupErr, st.setupFailed = SetupFailed, err.Error(), s.opts.Now()
			} else {
				st.setup, st.setupErr = SetupReady, ""
			}
		})
		if err == nil && s.opts.OnReady != nil {
			go s.opts.OnReady()
		}
	}()
	env := []string{"DEBIAN_FRONTEND=noninteractive"}
	j.Progress(5, "Reading the package list")
	// A stale list is not fatal: the install may still work from the cache, and its own error is the one shown.
	if uerr := s.run(ctx, j, hostexec.Cmd{Name: "apt-get", Actor: actor, Env: env, Args: []string{"update"}}); uerr != nil {
		j.Logf("apt-get update failed (%v); trying the install anyway.", uerr)
	}
	j.Progress(20, "Installing Samba")
	if err := s.run(ctx, j, hostexec.Cmd{Name: "apt-get", Actor: actor, Env: env,
		Args: []string{"install", "-y", "--no-install-recommends", "samba"}}); err != nil {
		return fmt.Errorf("install samba: %w", err)
	}
	// The recycle bin and Time Machine use VFS modules that Ubuntu and Debian only recommend; without them a share that
	// names one answers NT_STATUS_BAD_NETWORK_NAME.
	j.Progress(40, "Installing the Samba modules for the recycle bin and Time Machine")
	if err := s.run(ctx, j, hostexec.Cmd{Name: "apt-get", Actor: actor, Env: env,
		Args: []string{"install", "-y", "--no-install-recommends", vfsPackage}}); err != nil {
		return fmt.Errorf("install %s: %w", vfsPackage, err)
	}
	units := []string{smbUnit}
	j.Progress(55, "Installing wsdd2, so Windows finds the shares")
	if werr := s.run(ctx, j, hostexec.Cmd{Name: "apt-get", Actor: actor, Env: env,
		Args: []string{"install", "-y", "--no-install-recommends", "wsdd2"}}); werr != nil {
		j.Logf("wsdd2 could not be installed (%v); Windows will not list the shares in Network, but \\\\host\\Share works.", werr)
	} else {
		units = append(units, wsddUnit)
	}
	if needAvahi {
		j.Progress(70, "Installing avahi-daemon, so Macs find the shares")
		if aerr := s.run(ctx, j, hostexec.Cmd{Name: "apt-get", Actor: actor, Env: env,
			Args: []string{"install", "-y", "--no-install-recommends", "avahi-daemon"}}); aerr != nil {
			j.Logf("avahi-daemon could not be installed (%v); Macs will not list the shares, but smb://host.local/Share works once .local names are set up.", aerr)
		} else {
			units = append(units, avahiUnit)
		}
	}
	j.Progress(85, "Starting the services")
	for _, unit := range units {
		if err := s.opts.Bus.EnableUnit(ctx, actor, unit); err != nil {
			return fmt.Errorf("enable %s: %w", unit, err)
		}
		if err := s.opts.Bus.StartUnit(ctx, actor, unit); err != nil {
			return fmt.Errorf("start %s: %w", unit, err)
		}
	}
	j.Progress(100, "Ready")
	return nil
}

// run executes a command and copies its output to the job log.
func (s *Service) run(ctx context.Context, j *jobs.Job, c hostexec.Cmd) error {
	j.Logf("$ %s", c.Line())
	res, err := s.opts.Exec.Run(ctx, c)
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
