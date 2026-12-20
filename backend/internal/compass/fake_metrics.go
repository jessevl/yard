// @file fake_metrics.go
// @description The example box's Compass metrics (YARD_HOST=fake): a Compass that has been running for days, serving Lighthouse, Drift and Harbour with a daily rhythm, so Host › Compass has a table, apps and charts to show. Every counter is a closed-form function of time (monotonic), so the live answer and the backfilled history agree. With YARD_FAKE_GRAPHICS=ready Compass has run on the card from the start (an RTX A2000 drawing power with the load); with YARD_FAKE_COMPASS_URL the example box asks a real Compass for its health, capabilities and metrics instead (development: a real Compass under load, behind the pretend lifecycle).
// Used by: fake.go, internal/server (wiring on the example box).
package compass

import (
	"context"
	"fmt"
	"math"
	"time"

	"yard/internal/metrics"
)

// fakeFn is one function the example's apps use: requests per minute on average, the latency's median bucket, and
// the apps that ask.
type fakeFn struct {
	name     string
	perMin   float64
	bucket   int     // index into the bounds of the median latency
	first    int     // first-output bucket, -1 for none
	tokIn    float64 // per request
	tokOut   float64
	computeS float64 // per request
	cacheHit float64
	apps     []string
}

var fakeBounds = []float64{10, 25, 50, 100, 250, 500, 1000, 2500, 5000, 10000, 20000, 30000, 60000, 120000, 300000}

var fakeFns = []fakeFn{
	{"text/summary", 1.1, 8, -1, 950, 72, 4.1, 0.18, []string{"lighthouse"}},
	{"text/mail_line", 0.7, 6, 4, 420, 16, 1.0, 0.05, []string{"harbour"}},
	{"text/thread_gist", 0.25, 7, 5, 760, 30, 2.1, 0.08, []string{"harbour"}},
	{"text/cover", 0.06, 9, 6, 1400, 90, 7.5, 0.3, []string{"lighthouse"}},
	{"text/file_facts", 0.12, 7, -1, 640, 34, 2.2, 0.1, []string{"drift"}},
	{"text/translate", 0.03, 10, 6, 2100, 1900, 19, 0.02, []string{"lighthouse"}},
	{"embed/text", 5.5, 3, -1, 0, 0, 0.06, 0.12, []string{"drift", "lighthouse"}},
	{"embed/image", 1.8, 4, -1, 0, 0, 0.31, 0.02, []string{"drift"}},
	{"faces", 1.6, 3, -1, 0, 0, 0.09, 0.03, []string{"drift"}},
	{"speak", 0.12, 11, 6, 0, 0, 24, 0.25, []string{"lighthouse"}},
}

// fakeSpread is how a median bucket's requests fall around it.
var fakeSpread = map[int]float64{-2: 0.04, -1: 0.22, 0: 0.48, 1: 0.2, 2: 0.05, 3: 0.01}

const day = 24 * 3600.0

// fakeLoad is the integral of the daily rhythm 1 + 0.6·sin(2πt/day) from 0 to t (seconds): busy evenings, quiet nights.
func fakeLoad(t float64) float64 { return t + 0.6*day/(2*math.Pi)*(1-math.Cos(2*math.Pi*t/day)) }

// fakeRhythm is the rhythm itself at t.
func fakeRhythm(t float64) float64 { return 1 + 0.6*math.Sin(2*math.Pi*t/day) }

func fakeHist(n float64, median int) Hist {
	h := Hist{Buckets: make([]uint64, len(fakeBounds)+1)}
	if median < 0 {
		return h
	}
	for off, w := range fakeSpread {
		i := min(max(median+off, 0), len(fakeBounds))
		h.Buckets[i] += uint64(n * w)
	}
	for _, c := range h.Buckets {
		h.Count += c
	}
	h.P50, _ = quantile(fakeBounds, h.Buckets, 0.5)
	h.P95, _ = quantile(fakeBounds, h.Buckets, 0.95)
	h.P99, _ = quantile(fakeBounds, h.Buckets, 0.99)
	return h
}

