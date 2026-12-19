// @file selfupdate.go
// @description Wires Yard's own update: settles the outcome of the last update, registers the endpoints and returns the daily check loop.
// Used by: Setup in server.go.
package server

import (
	"context"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/config"
	"yard/internal/host"
	"yard/internal/jobs"
	"yard/internal/secrets"
	"yard/internal/selfupdate"
	"yard/internal/updates"
)

// wireSelfUpdate takes in the token install.sh left and, through installToken, also stores it as the ghcr.io sign-in. It
// runs before netw.start, so the sign-in is in place before the first proxy start. It must run after
// jobs.Runner.Recover: the restart marked the update's job failed, and Reconcile gives it the real result. The returned function runs the daily check; the caller starts it only when Yard really serves.
func wireSelfUpdate(se *core.ServeEvent, app core.App, cfg config.Config, runner *jobs.Runner, h *host.Host, box *secrets.Box, registry *updates.Registry, version string, installToken func(ctx context.Context, token string) error) func(ctx context.Context) {
	svc := selfupdate.New(selfupdate.Options{
		App: app, Docker: h.Docker, Jobs: runner, Box: box, Registry: registry, DataRoot: cfg.DataRoot, Version: version,
		HealthURL: selfupdate.HealthURLFor(cfg.HTTPAddr), DevImages: cfg.DevImages,
		// The token install.sh hands over is also the ghcr.io sign-in, so the proxy and the apps pull with it.
		OnInstallToken: func(token string) error { return installToken(context.Background(), token) },
	})
	if err := svc.ImportInstallToken(); err != nil {
		app.Logger().Error("take in the token install.sh left", "error", err)
	}
	if err := svc.Reconcile(); err != nil {
		app.Logger().Error("settle the last self-update", "error", err)
	}
	svc.Routes(se.Router)
	return svc.Run
}
