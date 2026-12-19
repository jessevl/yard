// @file service.go
// @description The media stack service: sets up SABnzbd through the catalogue's recipes, keeps their API keys sealed, resets passwords and rotates keys, and forgets what it kept for an app when that app is removed. Every host write goes through hostfs, every container through the deploy service or the Docker engine client, every secret through internal/secrets.
// Used by: internal/server (wiring).
package media

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/catalogue"
	"yard/internal/deploy"
	"yard/internal/disks"
	"yard/internal/docker"
	"yard/internal/folders"
	"yard/internal/hostexec"
	"yard/internal/hostfs"
	"yard/internal/jobs"
	"yard/internal/network"
	"yard/internal/secrets"
	"yard/internal/suite"
)

// Job kinds.
const (
	JobSetup    = "media.setup"
	JobPassword = "media.password"
	JobKey      = "media.key"
	// lane is the one resource every media job queues on, so apps are set up one after another in the order asked.
	lane = "media:stack"
)

// Deployer is the deploy service as the media stack needs it; *deploy.Service satisfies it.
type Deployer interface {
	Create(ctx context.Context, actor, ip string, req deploy.CreateRequest) (deploy.CreateResult, error)
	Retry(ctx context.Context, actor, ip, slug string) (deploy.AppView, string, error)
	State(slug string) (string, bool)
	Reconfigure(ctx context.Context, j *jobs.Job, actor, slug string, ch deploy.Change) error
	ComposeText(slug string) (string, error)
}

// Storage is the disks service as the media stack needs it.
type Storage interface {
	StoragePlaces() disks.Places
	Views() []disks.View
}

// FolderStore is the folders service as the media stack needs it.
type FolderStore interface {
	Ensure(actor string, in folders.Input) (folders.View, bool, error)
}

// Options configure a Service.
type Options struct {
	Deploy  Deployer
	Jobs    *jobs.Runner
	Box     *secrets.Box
	Engine  docker.Engine
	FS      *hostfs.FS
	Exec    hostexec.Runner
	Storage Storage
	Folders FolderStore
	// AppsDir is where app directories live; default /srv/yard/apps.
	AppsDir string
	// Client talks to the apps; the default has a timeout, no proxy and no redirects.
	Client *http.Client
	// URL overrides where an app is reached (tests point it at a fake); the default is its published loopback port.
	URL func(id string) string
	// HealthEvery and HealthFor bound the wait for an app's health call. Defaults: 2 s for 5 minutes.
	HealthEvery, HealthFor time.Duration
	// NewKey makes an API key; nil means 16 random bytes in hex. Only tests set it, so the keys match a recording.
	NewKey func() (string, error)
	// Releases is the registry the newest release is looked up in at setup. Nil means the bundled tag is used.
	Releases Releases
	Now      func() time.Time
	// YardHost is the box's own .local name, which the second name of an app is made from (network.AppHosts). Nil leaves
	// only <app>.local.
	YardHost func() string
}

// Service is the media stack.
type Service struct {
	app  core.App
	o    Options
	env  catalogue.MediaEnv
	by   map[string]catalogue.Entry
	pass *vault

	mu    sync.Mutex
	owner *hostfs.Owner
}

// hostPorts are the loopback ports the compose files publish: how Yard itself reaches each app.
var hostPorts = map[string]int{"sabnzbd": 8085}

