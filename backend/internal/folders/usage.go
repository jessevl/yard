// @file usage.go
// @description Usage: measures how big each folder and each app's data is, keeps the folders' sizes over time, and builds the usage view (disks, largest folders, apps, growth).
// Used by: the endpoints in api.go and Service.Run.
//
// Sizes come from walking the directories, which is slow on a big library and wakes sleeping disks, so it happens in the
// background every few hours (and when asked), never while serving a request. Sizes are the files' apparent sizes.
package folders

import (
	"context"
	"io/fs"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"syscall"
	"time"

	"yard/internal/disks"
	"yard/internal/docker"
)

// walk is the default SizeFunc: the sum of the sizes of the regular files under a host path. A file with several hard
// links under the path counts once, as du counts it: the media stack hardlinks a download into the library, and both
// names would otherwise add the same bytes twice (and the disk's other files would go missing to make up for it).
func (s *Service) walk(ctx context.Context, hostPath string) (uint64, error) {
	root, err := s.opts.FS.Resolve(hostPath)
	if err != nil {
		return 0, err
	}
	var total uint64
	type inode struct{ dev, ino uint64 }
	seen := map[inode]bool{}
	n := 0
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if n++; n%2000 == 0 && ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			if p == root {
				return err
			}
			return nil // a file that vanished or cannot be read does not fail the folder
		}
		if d.Type().IsRegular() {
			if info, ierr := d.Info(); ierr == nil {
				if st, ok := info.Sys().(*syscall.Stat_t); ok && st.Nlink > 1 {
					k := inode{dev: uint64(st.Dev), ino: st.Ino}
					if seen[k] {
						return nil
					}
					seen[k] = true
				}
				total += uint64(info.Size())
			}
		}
		return nil
	})
	return total, err
}

// Run measures once shortly after start and then every MeasureEvery, until ctx ends.
func (s *Service) Run(ctx context.Context) {
	first := time.NewTimer(45 * time.Second)
	defer first.Stop()
	t := time.NewTicker(s.opts.MeasureEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-first.C:
		case <-t.C:
		}
		s.Measure(ctx)
	}
}

// Measure measures every folder and every app path now. A run already queued or in progress makes this a no-op.
func (s *Service) Measure(ctx context.Context) {
	s.mu.Lock()
	if s.measuring {
		s.mu.Unlock()
		return
	}
	s.measuring = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.measuring = false
		s.mu.Unlock()
	}()
	// One run at a time: a MeasureMissing in progress finishes first, then this full run starts.
	s.run.Lock()
	defer s.run.Unlock()

	views, err := s.List(ctx)
	if err != nil {
		s.app.Logger().Warn("Could not list folders to measure", "error", err)
		return
	}
	s.markAll()
	s.measurePaths(ctx, s.measurable(ctx, views))
	if s.opts.History == nil {
		return
	}
	for _, v := range views {
		s.mu.Lock()
		m, ok := s.sizes[v.Abs]
		s.mu.Unlock()
		if ok && m.err == "" {
			if err := s.opts.History.Record(ctx, v.ID, m.at, m.bytes); err != nil {
				s.app.Logger().Warn("Could not record a folder size", "folder", v.Name, "error", err)
			}
		}
	}
}

// measurable is every available folder path and every app path.
func (s *Service) measurable(ctx context.Context, views []View) []string {
	seen := map[string]bool{}
	var paths []string
	add := func(p string) {
		if !seen[p] {
			seen[p] = true
			paths = append(paths, p)
		}
	}
	for _, v := range views {
		if v.Available {
			add(v.Abs)
		}
	}
	for _, p := range s.appPaths(ctx) {
		add(p.path)
	}
	return paths
}

// measurePaths measures the paths one after another and stores the results. The run lock must be held.
func (s *Service) measurePaths(ctx context.Context, paths []string) {
	s.mu.Lock()
	s.inflight = map[string]bool{}
	for _, p := range paths {
		s.inflight[p] = true
	}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.inflight = nil
		s.mu.Unlock()
	}()
	for _, p := range paths {
		if ctx.Err() != nil {
			return
		}
		b, err := s.opts.Size(ctx, p)
		m := measured{bytes: b, at: s.opts.Now()}
		if err != nil {
			m.err = err.Error()
		}
		s.mu.Lock()
		s.sizes[p] = m
		delete(s.inflight, p)
		s.mu.Unlock()
	}
}

