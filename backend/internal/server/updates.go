// @file updates.go
// @description Wires app updates (registry checks, the update flow with rollback, History, the patch policy) into the server, in one place so merges stay small.
// Used by: Setup in server.go.
package server

import (
	"context"
	"path/filepath"
	"strings"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/apps"
	"yard/internal/diskguard"
	"yard/internal/host"
	"yard/internal/hostexec"
	"yard/internal/jobs"
	"yard/internal/notify"
	"yard/internal/recreate"
	"yard/internal/suite"
	"yard/internal/updates"
)

// wireUpdates registers the update endpoints and returns the scheduler, which the caller runs only when Yard really
// serves. The updater drives `docker compose` through the local runner.
func wireUpdates(se *core.ServeEvent, app core.App, runner *jobs.Runner, h *host.Host, notifier *notify.Service, registry *updates.Registry, dockerRun hostexec.Runner, backup updates.BackupHook, guard diskguard.Func, intents *recreate.Store, appsSvc *apps.Service, settled func(slug string, ok bool)) (runs, repair func(ctx context.Context)) {
	checker := updates.NewChecker(app, h.Docker, registry, nil)
	checker.Suite = suiteImage
	updater := updates.NewUpdater(updates.Options{App: app, Docker: h.Docker, Exec: dockerRun, Jobs: runner, Checker: checker, Notifier: notifier, Backup: backup, DiskGuard: guard, FilePath: fakeFilePath(h), Intents: intents})
	(&updates.API{Checker: checker, Updater: updater}).Routes(se.Router)
	// Apps this Yard left half recreated are finished or undone once Docker answers.
	rep := &recreate.Repairer{App: app, Store: intents, Docker: h.Docker, Exec: dockerRun, Jobs: runner, Notifier: notifier,
		Known: func(slug string) bool { _, err := appsSvc.Get(context.Background(), slug); return err == nil },
		Name: func(slug string) string {
			a, err := appsSvc.Get(context.Background(), slug)
			if err != nil {
				return ""
			}
			return a.Name
		},
		Rollback: updater.RepairRollback,
		Settled:  settled,
	}
	repair = func(ctx context.Context) {
		if err := rep.Run(ctx); err != nil {
			app.Logger().Warn("repair of interrupted app operations", "error", err)
		}
	}
	return updates.NewScheduler(checker, updater, updates.SchedulerOptions{}).Run, repair
}

// fakeFilePath keeps the example box's updates out of the real /srv/yard: its app folders live under the fake host root.
// Nil on a real host, where Yard opens host paths as they are.
func fakeFilePath(h *host.Host) func(string) string {
	if !h.Fake || h.FS == nil {
		return nil
	}
	return func(p string) string {
		if r, err := h.FS.Resolve(p); err == nil {
			return r
		}
		return filepath.Join(h.FS.Root(), filepath.FromSlash(p))
	}
}

// suiteImage says whether image is the bundled suite app slug runs (those take any newer version, majors included).
// Both the slug and the image repository must match, so an app of someone else's that is only called "drift" is not one.
func suiteImage(slug, image string) bool {
	a, ok := suite.Find(slug)
	return ok && strings.HasPrefix(image, a.Repo+":")
}
