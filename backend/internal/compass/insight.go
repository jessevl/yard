// @file insight.go
// @description Host › Compass's insight (docs/api/compass.md): GET /api/yard/compass/insight reads Compass's metrics now and answers in Yard's words: its processes with their CPU share since the page last asked, memory split into model weights and working memory, the card, a table per function and per app over the last hour, day, week or since Compass started (requests, outcomes, cache hits, latency and first-output percentiles, tokens, compute share), the queues, each model's state, size and download, the disk split and the update; GET /api/yard/compass/history serves the sampled history (sampler.go) like the host's.
// Used by: api.go.
package compass

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/auth"
	"yard/internal/metrics"
	"yard/internal/updates"
)

// InsightComponent is one of Compass's processes.
type InsightComponent struct {
	Name     string   `json:"name"`
	Role     string   `json:"role"`
	Models   []string `json:"models"`
	Running  bool     `json:"running"`
	Ready    bool     `json:"ready"`
	Asleep   bool     `json:"asleep"` // not running, and started when it is needed
	Restarts int      `json:"restarts"`
	Uptime   int64    `json:"uptime"`
	// CPU is its share of the whole machine since the previous read (page or sampler); nil when not known yet.
	CPU     *float64 `json:"cpu"`
	Threads int      `json:"threads"`
	RSS     int64    `json:"rss"`
	Weights int64    `json:"weights"`
	Working int64    `json:"working"`
	VRAM    *int64   `json:"vram"`
}

// InsightRow is one function's or app's line: counts, rates and percentiles in milliseconds (nil when nothing was measured).
type InsightRow struct {
	Name            string   `json:"name"`
	Label           string   `json:"label,omitempty"` // an app's name
	Requests        uint64   `json:"requests"`
	OK              uint64   `json:"ok"`
	Errors          uint64   `json:"errors"`
	Cancelled       uint64   `json:"cancelled"`
	Rejected        uint64   `json:"rejected"`
	Cached          uint64   `json:"cached"`
	CacheHitRate    float64  `json:"cacheHitRate"`
	Items           uint64   `json:"items"`
	TokensIn        uint64   `json:"tokensIn"`
	TokensOut       uint64   `json:"tokensOut"`
	TokensPerSecond float64  `json:"tokensPerSecond"`
	ComputeSeconds  float64  `json:"computeSeconds"`
	ComputeShare    float64  `json:"computeShare"` // of all functions' compute in the same window, 0..1
	P50             *float64 `json:"p50"`
	P95             *float64 `json:"p95"`
	P99             *float64 `json:"p99"`
	FirstP50        *float64 `json:"firstP50"`
	FirstP95        *float64 `json:"firstP95"`
	WaitP95         *float64 `json:"waitP95"`
	InFlight        int      `json:"inFlight"`
}

// InsightGPU is the card as Compass sees it.
type InsightGPU struct {
	Present bool        `json:"present"`
	Error   string      `json:"error,omitempty"`
	Devices []GPUDevice `json:"devices"`
}

// InsightQueue is one model's queue now.
type InsightQueue struct {
	Name  string `json:"name"`
	Slots int    `json:"slots"`
	Busy  int    `json:"busy"`
	Now   int    `json:"now"`
	Later int    `json:"later"`
}

// InsightUpdate is the version in use and the newest release the last check found.
type InsightUpdate struct {
	Current string `json:"current"`
	Latest  string `json:"latest,omitempty"`
	// CheckedAt is when the registry last answered.
	CheckedAt *time.Time `json:"checkedAt,omitempty"`
	// Problem says why the last check failed, in plain words, until one works.
	Problem string `json:"problem,omitempty"`
	// Notes is where to read what changed: the releases page of Compass's repository (of the newer release when there is one).
	Notes string `json:"notes,omitempty"`
	// Local is true for an image built on this box (YARD_COMPASS_IMAGE): never checked for updates.
	Local bool `json:"local"`
}

