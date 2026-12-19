// @file registries.go
// @description Wires private registry sign-ins into the server: the endpoints, the registry client the update checks use, and the runner docker commands go through so `compose pull` and `up` carry the sign-ins.
// Used by: Setup in server.go.
package server

import (
	"context"
	"net/http"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/host"
	"yard/internal/hostexec"
	"yard/internal/registries"
	"yard/internal/secrets"
	"yard/internal/updates"
)

// wireRegistries registers the endpoints and returns the shared registry client, the docker runner and the service (the install token goes in through it). The docker
// config file is rewritten once at start-up, so a restored database or a deleted file heals itself.
func wireRegistries(se *core.ServeEvent, app core.App, h *host.Host, box *secrets.Box) (*updates.Registry, hostexec.Runner, *registries.Service) {
	client := &updates.Registry{}
	if h.Fake && h.Registry != nil {
		// The example box has no internet: its images and their newer versions come from the box itself.
		client.HTTP = &http.Client{Transport: h.Registry}
		client.BaseURL = func(string) string { return "http://registry.example" }
	}
	svc := registries.New(app, box, h.FS, client, "")
	client.Credentials = svc.Lookup
	svc.Routes(se.Router)
	if err := svc.Sync(context.Background(), "system"); err != nil {
		app.Logger().Error("write the registry sign-in file", "error", err)
	}
	return client, registries.Runner{Inner: h.Local, Dir: svc}, svc
}
