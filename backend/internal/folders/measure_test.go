// @file measure_test.go
// @description Tests of measuring what is new: MeasureMissing measures only paths with no size, never runs beside a full Measure, Kick is debounced to once every 30 s, a failed path is retried at most hourly, and the usage view says whether a size is measured, measuring, pending or failed.
package folders_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"yard/internal/folders"
)

// clock is a fake clock that is safe to read from the background runs.
type clock struct{ ns atomic.Int64 }

func newClock() *clock {
	c := &clock{}
	c.ns.Store(time.Date(2026, 10, 29, 12, 0, 0, 0, time.UTC).UnixNano())
	return c
}
func (c *clock) Now() time.Time          { return time.Unix(0, c.ns.Load()).UTC() }
func (c *clock) Advance(d time.Duration) { c.ns.Add(int64(d)) }

// counter counts Size calls per path and can fail or hold a path.
type counter struct {
	mu    sync.Mutex
	calls map[string]int
	fail  map[string]string
	gate  chan struct{} // when set, Size announces itself on entered and waits for gate to close
	enter chan string
}

func newCounter() *counter {
	return &counter{calls: map[string]int{}, fail: map[string]string{}}
}

func (c *counter) size(_ context.Context, p string) (uint64, error) {
	c.mu.Lock()
	c.calls[p]++
	msg, gate, enter := c.fail[p], c.gate, c.enter
	c.mu.Unlock()
	if gate != nil {
		enter <- p
		<-gate
	}
	if msg != "" {
		return 0, errors.New(msg)
	}
	return 100, nil
}

func (c *counter) n(p string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls[p]
}

func usageOf(t *testing.T, r *rig) folders.UsageView {
	t.Helper()
	rec := r.do(http.MethodGet, "/api/yard/storage/usage", "")
	var u folders.UsageView
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &u) != nil {
		t.Fatalf("usage: %d %s", rec.Code, rec.Body)
	}
	return u
}

func rigWith(t *testing.T, c *counter, clk *clock) *rig {
	return newRigWith(t, func(o *folders.Options) {
		o.Size, o.Now = c.size, clk.Now
	})
}

func TestMeasureMissingMeasuresOnlyNewPaths(t *testing.T) {
	c, clk := newCounter(), newClock()
	r := rigWith(t, c, clk)
	r.create("Media", r.data1, "Media")
	r.svc.MeasureMissing(context.Background())
	if c.n("/mnt/data1/Media") != 1 {
		t.Fatalf("a new folder was not measured: %v", c.calls)
	}
	r.create("Photos", r.data1, "Photos")
	r.apps = apps{{Slug: "paperless", Name: "Paperless", Paths: []string{"/mnt/data1/Docs"}}}
	r.svc.MeasureMissing(context.Background())
	if c.n("/mnt/data1/Media") != 1 || c.n("/mnt/data1/Photos") != 1 || c.n("/mnt/data1/Docs") != 1 {
		t.Errorf("only the new paths should be measured: %v", c.calls)
	}
	r.svc.MeasureMissing(context.Background())
	if c.n("/mnt/data1/Photos") != 1 {
		t.Errorf("a measured path was measured again: %v", c.calls)
	}
}

func TestMeasureMissingNeverRunsBesideAFullMeasure(t *testing.T) {
	c, clk := newCounter(), newClock()
	c.gate, c.enter = make(chan struct{}), make(chan string, 8)
	r := rigWith(t, c, clk)
	r.create("Media", r.data1, "Media")
	r.create("Photos", r.data1, "Photos")

	done := make(chan struct{})
	go func() { r.svc.Measure(context.Background()); close(done) }()
	<-c.enter // the full run is inside its first Size
	if !r.svc.Measuring() {
		t.Error("Measuring is false during a full run")
	}
	r.svc.MeasureMissing(context.Background()) // must return at once and measure nothing
	if got := c.n("/mnt/data1/Media") + c.n("/mnt/data1/Photos"); got != 1 {
		t.Errorf("MeasureMissing ran beside the full run: %v", c.calls)
	}
	// While it runs, every unmeasured path says measuring.
	for _, f := range usageOf(t, r).Folders {
		if f.State != folders.StateMeasuring {
			t.Errorf("%s: state %q during a full run", f.Name, f.State)
		}
	}
	close(c.gate)
	<-done
	if c.n("/mnt/data1/Media") != 1 || c.n("/mnt/data1/Photos") != 1 {
		t.Errorf("the full run measured each folder once: %v", c.calls)
	}
}

