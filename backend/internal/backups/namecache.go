// @file namecache.go
// @description The cache of restore points' indexes: one folder per destination and snapshot under Yard's backup cache, bounded in size and age, oldest evicted first.
// Used by: names.go.
//
// A snapshot never changes, so a cached index never goes stale and is keyed by the snapshot's full id. Reading one out
// of a repository can take a while (68 MB for a big workspace), which is why it is kept; the bound keeps the cache
// from growing without limit: it holds at most CacheMaxBytes and nothing older than CacheMaxAge, and a read refreshes
// an entry's age, so what is evicted first is what was used longest ago.
package backups

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Bounds of the cache of indexes.
const (
	CacheMaxBytes int64 = 1 << 30
	CacheMaxAge         = 30 * 24 * time.Hour
)

const metaFile = "meta.json"

var (
	idRe    = regexp.MustCompile(`^[A-Za-z0-9]{1,64}$`)
	wsIDRe  = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	hexIDRe = regexp.MustCompile(`^[0-9a-f]{8,64}$`)
)

// WorkspaceInfo describes one workspace of a restore point as the index header and a pass over its rows say.
type WorkspaceInfo struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Written string `json:"written,omitempty"`
	// Files and Bytes count the live files.
	Files int64 `json:"files"`
	Bytes int64 `json:"bytes"`
	// Damaged counts rows that could not be read.
	Damaged int `json:"damaged,omitempty"`
}

// cachedMeta is meta.json: the workspaces found in a restore point and why any were left out.
type cachedMeta struct {
	// Storage is the folder of the app's files in the snapshot, the parent of the index folder; blob paths are relative to it.
	Storage string `json:"storage,omitempty"`
	// App is the slug the restore point was taken from, so "Back into <app>" needs no second look at the repository.
	App        string          `json:"app,omitempty"`
	Workspaces []WorkspaceInfo `json:"workspaces"`
	// Unreadable is a plain sentence when an index was in a format this Yard does not read.
	Unreadable string `json:"unreadable,omitempty"`
}

// nameCache is the folder of cached indexes.
type nameCache struct {
	dir      string
	maxBytes int64
	maxAge   time.Duration
	now      func() time.Time
}

func (c *nameCache) snapDir(dest, snap string) (string, error) {
	if !idRe.MatchString(dest) || !hexIDRe.MatchString(snap) {
		return "", fmt.Errorf("cache key %q %q: %w", dest, snap, ErrNotFound)
	}
	return filepath.Join(c.dir, dest, snap), nil
}

// get returns the cached workspaces of a snapshot and refreshes the entry's age.
func (c *nameCache) get(dest, snap string) (cachedMeta, bool) {
	d, err := c.snapDir(dest, snap)
	if err != nil {
		return cachedMeta{}, false
	}
	b, err := os.ReadFile(filepath.Join(d, metaFile))
	if err != nil {
		return cachedMeta{}, false
	}
	var m cachedMeta
	if json.Unmarshal(b, &m) != nil {
		return cachedMeta{}, false
	}
	now := c.now()
	_ = os.Chtimes(filepath.Join(d, metaFile), now, now)
	return m, true
}

// file is the path of a cached workspace index; ws must have passed wsIDRe.
func (c *nameCache) file(dest, snap, ws string) (string, error) {
	d, err := c.snapDir(dest, snap)
	if err != nil || !wsIDRe.MatchString(ws) {
		return "", fmt.Errorf("no such workspace: %w", ErrNotFound)
	}
	return filepath.Join(d, ws+".tsv"), nil
}

// stage makes an empty folder to fill; commit moves it into place and evicts what the bounds ask for.
func (c *nameCache) stage(dest string) (string, error) {
	if !idRe.MatchString(dest) {
		return "", ErrNotFound
	}
	parent := filepath.Join(c.dir, dest)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return "", err
	}
	return os.MkdirTemp(parent, ".stage-")
}

func (c *nameCache) commit(stage, dest, snap string, m cachedMeta) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(stage, metaFile), b, 0o600); err != nil {
		return err
	}
	d, err := c.snapDir(dest, snap)
	if err != nil {
		return err
	}
	if err := os.RemoveAll(d); err != nil {
		return err
	}
	if err := os.Rename(stage, d); err != nil {
		return err
	}
	c.evict(d)
	return nil
}

type cacheEntry struct {
	dir  string
	size int64
	used time.Time
}

// evict removes entries older than the age bound, then the longest unused ones until the cache fits the size bound.
// keep is the entry just written or read; it is never removed. Half-written stages older than an hour go too.
func (c *nameCache) evict(keep string) {
	var entries []cacheEntry
	var total int64
	dests, _ := os.ReadDir(c.dir)
	for _, d := range dests {
		if !d.IsDir() {
			continue
		}
		snaps, _ := os.ReadDir(filepath.Join(c.dir, d.Name()))
		for _, s := range snaps {
			p := filepath.Join(c.dir, d.Name(), s.Name())
			if !s.IsDir() {
				continue
			}
			size, newest := dirSize(p)
			if strings.HasPrefix(s.Name(), ".stage-") {
				if c.now().Sub(newest) > time.Hour {
					_ = os.RemoveAll(p)
				}
				continue
			}
			if st, err := os.Stat(filepath.Join(p, metaFile)); err == nil {
				newest = st.ModTime()
			}
			entries = append(entries, cacheEntry{dir: p, size: size, used: newest})
			total += size
		}
	}
	slices.SortFunc(entries, func(a, b cacheEntry) int { return a.used.Compare(b.used) })
	for _, e := range entries {
		if e.dir == keep {
			continue
		}
		if c.now().Sub(e.used) > c.maxAge || total > c.maxBytes {
			if os.RemoveAll(e.dir) == nil {
				total -= e.size
			}
		}
	}
}

// dirSize adds up the files below p and finds the newest modified time.
func dirSize(p string) (int64, time.Time) {
	var n int64
	var newest time.Time
	_ = filepath.WalkDir(p, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, ierr := d.Info(); ierr == nil {
			n += info.Size()
			if info.ModTime().After(newest) {
				newest = info.ModTime()
			}
		}
		return nil
	})
	return n, newest
}