// needs says whether MeasureMissing would measure a path: it has no size yet, or its last measurement failed at least
// RetryFailedAfter ago. The lock must be held.
func (s *Service) needs(p string) bool {
	m, ok := s.sizes[p]
	return !ok || (m.err != "" && s.opts.Now().Sub(m.at) >= s.opts.RetryFailedAfter)
}

// MeasureMissing measures only the paths that have no size yet (and failed ones that are due a retry), so a new disk, app
// or folder shows a size soon and not at the next full run, up to MeasureEvery later. It does nothing while another
// measurement runs: a full run covers the same paths, and a missing run already going gets the rest on a later kick.
func (s *Service) MeasureMissing(ctx context.Context) {
	if !s.run.TryLock() {
		return
	}
	defer s.run.Unlock()
	views, err := s.List(ctx)
	if err != nil {
		s.app.Logger().Warn("Could not list folders to measure", "error", err)
		return
	}
	var todo []string
	s.mu.Lock()
	for _, p := range s.measurable(ctx, views) {
		if s.needs(p) {
			todo = append(todo, p)
		}
	}
	s.mu.Unlock()
	if len(todo) > 0 {
		s.measurePaths(ctx, todo)
	}
}

// KickEvery is the shortest time between two background MeasureMissing runs started by Kick.
const KickEvery = 30 * time.Second

// Kick starts MeasureMissing in the background, at most once every KickEvery. It reports whether it started one.
func (s *Service) Kick() bool {
	s.mu.Lock()
	now := s.opts.Now()
	if !s.lastKick.IsZero() && now.Sub(s.lastKick) < KickEvery {
		s.mu.Unlock()
		return false
	}
	s.lastKick = now
	s.mu.Unlock()
	s.bg.Add(1)
	go func() {
		defer s.bg.Done()
		s.MeasureMissing(context.Background())
	}()
	return true
}

// kickIfNeeded kicks when any of the paths is unmeasured or due a retry. Reads call it so a path that appeared after the
// last run does not wait for the next one.
func (s *Service) kickIfNeeded(paths []string) {
	s.mu.Lock()
	need := false
	for _, p := range paths {
		if s.needs(p) {
			need = true
			break
		}
	}
	s.mu.Unlock()
	if need {
		s.Kick()
	}
}

// state is how a path's size stands, with the reason when the last measurement failed. The lock must be held.
func (s *Service) state(p string) (string, string) {
	if s.inflight[p] {
		return StateMeasuring, ""
	}
	m, ok := s.sizes[p]
	switch {
	case ok && m.err == "":
		return StateMeasured, ""
	case ok:
		return StateFailed, m.err
	case s.measuring:
		return StateMeasuring, "" // a full run is queued or running and will reach it
	}
	return StatePending, ""
}

// Measuring is true while a measurement runs.
func (s *Service) Measuring() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.measuring
}

type appPath struct {
	slug, name, path string
	// files is true when the app's yard.files label names this bind: bulk files, not state.
	files bool
	// inside is true for a files folder that lies inside another path of the app (parent), not a bind of its own: it is
	// measured like any path, and its size is taken out of the parent's.
	inside bool
	parent string
	// owned marks an inside folder the app owns of a bind other apps use too (its yard.files.owned label). Its size is the
	// app's whole use of that bind, so it counts in the app's total.
	owned bool
	// shared marks a bind the app uses only in part (it owns folders inside it): the bind is not the app's to count.
	shared bool
}