// New returns the service.
func New(app core.App, o Options) (*Service, error) {
	if o.AppsDir == "" {
		o.AppsDir = docker.AppsDir
	}
	if o.HealthEvery == 0 {
		o.HealthEvery = 2 * time.Second
	}
	if o.HealthFor == 0 {
		o.HealthFor = 5 * time.Minute
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Client == nil {
		o.Client = &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{Proxy: nil}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	if o.YardHost == nil {
		o.YardHost = func() string { return "" }
	}
	if o.URL == nil {
		o.URL = func(id string) string { return fmt.Sprintf("http://127.0.0.1:%d", hostPorts[id]) }
	}
	s := &Service{app: app, o: o, by: map[string]catalogue.Entry{}, pass: &vault{box: o.Box}}
	s.env = catalogue.MediaEnv{
		Client: o.Client, URL: o.URL,
		Key:       s.key,
		ConfigDir: func(id string) string { return o.AppsDir + "/" + id + "/config" },
		Files:     o.FS,
		Owner:     s.ownerNow,
		Stop:      func(ctx context.Context, id string) error { return s.control(ctx, id, false) },
		Start:     func(ctx context.Context, id string) error { return s.control(ctx, id, true) },
		Names:     func(id string) []string { return network.AppHosts(id, o.YardHost()) },
	}
	entries, err := catalogue.MediaEntries(s.env)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		s.by[e.ID] = e
	}
	return s, nil
}

// Entries are the media entries for the catalogue.
func (s *Service) Entries() []catalogue.Entry {
	out := make([]catalogue.Entry, 0, len(catalogue.MediaIDs))
	for _, id := range catalogue.MediaIDs {
		out = append(out, s.by[id])
	}
	return out
}

func (s *Service) recipe(id string) catalogue.MediaRecipe {
	return s.by[id].Recipe.(catalogue.MediaRecipe)
}

// Problem is an answer a person can fix.
type Problem struct{ Message string }

// Error implements error.
func (p *Problem) Error() string { return p.Message }

// ErrNotInstalled is returned for an app that is not set up.
var ErrNotInstalled = errors.New("that app is not installed")

// ErrUnknown is returned for an id that is not a media app.
var ErrUnknown = errors.New("no such media app")

func (s *Service) known(id string) bool { _, ok := s.by[id]; return ok }

// installed says whether Yard has the app (any deploy state).
func (s *Service) installed(id string) bool {
	_, ok := s.o.Deploy.State(id)
	return ok
}

// running says whether the app's last deploy succeeded.
func (s *Service) running(id string) bool {
	st, ok := s.o.Deploy.State(id)
	return ok && st == deploy.StateDeployed
}

// control stops or starts an app's container through the engine.
func (s *Service) control(ctx context.Context, id string, start bool) error {
	cs, err := s.o.Engine.Containers(ctx)
	if err != nil {
		return fmt.Errorf("list containers: %w", err)
	}
	for _, c := range cs {
		if c.Labels[docker.LabelProject] != id || c.Labels[docker.LabelService] != id {
			continue
		}
		if start {
			return s.o.Engine.StartContainer(ctx, c.ID)
		}
		// SABnzbd writes its settings on the way out: give them time before the file is edited.
		return s.o.Engine.StopContainer(ctx, c.ID, 60*time.Second)
	}
	return fmt.Errorf("no container for %s", id)
}

// PlacementOf is where the app's state and files live, or would go for a new install (the catalogue's list).
func (s *Service) PlacementOf(id string) (suite.Placement, bool) {
	if !s.known(id) || s.o.Storage == nil {
		return suite.Placement{}, false
	}
	places := s.o.Storage.StoragePlaces()
	plc := suite.Placement{}
	if places.Apps != nil {
		plc.State = &suite.Disk{Serial: places.Apps.Serial, Name: places.Apps.Name}
	}
	if len(s.by[id].Files) == 0 {
		return plc, true
	}
	if s.installed(id) {
		if text, err := s.o.Deploy.ComposeText(id); err == nil {
			if src := dataSource(text); src != "" {
				if d := s.diskUnder(src); d != nil {
					plc.Files = d
				}
			}
		}
		return plc, true
	}
	if places.Files != nil {
		plc.Files = &suite.Disk{Serial: places.Files.Serial, Name: places.Files.Name}
	}
	return plc, true
}

func (s *Service) diskUnder(p string) *suite.Disk {
	var best *disks.View
	for _, v := range s.o.Storage.Views() {
		if v.Mount == "" || !(v.Mount == "/" || p == v.Mount || len(p) > len(v.Mount) && p[:len(v.Mount)+1] == v.Mount+"/") {
			continue
		}
		if best == nil || len(v.Mount) > len(best.Mount) {
			v := v
			best = &v
		}
	}
	if best == nil {
		return nil
	}
	return &suite.Disk{Serial: best.Serial, Name: best.Name}
}

// AppRemoved runs after an app was removed: Yard forgets its user and key. The media tree and the app's data are
// never touched.
func (s *Service) AppRemoved(_ context.Context, _, slug string) { s.deleteApp(slug) }
