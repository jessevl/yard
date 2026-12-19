// @file maintain.go
// @description The upkeep around shares: folder sizes, emptying recycle bins once files are older than the retention, and the loop that re-applies the shares every minute.
// Used by: Service and internal/server (Run).
//
// Sizes are measured in the background and cached, because walking a media folder takes minutes; the list shows the
// last measurement. The recycle bin is Samba's `recycle` module, which keeps deleted files but has no retention of its
// own, so Yard deletes files whose modification time (set to the deletion time by recycle:touch_mtime) is older than
// the share's days. Deletes go through hostfs, one audited call per file, and are capped per run.
package shares

import (
	"context"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"time"
)

// Sizer measures a folder in bytes.
type Sizer func(ctx context.Context, f Folder) (int64, error)

type sizeEntry struct {
	bytes int64
	at    time.Time
}

// sizeTTL is how long a measurement is trusted before RefreshSizes measures again.
const sizeTTL = 10 * time.Minute

// maxPurgePerRun bounds one recycle clean-up, so a huge bin is emptied over several days instead of in one burst.
const maxPurgePerRun = 5000

// walkSizer sums the sizes of the regular files under the folder, through hostfs's path resolution.
func walkSizer(files Files) Sizer {
	return func(ctx context.Context, f Folder) (int64, error) {
		if f.UsedBytes != nil {
			return *f.UsedBytes, nil
		}
		root, err := files.Resolve(f.Path)
		if err != nil {
			return 0, err
		}
		var total int64
		err = filepath.WalkDir(root, func(_ string, d fs.DirEntry, err error) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil {
				return nil // unreadable entries don't count
			}
			if d.Type().IsRegular() {
				if info, ierr := d.Info(); ierr == nil {
					total += info.Size()
				}
			}
			return nil
		})
		return total, err
	}
}

// size returns the cached measurement of a folder, nil when there is none yet.
func (s *Service) size(f Folder) *int64 {
	s.stateMu.RLock()
	defer s.stateMu.RUnlock()
	if e, ok := s.sizes[f.Path]; ok {
		v := e.bytes
		return &v
	}
	return nil
}

// RefreshSizes measures the folders of all shares whose measurement is missing or older than the TTL.
func (s *Service) RefreshSizes(ctx context.Context) {
	l, err := s.lookups(ctx)
	if err != nil {
		return
	}
	recs, err := s.app.FindAllRecords("shares")
	if err != nil {
		return
	}
	done := map[string]bool{}
	for _, r := range recs {
		f, ok := l.folders[r.GetString("folder")]
		if !ok || done[f.Path] {
			continue
		}
		done[f.Path] = true
		s.stateMu.RLock()
		e, have := s.sizes[f.Path]
		s.stateMu.RUnlock()
		if have && s.opts.Now().Sub(e.at) < sizeTTL {
			continue
		}
		mctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		n, err := s.opts.Sizer(mctx, f)
		cancel()
		if err != nil && n == 0 {
			continue
		}
		s.stateMu.Lock()
		s.sizes[f.Path] = sizeEntry{bytes: n, at: s.opts.Now()}
		s.stateMu.Unlock()
	}
}

// PurgeRecycle deletes recycled files older than each share's retention and returns how many it removed.
func (s *Service) PurgeRecycle(ctx context.Context, actor string) (int, error) {
	views, err := s.List(ctx)
	if err != nil {
		return 0, err
	}
	removed := 0
	for _, v := range views {
		if v.RecycleDays <= 0 || v.Problem != "" || v.TimeMachine {
			continue
		}
		bin := path.Join(v.FolderPath, ".recycle")
		root, err := s.opts.Files.Resolve(bin)
		if err != nil {
			continue
		}
		cutoff := s.opts.Now().Add(-time.Duration(v.RecycleDays) * 24 * time.Hour)
		var dirs []string
		var old []string
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || ctx.Err() != nil {
				return nil
			}
			rel, rerr := filepath.Rel(root, p)
			if rerr != nil {
				return nil
			}
			if d.IsDir() {
				if rel != "." {
					dirs = append(dirs, rel)
				}
				return nil
			}
			if info, ierr := d.Info(); ierr == nil && info.ModTime().Before(cutoff) && len(old) < maxPurgePerRun {
				old = append(old, rel)
			}
			return nil
		})
		for _, rel := range old {
			if err := s.opts.Files.Remove(actor, path.Join(bin, filepath.ToSlash(rel))); err != nil {
				return removed, err
			}
			removed++
		}
		// Empty folders go too, deepest first; a folder that still holds something is left alone by Remove.
		slices.SortFunc(dirs, func(a, b string) int { return len(b) - len(a) })
		for _, rel := range dirs {
			if _, serr := os.Stat(filepath.Join(root, rel)); serr == nil {
				_ = s.opts.Files.Remove(actor, path.Join(bin, filepath.ToSlash(rel)))
			}
		}
	}
	return removed, nil
}

// Run applies the shares every interval (the network interfaces may have changed), refreshes sizes and empties the
// recycle bins once a day, until ctx ends.
func (s *Service) Run(ctx context.Context, interval time.Duration, onError func(error)) {
	if interval <= 0 {
		interval = time.Minute
	}
	tick := time.NewTicker(interval)
	defer tick.Stop()
	var lastPurge time.Time
	for {
		if err := s.Reconcile(ctx, "system"); err != nil && onError != nil {
			onError(err)
		}
		s.RefreshSizes(ctx)
		if s.opts.Now().Sub(lastPurge) > 24*time.Hour {
			lastPurge = s.opts.Now()
			if _, err := s.PurgeRecycle(ctx, "system"); err != nil && onError != nil {
				onError(err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