// Insight is the answer of GET /api/yard/compass/insight.
type Insight struct {
	// Available is false while Compass is off or does not answer; then only Update is filled.
	Available  bool               `json:"available"`
	Time       time.Time          `json:"time"`
	Version    string             `json:"version,omitempty"`
	Device     string             `json:"device,omitempty"`
	CPUs       int                `json:"cpus,omitempty"`
	Uptime     int64              `json:"uptime,omitempty"`
	Started    *time.Time         `json:"started,omitempty"`
	Ready      bool               `json:"ready"`
	Config     map[string]any     `json:"config,omitempty"`
	CPU        *float64           `json:"cpu"`
	Components []InsightComponent `json:"components"`
	Memory     struct {
		RSS     int64 `json:"rss"`
		Weights int64 `json:"weights"`
		Working int64 `json:"working"`
		// Container is the container's own count, page cache included; 0 when Compass cannot read it.
		Container int64 `json:"container"`
		Limit     int64 `json:"limit"`
	} `json:"memory"`
	GPU        InsightGPU     `json:"gpu"`
	Window     string         `json:"window"`
	Totals     InsightRow     `json:"totals"`
	Functions  []InsightRow   `json:"functions"`
	Apps       []InsightRow   `json:"apps"`
	Priorities []InsightRow   `json:"priorities"`
	Queues     []InsightQueue `json:"queues"`
	NowActive  bool           `json:"nowActive"`
	Models     []Model        `json:"models"`
	Disk       Disk           `json:"disk"`
	Update     InsightUpdate  `json:"update"`
}

// Windows the insight answers for; "start" is since Compass started.
var insightWindows = []string{"1h", "24h", "7d", "start"}

func ptr(v float64, ok bool) *float64 {
	if !ok {
		return nil
	}
	return &v
}

func p(h Hist, v float64) *float64 { return ptr(v, h.Count > 0) }

// row turns counters into a line; total is all functions' compute in the window, for the share.
func row(name string, c Counts, total float64) InsightRow {
	r := InsightRow{Name: name, Requests: c.Requests, OK: c.OK, Errors: c.Errors, Cancelled: c.Cancelled, Rejected: c.Rejected,
		Cached: c.Cached, Items: c.Items, TokensIn: c.TokensIn, TokensOut: c.TokensOut, TokensPerSecond: c.TokensPerS,
		ComputeSeconds: c.ComputeS, InFlight: c.InFlight,
		P50: p(c.Latency, c.Latency.P50), P95: p(c.Latency, c.Latency.P95), P99: p(c.Latency, c.Latency.P99),
		FirstP50: p(c.FirstOutput, c.FirstOutput.P50), FirstP95: p(c.FirstOutput, c.FirstOutput.P95), WaitP95: p(c.Wait, c.Wait.P95)}
	if c.Requests > 0 {
		r.CacheHitRate = float64(c.Cached) / float64(c.Requests)
	}
	if total > 0 {
		r.ComputeShare = c.ComputeS / total
	}
	return r
}

