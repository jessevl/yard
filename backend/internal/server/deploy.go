// @file deploy.go
// @description Wires the deploy service (create, edit, remove and adopt apps from compose) into the server, and connects it to the network side (a deployed app with a web port gets its <slug>.local route), the media stack and the suite (a deployed or removed suite app updates the other apps' lists of addresses).
// Used by: Setup in server.go.
package server

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/apps"
	"yard/internal/catalogue"
	"yard/internal/deploy"
	"yard/internal/docker"
	"yard/internal/host"
	"yard/internal/hostexec"
	"yard/internal/jobs"
	"yard/internal/media"
	"yard/internal/network"
	"yard/internal/recreate"
	"yard/internal/secrets"
	"yard/internal/suite"
	"yard/internal/updates"
)

// appRoutes adapts the network side to deploy's RouteHook.
type appRoutes struct {
	routes network.AppRoutes
	engine docker.Engine
	// host is the .local name an app was told at install ("" lets the network side pick one); nil never knows one.
	host func(slug string) string
}

// AppDeployed gives an app with a web port its home route. The container is looked up by its compose labels, because
// container_name can rename it away from <project>-<service>-1. When no name is free (network.ErrConflict) the error
// comes back and the deploy only logs it: the app runs, and the person picks another name on the Network page.
func (r appRoutes) AppDeployed(ctx context.Context, a deploy.AppInfo) error {
	if a.WebPort <= 0 {
		return nil
	}
	name, err := r.containerOf(ctx, a.Project, a.WebService)
	if err != nil {
		return err
	}
	spec := network.AppRouteSpec{App: a.Slug, Container: name, Port: a.WebPort}
	if r.host != nil {
		spec.Host = r.host(a.Slug)
	}
	if _, err := r.routes.EnsureAppRoute(ctx, a.Actor, spec); err != nil {
		return fmt.Errorf("route for %s: %w", a.Slug, err)
	}
	return nil
}

// AppRemoved deletes the app's routes.
func (r appRoutes) AppRemoved(ctx context.Context, actor, slug string) error {
	return r.routes.RemoveAppRoutes(ctx, actor, slug)
}

// RemoveOfficeRoute takes the route of Drift's former document server away (suite/officeremoved.go).
func (r appRoutes) RemoveOfficeRoute(ctx context.Context, actor string) error {
	return r.routes.RemoveAppRoutes(ctx, actor, suite.OfficeRouteApp)
}

// Volumes lists the engine's volumes, for suite/officeremoved.go.
func (r appRoutes) Volumes(ctx context.Context) ([]docker.Volume, error) {
	return r.engine.Volumes(ctx)
}

// RemoveVolume removes one volume, never forced, for suite/officeremoved.go.
func (r appRoutes) RemoveVolume(ctx context.Context, name string) error {
	return r.engine.RemoveVolume(ctx, name)
}

// containerOf returns the name of the container of a compose service, preferring a running one.
func (r appRoutes) containerOf(ctx context.Context, project, service string) (string, error) {
	cs, err := r.engine.Containers(ctx)
	if err != nil {
		return "", fmt.Errorf("find the container of %s: %w", service, err)
	}
	found := ""
	for _, c := range cs {
		if c.Labels[docker.LabelProject] != project || c.Labels[docker.LabelService] != service {
			continue
		}
		if c.State == "running" {
			return c.Name(), nil
		}
		if found == "" {
			found = c.Name()
		}
	}
	if found == "" {
		return "", fmt.Errorf("no container for service %s of %s", service, project)
	}
	return found, nil
}

