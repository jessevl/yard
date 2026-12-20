// @file insight_test.go
// @description Compass's insight and history: the history points of a round (CPU per process from CPU time, rates per minute, the interval's latency percentiles from the difference of two histograms, the card, nothing but gauges after a restart), the sampler writing them to metrics.db under the watch loop, the example box's backfill, and the endpoints (admins only, windows, Compass off, the update and its release notes, the history like the host's).
package compass

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"yard/internal/metrics"
)

func pointMap(pts []metrics.Point) map[string]float64 {
	m := map[string]float64{}
	for _, p := range pts {
		if p.Scope != Scope {
			panic("wrong scope " + p.Scope)
		}
		m[p.Series] = p.Value
	}
	return m
}

func bucketsAt(i int, n uint64) []uint64 {
	b := make([]uint64, len(fakeBounds)+1)
	b[i] = n
	return b
}

func TestPoints(t *testing.T) {
	started := time.Unix(1_800_000_000, 0)
	prev := &Metrics{Started: started, UptimeS: 100, CPUs: 4, BucketsMs: fakeBounds,
		Components: []Component{{Name: "chat", Running: true, PID: 90, CPUSeconds: 10, RSS: 3 << 30}},
		Functions: map[string]Counts{"text/summary": {Requests: 10, Errors: 1, TokensOut: 100, ComputeS: 20,
			Latency: Hist{Buckets: bucketsAt(8, 10)}}}}
	cur := &Metrics{Started: started, UptimeS: 130, CPUs: 4, BucketsMs: fakeBounds,
		Components: []Component{{Name: "chat", Running: true, PID: 90, CPUSeconds: 70, RSS: 3 << 30}},
		Functions: map[string]Counts{"text/summary": {Requests: 25, Errors: 1, TokensOut: 400, ComputeS: 50,
			Latency: Hist{Buckets: append(bucketsAt(8, 10)[:9:9], append([]uint64{15}, make([]uint64, 6)...)...)}},
			"faces": {Requests: 3, Latency: Hist{Buckets: bucketsAt(3, 3)}}},
		Queues: map[string]Queue{"chat": {Slots: 2, Busy: 2, Later: 4}, "embed": {Slots: 2, Now: 1}}}
	cur.GPU.Present = true
	cur.GPU.Devices = []GPUDevice{{Util: f64(40), Temp: f64(55), Power: f64(30.5), PowerLimit: f64(70), VRAMUsed: i64(4 << 30), VRAMTotal: i64(12 << 30), SMClock: f64(1500)}}
	p := pointMap(Points(prev, cur, 30, 1_800_000_130))
	// 60 CPU seconds in 30 s on 4 threads: half the machine.
	if p["cpu.chat"] != 50 || p["cpu"] != 50 || p["mem.chat"] != 3<<30 {
		t.Fatalf("cpu %v", p)
	}
	// 15 summaries and 3 faces in 30 s: 30 and 6 a minute; 300 tokens in 30 s; 30 s of compute in 30 s.
	if p["req.text:summary"] != 30 || p["req.faces"] != 6 || p["req"] != 36 || p["err"] != 0 || p["tok_out"] != 10 || p["compute"] != 1 {
		t.Fatalf("rates %v", p)
	}
	// The interval's summaries all took 5-10 s (bucket 9), unlike the earlier ten.
	if v := p["lat_p50.text:summary"]; v <= 5000 || v > 10000 {
		t.Fatalf("interval p50 %v", v)
	}
	if p["lat_p95"] <= 5000 || p["queue_later"] != 4 || p["queue_now"] != 1 || p["busy"] != 2 {
		t.Fatalf("totals %v", p)
	}
	if p["gpu_util"] != 40 || p["gpu_power"] != 30.5 || p["gpu_vram"] != 4<<30 || p["gpu_temp"] != 55 || p["gpu_power_limit"] != 70 {
		t.Fatalf("gpu %v", p)
	}
	// A restart (another start time): gauges only.
	again := *cur
	again.Started = started.Add(time.Minute)
	p = pointMap(Points(cur, &again, 30, 1_800_000_160))
	if _, ok := p["cpu"]; ok {
		t.Fatalf("cpu across a restart: %v", p)
	}
	if _, ok := p["req"]; ok || p["mem.chat"] == 0 {
		t.Fatalf("rates across a restart: %v", p)
	}
	// Without a card: no gpu series.
	none := *cur
	none.GPU.Present, none.GPU.Devices = false, nil
	if _, ok := pointMap(Points(prev, &none, 30, 1))["gpu_util"]; ok {
		t.Fatal("gpu points without a card")
	}
}

