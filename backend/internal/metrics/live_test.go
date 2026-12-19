// @file live_test.go
// @description Tests the live host tick (option c): when a tick stores, goes live or rests, and that live readings never change the window a stored sample's rates cover.
package metrics

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestHostTick(t *testing.T) {
	t0 := time.Unix(1_792_700_000, 0)
	const stored, live = 10 * time.Second, 2 * time.Second
	for _, c := range []struct {
		name      string
		now, last time.Time
		watched   bool
		want      tick
	}{
		{"first tick stores", t0, time.Time{}, false, tickStore},
		{"stored period passed", t0.Add(10 * time.Second), t0, false, tickStore},
		{"jitter still stores", t0.Add(9*time.Second + 100*time.Millisecond), t0, true, tickStore},
		{"watched between stores", t0.Add(4 * time.Second), t0, true, tickLive},
		{"nobody watching rests", t0.Add(4 * time.Second), t0, false, tickNone},
	} {
		if got := hostTick(c.now, c.last, stored, live, c.watched); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// setRx rewrites eth0's received-bytes counter in the fixture's /proc/net/dev.
func setRx(t *testing.T, root, from, to string) {
	t.Helper()
	p := filepath.Join(root, "proc", "net", "dev")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "eth0:  "+from+" ") {
		t.Fatalf("eth0 rx %s not in fixture", from)
	}
	if err := os.WriteFile(p, []byte(strings.Replace(string(b), "eth0:  "+from+" ", "eth0:  "+to+" ", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLiveKeepsStoredWindow(t *testing.T) {
	root := copyTree(t, "wsl")
	src := NewRealSource(RealPaths{Proc: filepath.Join(root, "proc"), Sys: filepath.Join(root, "sys"), HostRoot: filepath.Join(root, "host")})
	ctx := context.Background()
	t0 := time.Unix(1_792_700_000, 0)
	if _, err := src.Host(ctx, t0); err != nil {
		t.Fatal(err)
	}

	// 2 s later 2 000 bytes arrived: the live reading measures that tick alone.
	setRx(t, root, "157877", "159877")
	h, err := src.HostLive(ctx, t0.Add(2*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if h.Net.Rx != 1000 {
		t.Errorf("live rx %v B/s, want 1000", h.Net.Rx)
	}

	// At 10 s, 10 000 bytes in all: the stored sample still covers its whole 10 s window, not the 8 s since the live one.
	setRx(t, root, "159877", "167877")
	h, err = src.Host(ctx, t0.Add(10*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if h.Net.Rx != 1000 {
		t.Errorf("stored rx %v B/s, want 1000 over 10 s", h.Net.Rx)
	}

	// The next live reading starts from that newer stored one.
	setRx(t, root, "167877", "171877")
	if h, err = src.HostLive(ctx, t0.Add(12*time.Second)); err != nil || h.Net.Rx != 2000 {
		t.Errorf("live after store: rx %v B/s (want 2000), err %v", h.Net.Rx, err)
	}
}

// TestLiveContainers checks the live container reading on the example box: CPU from one-shot stats measured against
// the stored sample, nothing written to metrics.db, and the stored numbers left for the next stored sample.
func TestLiveContainers(t *testing.T) {
	var mu sync.Mutex
	at := time.Unix(1_792_700_000, 0)
	now := func() time.Time { mu.Lock(); defer mu.Unlock(); return at }
	h := newHarness(t, now)
	ctx := context.Background()
	if err := h.c.sampleContainers(ctx); err != nil {
		t.Fatal(err)
	}
	stored, ok := h.c.ContainerLatest(immichML(t, h))
	if !ok {
		t.Fatal("no stored sample for immich machine-learning")
	}
	rows := countRaw(t, h)

	mu.Lock()
	at = at.Add(2 * time.Second)
	mu.Unlock()
	if err := h.c.sampleContainersLive(ctx); err != nil {
		t.Fatal(err)
	}
	live, ok := h.c.ContainerLatest(stored.ID)
	if !ok || !live.Time.Equal(now()) {
		t.Fatalf("live sample %+v", live)
	}
	// The example box's CPU moves slowly, so a 2 s window must land near the stored value; zero would mean the
	// one-shot reading lost its previous CPU sample.
	if live.CPU <= 0 || math.Abs(live.CPU-stored.CPU) > stored.CPU {
		t.Errorf("live CPU %.2f %%, stored %.2f %%", live.CPU, stored.CPU)
	}
	if got := countRaw(t, h); got != rows {
		t.Errorf("a live reading wrote %d rows to metrics.db", got-rows)
	}
}

func immichML(t *testing.T, h *harness) string {
	t.Helper()
	for _, s := range h.c.ContainersLatest() {
		if strings.Contains(s.Name, "machine-learning") {
			return s.ID
		}
	}
	t.Fatal("immich machine-learning not running on the example box")
	return ""
}

func countRaw(t *testing.T, h *harness) int {
	t.Helper()
	var n int
	if err := h.c.Store().db.QueryRow("SELECT COUNT(*) FROM " + tables[ResRaw]).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestLiveNewContainerHasCPU: a container without an earlier reading gets a plain stats call on its first live tick,
// so its CPU shows at once instead of a tick later.
func TestLiveNewContainerHasCPU(t *testing.T) {
	at := time.Unix(1_792_700_000, 0)
	h := newHarness(t, func() time.Time { return at })
	// No stored sample first: every container is new to the live reading.
	if err := h.c.sampleContainersLive(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s, ok := h.c.ContainerLatest(immichML(t, h)); !ok || s.CPU <= 0 {
		t.Fatalf("new container's first live sample: %+v", s)
	}
}

// TestLiveReadingsCloseTogetherKeepTheRates: two container events in a row make two live readings a moment apart. The
// second must not measure rates over that moment (the engine counts CPU in clock ticks, so it would be noise): it
// keeps the first one's rates and the old start of the window.
func TestLiveReadingsCloseTogetherKeepTheRates(t *testing.T) {
	var mu sync.Mutex
	at := time.Unix(1_792_700_000, 0)
	now := func() time.Time { mu.Lock(); defer mu.Unlock(); return at }
	advance := func(d time.Duration) { mu.Lock(); at = at.Add(d); mu.Unlock() }
	h := newHarness(t, now)
	ctx := context.Background()
	if err := h.c.sampleContainers(ctx); err != nil {
		t.Fatal(err)
	}
	advance(2 * time.Second)
	if err := h.c.sampleContainersLive(ctx); err != nil {
		t.Fatal(err)
	}
	id := immichML(t, h)
	first, _ := h.c.ContainerLatest(id)
	start := h.c.livePrev[id].at

	advance(100 * time.Millisecond)
	if err := h.c.sampleContainersLive(ctx); err != nil {
		t.Fatal(err)
	}
	second, ok := h.c.ContainerLatest(id)
	if !ok || !second.Time.Equal(now()) {
		t.Fatalf("second reading %+v", second)
	}
	if second.CPU != first.CPU || second.NetRx != first.NetRx {
		t.Errorf("a 100 ms window changed the rates: cpu %.4f -> %.4f, rx %.1f -> %.1f", first.CPU, second.CPU, first.NetRx, second.NetRx)
	}
	if !h.c.livePrev[id].at.Equal(start) {
		t.Errorf("the window start moved to %v, want %v", h.c.livePrev[id].at, start)
	}
}
