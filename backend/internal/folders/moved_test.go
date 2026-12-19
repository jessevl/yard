// @file moved_test.go
// @description Tests of measuring again when a disk's used space moves: only the paths on the moved disk, only past
// the disk's threshold (MovedBytes, or half a percent of a big disk), at most once every MovedEvery per disk.
package folders_test

import (
	"context"
	"sync"
	"testing"

	"yard/internal/disks"
	"yard/internal/folders"
)

// usedDisks wraps the real disk source and reports the used space the test sets, per mount.
type usedDisks struct {
	inner folders.DiskSource
	mu    sync.Mutex
	used  map[string]uint64
}

func (u *usedDisks) Views() []disks.View {
	vs := u.inner.Views()
	u.mu.Lock()
	defer u.mu.Unlock()
	for i := range vs {
		if b, ok := u.used[vs[i].Mount]; ok {
			vs[i].Mounted = true
			size := uint64(100 << 30) // threshold MovedBytes
			if vs[i].Mount != "/" {
				size = 2 << 40 // threshold about 10 GiB
			}
			vs[i].Usage = &disks.Usage{Used: b, Size: size}
		}
	}
	return vs
}

func (u *usedDisks) add(mount string, b uint64) {
	u.mu.Lock()
	u.used[mount] += b
	u.mu.Unlock()
}

func (u *usedDisks) sub(mount string, b uint64) {
	u.mu.Lock()
	u.used[mount] -= b
	u.mu.Unlock()
}

func TestMovedDiskIsMeasuredAgain(t *testing.T) {
	c, clk := newCounter(), newClock()
	ud := &usedDisks{used: map[string]uint64{"/": 50 << 30, "/mnt/data1": 500 << 30}}
	r := newRigWith(t, func(o *folders.Options) {
		o.Size, o.Now = c.size, clk.Now
		ud.inner = o.Disks
		o.Disks = ud
	})
	r.create("Media", r.data1, "Media")
	r.apps = apps{{Slug: "drift", Name: "Drift", Paths: []string{"/srv/yard/apps/drift/data"}}}
	drift, media := "/srv/yard/apps/drift/data", "/mnt/data1/Media"
	r.svc.Measure(context.Background())
	if c.n(drift) != 1 || c.n(media) != 1 {
		t.Fatalf("the full pass: %v", c.calls)
	}

	// Files uploaded into Drift: the system disk grows.
	ud.add("/", 3<<30)
	usageOf(t, r)
	r.svc.Wait()
	if c.n(drift) != 1 {
		t.Errorf("measured again within %s of the pass: %v", folders.MovedEvery, c.calls)
	}

	clk.Advance(folders.MovedEvery)
	usageOf(t, r)
	r.svc.Wait()
	if c.n(drift) != 2 || c.n(media) != 1 {
		t.Errorf("only the moved disk's paths should be measured again: %v", c.calls)
	}

	// The mark moved with the run: no move since, no run.
	clk.Advance(folders.MovedEvery)
	usageOf(t, r)
	r.svc.Wait()
	if c.n(drift) != 2 {
		t.Errorf("measured again without a move: %v", c.calls)
	}

	// On the big disk, 5 GiB is not worth a walk; a 12 GiB removal is.
	ud.add("/mnt/data1", 5<<30)
	usageOf(t, r)
	r.svc.Wait()
	if c.n(media) != 1 {
		t.Errorf("measured again for a small change: %v", c.calls)
	}
	ud.sub("/mnt/data1", 17<<30)
	usageOf(t, r)
	r.svc.Wait()
	if c.n(media) != 2 || c.n(drift) != 2 {
		t.Errorf("a removal on data1 should measure data1's paths only: %v", c.calls)
	}
}

func TestMovedDiskWithoutAMarkWaitsForTheNextMove(t *testing.T) {
	c, clk := newCounter(), newClock()
	ud := &usedDisks{used: map[string]uint64{"/": 50 << 30}}
	r := newRigWith(t, func(o *folders.Options) {
		o.Size, o.Now = c.size, clk.Now
		ud.inner = o.Disks
		o.Disks = ud
	})
	r.apps = apps{{Slug: "drift", Name: "Drift", Paths: []string{"/srv/yard/apps/drift/data"}}}
	usageOf(t, r) // first sight: the mark is set, and MeasureMissing measures the new path
	r.svc.Wait()
	ud.add("/", 2<<30)
	clk.Advance(folders.MovedEvery)
	usageOf(t, r)
	r.svc.Wait()
	if n := c.n("/srv/yard/apps/drift/data"); n != 2 {
		t.Errorf("measured %d times, want 2 (missing, then moved)", n)
	}
}
