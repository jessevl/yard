// @file storage.go
// @description Wires Storage: the disks service, the folders service and their adapters to the metrics collector (usage, folder history) and Docker (which apps bind which paths); on the example box also seeds the disks and folders.
// Used by: Setup in server.go.
package server

import (
	"context"
	"fmt"
	"os"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/alerts"
	"yard/internal/apps"
	"yard/internal/compose"
	"yard/internal/config"
	"yard/internal/disks"
	"yard/internal/docker"
	"yard/internal/folders"
	"yard/internal/host"
	"yard/internal/jobs"
	"yard/internal/metrics"
	"yard/internal/suite"
)

// storage is the wired storage feature.
type storage struct {
	Disks   *disks.Service
	Folders *folders.Service
	// Metrics is metrics.db, where sizes over time are kept (folders, backup destinations).
	Metrics *metrics.Store
	// Mounted fires when a data or backup disk becomes mounted; server.go binds it to the apps actions.
	Mounted *diskMounted
	// Moves is the disk lock a move holds; wireMoves fills it in.
	Moves *moveLock
}

// wireStorage builds the disks and folders services and registers their routes. Call start to run the background loops.
func wireStorage(se *core.ServeEvent, app core.App, cfg config.Config, h *host.Host, runner *jobs.Runner, collector *metrics.Collector, ready *diskReady) (*storage, error) {
	apps := dockerAppMounts{h.Docker}
	mounted := &diskMounted{}
	lock := &moveLock{}
	// A disk that just came up has folders and app data nobody has measured: measure them soon, not at the next full run.
	var f *folders.Service
	kick := func() {
		if f != nil {
			f.Kick()
		}
	}
	dOpts := disks.Options{AppsInstalled: appsInstalled(app), Exec: h.Exec, FS: h.FS, Jobs: runner, Usage: diskUsage{collector}, Apps: apps, Confirm: h.Confirm, Units: h.Bus, AllowLoop: cfg.LoopDisks, OnBackupDiskReady: ready.fire, OnDiskReady: func(v disks.View) { mounted.fire(v); kick() }, Busy: lock.busy}
	if !h.Fake {
		dOpts.IsMountPoint = isMountPoint // the fake box has no mount table; its mounts are always as asked
		dOpts.MountInfo = func() ([]byte, error) { return os.ReadFile("/proc/self/mountinfo") }
	}
	d := disks.New(app, dOpts)
	fOpts := folders.Options{FS: h.FS, Disks: d, Apps: apps, History: folderHistory{collector.Store()}}
	if h.Fake {
		fOpts.Size = fakeFolderSize(time.Now())
	}
	f = folders.New(app, fOpts)
	if h.Fake {
		if err := seedFakeStorage(app, d, h, collector.Store()); err != nil {
			return nil, fmt.Errorf("example disks: %w", err)
		}
	}
	d.Routes(se.Router)
	f.Routes(se.Router)
	return &storage{Disks: d, Folders: f, Metrics: collector.Store(), Mounted: mounted, Moves: lock}, nil
}

// start runs the loops until ctx ends. Tests trigger OnServe without a server and do not call it.
func (s *storage) start(ctx context.Context) {
	go s.Disks.Run(ctx)
	go s.Folders.Run(ctx)
}

// diskUsage adapts the collector's filesystem usage to the disks package.
type diskUsage struct{ c *metrics.Collector }

func (u diskUsage) Filesystems() []disks.FSUsage {
	fss := u.c.Filesystems()
	out := make([]disks.FSUsage, 0, len(fss))
	for _, f := range fss {
		out = append(out, disks.FSUsage{Mount: f.Mount, Size: f.Size, Used: f.Used})
	}
	return out
}

// dockerAppMounts lists the host paths each app's containers bind. It looks at every container, managed or not,
// because ejecting a disk under any of them would hurt.
type dockerAppMounts struct{ engine docker.Engine }

