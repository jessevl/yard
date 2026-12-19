// @file service.go
// @description The deploy service: creates, edits, removes and adopts the apps Yard runs from compose files, driving `docker compose` through an injected hostexec runner and writing files only through hostfs.
// Used by: internal/server (wiring).
//
// Layout of an app on disk: /srv/yard/apps/<slug>/compose.yml, .env (mode 600) and yard.json. Compose runs
// with `-p <project> --project-directory <dir>`, so the same directory works for the CLI inside Yard and for the
// daemon on the host.
package deploy

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"regexp"
	"strings"
	"time"
	"yard/internal/diskguard"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/audit"
	"yard/internal/compose"
	"yard/internal/docker"
	"yard/internal/hostexec"
	"yard/internal/hostfs"
	"yard/internal/jobs"
	"yard/internal/recreate"
	"yard/internal/secrets"
)

// Collection is the PocketBase collection apps are stored in (migration 009).
const Collection = "apps"

// Sources of an app (the `source` field; the apps list's `kind` describes what Docker found instead, see docs/api/apps.md).
const (
	SourceCompose = "compose"
	SourceSingle  = "single"
	SourceAdopted = "adopted"
)

// States of the last deploy.
const (
	StateDeploying = "deploying"
	StateDeployed  = "deployed"
	StateFailed    = "failed"
	StateRemoving  = "removing"
)

// Job kinds and the resource lock name.
const (
	JobDeploy   = "app.deploy"
	JobRedeploy = "app.redeploy"
	JobRemove   = "app.remove"
)

func resource(slug string) string { return "app:" + slug }

// AppInfo is what a route hook needs to know about an app.
type AppInfo struct {
	Slug    string
	Name    string
	Project string
	Source  string
	// Actor is who started the deploy, for the audit record of whatever the hook changes.
	Actor string
	// WebPort is the container port to route to, 0 when the app has none; WebService is the service that has it.
	WebPort    int
	WebService string
	// Published is the host port WebPort is published on, 0 when it is not published.
	Published int
}

// RouteHook is how the network side hears about apps. AppDeployed runs after every successful deploy, redeploy and
// adoption, so it must be safe to call again for an app that already has a route; AppRemoved runs after removal.
// An error is logged on the job and does not undo the deploy.
type RouteHook interface {
	AppDeployed(ctx context.Context, app AppInfo) error
	AppRemoved(ctx context.Context, actor, slug string) error
}

// NopRoutes is the hook until routes exist.
type NopRoutes struct{}

// AppDeployed implements RouteHook.
func (NopRoutes) AppDeployed(context.Context, AppInfo) error { return nil }

// AppRemoved implements RouteHook.
func (NopRoutes) AppRemoved(context.Context, string, string) error { return nil }

// Options configure a Service.
type Options struct {
	// Intents records an install, settings change or reconfigure before its `compose up`, so a Yard that is stopped in the middle can finish it. Nil records nothing.
	Intents *recreate.Store
	// AppsDir is where app directories live, as host path and container path alike. Default /srv/yard/apps.
	AppsDir string
	// Routes is told about deployed and removed apps. Nil means NopRoutes.
	Routes RouteHook
	// Visible reports whether a host directory can be read at the same path inside this container, which adopting by
	// link needs (the bundled compose CLI reads the files there). Nil means os.Stat.
	Visible func(dir string) bool
	// DiskGuard names the unmounted disks that hold given host paths; every create, edit, retry and reconfigure checks
	// the bind sources of the compose file first and answers 409. Nil means no check.
	DiskGuard diskguard.Func
	// OnRemoved runs after an app was removed, so the media stack can take the "Yard · …" entries of the app out of the
	// others. Nil does nothing.
	OnRemoved func(ctx context.Context, actor, slug string)
	// OnDeployed runs after every successful deploy, redeploy (an edit) and retry, with who started it, so the suite can
	// hand every suite app the other apps' addresses (its app switcher) when one of them appears or its address changes. Nil does nothing.
	OnDeployed func(ctx context.Context, actor, slug string)
	// BeforeUp runs just before every `compose up` of a deploy, redeploy, retry and settings change, once the files are
	// written, so the suite can make the networks the app's file names (Compass's). Nil does nothing.
	BeforeUp func(ctx context.Context, slug string)
	// OnSettled runs after a deploy or a removal finished, when the app's folders may have appeared or gone (the storage
	// map wants their size). Nil does nothing.
	OnSettled func()
	// Now is the clock; nil means time.Now.
	Now func() time.Time
}

// guard refuses to go on when a disk that holds one of the file's bind sources, or the app's own folder, is not mounted. The
// app's folder counts so that a compose file with no folders still stops when /srv/yard/apps comes from a disk that is away.
func (s *Service) guard(slug string, a compose.Analysis) error {
	paths := make([]string, 0, len(a.Folders)+1)
	paths = append(paths, path.Join(s.opts.AppsDir, slug))
	for _, f := range a.Folders {
		paths = append(paths, f.Path)
	}
	return s.opts.DiskGuard.Check(paths)
}

