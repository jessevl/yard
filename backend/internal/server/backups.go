// @file backups.go
// @description Wires backups (destinations, jobs, restic runs, restore, the settings backup and the pre-update hook) into the server, in one place so merges stay small.
// Used by: Setup in server.go.
package server

import (
	"context"
	"errors"
	"path/filepath"
	"sync"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/alerts"
	"yard/internal/backups"
	"yard/internal/config"
	"yard/internal/docker"
	"yard/internal/host"
	"yard/internal/hostexec"
	"yard/internal/jobs"
	"yard/internal/notify"
	"yard/internal/secrets"
	"yard/internal/suite"
)

// wireBackups registers the backup endpoints and returns the service, which the update flow uses as its backup hook,
// and the scheduler loop, which the caller runs only when Yard really serves. restic runs through the local runner.
// On the example box restic is an in-memory fake with the example destinations and history.
//
// Backup disks (role=backup, by serial) and folders come from Storage. A backup disk that is mounted wakes the
// scheduler, so a run a missing USB disk made impossible is caught up at once. The example box keeps its own
// example disks so the backups story is the same everywhere.
func wireBackups(se *core.ServeEvent, app core.App, cfg config.Config, runner *jobs.Runner, h *host.Host, box *secrets.Box, notifier *notify.Service, store *storage, ready *diskReady, suiteSvc *suite.Service) (*backups.Service, func(ctx context.Context)) {
	opts := backups.Options{
		App: app, Local: h.Local, Docker: h.Docker, Box: box, Jobs: runner, Notifier: notifier,
		DataRoot: cfg.DataRoot, HostRoot: cfg.HostRoot, HostFS: h.FS,
		Restart: func() { _ = app.Restart() },
		Disks:   backupDisks{store.Disks}, Folders: backupFolders{store.Folders},
		History:   destHistory{store.Metrics},
		DiskGuard: store.Disks.Missing,
		Suite:     suiteApps(suiteSvc),
	}
	if suiteSvc != nil {
		// A restored suite app's file may name its Compass network: it exists before the app starts.
		opts.BeforeStart = suiteSvc.PrepareUp
	}
	if opts.DataRoot == "" {
		opts.DataRoot = filepath.Dir(app.DataDir())
	}
	var fr *backups.FakeRestic
	if h.Fake {
		fr = backups.NewFakeRestic()
		if fake, ok := h.Local.(*hostexec.Fake); ok {
			fake.Chain(fr.Handle)
		}
		opts.Exec = backups.FakeExec{}
		opts.Disks = &backups.FakeDisks{}
		opts.Suite = backups.FakeSuite{}
		opts.Restart = nil
	} else {
		opts.Exec = docker.NewClient(docker.DefaultSocket)
	}
	svc := backups.New(opts)
	// Nothing can be running yet: scratch files of work a stop or crash interrupted go now.
	svc.CleanLeftovers()
	if err := svc.EnsureSystemJob(); err != nil {
		app.Logger().Error("create the settings backup job", "error", err)
	}
	if fr != nil {
		if err := svc.SeedExample(fr); err != nil {
			app.Logger().Error("example backups", "error", err)
		}
	}
	(&backups.API{S: svc}).Routes(se.Router)
	sched := backups.NewScheduler(svc, backups.SchedulerOptions{})
	ready.set(sched.Poke)
	return svc, sched.Run
}

// lateBackups is the alerts engine's backup source, filled in once the backups service exists (it is wired after the
// engine). Before that it answers with an error, so the rules are skipped rather than taken as all clear.
type lateBackups struct {
	mu  sync.Mutex
	svc *backups.Service
}

func (l *lateBackups) set(s *backups.Service) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.svc = s
}

func (l *lateBackups) BackupIssues(ctx context.Context) ([]alerts.BackupIssue, error) {
	l.mu.Lock()
	s := l.svc
	l.mu.Unlock()
	if s == nil {
		return nil, errors.New("backups are not ready yet")
	}
	list, err := s.Issues(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]alerts.BackupIssue, 0, len(list))
	for _, is := range list {
		out = append(out, alerts.BackupIssue{Key: is.Key, Title: is.Title, Detail: is.Detail, Missed: is.Missed, Slot: is.Slot})
	}
	return out, nil
}

// suiteApps hands the suite service to backups as its way to the apps; a nil service stays a nil interface.
func suiteApps(su *suite.Service) backups.SuiteApps {
	if su == nil {
		return nil
	}
	return su
}
