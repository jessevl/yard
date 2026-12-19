// @file sampler.go
// @description Compass's history: while Compass runs, the watch loop reads its metrics every 30 s and stores the differences since the previous read as points in metrics.db under the scope "compass", beside the host's history, with the same rollups and retention (raw 48 h, 5-minute averages 30 days, hourly a year). CPU per process from CPU time, memory per process, the card, requests and errors per minute overall and per function, latency percentiles of the interval (from the difference of two histograms), tokens per second, queue depth. A Compass that restarted (counters went down) gives no rates for that round.
// Used by: lifecycle.go (the watch loop), fake.go (the example box's history).
package compass

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"yard/internal/metrics"
)

// Scope is the metrics.db scope of Compass's series.
const Scope = "compass"

// SampleEvery is how often the watch loop samples Compass (it ticks at this rate).
const SampleEvery = 30 * time.Second

// sampler keeps the previous read so each round stores what happened in between.
type sampler struct {
	mu   sync.Mutex
	prev *Metrics
	at   time.Time
}

// seriesKey turns a function name ("text/summary") into a series suffix ("text:summary"): metrics series allow no slash.
func seriesKey(fn string) string { return strings.ReplaceAll(fn, "/", ":") }

// restarted reports whether cur comes from another Compass process than prev (or one that started again).
func restarted(prev, cur *Metrics) bool {
	return prev == nil || !cur.Started.Equal(prev.Started) || cur.UptimeS < prev.UptimeS
}

// cpuPercent is a component's share of the whole machine between two reads; false when it restarted in between.
func cpuPercent(prev, cur Component, dt float64, cpus int) (float64, bool) {
	if !prev.Running || !cur.Running || prev.PID != cur.PID || cur.CPUSeconds < prev.CPUSeconds || dt <= 0 || cpus <= 0 {
		return 0, false
	}
	return (cur.CPUSeconds - prev.CPUSeconds) / dt / float64(cpus) * 100, true
}

