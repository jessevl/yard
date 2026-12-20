// @file metrics.go
// @description Compass's admin metrics as Yard reads them (GET /v1/metrics, contract: compass docs/api.md, "Metrics and usage"): its processes' CPU time and memory, the card from nvidia-smi, counters and latency histograms per function, app and priority, the queues, each model's state and download, and its disk. Decoded as Compass writes them (snake_case); insight.go turns them into Yard's own answer and sampler.go into history points.
// Used by: client.go (the API), insight.go, sampler.go, fake.go.
package compass

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Hist is one latency histogram in milliseconds; Buckets (totals only) are counts per bucket of Metrics.BucketsMs
// plus one above the last bound.
type Hist struct {
	Count   uint64   `json:"count"`
	SumMs   float64  `json:"sum_ms"`
	MeanMs  float64  `json:"mean_ms"`
	P50     float64  `json:"p50_ms"`
	P95     float64  `json:"p95_ms"`
	P99     float64  `json:"p99_ms"`
	Buckets []uint64 `json:"buckets,omitempty"`
}

// Counts are one function's, app's or priority's counters.
type Counts struct {
	Requests    uint64  `json:"requests"`
	OK          uint64  `json:"ok"`
	Errors      uint64  `json:"errors"`
	Cancelled   uint64  `json:"cancelled"`
	Rejected    uint64  `json:"rejected"`
	Cached      uint64  `json:"cached"`
	Preempted   uint64  `json:"preempted"`
	Items       uint64  `json:"items"`
	TokensIn    uint64  `json:"tokens_in"`
	TokensOut   uint64  `json:"tokens_out"`
	ComputeS    float64 `json:"compute_s"`
	GenS        float64 `json:"gen_s"`
	TokensPerS  float64 `json:"tokens_per_s"`
	InFlight    int     `json:"in_flight,omitempty"`
	Latency     Hist    `json:"latency"`
	Wait        Hist    `json:"queue_wait"`
	FirstOutput Hist    `json:"first_output"`
}

// Component is one of Compass's processes.
type Component struct {
	Name       string   `json:"name"`
	Role       string   `json:"role"`
	Models     []string `json:"models"`
	Running    bool     `json:"running"`
	Ready      bool     `json:"ready"`
	Asleep     bool     `json:"asleep"` // not running, and started when it is needed
	UptimeS    int64    `json:"uptime_s"`
	Restarts   int      `json:"restarts"`
	PID        int      `json:"pid"`
	CPUSeconds float64  `json:"cpu_seconds"`
	Threads    int      `json:"threads"`
	RSS        int64    `json:"rss"`
	RSSAnon    int64    `json:"rss_anon"`
	RSSFile    int64    `json:"rss_file"`
	Weights    int64    `json:"weights"`
	Working    int64    `json:"working"`
	VRAM       *int64   `json:"vram"`
}

// GPUDevice is one card as nvidia-smi reports it inside Compass; readings a card does not give are nil.
type GPUDevice struct {
	Index      int      `json:"index"`
	Name       string   `json:"name"`
	Driver     string   `json:"driver"`
	Util       *float64 `json:"util"`
	MemUtil    *float64 `json:"mem_util"`
	VRAMUsed   *int64   `json:"vram_used"`
	VRAMTotal  *int64   `json:"vram_total"`
	Power      *float64 `json:"power"`
	PowerLimit *float64 `json:"power_limit"`
	Temp       *float64 `json:"temp"`
	SMClock    *float64 `json:"sm_clock"`
	MemClock   *float64 `json:"mem_clock"`
	MaxSMClock *float64 `json:"max_sm_clock"`
	Fan        *float64 `json:"fan"`
	PState     string   `json:"pstate"`
}

// Queue is one model's slots at the moment of the read.
type Queue struct {
	Slots int                       `json:"slots"`
	Busy  int                       `json:"busy"`
	Now   int                       `json:"now"`
	Later int                       `json:"later"`
	Apps  map[string]map[string]int `json:"apps"`
}

// Transfer is a download or check in progress.
type Transfer struct {
	Stage string  `json:"stage"`
	Bytes int64   `json:"bytes"`
	Total int64   `json:"total"`
	Speed float64 `json:"speed"`
	ETA   float64 `json:"eta_s"`
}