// appPaths lists apps' bind mounts that are on data or backup disks, or under Yard's apps directory on the system disk
// (an app's settings and database live there, and the storage map needs their size), without the ones nested inside
// another of the same app's (a media library and its cache folder are measured once). Other binds on the system disk
// (/var/run/docker.sock, /etc/...) are not app data and are not measured.
func (s *Service) appPaths(ctx context.Context) []appPath {
	var mounts []string
	if s.opts.Disks != nil {
		for _, v := range s.opts.Disks.Views() {
			if v.Mounted && (v.Role == disks.RoleData || v.Role == disks.RoleBackup) {
				mounts = append(mounts, v.Mount)
			}
		}
	}
	mounts = append(mounts, docker.AppsDir)
	var out []appPath
	for _, a := range s.appMounts(ctx) {
		var mine []string
		for _, p := range a.Paths {
			for _, m := range mounts {
				if p == m || strings.HasPrefix(p, strings.TrimSuffix(m, "/")+"/") {
					mine = append(mine, p)
					break
				}
			}
		}
		sort.Strings(mine)
		var kept []string
		for _, p := range mine {
			if n := len(kept); n > 0 && (p == kept[n-1] || strings.HasPrefix(p, kept[n-1]+"/")) {
				continue
			}
			kept = append(kept, p)
		}
		first := len(out)
		for _, p := range kept {
			out = append(out, appPath{slug: a.Slug, name: a.Name, path: p, files: slices.Contains(a.Files, p)})
		}
		// A files folder inside a kept bind (an app on the system disk keeps its files in its app data) is a place of its own.
		for _, sub := range a.FilesInside {
			sub = filepath.Clean(sub)
			for _, p := range kept {
				if strings.HasPrefix(sub, strings.TrimSuffix(p, "/")+"/") {
					out = append(out, appPath{slug: a.Slug, name: a.Name, path: sub, files: true, inside: true, parent: p})
					break
				}
			}
		}
		// A folder the app owns of a shared bind is its place; the bind itself is then not counted as the app's, so the bytes
		// are never added twice (the folder's bytes are part of the bind's, and of the Yard folder's).
		for _, sub := range a.Owned {
			sub = filepath.Clean(sub)
			for i, p := range kept {
				if strings.HasPrefix(sub, strings.TrimSuffix(p, "/")+"/") {
					out[first+i].shared = true
					if !slices.ContainsFunc(out[first:], func(o appPath) bool { return o.path == sub && o.slug == a.Slug && o.owned }) {
						out = append(out, appPath{slug: a.Slug, name: a.Name, path: sub, files: true, inside: true, owned: true, parent: p})
					}
					break
				}
			}
		}
	}
	return out
}

// DiskUsage is one disk's use, for the usage view's header.
type DiskUsage struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Mount string `json:"mount"`
	Used  uint64 `json:"used"`
	Size  uint64 `json:"size"`
}

// AppPlace is one measured bind-mount path of an app.
type AppPlace struct {
	Path  string  `json:"path"`
	Bytes *uint64 `json:"bytes"`
	// Files is true for a bind the app's yard.files label names (bulk files); false for its state.
	Files bool `json:"files"`
	// Owned is true for a folder the app owns inside a files bind that other apps share (its yard.files.owned label). Its
	// bytes are part of the bind's and of the Yard folder's, so the storage map labels it and does not count it twice.
	Owned bool `json:"owned,omitempty"`
	// State is measured, measuring, pending or failed; Error says why when it failed.
	State string `json:"state"`
	Error string `json:"error,omitempty"`
}

// AppUsage is the size of an app's data on data and backup disks.
type AppUsage struct {
	Slug  string   `json:"slug"`
	Name  string   `json:"name"`
	Bytes uint64   `json:"bytes"`
	Paths []string `json:"paths"`
	// Places are the same paths with their own sizes (null until measured), for the storage map, which needs the size per disk.
	Places []AppPlace `json:"places"`
	// Measured is false until every one of the app's paths has been measured.
	Measured bool `json:"measured"`
}

// UsageView is GET /api/yard/storage/usage.
type UsageView struct {
	Disks   []DiskUsage `json:"disks"`
	Folders []View      `json:"folders"` // largest first; unmeasured ones last
	Apps    []AppUsage  `json:"apps"`    // largest first
	// AppsKnown is false when Yard could not ask Docker which apps bind which paths.
	AppsKnown bool `json:"appsKnown"`
	Measuring bool `json:"measuring"`
}

