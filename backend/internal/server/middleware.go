// @file middleware.go
// @description Request middleware: security headers, PocketBase's dashboard hidden outside dev mode, and what the health probe adds for a signed-in request.
// Used by: internal/server.
package server

import (
	"context"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	kitmw "github.com/jessevl/frameer/go/middleware"

	"yard/internal/config"
	"yard/internal/docker"
)

// securityMiddleware hides the dashboard and sets the security headers on every response.
//
// The dashboard answers 404, not 403: a superuser exists but is never shown, and nothing on the network
// should learn that the dashboard is there.
func securityMiddleware(app core.App, cfg config.Config) func(*core.RequestEvent) error {
	return func(e *core.RequestEvent) error {
		if kitmw.IsAdminUIPath(e.Request.URL.Path) && !cfg.AllowAdminUI && !app.IsDev() {
			return e.NotFoundError("", nil)
		}
		h := e.Response.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		return e.Next()
	}
}

// healthInfo is what /api/health adds for a signed-in request (Frameer's Go kit middleware.Health answers the
// route): "docker" (the engine's version) and "os" (the distribution), which the setup wizard shows in its footer.
// Nothing but the Yard version is told to anyone who is not signed in.
func healthInfo(info func(context.Context) (docker.Info, error)) func(context.Context) map[string]string {
	if info == nil {
		return nil
	}
	return func(ctx context.Context) map[string]string {
		i, err := info(ctx)
		if err != nil {
			return nil
		}
		return map[string]string{"docker": i.ServerVersion, "os": i.OperatingSystem}
	}
}
