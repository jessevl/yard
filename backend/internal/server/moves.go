// @file moves.go
// @description Wires Moves: the moves service with its adapters to apps, folders and shares, the lock that keeps a disk with a move from being ejected, and the follow-up of units after Yard starts.
// Used by: Setup in server.go; wireStorage (the disk lock).
package server

import (
	"context"
	"fmt"
	"path"
	"sync"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/apps"
	"yard/internal/compose"
	"yard/internal/docker"
	"yard/internal/host"
	"yard/internal/hostfs"
	"yard/internal/jobs"
	"yard/internal/moves"
	"yard/internal/shares"
	"yard/internal/suite"
)

// moveLock is disks.Options.Busy before the moves service exists: the disks service is built first, the lock is filled in
// when moves are wired.
type moveLock struct {
	mu  sync.Mutex
	svc *moves.Service
}

func (l *moveLock) busy(serial string) string {
	l.mu.Lock()
	svc := l.svc
	l.mu.Unlock()
	if svc == nil {
		return ""
	}
	return svc.Busy(serial)
}

func (l *moveLock) set(svc *moves.Service) {
	l.mu.Lock()
	l.svc = svc
	l.mu.Unlock()
}

// wireMoves builds the moves service and registers its routes. Call the returned start once Yard serves.
func wireMoves(se *core.ServeEvent, app core.App, h *host.Host, runner *jobs.Runner, st *storage, appsSvc *apps.Service, act *apps.Actions, shareSvc *shares.Service) func() {
	svc := moves.New(app, moves.Options{
		Exec: h.Exec, Jobs: runner, Bus: h.Bus, FS: h.FS, Disks: st.Disks, Folders: st.Folders, Apps: moveApps{svc: appsSvc, act: act, fs: h.FS},
		AppMounts: dockerAppMounts{h.Docker}, Confirm: h.Confirm, // Dir stays empty: the unit appends to /srv/yard/moves on the host, the same path as in the container
		OnFinished: func() { st.Folders.Kick() },
		OnSwitched: func(ctx context.Context, _ string) {
			if err := shareSvc.Reconcile(ctx, "system"); err != nil {
				app.Logger().Warn("shares after a folder move", "error", err)
			}
		},
	})
	st.Moves.set(svc)
	svc.Routes(se.Router)
	app.OnTerminate().BindFunc(func(te *core.TerminateEvent) error {
		svc.Close() // the units keep running; only the following stops
		return te.Next()
	})
	return func() {
		if err := svc.Recover(); err != nil {
			app.Logger().Error("moves: find the running moves again", "error", err)
		}
	}
}

// moveApps adapts the apps service and actions to what a move does to an app.
type moveApps struct {
	svc *apps.Service
	act *apps.Actions
	fs  *hostfs.FS
}

func composePath(slug string) string { return path.Join(docker.AppsDir, slug, "compose.yml") }

func (a moveApps) Name(ctx context.Context, slug string) (string, error) {
	app, err := a.svc.Get(ctx, slug)
	if err != nil {
		return "", err
	}
	if !app.Managed {
		return "", fmt.Errorf("%s is not managed by Yard", slug)
	}
	return suiteName(slug, app.Name), nil
}

// suiteName is a Yard app's catalogue name ("Lighthouse"), so a split names its folder record exactly as a fresh install
// does ("Lighthouse files"); any other app keeps the name it was deployed with.
func suiteName(slug, deployed string) string {
	if a, ok := suite.Find(slug); ok {
		return a.Name
	}
	return deployed
}

func (a moveApps) Compose(slug string) (string, error) {
	b, err := a.fs.ReadFile(composePath(slug))
	return string(b), err
}

// Splits is the files of a suite app that are still inside its ./data.
func (a moveApps) Splits(slug, text string) []compose.FilesSplit { return suite.SplitsOf(text, slug) }

func (a moveApps) Binds(_ context.Context, slug string) ([]moves.Bind, error) {
	text, err := a.Compose(slug)
	if err != nil {
		return nil, err
	}
	an := compose.Analyze(context.Background(), text, compose.Options{Slug: slug, AppsDir: docker.AppsDir})
	files := map[string]bool{} // service + container path of every yard.files label
	for _, sv := range an.Services {
		for _, p := range sv.Files {
			files[sv.Name+" "+path.Clean(p)] = true
		}
	}
	var out []moves.Bind
	for _, f := range an.Folders {
		if f.Kind != "folder" {
			continue
		}
		for i := range f.Services {
			out = append(out, moves.Bind{Service: f.Services[i], Target: f.Targets[i], Source: f.Path, Files: files[f.Services[i]+" "+path.Clean(f.Targets[i])], ReadOnly: f.ReadOnly})
		}
	}
	return out, nil
}

func (a moveApps) WriteCompose(actor, slug, text string) error {
	return a.fs.WriteFile(actor, composePath(slug), []byte(text), 0o644, nil)
}

func (a moveApps) Stop(ctx context.Context, slug string) error {
	return a.act.RunApp(ctx, slug, apps.ActionStop)
}
func (a moveApps) Start(ctx context.Context, slug string) error {
	return a.act.RunApp(ctx, slug, apps.ActionStart)
}
func (a moveApps) Recreate(ctx context.Context, slug, actor string) error {
	return a.act.RecreateApp(ctx, slug, actor)
}
func (a moveApps) Healthy(ctx context.Context, slug string) (bool, string, error) {
	return a.svc.Health(ctx, slug)
}
