// @file install.go
// @description Installing updates: a job that runs `apt-get dist-upgrade` noninteractively with the log streamed into it, now or at a scheduled time, after any running backup.
// Used by: api.go (install now), scheduler.go (scheduled installs).
//
// Docker's packages are held in apt, so dist-upgrade skips them; ensureDockerHeld makes sure of it before every
// run, because a box set up by hand may not hold them. Config files the person edited are kept (--force-confold).
package hostupdates

import (
	"context"
	"fmt"
	"time"

	"yard/internal/activity"
	"yard/internal/jobs"
)

// StartInstall installs the pending updates as a job. scheduled installs wait for running backups first; one a person
// asks for starts at once.
func (s *Service) StartInstall(actor string, scheduled bool) (*jobs.Job, error) {
	return s.start(actor, KindInstall, func(ctx context.Context, j *jobs.Job) error { return s.install(ctx, j, actor, scheduled) })
}

func (s *Service) install(ctx context.Context, j *jobs.Job, actor string, scheduled bool) error {
	if scheduled {
		if err := s.waitForBackups(ctx, j); err != nil {
			return err
		}
	}
	if err := s.ensureDockerHeld(ctx, j, actor); err != nil {
		return err
	}
	j.Progress(5, "Refreshing package lists")
	if _, err := s.run(ctx, j, actor, "apt-get", "update"); err != nil {
		return fmt.Errorf("apt-get update: %w", err)
	}
	j.Progress(15, "Installing updates")
	_, err := s.run(ctx, j, actor, "apt-get", "-y", "-o", "Dpkg::Options::=--force-confold", "dist-upgrade")
	if err != nil {
		s.note("host.updates.failed", activity.Failed, "Installing updates failed", err.Error(), actor)
		return fmt.Errorf("apt-get dist-upgrade: %w", err)
	}
	j.Progress(90, "Checking what is left")
	// A failed re-check must not fail an install that worked; the daily check tries again.
	if cerr := s.check(ctx, j, actor, false); cerr != nil {
		j.Logf("The updates are installed, but the list could not be refreshed: %v", cerr)
	}
	rest := s.restartState()
	title := "Updates installed"
	if rest.Required {
		title = "Updates installed; the server needs a restart"
	}
	s.note("host.updates.installed", activity.Info, title, "", actor)
	return nil
}

// waitForBackups holds a scheduled install while any backup job runs, so apt does not change packages under a dump.
func (s *Service) waitForBackups(ctx context.Context, j *jobs.Job) error {
	logged := false
	for s.backupsRunning() {
		if !logged {
			j.Logf("Waiting for the running backup to finish before installing updates.")
			j.Progress(0, "Waiting for backups")
			logged = true
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(s.o.BackupPoll):
		}
	}
	return nil
}