// Model is one model's state and place.
type Model struct {
	ID        string     `json:"id"`
	Title     string     `json:"title"`
	Component string     `json:"component"`
	State     string     `json:"state"`
	Size      int64      `json:"size"`
	OnDisk    int64      `json:"on_disk"`
	Location  string     `json:"location"`
	Memory    int64      `json:"memory"`
	Transfer  *Transfer  `json:"transfer,omitempty"`
	Error     string     `json:"error,omitempty"`
	ErrorAt   *time.Time `json:"error_at,omitempty"`
	Attempts  int        `json:"failed_attempts,omitempty"`
	ReadyAt   *time.Time `json:"ready_at,omitempty"`
}

// Disk is Compass's /data volume and what Compass keeps on it.
type Disk struct {
	Size         int64 `json:"size"`
	Free         int64 `json:"free"`
	Models       int64 `json:"models"`
	ModelsShared int64 `json:"models_shared"`
	Cache        int64 `json:"cache"`
	Audio        int64 `json:"audio"`
	Usage        int64 `json:"usage"`
	Tokens       int64 `json:"tokens"`
}

// Window is the usage of the last hour, day or week.
type Window struct {
	Functions map[string]Counts `json:"functions"`
	Apps      map[string]Counts `json:"apps"`
}

// Metrics is GET /v1/metrics.
type Metrics struct {
	Version    string         `json:"version"`
	Time       time.Time      `json:"time"`
	Started    time.Time      `json:"started"`
	UptimeS    int64          `json:"uptime_s"`
	Device     string         `json:"device"`
	CPUs       int            `json:"cpus"`
	Ready      bool           `json:"ready"`
	Config     map[string]any `json:"config"`
	Components []Component    `json:"components"`
	Memory     struct {
		RSS       int64 `json:"rss"`
		Weights   int64 `json:"weights"`
		Working   int64 `json:"working"`
		Container *struct {
			Memory int64 `json:"memory"`
			Limit  int64 `json:"limit"`
			Anon   int64 `json:"anon"`
			File   int64 `json:"file"`
		} `json:"container,omitempty"`
	} `json:"memory"`
	GPU struct {
		Present bool        `json:"present"`
		Devices []GPUDevice `json:"devices"`
		Error   string      `json:"error,omitempty"`
	} `json:"gpu"`
	BucketsMs  []float64         `json:"buckets_ms"`
	Functions  map[string]Counts `json:"functions"`
	Apps       map[string]Counts `json:"apps"`
	Priorities map[string]Counts `json:"priorities"`
	Queues     map[string]Queue  `json:"queues"`
	NowActive  bool              `json:"now_active"`
	Models     []Model           `json:"models"`
	Disk       Disk              `json:"disk"`
	Windows    map[string]Window `json:"windows,omitempty"`
}

// Metrics implements API.
func (c *HTTPClient) Metrics(ctx context.Context, base, admin string, windows []string) (Metrics, error) {
	u := base + "/v1/metrics"
	if len(windows) > 0 {
		u += "?windows=" + url.QueryEscape(strings.Join(windows, ","))
	}
	var out Metrics
	return out, c.call(ctx, http.MethodGet, u, admin, &out)
}

// quantile estimates the q-quantile of bucket counts laid out as bounds plus one bucket above, as Compass does.
func quantile(bounds []float64, counts []uint64, q float64) (float64, bool) {
	var n uint64
	for _, c := range counts {
		n += c
	}
	if n == 0 || len(bounds) == 0 {
		return 0, false
	}
	rank := q * float64(n)
	var seen float64
	for i, c := range counts {
		if c == 0 {
			continue
		}
		if seen+float64(c) >= rank {
			if i >= len(bounds) {
				return bounds[len(bounds)-1], true
			}
			lo := 0.0
			if i > 0 {
				lo = bounds[i-1]
			}
			return lo + (bounds[i]-lo)*min(max((rank-seen)/float64(c), 0), 1), true
		}
		seen += float64(c)
	}
	return bounds[len(bounds)-1], true
}

// bucketDelta is cur - prev per bucket; ok is false when a count went down (Compass restarted) or the shapes differ.
func bucketDelta(prev, cur []uint64) ([]uint64, bool) {
	if len(prev) != len(cur) {
		return nil, false
	}
	out := make([]uint64, len(cur))
	for i := range cur {
		if cur[i] < prev[i] {
			return nil, false
		}
		out[i] = cur[i] - prev[i]
	}
	return out, true
}
