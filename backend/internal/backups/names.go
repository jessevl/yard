// @file names.go
// @description Restore by name: finds an app's index of file names through its `yard.backup.index` label, reads it out of a restore point into the cache, and answers which workspaces and folders it holds.
// Used by: api_names.go, namesget.go, namesrestore.go.
//
// An app may publish the names of the files it stores under hash names (Drift keeps each file as one blob named by its
// SHA-256, and writes a plain-text index next to the blobs). The label `yard.backup.index` holds the container path
// of the folder with the index; blob paths in it are relative to that folder's parent. Everything here is generic: it
// knows the index format, not the app. An app without the label, and a restore point that holds no index file,
// show the stored files as they are.
package backups

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"yard/internal/docker"
)

// LabelIndex names where an app keeps its index of file names (a container path); see docs/api/backups.md.
const LabelIndex = "yard.backup.index"

// maxIndexBytes bounds one index read out of a repository (a 400,000-entry workspace is 68 MB).
const maxIndexBytes = 1 << 30

var indexFileRe = regexp.MustCompile(`^([A-Za-z0-9_-]{1,64})\.tsv$`)

// parseIndexLabel checks the label's value: an absolute, clean container path with a parent below the root, because
// blobs are read relative to that parent and the root must not be it.
func parseIndexLabel(v string) (string, bool) {
	v = strings.TrimSpace(v)
	if v == "" || strings.ContainsRune(v, 0) || !path.IsAbs(v) || path.Clean(v) != v {
		return "", false
	}
	if path.Dir(v) == "/" {
		return "", false
	}
	return v, true
}

// indexDirFor maps a container's index label value (from the container or the bundled file, labelOf) to the folder on
// the box, through the container's own mounts like `yard.backup.exclude` does, so it still holds after the App data
// move. "" when there is no valid label or no mount covers the path.
func indexDirFor(d docker.ContainerDetails, label string) string {
	inner, ok := parseIndexLabel(label)
	if !ok {
		return ""
	}
	best, bestLen := "", -1
	for _, m := range d.Mounts {
		if (m.Type != "bind" && m.Type != "volume") || skippable(m.Source) {
			continue
		}
		dest := path.Clean(m.Destination)
		if inner == dest || strings.HasPrefix(inner, strings.TrimSuffix(dest, "/")+"/") {
			if len(dest) > bestLen {
				best, bestLen = path.Join(m.Source, strings.TrimPrefix(inner, dest)), len(dest)
			}
		}
	}
	return best
}

// appIndexDir finds the index folder of an app on the box, "" when the app has no `yard.backup.index` label.
func (s *Service) appIndexDir(ctx context.Context, slug string) (string, error) {
	if !slugRe.MatchString(slug) {
		return "", nil
	}
	_, _, cs, err := s.appTarget(ctx, slug)
	if err != nil {
		return "", err
	}
	for _, c := range cs {
		d, err := s.o.Docker.Inspect(ctx, c.ID)
		if err != nil {
			return "", fmt.Errorf("inspect %s: %w", c.Name(), err)
		}
		if dir := indexDirFor(d, s.labelOf(d, slug, LabelIndex)); dir != "" {
			return dir, nil
		}
	}
	return "", nil
}

// NamesAnswer says whether a restore point has names and which workspaces they cover.
type NamesAnswer struct {
	Available bool `json:"available"`
	// Reason is one plain sentence when the app publishes names but this restore point has none.
	Reason     string          `json:"reason,omitempty"`
	Workspaces []WorkspaceInfo `json:"workspaces"`
	// IntoApp says whether chosen files can go straight back into the app; absent when the app cannot take them.
	IntoApp *IntoAppAnswer `json:"intoApp,omitempty"`
}

// nameSet is a restore point whose index is in the cache.
type nameSet struct {
	dest, snap string
	meta       cachedMeta
}

const noIndexReason = "This restore point was made before the app wrote its list of file names, so only the stored files can be shown."

var fillMu sync.Mutex

func (s *Service) nameCache() *nameCache {
	return &nameCache{dir: filepath.Join(s.o.DataRoot, "backup-cache", "names"), maxBytes: s.cacheMax, maxAge: CacheMaxAge, now: s.o.Now}
}

// Names answers GET …/names.
func (s *Service) Names(ctx context.Context, actor, destID, snapID string) (NamesAnswer, error) {
	ns, ans, err := s.nameSet(ctx, actor, destID, snapID)
	if err != nil || ns == nil {
		return ans, err
	}
	ans = NamesAnswer{Available: true, Workspaces: ns.meta.Workspaces}
	if slug, err := s.nameApp(ctx, actor, ns); err == nil {
		ans.IntoApp = s.intoAppAnswer(ctx, slug)
	}
	return ans, nil
}