// merged adds counters up; percentiles come from merged buckets when every part has them, else the largest part's.
func merged(bounds []float64, cs map[string]Counts) Counts {
	var t Counts
	var lat, first, wait []uint64
	sumB := func(acc, b []uint64) []uint64 {
		if acc == nil {
			acc = make([]uint64, len(b))
		}
		if len(acc) != len(b) {
			return acc
		}
		for i := range b {
			acc[i] += b[i]
		}
		return acc
	}
	var biggest Counts
	for _, c := range cs {
		t.Requests, t.OK, t.Errors, t.Cancelled, t.Rejected = t.Requests+c.Requests, t.OK+c.OK, t.Errors+c.Errors, t.Cancelled+c.Cancelled, t.Rejected+c.Rejected
		t.Cached, t.Items, t.TokensIn, t.TokensOut = t.Cached+c.Cached, t.Items+c.Items, t.TokensIn+c.TokensIn, t.TokensOut+c.TokensOut
		t.ComputeS, t.GenS, t.InFlight = t.ComputeS+c.ComputeS, t.GenS+c.GenS, t.InFlight+c.InFlight
		t.Latency.Count, t.FirstOutput.Count, t.Wait.Count = t.Latency.Count+c.Latency.Count, t.FirstOutput.Count+c.FirstOutput.Count, t.Wait.Count+c.Wait.Count
		lat, first, wait = sumB(lat, c.Latency.Buckets), sumB(first, c.FirstOutput.Buckets), sumB(wait, c.Wait.Buckets)
		if c.Requests > biggest.Requests {
			biggest = c
		}
	}
	if t.GenS > 0 {
		t.TokensPerS = float64(t.TokensOut) / t.GenS
	}
	fill := func(h *Hist, b []uint64, fallback Hist) {
		if v, ok := quantile(bounds, b, 0.5); ok {
			h.P50 = v
			h.P95, _ = quantile(bounds, b, 0.95)
			h.P99, _ = quantile(bounds, b, 0.99)
			return
		}
		h.P50, h.P95, h.P99 = fallback.P50, fallback.P95, fallback.P99
	}
	fill(&t.Latency, lat, biggest.Latency)
	fill(&t.FirstOutput, first, biggest.FirstOutput)
	fill(&t.Wait, wait, biggest.Wait)
	return t
}

// rows sorts lines by compute share, then requests, then name.
func rows(cs map[string]Counts, total float64, label func(string) string) []InsightRow {
	out := make([]InsightRow, 0, len(cs))
	for name, c := range cs {
		r := row(name, c, total)
		if label != nil {
			r.Label = label(name)
		}
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.ComputeSeconds != b.ComputeSeconds {
			return a.ComputeSeconds > b.ComputeSeconds
		}
		if a.Requests != b.Requests {
			return a.Requests > b.Requests
		}
		return a.Name < b.Name
	})
	return out
}

// update is the version in use, the newest release found and where to read about it.
func (s *Service) update() InsightUpdate {
	st := s.load()
	u := InsightUpdate{Current: s.tag(st)}
	if s.opts.Image != "" {
		u.Current, u.Local = s.opts.Image, true
		return u
	}
	u.Latest = s.offer(st)
	if st.On {
		u.Problem, _ = s.checkFailed()
	}
	if !st.CheckedAt.IsZero() {
		t := st.CheckedAt
		u.CheckedAt = &t
	}
	if ref, err := updates.ParseRef(Repo + ":" + u.Current); err == nil {
		u.Notes = updates.NotesURL(nil, ref)
		if u.Latest != "" && strings.HasSuffix(u.Notes, "/releases") {
			u.Notes += "/tag/v" + strings.TrimSuffix(u.Latest, "-cuda")
		}
	}
	return u
}

