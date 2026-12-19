// @file restart.go
// @description Restarting the server for an update: the optional 10-minute warning, then power's clean restart; plus the helpers the Docker update shares (running apps, stopping them in reverse order, health and engine waits).
// Used by: api.go (restart now), scheduler.go (automatic restart), docker.go (runningApps, stopApps, waitHealthy, waitEngine).
//
// There is one clean-restart path, internal/power: it stops the apps in reverse dependency order, saves which
// ran, reboots through logind and starts them again after the boot. This file adds only the warning in front of it and
// keeps no plan of its own: two plans and two resumes would start the apps twice. The typed word "restart" is checked
// by the API (or is the autoRestart setting); power mints the host token for the reboot.
//
// The warning to share users: smbcontrol cannot send a message to clients (its commands are reload-config,
// close-share, ping and the like), and Windows and macOS ignore the old message popups anyway. So the warning is an
// entry in the activity feed ("the server restarts in 10 minutes"), which admins see, and the wait itself; nothing
// reaches SMB clients, and a person can cancel the job during the wait.
package hostupdates

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"yard/internal/activity"
	"yard/internal/jobs"
)

// Restarter restarts the host cleanly. internal/power's Service implements it; the server wires it in with SetRestarter.
type Restarter interface {
	RestartCleanly(ctx context.Context, actor, reason string) error
}

// loggedRestarter is a Restarter that writes what it does (each app it stops) to the log it is given. power's Service is one, so the
// restart job's log shows the stop order; a Restarter without it still works.
type loggedRestarter interface {
	RestartCleanlyLogged(ctx context.Context, actor, reason string, logf func(string, ...any)) error
}

// SetRestarter sets the clean-restart implementation. It is a setter because power is created after this service.
func (s *Service) SetRestarter(r Restarter) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.o.Restarter = r
}

func (s *Service) restarter() Restarter {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.o.Restarter
}

// runningApps lists the slugs of apps with running containers, in start order (by slug). Within an app the apps
// package orders containers by their depends_on labels; between apps there is no declared dependency, so the order is
// the slug order and stopping is its reverse.
func (s *Service) runningApps(ctx context.Context) ([]string, error) {
	list, err := s.o.Apps.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list apps: %w", err)
	}
	var out []string
	for _, a := range list {
		if a.Running {
			out = append(out, a.Slug)
		}
	}
	slices.Sort(out)
	return out, nil
}

// stopApps stops apps in reverse of the given start order. A failure on one app is logged and does not stop the rest:
// a restart with one stuck app must still stop the others cleanly.
func (s *Service) stopApps(ctx context.Context, j *jobs.Job, actor string, order []string) {
	for i := len(order) - 1; i >= 0; i-- {
		if ctx.Err() != nil {
			return
		}
		j.Logf("Stopping %s", order[i])
		if err := s.o.Apps.Stop(ctx, order[i], actor); err != nil {
			j.Logf("Could not stop %s: %v", order[i], err)
		}
	}
}

// waitHealthy polls an app until it runs without a failing health check, or the timeout passes.
func (s *Service) waitHealthy(ctx context.Context, j *jobs.Job, slug string) bool {
	deadline := time.Now().Add(s.o.HealthTimeout)
	for {
		list, err := s.o.Apps.List(ctx)
		if err == nil {
			for _, a := range list {
				if a.Slug == slug && a.Running && a.Healthy {
					j.Logf("%s is healthy.", slug)
					return true
				}
			}
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			j.Logf("%s did not become healthy in time.", slug)
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(s.o.Poll):
		}
	}
}

// StartRestart restarts the server as a job. warn waits ten minutes after a notice in the activity feed.
func (s *Service) StartRestart(actor string, warn bool) (*jobs.Job, error) {
	if s.restarter() == nil {
		return nil, errors.New("restarting is not available: no restarter is set")
	}
	return s.start(actor, KindRestart, func(ctx context.Context, j *jobs.Job) error { return s.restart(ctx, j, actor, warn) })
}

func (s *Service) restart(ctx context.Context, j *jobs.Job, actor string, warn bool) error {
	if warn {
		j.Progress(0, "Warning people on the network")
		s.note("host.restart.warning", activity.Watch, fmt.Sprintf("The server restarts in %d minutes", int(s.o.WarnDelay.Minutes())), "Save your work and close files you have open on the shares.", actor)
		j.Logf("Waiting %s before the restart so people can save their work.", s.o.WarnDelay)
		select {
		case <-ctx.Done():
			s.note("host.restart.cancelled", activity.Info, "The restart was cancelled", "", actor)
			return ctx.Err()
		case <-time.After(s.o.WarnDelay):
		}
	}
	j.Progress(20, "Stopping apps and restarting")
	j.Logf("Stopping the apps and restarting the server through logind. Yard starts the apps again after it is back.")
	var err error
	if lr, ok := s.restarter().(loggedRestarter); ok {
		err = lr.RestartCleanlyLogged(ctx, actor, "host update", j.Logf)
	} else {
		err = s.restarter().RestartCleanly(ctx, actor, "host update")
	}
	if err != nil {
		return fmt.Errorf("restart: %w", err)
	}
	j.Logf("The server is going down.")
	return nil
}

// waitEngine polls the Docker engine until it answers, for up to EngineTimeout.
func (s *Service) waitEngine(ctx context.Context, j *jobs.Job) bool {
	deadline := time.Now().Add(s.o.EngineTimeout)
	for {
		if _, err := s.o.Docker.Info(ctx); err == nil {
			return true
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			j.Logf("The Docker engine did not answer in time.")
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(s.o.Poll):
		}
	}
}