// Service deploys apps.
type Service struct {
	app    core.App
	jobs   *jobs.Runner
	exec   hostexec.Runner
	fs     *hostfs.FS
	box    *secrets.Box
	engine docker.Engine
	opts   Options
}

// New returns the service. exec runs `docker compose` (hostexec's local mode in production, a fake in tests); engine
// is only read, for ports in use and for projects to adopt.
func New(app core.App, run *jobs.Runner, exec hostexec.Runner, fsys *hostfs.FS, box *secrets.Box, engine docker.Engine, opts Options) *Service {
	if opts.AppsDir == "" {
		opts.AppsDir = docker.AppsDir
	}
	if opts.Routes == nil {
		opts.Routes = NopRoutes{}
	}
	if opts.Visible == nil {
		opts.Visible = func(dir string) bool { _, err := os.Stat(dir); return err == nil }
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	return &Service{app: app, jobs: run, exec: exec, fs: fsys, box: box, engine: engine, opts: opts}
}

var slugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

// reserved slugs belong to Yard's own containers and endpoints.
var reserved = map[string]bool{"yard": true, "yard-proxy": true, "yard-updater": true, "yard-compass": true, "analyze": true, "adopt": true}

// ValidSlug reports whether slug can name an app directory.
func ValidSlug(slug string) bool { return slugPattern.MatchString(slug) && !reserved[slug] }

// Errors the API turns into 4xx answers.
var (
	ErrNoApp      = errors.New("no such app")
	ErrSlugTaken  = errors.New("an app with this name already exists")
	ErrBadRequest = errors.New("bad request")
)

// badf wraps a message for the person to read; the handler answers 422 with it.
func badf(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrBadRequest, fmt.Sprintf(format, args...))
}

// dirOf is where an app's compose project lives: its own directory, or the original one for a project adopted in place.
func (s *Service) dirOf(rec *core.Record) string {
	if d := rec.GetString("dir"); d != "" {
		return d
	}
	return path.Join(s.opts.AppsDir, rec.GetString("slug"))
}

func (s *Service) find(slug string) (*core.Record, error) {
	rec, err := s.app.FindFirstRecordByFilter(Collection, "slug = {:slug}", dbx.Params{"slug": slug})
	if err != nil {
		return nil, ErrNoApp
	}
	return rec, nil
}

// exists reports whether a host path exists, for the analysis.
func (s *Service) exists(p string) bool {
	_, err := s.fs.Stat(p)
	return err == nil
}

// usedPorts maps the host ports published by containers of other apps to the app's project name. A failing engine
// gives an empty map: the warnings are help, not a gate.
func (s *Service) usedPorts(ctx context.Context, exceptProject string) map[int]string {
	out := map[int]string{}
	cs, err := s.engine.Containers(ctx)
	if err != nil {
		return out
	}
	for _, c := range cs {
		if c.State != "running" {
			continue
		}
		proj := c.Labels[docker.LabelProject]
		if proj == exceptProject && proj != "" {
			continue
		}
		who := proj
		if who == "" {
			who = c.Name()
		}
		for _, p := range c.Ports {
			if p.PublicPort > 0 {
				out[int(p.PublicPort)] = who
			}
		}
	}
	return out
}

// analyze runs the analysis for an app (new or existing) with the box's folders and ports.
func (s *Service) analyze(ctx context.Context, slug, project, text string, env []compose.EnvVar) compose.Analysis {
	return compose.Analyze(ctx, text, s.analysisOptions(ctx, slug, project, env))
}

func (s *Service) analysisOptions(ctx context.Context, slug, project string, env []compose.EnvVar) compose.Options {
	return compose.Options{Slug: slug, AppsDir: s.opts.AppsDir, Env: env, Exists: s.exists, UsedPorts: s.usedPorts(ctx, project)}
}

// auditApp records a change to an app in the audit log. A failed audit write is returned: a change that cannot be
// audited is reported (internal/audit).
func (s *Service) auditApp(actor, ip, action, slug string, detail map[string]any) error {
	return audit.Log(s.app, audit.Entry{Actor: actor, Action: action, Target: "app:" + slug, IP: ip, Detail: detail})
}

// infoOf builds the route hook's view of an app from its analysis.
func infoOf(rec *core.Record, a compose.Analysis, actor string) AppInfo {
	info := AppInfo{Slug: rec.GetString("slug"), Name: rec.GetString("name"), Project: rec.GetString("project"), Source: rec.GetString("source"), Actor: actor}
	if a.WebPort != nil {
		info.WebPort, info.WebService, info.Published = a.WebPort.Container, a.WebPort.Service, a.WebPort.Published
	}
	return info
}

// cleanName trims a display name.
func cleanName(n string) string { return strings.TrimSpace(n) }

// Repaired is told by the start-up repair how an interrupted install or settings change ended: an app that came up
// is deployed, one that did not is failed, so it no longer reads "deploying" for ever.
func (s *Service) Repaired(slug string, ok bool) {
	if ok {
		s.setState(slug, StateDeployed)
		return
	}
	s.setState(slug, StateFailed)
}