// fakeCounts are a function's counters for an app over a span with load units (seconds weighted by the rhythm).
func fakeCounts(f fakeFn, units float64, share float64) Counts {
	n := f.perMin / 60 * units * share
	c := Counts{Requests: uint64(n)}
	c.Cached = uint64(n * f.cacheHit)
	c.Errors = uint64(n * 0.004)
	c.Rejected = uint64(n * 0.006)
	c.Cancelled = uint64(n * 0.003)
	c.OK = c.Requests - c.Errors - c.Rejected - c.Cancelled
	live := n * (1 - f.cacheHit)
	c.TokensIn, c.TokensOut = uint64(live*f.tokIn), uint64(live*f.tokOut)
	c.ComputeS = live * f.computeS
	if f.tokOut > 0 {
		c.GenS = live * f.tokOut / 21.5 // the A2000's tokens per second for this 4B model, about
		c.TokensPerS = float64(c.TokensOut) / max(c.GenS, 1e-9)
	}
	c.Latency = fakeHist(n, f.bucket)
	c.FirstOutput = fakeHist(n, f.first)
	c.Wait = fakeHist(n, 2)
	switch f.name {
	case "embed/text":
		c.Items = uint64(n * 6)
	case "speak":
		c.Items = uint64(n * 14)
	default:
		if f.tokOut == 0 {
			c.Items = c.Requests
		}
	}
	return c
}

func addCounts(a, b Counts) Counts {
	h := func(x, y Hist) Hist {
		out := Hist{Count: x.Count + y.Count, Buckets: make([]uint64, len(fakeBounds)+1)}
		for i := range out.Buckets {
			if i < len(x.Buckets) {
				out.Buckets[i] += x.Buckets[i]
			}
			if i < len(y.Buckets) {
				out.Buckets[i] += y.Buckets[i]
			}
		}
		out.P50, _ = quantile(fakeBounds, out.Buckets, 0.5)
		out.P95, _ = quantile(fakeBounds, out.Buckets, 0.95)
		out.P99, _ = quantile(fakeBounds, out.Buckets, 0.99)
		return out
	}
	return Counts{Requests: a.Requests + b.Requests, OK: a.OK + b.OK, Errors: a.Errors + b.Errors, Cancelled: a.Cancelled + b.Cancelled,
		Rejected: a.Rejected + b.Rejected, Cached: a.Cached + b.Cached, Items: a.Items + b.Items, TokensIn: a.TokensIn + b.TokensIn,
		TokensOut: a.TokensOut + b.TokensOut, ComputeS: a.ComputeS + b.ComputeS, GenS: a.GenS + b.GenS, TokensPerS: max(a.TokensPerS, b.TokensPerS),
		Latency: h(a.Latency, b.Latency), FirstOutput: h(a.FirstOutput, b.FirstOutput), Wait: h(a.Wait, b.Wait)}
}

// fakeUsage is the functions and apps over load units.
func fakeUsage(units float64, buckets bool) (fns, apps map[string]Counts) {
	fns, apps = map[string]Counts{}, map[string]Counts{}
	for _, f := range fakeFns {
		for _, app := range f.apps {
			c := fakeCounts(f, units, 1/float64(len(f.apps)))
			fns[f.name] = addCounts(fns[f.name], c)
			apps[app] = addCounts(apps[app], c)
		}
	}
	if !buckets {
		for k, c := range fns {
			c.Latency.Buckets, c.FirstOutput.Buckets, c.Wait.Buckets = nil, nil, nil
			fns[k] = c
		}
	}
	return fns, apps
}

func f64(v float64) *float64 { return &v }
func i64(v int64) *int64     { return &v }