// nameSet returns the cached restore point; when there is nothing to show it returns nil and the answer to give.
func (s *Service) nameSet(ctx context.Context, actor, destID, snapID string) (*nameSet, NamesAnswer, error) {
	none := NamesAnswer{Workspaces: []WorkspaceInfo{}}
	c := s.nameCache()
	if m, ok := c.get(destID, snapID); ok {
		return s.fromMeta(destID, snapID, m, none)
	}
	_, r, err := s.destRepo(ctx, destID)
	if err != nil {
		return nil, none, err
	}
	defer r.Close()
	actor = s.actorFor(actor)
	sn, err := s.snapshot(ctx, r, actor, snapID)
	if err != nil {
		return nil, none, err
	}
	if m, ok := c.get(destID, sn.ID); ok {
		return s.fromMeta(destID, sn.ID, m, none)
	}
	slug := tagValue(sn.Tags, "app:")
	if slug == "" {
		return nil, none, nil
	}
	idxDir, err := s.appIndexDir(ctx, slug)
	if err != nil || idxDir == "" {
		return nil, none, err
	}
	snapIdx := s.hostPath(idxDir)
	fillMu.Lock()
	defer fillMu.Unlock()
	if m, ok := c.get(destID, sn.ID); ok {
		return s.fromMeta(destID, sn.ID, m, none)
	}
	m, err := s.fillNames(ctx, c, r, actor, destID, sn.ID, slug, snapIdx)
	if err != nil {
		return nil, none, err
	}
	return s.fromMeta(destID, sn.ID, m, none)
}

func (s *Service) fromMeta(dest, snap string, m cachedMeta, none NamesAnswer) (*nameSet, NamesAnswer, error) {
	if len(m.Workspaces) == 0 {
		none.Reason = m.Unreadable
		if none.Reason == "" {
			none.Reason = noIndexReason
		}
		return nil, none, nil
	}
	return &nameSet{dest: dest, snap: snap, meta: m}, none, nil
}

// fillNames reads every index file of the restore point into a new cache entry.
func (s *Service) fillNames(ctx context.Context, c *nameCache, r resolved, actor, dest, snap, slug, snapIdx string) (cachedMeta, error) {
	nodes, err := s.restic.Ls(ctx, r.Repo, actor, snap, snapIdx)
	if err != nil {
		// A restore point without the folder, or with a folder that cannot be listed, has no names.
		nodes = nil
	}
	stage, err := c.stage(dest)
	if err != nil {
		return cachedMeta{}, err
	}
	defer os.RemoveAll(stage)
	m := cachedMeta{Storage: path.Dir(snapIdx), App: slug, Workspaces: []WorkspaceInfo{}}
	for _, n := range nodes {
		mt := indexFileRe.FindStringSubmatch(n.Name)
		if mt == nil || n.Type != "file" {
			continue
		}
		info, err := s.readIndex(ctx, r, actor, snap, path.Join(snapIdx, n.Name), filepath.Join(stage, n.Name), mt[1])
		switch {
		case errors.Is(err, ErrIndexVersion):
			m.Unreadable = "This restore point's list of file names is in a newer format than this version of Yard reads. Update Yard to see it."
		case errors.Is(err, ErrNotIndex):
			m.Unreadable = "This restore point has a file that looks like a list of names but is not one, so only the stored files can be shown."
		case err != nil:
			return cachedMeta{}, err
		default:
			m.Workspaces = append(m.Workspaces, info)
		}
	}
	if err := c.commit(stage, dest, snap, m); err != nil {
		return cachedMeta{}, err
	}
	return m, nil
}

// readIndex dumps one index file of the snapshot into dst and summarises it.
func (s *Service) readIndex(ctx context.Context, r resolved, actor, snap, src, dst, id string) (WorkspaceInfo, error) {
	f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return WorkspaceInfo{}, err
	}
	err = s.restic.Dump(ctx, r.Repo, actor, snap, src, &limitWriter{w: f, left: maxIndexBytes})
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return WorkspaceInfo{}, err
	}
	in, err := os.Open(dst)
	if err != nil {
		return WorkspaceInfo{}, err
	}
	defer in.Close()
	info := WorkspaceInfo{ID: id}
	h, st, err := ParseIndex(in, func(row IndexRow) bool {
		if row.State == IdxLive && row.Kind == IdxFile {
			info.Files++
			info.Bytes += row.Size
		}
		return true
	})
	if err != nil {
		_ = os.Remove(dst)
		return WorkspaceInfo{}, err
	}
	info.Name = cmp(h.Workspace, id)
	if !h.Written.IsZero() {
		info.Written = h.Written.Format(time.RFC3339)
	}
	info.Damaged = st.Malformed
	return info, nil
}

// limitWriter fails once more than left bytes are written.
type limitWriter struct {
	w    io.Writer
	left int64
}

func (l *limitWriter) Write(p []byte) (int, error) {
	if int64(len(p)) > l.left {
		return 0, errors.New("the list of names is larger than Yard reads")
	}
	l.left -= int64(len(p))
	return l.w.Write(p)
}

// open opens a workspace's cached index for reading.
func (ns *nameSet) open(s *Service, ws string) (*os.File, WorkspaceInfo, error) {
	for _, w := range ns.meta.Workspaces {
		if w.ID == ws {
			p, err := s.nameCache().file(ns.dest, ns.snap, ws)
			if err != nil {
				return nil, w, err
			}
			f, err := os.Open(p)
			return f, w, err
		}
	}
	return nil, WorkspaceInfo{}, fmt.Errorf("workspace %q: %w", ws, ErrNotFound)
}

// ListNames answers GET …/names/list.
func (s *Service) ListNames(ctx context.Context, actor, destID, snapID, ws, dir string, trash bool) ([]NameEntry, int, error) {
	ns, _, err := s.nameSet(ctx, actor, destID, snapID)
	if err != nil {
		return nil, 0, err
	}
	if ns == nil {
		return nil, 0, fmt.Errorf("restore point has no names: %w", ErrNotFound)
	}
	f, _, err := ns.open(s, ws)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	return ListNames(f, stateOf(trash), dir)
}

func stateOf(trash bool) string {
	if trash {
		return IdxTrash
	}
	return IdxLive
}
