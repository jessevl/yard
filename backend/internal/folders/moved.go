// @file moved.go
// @description Measuring again when a disk's used space moves: a read that finds a disk's use far from what it was when
// its paths were last measured re-measures that disk's paths in the background, so files uploaded into an app between
// the six-hourly passes count as the app's, not as the disk's "other files".
// Used by: Usage (usage.go) and Measure.
package folders

import (
	"context"
	"strings"
	"time"
)

const (
	// MovedBytes is how far a disk's used space may move from its mark before a read measures the disk's paths again;
	// on a disk over 200 GiB it is half a percent of its size instead, so downloads onto a big Files disk do not
	// re-walk a library of millions of files for every gigabyte.
	MovedBytes = 1 << 30
	// MovedEvery is the shortest time between two such measurements of one disk. The disk is awake anyway (something
	// wrote to it), but a big library takes a while to walk, so a long copy does not re-walk it on every read.
	MovedEvery = 30 * time.Minute
)

// usedMark is a disk's used space when its paths were last measured (or first seen).
type usedMark struct {
	used uint64
	at   time.Time
}

// diskUse is a mounted disk's used space and size.
type diskUse struct{ used, size uint64 }

// threshold is how far this disk's use must move to be measured again.
func (d diskUse) threshold() uint64 {
	return max(MovedBytes, d.size/200)
}

// mountedUse is the use of every mounted disk Yard reads usage for, by mount.
func (s *Service) mountedUse() map[string]diskUse {
	out := map[string]diskUse{}
	if s.opts.Disks == nil {
		return out
	}
	for _, v := range s.opts.Disks.Views() {
		if v.Mounted && v.Mount != "" && v.Usage != nil {
			out[v.Mount] = diskUse{used: v.Usage.Used, size: v.Usage.Size}
		}
	}
	return out
}

// markAll sets every mounted disk's mark to its use now: a full pass is about to measure all their paths.
func (s *Service) markAll() {
	use := s.mountedUse()
	now := s.opts.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	for m, u := range use {
		s.marks[m] = usedMark{used: u.used, at: now}
	}
}

// kickIfMoved starts a background measurement of the paths on every disk whose use moved its threshold or more from its
// mark, at most once every MovedEvery per disk. A disk without a mark gets one and waits for the next move. The mark is
// set before the run starts, so reads that come in meanwhile do not start it again.
func (s *Service) kickIfMoved() {
	use := s.mountedUse()
	now := s.opts.Now()
	var moved []string
	s.mu.Lock()
	for m, u := range use {
		mk, ok := s.marks[m]
		if !ok {
			s.marks[m] = usedMark{used: u.used, at: now}
			continue
		}
		d := u.used - mk.used
		if mk.used > u.used {
			d = mk.used - u.used
		}
		if d >= u.threshold() && now.Sub(mk.at) >= MovedEvery {
			s.marks[m] = usedMark{used: u.used, at: now}
			moved = append(moved, m)
		}
	}
	s.mu.Unlock()
	if len(moved) == 0 {
		return
	}
	s.bg.Add(1)
	go func() {
		defer s.bg.Done()
		s.measureMounts(context.Background(), moved, use)
	}()
}

// measureMounts measures again the paths that lie on the given mounts. It waits for a run in progress: that run may have
// passed the paths before the files arrived.
func (s *Service) measureMounts(ctx context.Context, mounts []string, use map[string]diskUse) {
	s.run.Lock()
	defer s.run.Unlock()
	views, err := s.List(ctx)
	if err != nil {
		s.app.Logger().Warn("Could not list folders to measure", "error", err)
		return
	}
	want := map[string]bool{}
	for _, m := range mounts {
		want[m] = true
	}
	var todo []string
	for _, p := range s.measurable(ctx, views) {
		if want[mountOf(p, use)] {
			todo = append(todo, p)
		}
	}
	if len(todo) > 0 {
		s.measurePaths(ctx, todo)
	}
}

// mountOf is the mount the path lies on: the longest mount that is a prefix of it ("" when none).
func mountOf(p string, use map[string]diskUse) string {
	best := ""
	for m := range use {
		if (p == m || strings.HasPrefix(p, strings.TrimSuffix(m, "/")+"/")) && len(m) > len(best) {
			best = m
		}
	}
	return best
}