// metricsAt is the example's Compass at t, started at origin. gpu makes it run on the card.
func fakeMetricsAt(t, origin time.Time, gpu bool, windows []string) Metrics {
	el := t.Sub(origin).Seconds()
	units := fakeLoad(el)
	r := fakeRhythm(el)
	m := Metrics{Version: Version, Time: t.UTC(), Started: origin.UTC(), UptimeS: int64(el), Device: "cpu", CPUs: 8, Ready: true,
		Config:    map[string]any{"slots": 2, "context": 16384, "threads": 4, "text_quant": "IQ4_XS", "vision": true},
		BucketsMs: fakeBounds, Queues: map[string]Queue{}, Priorities: map[string]Counts{}}
	if gpu {
		m.Device = "cuda"
		m.Config["slots"], m.Config["context"] = 4, 32768
	}
	wave := 0.5 + 0.3*math.Sin(el/1900) + 0.2*math.Sin(el/530) // an hours-scale wobble, slow enough to read at every range
	// CPU seconds: the processor does the model work without a card; with one, the processes mostly wait on it.
	cpuShare := map[string]float64{"gateway": 0.05, "chat": 1.6, "embed": 0.12, "worker": 0.25, "voice": 0.1}
	rss := map[string]int64{"gateway": 96 << 20, "chat": 3_420 << 20, "embed": 270 << 20, "worker": 1_010 << 20, "voice": 700 << 20}
	weights := map[string]int64{"gateway": 39 << 20, "chat": 3_003 << 20, "embed": 126 << 20, "worker": 930 << 20, "voice": 209 << 20}
	vram := map[string]int64{"chat": 3_610 << 20, "embed": 290 << 20, "worker": 610 << 20}
	roles := map[string]string{"gateway": "API, queues, cache and faces", "chat": "Text tasks and reading pictures (llama-server)",
		"embed": "Text embeddings (llama-server)", "worker": "Picture search (ONNX worker)",
		"voice": "English voice (Pocket TTS)", "voice_nl": "Dutch voice (Pocket TTS)"}
	modelsOf := map[string][]string{"gateway": {"faces"}, "chat": {"text", "vision"}, "embed": {"embed_text"}, "worker": {"embed_image"}, "voice": {"voice"}, "voice_nl": {"voice_nl"}}
	for i, name := range []string{"gateway", "chat", "embed", "worker", "voice", "voice_nl"} {
		if name == "voice_nl" { // a voice runs only while it reads
			m.Components = append(m.Components, Component{Name: name, Role: roles[name], Models: modelsOf[name], Ready: true, Asleep: true})
			continue
		}
		share := cpuShare[name]
		if gpu && name != "gateway" {
			share *= 0.15
		}
		c := Component{Name: name, Role: roles[name], Models: modelsOf[name], Running: true, Ready: true, UptimeS: int64(el), PID: 1 + i*40,
			CPUSeconds: share * units / 4, Threads: 12 + i, RSS: rss[name] + int64(float64(40<<20)*wave), Weights: weights[name]}
		if v, ok := vram[name]; gpu && ok {
			c.RSS -= weights[name] * 8 / 10 // the weights live on the card
			c.Weights = weights[name] / 5
			c.VRAM = &v
		}
		c.Working = c.RSS - c.Weights
		m.Components = append(m.Components, c)
		m.Memory.RSS, m.Memory.Weights, m.Memory.Working = m.Memory.RSS+c.RSS, m.Memory.Weights+c.Weights, m.Memory.Working+c.Working
	}
	if gpu {
		util := min(96, 8+70*r*wave)
		m.GPU.Present = true
		m.GPU.Devices = []GPUDevice{{Name: "NVIDIA RTX A2000 12GB", Driver: "550.54.14", Util: f64(math.Round(util)), MemUtil: f64(math.Round(util * 0.4)),
			VRAMUsed: i64(4_680<<20 + int64(util*4)<<20), VRAMTotal: i64(12_282 << 20), Power: f64(math.Round((9+0.6*util)*10) / 10), PowerLimit: f64(70),
			Temp: f64(math.Round(38 + 0.3*util)), SMClock: f64(math.Round(210 + 18.9*util)), MemClock: f64(6001), MaxSMClock: f64(2100), Fan: f64(math.Round(30 + 0.3*util)), PState: "P2"}}
	} else {
		m.GPU.Devices = []GPUDevice{}
	}
	m.Functions, m.Apps = fakeUsage(units, true)
	var now, later Counts
	for _, c := range m.Functions {
		n := c
		n.Requests /= 3
		now, later = addCounts(now, Counts{Requests: n.Requests, OK: n.Requests, Latency: c.Latency}), addCounts(later, Counts{Requests: c.Requests - n.Requests, OK: c.Requests - n.Requests, Latency: c.Latency})
	}
	m.Priorities["now"], m.Priorities["later"] = now, later
	if f, ok := m.Functions["text/summary"]; ok && wave > 0.6 {
		f.InFlight = 1
		m.Functions["text/summary"] = f
	}
	later1 := int(math.Round(3 * wave * r))
	m.Queues["chat"] = Queue{Slots: 2, Busy: min(2, 1+later1/3), Later: later1}
	m.Queues["embed"] = Queue{Slots: 2, Busy: int(wave + 0.3)}
	m.Queues["image"] = Queue{Slots: 2}
	m.Queues["voice"] = Queue{Slots: 2}
	ready := origin.UTC()
	for _, x := range []struct {
		id, title, comp string
		size            int64
	}{{"faces", "YuNet-2023mar+SFace-2021dec", "gateway", 38_928_942}, {"embed_text", "multilingual-e5-small", "embed", 132_439_008},
		{"embed_image", "siglip2-base", "worker", 971_033_021}, {"voice", "Pocket TTS", "voice", 244_447_432}, {"voice_nl", "Pocket TTS", "voice_nl", 233_138_962},
		{"text", "Qwen3.5-4B", "chat", 2_477_053_088}, {"vision", "Qwen3.5-4B-mmproj", "chat", 672_423_616}} {
		m.Models = append(m.Models, Model{ID: x.id, Title: x.title, Component: x.comp, State: "ready", Size: x.size, OnDisk: x.size, Location: "data",
			Memory: min(x.size, 3_003<<20), ReadyAt: &ready})
	}
	m.Disk = Disk{Size: 3_840_000_000_000, Free: 2_210_000_000_000, Models: 4_769_464_069, Cache: 38_000_000 + int64(el/60)*900, Audio: 212_000_000, Usage: 410_000, Tokens: 20_480}
	for _, w := range windows {
		span := map[string]float64{"1h": 3600, "24h": day, "7d": 7 * day}[w]
		if span == 0 {
			continue
		}
		if m.Windows == nil {
			m.Windows = map[string]Window{}
		}
		fns, apps := fakeUsage(units-fakeLoad(max(el-span, 0))+math.Max(0, span-el), false)
		m.Windows[w] = Window{Functions: fns, Apps: apps}
	}
	return m
}