// wireDeploy registers the deploy endpoints. routes is the network side; nil keeps deploy.NopRoutes (tests).
func wireDeploy(se *core.ServeEvent, app core.App, runner *jobs.Runner, h *host.Host, box *secrets.Box, dockerRun hostexec.Runner, reg *updates.Registry, routes network.AppRoutes, suiteRegistry string, st *storage, appsSvc *apps.Service, intents *recreate.Store, repaired *func(string, bool)) *suite.Service {
	var (
		med *media.Service
		su  *suite.Service
	)
	opts := deploy.Options{Intents: intents, AppsDir: docker.AppsDir, DiskGuard: st.Disks.Missing,
		OnSettled: func() { st.Folders.Kick() },
		// A suite app that appeared or changed its address is passed on to the other suite apps (suite/suiteapps.go).
		OnDeployed: func(_ context.Context, actor, slug string) {
			if su != nil {
				su.Sync(actor, slug)
			}
		},
		// The network a suite app's file names (Compass's) exists before compose starts it.
		BeforeUp: func(ctx context.Context, slug string) {
			if su != nil {
				su.PrepareUp(ctx, slug)
			}
		},
		// Removing a media app makes Yard forget what it kept for it; a removed suite app leaves the other apps' app switchers.
		OnRemoved: func(ctx context.Context, actor, slug string) {
			if med != nil {
				med.AppRemoved(ctx, actor, slug)
			}
			if su != nil {
				su.Sync(actor, slug)
			}
		}}
	if routes != nil {
		opts.Routes = appRoutes{routes: routes, engine: h.Docker, host: func(slug string) string {
			if su == nil {
				return ""
			}
			return su.RouteHost(slug)
		}}
	}
	svc := deploy.New(app, runner, dockerRun, h.FS, box, h.Docker, opts)
	*repaired = svc.Repaired
	svc.Routes(se.Router)
	su = suite.New(app, svc, runner, suite.Options{Ports: fakeSuitePorts(os.Getenv), Registry: reg, RepoPrefix: suiteRegistry, Storage: st.Disks, Folders: st.Folders,
		// The address the household opens Yard at, as the Network page shows it: every suite app is given it.
		OfficeCleanup: officeCleanup(routes, h),
		// A change Compass asks for leaves a stopped app stopped.
		AppRunning: svc.Running,
		FreeHost:   freeHost(routes),
		YardAddress: func(ctx context.Context) string {
			if name := localName(ctx, h); name != "" {
				return "https://" + name
			}
			return ""
		}})
	su.Routes(se.Router)
	// The media stack: set up, connected, kept in step.
	med, err := media.New(app, media.Options{Deploy: svc, Jobs: runner, Box: box, Engine: h.Docker, FS: h.FS, Exec: h.Exec, Storage: st.Disks, Folders: st.Folders, AppsDir: docker.AppsDir, Releases: reg,
		YardHost: func() string { return localName(context.Background(), h) }})
	if err != nil {
		app.Logger().Error("media: read the bundled apps", "error", err)
		return su
	}
	med.Routes(se.Router)
	// Reel joins the media stack: the suite installs it with the media tree, yardshare's ids and SABnzbd's key.
	su.SetMedia(med)
	// The catalogue: the suite apps and the media apps are its entries.
	entries, err := catalogue.SuiteEntries(su)
	if err != nil {
		app.Logger().Error("catalogue: read the bundled apps", "error", err)
		return su
	}
	cat := catalogue.New(append(entries, med.Entries()...), appsSvc, su)
	cat.SetMedia(med)
	cat.Routes(se.Router)
	return su
}

// localName is the box's own name on the network (orchard.local), or "" when it cannot be read.
func localName(ctx context.Context, h *host.Host) string {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	name, err := h.Bus.Hostname(ctx)
	if err != nil || name == "" {
		return ""
	}
	return strings.ToLower(name) + ".local"
}

// freeHost is nil without a network side (tests).
func freeHost(routes network.AppRoutes) func(context.Context, string) (string, error) {
	if routes == nil {
		return nil
	}
	return routes.FreeAppHost
}

// officeCleanup is nil without a network side (tests).
func officeCleanup(routes network.AppRoutes, h *host.Host) suite.OfficeCleanup {
	if routes == nil {
		return nil
	}
	return appRoutes{routes: routes, engine: h.Docker}
}

// fakeSuitePorts reads YARD_SUITE_PORTS ("drift=8091,harbour=8071") for the fake host only: end-to-end tests run a
// real app on another loopback port than the catalog's, so that Yard's claim and push never reach a real app on the
// catalog port. Ignored on a real host; the address is still 127.0.0.1.
func fakeSuitePorts(get func(string) string) map[string]int {
	if get("YARD_HOST") != "fake" {
		return nil
	}
	out := map[string]int{}
	for _, kv := range strings.Split(get("YARD_SUITE_PORTS"), ",") {
		id, v, ok := strings.Cut(strings.TrimSpace(kv), "=")
		if n, err := strconv.Atoi(v); ok && err == nil && n > 0 && n < 65536 {
			out[id] = n
		}
	}
	return out
}