// Insight reads Compass now; window is one of insightWindows.
func (s *Service) Insight(ctx context.Context, window string) Insight {
	out := Insight{Time: s.opts.Now().UTC(), Window: window, Components: []InsightComponent{}, Functions: []InsightRow{}, Apps: []InsightRow{},
		Priorities: []InsightRow{}, Queues: []InsightQueue{}, Models: []Model{}, GPU: InsightGPU{Devices: []GPUDevice{}}, Update: s.update()}
	if !s.load().On {
		return out
	}
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	base, err := s.base(cctx)
	if err != nil {
		return out
	}
	admin, err := s.openAdmin()
	if err != nil {
		return out
	}
	var ws []string
	if window != "start" {
		ws = []string{window}
	}
	m, err := s.opts.API.Metrics(cctx, base, admin, ws)
	if err != nil {
		return out
	}
	now := s.opts.Now()
	// CPU since the page's previous read, or the sampler's when the page has none recent enough.
	s.live.mu.Lock()
	prev, at := s.live.prev, s.live.at
	if prev == nil || now.Sub(at) > 2*time.Minute {
		s.hist.mu.Lock()
		prev, at = s.hist.prev, s.hist.at
		s.hist.mu.Unlock()
	}
	if now.Sub(s.live.at) >= 2*time.Second {
		s.live.prev, s.live.at = &m, now
	}
	s.live.mu.Unlock()
	dt := now.Sub(at).Seconds()
	if prev != nil && (restarted(prev, &m) || dt < 1) {
		prev = nil
	}

	out.Available, out.Version, out.Device, out.CPUs, out.Uptime, out.Ready, out.Config = true, m.Version, m.Device, m.CPUs, m.UptimeS, m.Ready, m.Config
	if !m.Started.IsZero() {
		st := m.Started
		out.Started = &st
	}
	prevComp := map[string]Component{}
	if prev != nil {
		for _, c := range prev.Components {
			prevComp[c.Name] = c
		}
	}
	var cpuTotal float64
	cpuKnown := prev != nil
	for _, c := range m.Components {
		ic := InsightComponent{Name: c.Name, Role: c.Role, Models: c.Models, Running: c.Running, Ready: c.Ready, Asleep: c.Asleep, Restarts: c.Restarts,
			Uptime: c.UptimeS, Threads: c.Threads, RSS: c.RSS, Weights: c.Weights, Working: c.Working, VRAM: c.VRAM}
		if pc, ok := prevComp[c.Name]; ok {
			if v, ok := cpuPercent(pc, c, dt, m.CPUs); ok {
				ic.CPU = &v
				cpuTotal += v
			}
		}
		out.Components = append(out.Components, ic)
	}
	if cpuKnown {
		out.CPU = &cpuTotal
	}
	out.Memory.RSS, out.Memory.Weights, out.Memory.Working = m.Memory.RSS, m.Memory.Weights, m.Memory.Working
	if m.Memory.Container != nil {
		out.Memory.Container, out.Memory.Limit = m.Memory.Container.Memory, m.Memory.Container.Limit
	}
	out.GPU = InsightGPU{Present: m.GPU.Present, Error: m.GPU.Error, Devices: m.GPU.Devices}
	if out.GPU.Devices == nil {
		out.GPU.Devices = []GPUDevice{}
	}

	fns, apps := m.Functions, m.Apps
	if w, ok := m.Windows[window]; ok && window != "start" {
		fns, apps = w.Functions, w.Apps
	}
	total := merged(m.BucketsMs, fns)
	out.Totals = row("all", total, total.ComputeS)
	out.Functions = rows(fns, total.ComputeS, nil)
	names := map[string]string{AdminName: "Yard"}
	if s.suite != nil {
		for _, a := range s.suite.CompassApps() {
			names[a.ID] = a.Name
		}
	}
	out.Apps = rows(apps, total.ComputeS, func(id string) string {
		if n, ok := names[id]; ok {
			return n
		}
		if id == "" {
			return id
		}
		return strings.ToUpper(id[:1]) + id[1:]
	})
	if window == "start" {
		out.Priorities = rows(m.Priorities, total.ComputeS, nil)
	}
	for _, name := range []string{"chat", "embed", "image", "voice"} {
		if q, ok := m.Queues[name]; ok {
			out.Queues = append(out.Queues, InsightQueue{Name: name, Slots: q.Slots, Busy: q.Busy, Now: q.Now, Later: q.Later})
		}
	}
	out.NowActive = m.NowActive
	if m.Models != nil {
		out.Models = m.Models
	}
	out.Disk = m.Disk
	return out
}

func (s *Service) insightHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	w := e.Request.URL.Query().Get("window")
	if w == "" {
		w = "24h"
	}
	ok := false
	for _, x := range insightWindows {
		ok = ok || x == w
	}
	if !ok {
		return e.BadRequestError("window must be one of 1h, 24h, 7d or start.", nil)
	}
	return e.JSON(http.StatusOK, s.Insight(e.Request.Context(), w))
}

// defaultSeries are the history's series when the page asks for none.
var defaultSeries = []string{"cpu", "mem"}

func (s *Service) historyHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	if s.opts.History == nil {
		return e.Error(http.StatusServiceUnavailable, "Yard keeps no metrics history here.", nil)
	}
	return metrics.ServeHistory(e, s.opts.History, []string{Scope}, defaultSeries, s.opts.Now())
}