// UseCompass makes the example box ask a real Compass (base URL and its admin token) for health, capabilities and
// metrics (YARD_FAKE_COMPASS_URL, development only).
func (f *FakeBox) UseCompass(base, admin string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.realBase, f.realAdmin = base, admin
}

// CardReady makes the example's Compass one that has run on the card from the start.
func (f *FakeBox) CardReady() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cardReady = true
}

func (f *FakeBox) real() (string, string, bool) {
	return f.realBase, f.realAdmin, f.realBase != ""
}

// Metrics implements API.
func (f *FakeBox) Metrics(ctx context.Context, _, admin string, windows []string) (Metrics, error) {
	f.mu.Lock()
	if !f.running {
		f.mu.Unlock()
		return Metrics{}, errNotRunning
	}
	if err := f.check(admin, true); err != nil {
		f.mu.Unlock()
		return Metrics{}, err
	}
	base, tok, real := f.real()
	origin, gpu, now := f.origin, f.cardReady, f.now()
	loading := f.loadingAt(now)
	f.mu.Unlock()
	if real {
		return NewHTTPClient().Metrics(ctx, base, tok, windows)
	}
	m := fakeMetricsAt(now, origin, gpu, windows)
	withLoading(&m, loading)
	return m, nil
}

// fakeDownloadS is how long the first start's downloads take on the example box (loadingAt's timings).
var fakeDownloadS = map[string]float64{"embed_image": 20, "voice": 35, "text": 110}

// withLoading shows the models still on their way as Compass would: a download with its bytes, speed and time left,
// then checking and loading, neither of them in memory yet.
func withLoading(m *Metrics, loading []Loading) {
	for _, l := range loading {
		for i := range m.Models {
			x := &m.Models[i]
			if x.ID != l.Name {
				continue
			}
			x.State, x.Memory, x.ReadyAt = l.Stage, 0, nil
			if l.Stage == "download" {
				d := fakeDownloadS[l.Name]
				x.OnDisk = int64(l.Progress * float64(x.Size))
				x.Transfer = &Transfer{Stage: "download", Bytes: x.OnDisk, Total: x.Size, Speed: float64(x.Size) / d, ETA: math.Ceil((1 - l.Progress) * d)}
			}
		}
	}
}

// Backfill writes the example's Compass history before now into an empty store: every minute for 48 h, every
// 30 minutes for 30 days, every 6 hours for a year, as the host's backfill does.
func (f *FakeBox) Backfill(ctx context.Context, store *metrics.Store) error {
	f.mu.Lock()
	origin, gpu, now := f.origin, f.cardReady, f.now()
	_, _, real := f.real()
	f.mu.Unlock()
	if real {
		return nil
	}
	has, err := store.HasScope(ctx, Scope)
	if err != nil || has {
		return err
	}
	for _, b := range []struct {
		res     string
		span    time.Duration
		spacing time.Duration
	}{{metrics.ResRaw, 48 * time.Hour, time.Minute}, {metrics.Res5m, 30 * 24 * time.Hour, 30 * time.Minute}, {metrics.Res1h, 365 * 24 * time.Hour, 6 * time.Hour}} {
		var pts []metrics.Point
		var prev *Metrics
		// The history counts from a year and more before the live Compass started, whole days earlier so the daily
		// rhythm lines up; only differences are stored.
		from := origin.Add(-400 * 24 * time.Hour)
		for t := now.Add(-b.span).Truncate(b.spacing); t.Before(now.Add(-time.Minute)); t = t.Add(b.spacing) {
			m := fakeMetricsAt(t, from, gpu, nil)
			pts = append(pts, Points(prev, &m, b.spacing.Seconds(), t.Unix())...)
			prev = &m
			if len(pts) >= 5000 {
				if err := store.Write(ctx, b.res, pts); err != nil {
					return fmt.Errorf("backfill compass: %w", err)
				}
				pts = pts[:0]
			}
		}
		if err := store.Write(ctx, b.res, pts); err != nil {
			return fmt.Errorf("backfill compass: %w", err)
		}
	}
	return nil
}