func TestSamplerAndEndpoints(t *testing.T) {
	h := newHarness(t)
	store, err := metrics.OpenStore(filepath.Join(t.TempDir(), "metrics.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	h.svc.opts.History = store

	// Off: the insight says so and still names the version.
	res := h.do("GET", "/api/yard/compass/insight", h.admin, nil)
	var in Insight
	if err := json.Unmarshal(res.Body.Bytes(), &in); err != nil || res.Code != http.StatusOK || in.Available || in.Update.Current != Version ||
		!strings.HasPrefix(in.Update.Notes, "https://github.com/jessevl/compass/releases") {
		t.Fatalf("off insight %d %s", res.Code, res.Body)
	}
	for _, path := range []string{"/api/yard/compass/insight", "/api/yard/compass/history"} {
		if res := h.do("GET", path, h.member, nil); res.Code != http.StatusForbidden {
			t.Fatalf("member read %s: %d", path, res.Code)
		}
		if res := h.do("GET", path, "", nil); res.Code != http.StatusUnauthorized {
			t.Fatalf("anyone read %s: %d", path, res.Code)
		}
	}
	if res := h.do("GET", "/api/yard/compass/insight?window=2d", h.admin, nil); res.Code != http.StatusBadRequest {
		t.Fatalf("bad window %d", res.Code)
	}

	h.job(t, h.do("PUT", "/api/yard/compass", h.admin, map[string]bool{"on": true}))
	// Two watch-loop ticks: the first stores gauges, the second rates too.
	h.svc.tick(context.Background())
	h.svc.hist.mu.Lock()
	h.svc.hist.at = h.svc.hist.at.Add(-30 * time.Second)
	h.svc.hist.mu.Unlock()
	h.svc.tick(context.Background())
	res = h.do("GET", "/api/yard/compass/history?range=1h&series=cpu,mem.chat,req,req.text:summary,lat_p95", h.admin, nil)
	var hist struct {
		Range  string
		Series map[string][][2]float64
	}
	if err := json.Unmarshal(res.Body.Bytes(), &hist); err != nil || res.Code != http.StatusOK || hist.Range != "1h" {
		t.Fatalf("history %d %s", res.Code, res.Body)
	}
	for _, s := range []string{"cpu", "mem.chat", "req", "req.text:summary"} {
		if len(hist.Series[s]) == 0 {
			t.Errorf("no %s in the history: %s", s, res.Body)
		}
	}

	for _, w := range []string{"1h", "24h", "7d", "start"} {
		res = h.do("GET", "/api/yard/compass/insight?window="+w, h.admin, nil)
		in = Insight{}
		if err := json.Unmarshal(res.Body.Bytes(), &in); err != nil || !in.Available || in.Window != w || len(in.Functions) == 0 || len(in.Apps) == 0 ||
			len(in.Components) != 6 || !in.Components[5].Asleep || len(in.Models) != 7 || len(in.Queues) != 4 || in.Totals.Requests == 0 || in.Disk.Size == 0 {
			t.Fatalf("insight %s: %d %s", w, res.Code, res.Body)
		}
	}
	var share float64
	for _, f := range in.Functions {
		share += f.ComputeShare
		if f.Requests > 0 && f.P50 == nil {
			t.Errorf("%s has requests but no p50", f.Name)
		}
	}
	if share < 0.99 || share > 1.01 {
		t.Errorf("compute shares add up to %v", share)
	}
	// CPU is the share since the page's previous read.
	h.svc.live.mu.Lock()
	h.svc.live.at = h.svc.live.at.Add(-30 * time.Second)
	h.svc.live.mu.Unlock()
	res = h.do("GET", "/api/yard/compass/insight?window=start", h.admin, nil)
	in = Insight{}
	_ = json.Unmarshal(res.Body.Bytes(), &in)
	if in.Apps[0].Label == "" || in.Components[1].Name != "chat" || in.CPU == nil || in.Components[1].CPU == nil {
		t.Errorf("apps %+v components %+v cpu %v", in.Apps, in.Components, in.CPU)
	}
	if len(in.Priorities) != 2 {
		t.Errorf("priorities since start %+v", in.Priorities)
	}
	// No token in the answer.
	if admin, _ := h.svc.openAdmin(); admin == "" || strings.Contains(res.Body.String(), admin) {
		t.Fatal("the admin token is in the insight")
	}
}

func TestFakeCardAndBackfill(t *testing.T) {
	box := NewFakeBox(nil)
	box.CardReady()
	if g := box.GPU(context.Background()); !g.Usable {
		t.Fatal("card not usable")
	}
	m := fakeMetricsAt(time.Now(), box.origin, true, []string{"24h"})
	if m.Device != "cuda" || !m.GPU.Present || *m.GPU.Devices[0].Power <= 0 || m.Components[1].VRAM == nil || len(m.Windows["24h"].Functions) == 0 {
		t.Fatalf("fake card metrics %+v", m.GPU)
	}
	store, err := metrics.OpenStore(filepath.Join(t.TempDir(), "metrics.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := box.Backfill(context.Background(), store); err != nil {
		t.Fatal(err)
	}
	r, _ := metrics.RangeFor("7d")
	pts, err := store.Query(context.Background(), []string{Scope}, []string{"req", "gpu_power", "lat_p95.text:summary"}, r, time.Now())
	if err != nil || len(pts["req"]) < 100 || len(pts["gpu_power"]) < 100 || len(pts["lat_p95.text:summary"]) < 50 {
		t.Fatalf("backfill %v: %d %d %d", err, len(pts["req"]), len(pts["gpu_power"]), len(pts["lat_p95.text:summary"]))
	}
	// Only into an empty store.
	if err := box.Backfill(context.Background(), store); err != nil {
		t.Fatal(err)
	}
}

func TestFakeLoadingModels(t *testing.T) {
	m := fakeMetricsAt(time.Now(), time.Now().Add(-time.Hour), false, nil)
	withLoading(&m, []Loading{{Name: "text", Stage: "download", Progress: 0.5}, {Name: "voice", Stage: "load"}})
	for _, x := range m.Models {
		switch x.ID {
		case "text":
			if x.State != "download" || x.Transfer == nil || x.Transfer.Bytes != x.Size/2 || x.Transfer.ETA != 55 || x.Memory != 0 {
				t.Fatalf("text: %+v %+v", x, x.Transfer)
			}
		case "voice":
			if x.State != "load" || x.Transfer != nil || x.Memory != 0 {
				t.Fatalf("voice: %+v", x)
			}
		default:
			if x.State != "ready" {
				t.Fatalf("%s: %s", x.ID, x.State)
			}
		}
	}
}