// Usage builds the usage view from the last measurements.
func (s *Service) Usage(ctx context.Context) (UsageView, error) {
	out := UsageView{Disks: []DiskUsage{}, Apps: []AppUsage{}}
	if s.opts.Disks != nil {
		for _, v := range s.opts.Disks.Views() {
			if v.Usage != nil && v.Role != disks.RoleIgnored && v.ID != "" {
				out.Disks = append(out.Disks, DiskUsage{ID: v.ID, Name: v.Name, Mount: v.Mount, Used: v.Usage.Used, Size: v.Usage.Size})
			}
		}
	}
	folderViews, err := s.List(ctx)
	if err != nil {
		return out, err
	}
	sort.SliceStable(folderViews, func(i, j int) bool {
		a, b := folderViews[i].Bytes, folderViews[j].Bytes
		switch {
		case a == nil:
			return false
		case b == nil:
			return true
		}
		return *a > *b
	})
	out.Folders = folderViews
	out.Measuring = s.Measuring()
	var seen []string // the paths this view shows, to start measuring the ones with no size
	for _, v := range folderViews {
		if v.Available {
			seen = append(seen, v.Abs)
		}
	}
	if s.opts.Apps != nil {
		if _, err := s.opts.Apps.AppMounts(ctx); err == nil {
			out.AppsKnown = true
		}
	}
	byApp := map[string]*AppUsage{}
	var order []string
	type insidePlace struct{ slug, path, parent string }
	var inside []insidePlace
	for _, p := range s.appPaths(ctx) {
		u, ok := byApp[p.slug]
		if !ok {
			u = &AppUsage{Slug: p.slug, Name: p.name, Paths: []string{}, Places: []AppPlace{}, Measured: true}
			byApp[p.slug] = u
			order = append(order, p.slug)
		}
		if p.shared {
			continue // the app owns only a folder inside this bind: that folder is its place
		}
		if !p.inside || p.owned {
			u.Paths = append(u.Paths, p.path)
		}
		s.mu.Lock()
		m, ok := s.sizes[p.path]
		st, why := s.state(p.path)
		s.mu.Unlock()
		if p.inside && ok && strings.Contains(m.err, "no such file") {
			m, st, why = measured{at: m.at}, StateMeasured, "" // the folder is not made yet: no files
		}
		pl := AppPlace{Path: p.path, Files: p.files, Owned: p.owned, State: st, Error: why}
		seen = append(seen, p.path)
		if ok && m.err == "" {
			if !p.inside || p.owned {
				u.Bytes += m.bytes // a plain inside folder is already part of its parent's size
			}
			b := m.bytes
			pl.Bytes = &b
		} else {
			u.Measured = false
		}
		u.Places = append(u.Places, pl)
		if p.inside && !p.owned {
			inside = append(inside, insidePlace{slug: p.slug, path: p.path, parent: p.parent})
		}
	}
	// The data place of an inside folder reports its size without it, so the two add up to what the bind holds. When
	// either size is not known, the data place says so too: never a wrong number.
	for _, in := range inside {
		u := byApp[in.slug]
		var child, parent *AppPlace
		for i := range u.Places {
			switch u.Places[i].Path {
			case in.path:
				child = &u.Places[i]
			case in.parent:
				parent = &u.Places[i]
			}
		}
		if child == nil || parent == nil || parent.Bytes == nil {
			continue
		}
		if child.Bytes == nil {
			parent.Bytes, parent.State, parent.Error = nil, child.State, child.Error
			continue
		}
		whole, files := *parent.Bytes, *child.Bytes
		if files > whole {
			files = whole
		}
		rest := whole - files
		parent.Bytes = &rest
	}
	for _, slug := range order {
		out.Apps = append(out.Apps, *byApp[slug])
	}
	sort.SliceStable(out.Apps, func(i, j int) bool { return out.Apps[i].Bytes > out.Apps[j].Bytes })
	s.kickIfNeeded(seen)
	s.kickIfMoved()
	return out, nil
}

// HistoryPoints reads a folder's size over a range ("30d" or "1y").
func (s *Service) HistoryPoints(ctx context.Context, id, rng string) ([][2]float64, error) {
	if _, err := s.app.FindRecordById(Collection, id); err != nil {
		return nil, ErrNotFound
	}
	if rng != "30d" && rng != "1y" {
		return nil, invalid("The range must be 30d or 1y.")
	}
	if s.opts.History == nil {
		return [][2]float64{}, nil
	}
	return s.opts.History.Points(ctx, id, rng, s.opts.Now())
}