func TestFullMeasureWaitsForAMissingRun(t *testing.T) {
	c, clk := newCounter(), newClock()
	c.gate, c.enter = make(chan struct{}), make(chan string, 8)
	r := rigWith(t, c, clk)
	r.create("Media", r.data1, "Media")

	missing := make(chan struct{})
	go func() { r.svc.MeasureMissing(context.Background()); close(missing) }()
	<-c.enter
	full := make(chan struct{})
	go func() { r.svc.Measure(context.Background()); close(full) }()
	select {
	case <-full:
		t.Fatal("the full run did not wait for the missing run")
	case <-time.After(50 * time.Millisecond):
	}
	close(c.gate)
	<-missing
	<-full
	if c.n("/mnt/data1/Media") != 2 {
		t.Errorf("the missing run then the full run measure once each: %v", c.calls)
	}
}

func TestKickIsDebounced(t *testing.T) {
	c, clk := newCounter(), newClock()
	r := rigWith(t, c, clk)
	r.create("Media", r.data1, "Media")
	if !r.svc.Kick() {
		t.Fatal("the first kick did not start")
	}
	r.svc.Wait()
	if c.n("/mnt/data1/Media") != 1 {
		t.Fatalf("a kick measures what is missing: %v", c.calls)
	}
	r.create("Photos", r.data1, "Photos")
	clk.Advance(29 * time.Second)
	if r.svc.Kick() {
		t.Error("a second kick inside 30 s started")
	}
	r.svc.Wait()
	if c.n("/mnt/data1/Photos") != 0 {
		t.Errorf("a debounced kick measured: %v", c.calls)
	}
	clk.Advance(2 * time.Second)
	if !r.svc.Kick() {
		t.Error("a kick after 30 s did not start")
	}
	r.svc.Wait()
	if c.n("/mnt/data1/Photos") != 1 {
		t.Errorf("the later kick did not measure the new folder: %v", c.calls)
	}
}

func TestFailedPathIsRetriedAtMostHourly(t *testing.T) {
	c, clk := newCounter(), newClock()
	c.fail["/mnt/data1/Media"] = "permission denied"
	r := rigWith(t, c, clk)
	r.create("Media", r.data1, "Media")
	r.svc.MeasureMissing(context.Background())
	u := usageOf(t, r)
	f := u.Folders[0]
	if f.Bytes != nil || f.State != folders.StateFailed || f.Error != "permission denied" {
		t.Fatalf("failed folder: %+v", f)
	}
	r.svc.Wait() // the read above kicked nothing: the path has an entry and its retry is not due
	clk.Advance(59 * time.Minute)
	r.svc.MeasureMissing(context.Background())
	if c.n("/mnt/data1/Media") != 1 {
		t.Errorf("retried inside the hour: %v", c.calls)
	}
	clk.Advance(2 * time.Minute)
	delete(c.fail, "/mnt/data1/Media")
	r.svc.MeasureMissing(context.Background())
	if c.n("/mnt/data1/Media") != 2 {
		t.Errorf("not retried after the hour: %v", c.calls)
	}
	if f := usageOf(t, r).Folders[0]; f.Bytes == nil || f.State != folders.StateMeasured {
		t.Errorf("after the retry: %+v", f)
	}
}

func TestUsageReadKicksAndSaysPending(t *testing.T) {
	c, clk := newCounter(), newClock()
	r := rigWith(t, c, clk)
	r.create("Media", r.data1, "Media")
	r.apps = apps{{Slug: "paperless", Name: "Paperless", Paths: []string{"/mnt/data1/Docs"}}}
	u := usageOf(t, r)
	if u.Folders[0].State != folders.StatePending || u.Apps[0].Places[0].State != folders.StatePending {
		t.Errorf("before anything measured: %+v %+v", u.Folders[0], u.Apps[0].Places)
	}
	r.svc.Wait() // the read started a measurement of what is missing
	u = usageOf(t, r)
	if u.Folders[0].Bytes == nil || u.Folders[0].State != folders.StateMeasured || !u.Apps[0].Measured || u.Apps[0].Places[0].State != folders.StateMeasured {
		t.Errorf("after the kick: %+v %+v", u.Folders[0], u.Apps[0])
	}
}

func TestUsagePlacesCarryTheFilesLabel(t *testing.T) {
	r := rigWith(t, newCounter(), newClock())
	r.apps = apps{{Slug: "lighthouse", Name: "Lighthouse", Paths: []string{"/mnt/data1/lh/books", "/mnt/data1/lh/db"}, Files: []string{"/mnt/data1/lh/books"}}}
	got := map[string]bool{}
	for _, p := range usageOf(t, r).Apps[0].Places {
		got[p.Path] = p.Files
	}
	if len(got) != 2 || !got["/mnt/data1/lh/books"] || got["/mnt/data1/lh/db"] {
		t.Errorf("places = %v", got)
	}
	r.svc.Wait()
}