// Points are the history points of one round: gauges from cur, rates and interval percentiles from cur - prev over
// dt seconds. prev may be nil (the first round, or after a restart: gauges only).
func Points(prev, cur *Metrics, dt float64, ts int64) []metrics.Point {
	var pts []metrics.Point
	add := func(series string, v float64) {
		pts = append(pts, metrics.Point{Scope: Scope, Series: series, TS: ts, Value: v})
	}
	fresh := restarted(prev, cur) || dt <= 0

	// Processes: memory always, CPU when the same process was read twice.
	var cpuTotal float64
	cpuKnown := false
	prevComp := map[string]Component{}
	if !fresh {
		for _, c := range prev.Components {
			prevComp[c.Name] = c
		}
	}
	var vram int64
	vramKnown := false
	for _, c := range cur.Components {
		add("mem."+c.Name, float64(c.RSS))
		if p, ok := prevComp[c.Name]; ok {
			if pct, ok := cpuPercent(p, c, dt, cur.CPUs); ok {
				add("cpu."+c.Name, pct)
				cpuTotal += pct
				cpuKnown = true
			}
		}
		if c.VRAM != nil {
			add("vram."+c.Name, float64(*c.VRAM))
			vram += *c.VRAM
			vramKnown = true
		}
	}
	if cpuKnown {
		add("cpu", cpuTotal)
	}
	add("mem", float64(cur.Memory.RSS))
	add("mem_weights", float64(cur.Memory.Weights))
	add("mem_working", float64(cur.Memory.Working))
	if cur.Memory.Container != nil {
		add("mem_container", float64(cur.Memory.Container.Memory))
	}

	// The card: the busiest reading of the cards, memory and power added up.
	if cur.GPU.Present && len(cur.GPU.Devices) > 0 {
		var util, temp, clock, power, limit float64
		var used, total int64
		var hasPower, hasLimit bool
		for _, d := range cur.GPU.Devices {
			util, temp, clock = max(util, val(d.Util)), max(temp, val(d.Temp)), max(clock, val(d.SMClock))
			if d.VRAMUsed != nil {
				used += *d.VRAMUsed
			}
			if d.VRAMTotal != nil {
				total += *d.VRAMTotal
			}
			if d.Power != nil {
				power, hasPower = power+*d.Power, true
			}
			if d.PowerLimit != nil {
				limit, hasLimit = limit+*d.PowerLimit, true
			}
		}
		add("gpu_util", util)
		add("gpu_temp", temp)
		add("gpu_clock", clock)
		add("gpu_vram", float64(used))
		add("gpu_vram_total", float64(total))
		if hasPower {
			add("gpu_power", power)
		}
		if hasLimit {
			add("gpu_power_limit", limit)
		}
	} else if vramKnown {
		add("gpu_vram", float64(vram))
	}

	// Queues: calls waiting and slots taken now.
	var qNow, qLater, busy int
	for _, q := range cur.Queues {
		qNow, qLater, busy = qNow+q.Now, qLater+q.Later, busy+q.Busy
	}
	add("queue_now", float64(qNow))
	add("queue_later", float64(qLater))
	add("busy", float64(busy))

	if fresh {
		return pts
	}
	// Rates and the interval's percentiles.
	perMin := 60 / dt
	var req, errs, rejected, cached, tokOut, compute float64
	var lat, first, wait []uint64
	merge := func(acc []uint64, d []uint64) []uint64 {
		if acc == nil {
			acc = make([]uint64, len(d))
		}
		for i := range d {
			if i < len(acc) {
				acc[i] += d[i]
			}
		}
		return acc
	}
	names := make([]string, 0, len(cur.Functions))
	for fn := range cur.Functions {
		names = append(names, fn)
	}
	sort.Strings(names)
	for _, fn := range names {
		c, p := cur.Functions[fn], prev.Functions[fn]
		if c.Requests < p.Requests {
			continue
		}
		key := seriesKey(fn)
		n := float64(c.Requests - p.Requests)
		add("req."+key, n*perMin)
		req += n
		errs += float64(sub(c.Errors, p.Errors))
		rejected += float64(sub(c.Rejected, p.Rejected))
		cached += float64(sub(c.Cached, p.Cached))
		tokOut += float64(sub(c.TokensOut, p.TokensOut))
		compute += max(c.ComputeS-p.ComputeS, 0)
		if d, ok := bucketDelta(p.Latency.Buckets, c.Latency.Buckets); ok {
			if v, ok := quantile(cur.BucketsMs, d, 0.5); ok {
				add("lat_p50."+key, v)
			}
			if v, ok := quantile(cur.BucketsMs, d, 0.95); ok {
				add("lat_p95."+key, v)
			}
			lat = merge(lat, d)
		}
		if d, ok := bucketDelta(p.FirstOutput.Buckets, c.FirstOutput.Buckets); ok {
			first = merge(first, d)
		}
		if d, ok := bucketDelta(p.Wait.Buckets, c.Wait.Buckets); ok {
			wait = merge(wait, d)
		}
	}
	add("req", req*perMin)
	add("err", errs*perMin)
	add("rejected", rejected*perMin)
	add("cached", cached*perMin)
	add("tok_out", tokOut/dt)
	add("compute", compute/dt)
	for _, q := range []struct {
		series string
		counts []uint64
		q      float64
	}{{"lat_p50", lat, 0.5}, {"lat_p95", lat, 0.95}, {"first_p50", first, 0.5}, {"first_p95", first, 0.95}, {"wait_p95", wait, 0.95}} {
		if v, ok := quantile(cur.BucketsMs, q.counts, q.q); ok {
			add(q.series, v)
		}
	}
	return pts
}

func val(p *float64) float64 {
	if p == nil {
		return 0
	}
	return *p
}

func sub(a, b uint64) uint64 {
	if a < b {
		return 0
	}
	return a - b
}

// sample reads Compass's metrics and stores the round's points. Called by the watch loop while Compass answers.
func (s *Service) sample(ctx context.Context, base string) {
	if s.opts.History == nil {
		return
	}
	admin, err := s.openAdmin()
	if err != nil {
		return
	}
	m, err := s.opts.API.Metrics(ctx, base, admin, nil)
	if err != nil {
		s.app.Logger().Debug("compass: metrics", "error", err)
		return
	}
	now := s.opts.Now()
	s.hist.mu.Lock()
	prev, at := s.hist.prev, s.hist.at
	s.hist.prev, s.hist.at = &m, now
	s.hist.mu.Unlock()
	dt := now.Sub(at).Seconds()
	if prev != nil && dt > 3*SampleEvery.Seconds() {
		prev = nil // a gap (Compass was down): no rates over it
	}
	if err := s.opts.History.Write(ctx, metrics.ResRaw, Points(prev, &m, dt, now.Unix())); err != nil {
		s.app.Logger().Warn("compass: store metrics", "error", err)
	}
}