func (d dockerAppMounts) AppMounts(ctx context.Context) ([]disks.AppMounts, error) {
	cs, err := d.engine.Containers(ctx)
	if err != nil {
		return nil, fmt.Errorf("list containers: %w", err)
	}
	// paths are the bind sources of the containers; files are the ones a container mounts at a path its yard.files label names.
	paths := func(cs []docker.Container) (out, files []string) {
		seen := map[string]bool{}
		for _, c := range cs {
			labelled := map[string]bool{}
			for _, p := range strings.Split(c.Labels[compose.LabelFiles], ",") {
				if p = strings.TrimSpace(p); p != "" {
					labelled[path.Clean(p)] = true
				}
			}
			for _, m := range c.Mounts {
				if m.Type != "bind" || m.Source == "" {
					continue
				}
				if labelled[path.Clean(m.Destination)] && !slices.Contains(files, m.Source) {
					files = append(files, m.Source)
				}
				if !seen[m.Source] {
					seen[m.Source] = true
					out = append(out, m.Source)
				}
			}
		}
		return out, files
	}
	var out []disks.AppMounts
	// subs are the host folders of files paths that lie inside a bind (an app on the system disk keeps its files inside its
	// app data folder): the paths its yard.files label names, and for a catalogue app the catalogue's own.
	subs := func(slug string, managed bool, cs []docker.Container) []string {
		var known []string
		if managed {
			known = catalogueFiles(slug)
		}
		var out []string
		for _, c := range cs {
			for _, sub := range filesInsideBinds(c, known) {
				if !slices.Contains(out, sub) {
					out = append(out, sub)
				}
			}
		}
		return out
	}
	owned := func(cs []docker.Container) []string {
		var out []string
		for _, c := range cs {
			for _, sub := range ownedInsideBinds(c) {
				if !slices.Contains(out, sub) {
					out = append(out, sub)
				}
			}
		}
		return out
	}
	g := docker.Group(cs)
	for _, p := range g.Projects {
		name := p.Name
		if p.Managed {
			name = prettyName(p.Name)
			for _, c := range p.Containers {
				if n := strings.TrimSpace(c.Labels["yard.name"]); n != "" {
					name = n
					break
				}
			}
		}
		if ps, fs := paths(p.Containers); len(ps) > 0 {
			slug := p.Slug()
			if slug == "" {
				slug = p.Name
			}
			out = append(out, disks.AppMounts{Slug: slug, Name: name, Paths: ps, Files: fs, FilesInside: subs(slug, p.Managed, p.Containers), Owned: owned(p.Containers)})
		}
	}
	for _, c := range g.Standalone {
		name := c.ID
		if len(c.Names) > 0 {
			name = strings.TrimPrefix(c.Names[0], "/")
		}
		if ps, fs := paths([]docker.Container{c}); len(ps) > 0 {
			out = append(out, disks.AppMounts{Slug: name, Name: name, Paths: ps, Files: fs, FilesInside: subs(name, false, []docker.Container{c}), Owned: owned([]docker.Container{c})})
		}
	}
	return out, nil
}

var (
	catalogueMu    sync.Mutex
	catalogueCache = map[string][]string{}
)

// catalogueFiles is the container paths the catalogue knows hold a suite app's files (its bundled compose file's
// yard.files labels), empty for an app that is not in the catalogue. It is the same reading moves uses for the split.
func catalogueFiles(slug string) []string {
	catalogueMu.Lock()
	defer catalogueMu.Unlock()
	if v, ok := catalogueCache[slug]; ok {
		return v
	}
	var out []string
	if a, ok := suite.Find(slug); ok {
		if text, err := a.Compose(); err == nil {
			out, _ = suite.FilesPaths(text, slug)
		}
	}
	catalogueCache[slug] = out
	return out
}

// filesInsideBinds returns the host folders of the container's files paths (its yard.files label and the extra paths)
// that lie inside a bind of the container without a bind of their own: the bind's source plus the path below it.
func filesInsideBinds(c docker.Container, extra []string) []string {
	want := append([]string{}, extra...)
	for _, p := range strings.Split(c.Labels[compose.LabelFiles], ",") {
		if p = strings.TrimSpace(p); p != "" {
			want = append(want, p)
		}
	}
	return hostSubfolders(c, want)
}

// ownedInsideBinds returns the host folders of the container's yard.files.owned paths, resolved through the bind that
// holds each (the same reading as filesInsideBinds; a path that is a bind of its own is not a part of a shared bind).
func ownedInsideBinds(c docker.Container) []string {
	var want []string
	for _, p := range strings.Split(c.Labels[compose.LabelOwned], ",") {
		if p = strings.TrimSpace(p); p != "" {
			want = append(want, p)
		}
	}
	return hostSubfolders(c, want)
}

// hostSubfolders maps container paths to host folders through the container's longest bind that holds each one strictly.
func hostSubfolders(c docker.Container, want []string) []string {
	var out []string
	for _, w := range want {
		w = path.Clean(w)
		exact, best := false, -1
		for i, m := range c.Mounts {
			if m.Type != "bind" || m.Source == "" {
				continue
			}
			d := path.Clean(m.Destination)
			switch {
			case d == w:
				exact = true
			case strings.HasPrefix(w, strings.TrimSuffix(d, "/")+"/") && (best < 0 || len(d) > len(path.Clean(c.Mounts[best].Destination))):
				best = i
			}
		}
		if exact || best < 0 {
			continue
		}
		m := c.Mounts[best]
		sub := path.Join(m.Source, strings.TrimPrefix(w, path.Clean(m.Destination)))
		if !slices.Contains(out, sub) {
			out = append(out, sub)
		}
	}
	return out
}

// folderHistory keeps folder sizes in metrics.db, one scope per folder.
type folderHistory struct{ store *metrics.Store }

func scopeOf(id string) string { return "folder:" + id }

const folderSeries = "bytes"

func (h folderHistory) Record(ctx context.Context, id string, at time.Time, bytes uint64) error {
	return h.store.Write(ctx, metrics.ResRaw, []metrics.Point{{Scope: scopeOf(id), Series: folderSeries, TS: at.Unix(), Value: float64(bytes)}})
}

func (h folderHistory) Points(ctx context.Context, id, rng string, now time.Time) ([][2]float64, error) {
	r, ok := metrics.RangeFor(rng)
	if !ok {
		return nil, fmt.Errorf("unknown range %q", rng)
	}
	m, err := h.store.Query(ctx, []string{scopeOf(id)}, []string{folderSeries}, r, now)
	if err != nil {
		return nil, err
	}
	return m[folderSeries], nil
}

// diskHealth adapts the disks service's SMART findings to the alerts engine.
type diskHealth struct{ d *disks.Service }

func (h diskHealth) DiskIssues() ([]alerts.DiskIssue, error) {
	is, err := h.d.DiskIssues()
	out := make([]alerts.DiskIssue, 0, len(is))
	for _, i := range is {
		out = append(out, alerts.DiskIssue{Key: i.Key, Level: i.Level, Title: i.Title, Detail: i.Detail, Link: i.Link})
	}
	return out, err
}

// destHistory keeps a backup destination's stored size in metrics.db, one scope per destination.
type destHistory struct{ store *metrics.Store }

func (h destHistory) scope(id string) string { return "destination:" + id }

func (h destHistory) Record(ctx context.Context, id string, at time.Time, bytes uint64) error {
	return h.store.Write(ctx, metrics.ResRaw, []metrics.Point{{Scope: h.scope(id), Series: folderSeries, TS: at.Unix(), Value: float64(bytes)}})
}

func (h destHistory) Points(ctx context.Context, id, rng string, now time.Time) ([][2]float64, error) {
	r, ok := metrics.RangeFor(rng)
	if !ok {
		return nil, fmt.Errorf("unknown range %q", rng)
	}
	m, err := h.store.Query(ctx, []string{h.scope(id)}, []string{folderSeries}, r, now)
	if err != nil {
		return nil, err
	}
	return m[folderSeries], nil
}

// waitingApps adapts the apps service to the alerts engine's list of apps that wait for a disk.
type waitingApps struct{ a *apps.Service }

func (w waitingApps) WaitingApps(ctx context.Context) ([]alerts.WaitingApp, error) {
	list, err := w.a.Waiting(ctx)
	out := make([]alerts.WaitingApp, 0, len(list))
	for _, a := range list {
		out = append(out, alerts.WaitingApp{Slug: a.Slug, Name: a.Name, Disks: a.WaitingFor})
	}
	return out, err
}
