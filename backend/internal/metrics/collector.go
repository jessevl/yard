// @file collector.go
// @description The metrics collector: samples the host every 10 s and running containers every 30 s, keeps the latest in memory, stores them in metrics.db and broadcasts them on metrics/host and metrics/apps.
// Used by: internal/server (wiring); internal/alerts and the overview, apps and disks packages read the latest values through Latest, Filesystems, ContainerLatest and OnHostSample.
package metrics

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/routine"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/subscriptions"

	"yard/internal/auth"
	"yard/internal/disks"
	"yard/internal/docker"
	"yard/internal/sysbus"
)

// Realtime topics.
const (
	TopicHost = "metrics/host"
	TopicApps = "metrics/apps"
)

// Options configure a Collector.
type Options struct {
	// DataRoot holds metrics.db: /srv/yard in production. Empty means the parent of app.DataDir(), as for jobs.
	DataRoot string
	Source   Source
	Docker   docker.Engine
	// Bus names the host and its OS for the summary; nil leaves them empty.
	Bus sysbus.Bus
	// Devices lists block devices for joining filesystems to their disks; nil skips the join.
	Devices func(ctx context.Context) ([]disks.Device, error)
	// Graphics is the graphics card's newest reading; nil without one. It must answer at once.
	Graphics func() *GraphicsUse
	// Fake marks the example box: the summary says so, and an empty store is filled with a year of history.
	Fake bool
	// HostEvery and ContainerEvery default to 10 s and 30 s: how often samples are stored.
	HostEvery, ContainerEvery time.Duration
	// LiveEvery (default 2 s) is how often the host tiles update while an admin watches metrics/host. Live samples are
	// only broadcast, never stored, and taken only while someone is subscribed, so an idle box pays nothing.
	LiveEvery time.Duration
	Now       func() time.Time
}

// Collector samples, stores and serves the box's metrics.
type Collector struct {
	app   core.App
	opts  Options
	store *Store

	mu         sync.RWMutex
	latest     HostSample
	fs         []FSUsage
	containers map[string]ContainerSample // by full ID
	appsMem    uint64
	prev       map[string]netCounter
	livePrev   map[string]liveCounter // each running container's newest raw counters, the start of the next live window
	subs       []func(HostSample)

	poke   chan struct{} // container events ask the container loop for a live reading
	devMu  sync.Mutex
	devAt  time.Time
	devs   []disks.Device
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

type netCounter struct {
	at     time.Time
	rx, tx uint64
}

// minLiveWindow is the shortest span a live container reading measures rates over; events can poke twice in a row.
const minLiveWindow = time.Second

// liveCounter is a container's raw CPU and network counters at one reading; a one-shot stats call has no previous
// CPU sample, so the live reading computes CPU against this.
type liveCounter struct {
	at     time.Time
	cpu    docker.CPUStats
	rx, tx uint64
}

// rollupJob is the PocketBase cron job's ID.
const rollupJob = "yardMetricsRollup"

// New opens metrics.db. Start begins sampling.
func New(app core.App, opts Options) (*Collector, error) {
	if opts.Source == nil {
		return nil, fmt.Errorf("metrics: no source")
	}
	if opts.HostEvery <= 0 {
		opts.HostEvery = 10 * time.Second
	}
	if opts.ContainerEvery <= 0 {
		opts.ContainerEvery = 30 * time.Second
	}
	if opts.LiveEvery <= 0 {
		opts.LiveEvery = 2 * time.Second
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	root := opts.DataRoot
	if root == "" {
		root = filepath.Dir(app.DataDir())
	}
	store, err := OpenStore(filepath.Join(root, "metrics.db"))
	if err != nil {
		return nil, fmt.Errorf("metrics: %w", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Collector{
		app: app, opts: opts, store: store, ctx: ctx, cancel: cancel,
		containers: map[string]ContainerSample{}, prev: map[string]netCounter{}, poke: make(chan struct{}, 1),
	}, nil
}

// Store is the collector's metrics.db.
func (c *Collector) Store() *Store { return c.store }

// Start samples containers first (the host's memory split needs their total), then runs both loops and registers
// the rollup on PocketBase's cron.
func (c *Collector) Start() {
	c.app.Cron().MustAdd(rollupJob, "*/5 * * * *", func() {
		if err := c.store.Rollup(c.ctx, c.opts.Now()); err != nil && c.ctx.Err() == nil {
			c.app.Logger().Error("metrics rollup", "error", err)
		}
	})
	ready := make(chan struct{})
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		c.logErr("container metrics", c.sampleContainers(c.ctx))
		first := c.opts.Now()
		close(ready)
		if c.opts.Fake {
			c.logErr("example history", c.backfill(c.ctx))
		}
		c.tickLoop("container metrics", c.opts.ContainerEvery, TopicApps, first, c.poke, c.sampleContainers, c.sampleContainersLive)
	}()
	if c.opts.Docker != nil {
		c.wg.Add(1)
		go func() { defer c.wg.Done(); c.watchEvents() }()
	}
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		// A slow engine must not hold the host tiles back for long.
		select {
		case <-ready:
		case <-time.After(5 * time.Second):
		case <-c.ctx.Done():
			return
		}
		c.tickLoop("host metrics", c.opts.HostEvery, TopicHost, time.Time{}, nil, c.sampleHost, c.sampleLive)
	}()
}

// tickLoop ticks every LiveEvery: a stored sample when one is due, otherwise a live one if an admin watches topic.
// lastStored is when the caller last stored one (zero: store on the first tick).
//
// poke (nil for none) asks for a live reading now, outside the tick: a container event must show within 2 s, and
// waiting for the next tick can cost nearly a whole period on top of the reading itself.
func (c *Collector) tickLoop(what string, stored time.Duration, topic string, lastStored time.Time, poke <-chan struct{}, store, live func(context.Context) error) {
	every := min(c.opts.LiveEvery, stored)
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		now := c.opts.Now()
		switch hostTick(now, lastStored, stored, every, c.watched(topic)) {
		case tickStore:
			lastStored = now
			c.logErr(what, store(c.ctx))
		case tickLive:
			c.logErr("live "+what, live(c.ctx))
		}
		select {
		case <-c.ctx.Done():
			return
		case <-t.C:
		case <-poke:
			if c.watched(topic) {
				c.logErr("live "+what, live(c.ctx))
			}
		}
	}
}

// containerEvents are the engine events that change which containers run or how healthy they are.
var containerEvents = []string{"start", "die", "destroy", "health_status"}

// watchEvents pokes the container loop on each container event until the collector closes, reconnecting with a
// growing pause when the stream breaks.
func (c *Collector) watchEvents() {
	backoff := time.Second
	for {
		err := c.opts.Docker.Events(c.ctx, docker.EventFilter{Types: []string{"container"}, Actions: containerEvents}, func(e docker.Event) error {
			backoff = time.Second
			select {
			case c.poke <- struct{}{}:
			default: // one is already waiting: it covers this event too
			}
			return nil
		})
		if c.ctx.Err() != nil {
			return
		}
		c.logErr("Docker events", err)
		select {
		case <-c.ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, time.Minute)
	}
}

type tick int

const (
	tickNone tick = iota
	tickLive
	tickStore
)

// hostTick decides what one tick does. A stored sample is due once a stored period has passed, less half a tick so
// ticker jitter never skips one.
func hostTick(now, lastStored time.Time, stored, live time.Duration, watched bool) tick {
	switch {
	case lastStored.IsZero() || now.Sub(lastStored) >= stored-live/2:
		return tickStore
	case watched:
		return tickLive
	}
	return tickNone
}

// sampleLive reads and broadcasts a host sample without storing it. Sensors and the memory split carry over from
// the last stored sample; alert rules keep evaluating on stored samples only.
func (c *Collector) sampleLive(ctx context.Context) error {
	h, err := c.opts.Source.HostLive(ctx, c.opts.Now())
	if err != nil {
		return err
	}
	c.mu.Lock()
	h.Mem = h.Mem.withApps(c.appsMem)
	h.Temp, h.Temps, h.Fans, h.Graphics = c.latest.Temp, c.latest.Temps, c.latest.Fans, c.latest.Graphics
	c.latest = h
	c.mu.Unlock()
	c.broadcast(TopicHost, h)
	return nil
}

// watched reports whether a signed-in admin is subscribed to topic.
func (c *Collector) watched(topic string) bool {
	for _, client := range c.app.SubscriptionsBroker().Clients() {
		if client.HasSubscription(topic) && isAdmin(client) {
			return true
		}
	}
	return false
}

func (c *Collector) logErr(what string, err error) {
	if err != nil && c.ctx.Err() == nil {
		c.app.Logger().Warn("Could not read "+what, "error", err)
	}
}

// Close stops sampling and closes metrics.db.
func (c *Collector) Close() error {
	c.app.Cron().Remove(rollupJob)
	c.cancel()
	c.wg.Wait()
	return c.store.Close()
}

// Latest is the newest host sample; its Time is zero before the first one.
func (c *Collector) Latest() HostSample {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.latest
}

// Filesystems is the newest filesystem usage, joined with the disks they live on where lsblk could tell.
func (c *Collector) Filesystems() []FSUsage {
	c.mu.RLock()
	out := append([]FSUsage(nil), c.fs...)
	c.mu.RUnlock()
	return c.joinDisks(c.ctx, out)
}

// ContainerLatest is a running container's newest sample, by full or short ID.
func (c *Collector) ContainerLatest(id string) (ContainerSample, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if s, ok := c.containers[id]; ok {
		return s, true
	}
	for full, s := range c.containers {
		if len(id) >= 12 && len(full) >= len(id) && full[:len(id)] == id {
			return s, true
		}
	}
	return ContainerSample{}, false
}

// ContainersLatest is every running container's newest sample, by name.
func (c *Collector) ContainersLatest() []ContainerSample {
	c.mu.RLock()
	out := make([]ContainerSample, 0, len(c.containers))
	for _, s := range c.containers {
		out = append(out, s)
	}
	c.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// OnHostSample calls fn with every new host sample, after it is stored (alerts evaluate here). fn runs on the
// sampling goroutine, so it must return quickly.
func (c *Collector) OnHostSample(fn func(HostSample)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.subs = append(c.subs, fn)
}

// sampleHost takes, stores and announces one host sample.
func (c *Collector) sampleHost(ctx context.Context) error {
	now := c.opts.Now()
	h, err := c.opts.Source.Host(ctx, now)
	if err != nil {
		return err
	}
	if c.opts.Graphics != nil {
		h.Graphics = c.opts.Graphics()
	}
	fs, fsErr := c.opts.Source.Filesystems(ctx)
	c.mu.Lock()
	h.Mem = h.Mem.withApps(c.appsMem)
	if fsErr == nil {
		c.fs = fs
	}
	fs = c.fs
	c.latest = h
	subs := make([]func(HostSample), len(c.subs))
	copy(subs, c.subs)
	c.mu.Unlock()

	if err := c.store.Write(ctx, ResRaw, hostPoints(h, fs)); err != nil {
		return err
	}
	for _, fn := range subs {
		fn(h)
	}
	c.broadcast(TopicHost, h)
	if fsErr != nil {
		return fmt.Errorf("filesystems: %w", fsErr)
	}
	return nil
}

// hostPoints are the series one host sample stores. The aggregate names are what the API's series parameter takes;
// per-device series carry the device after a dot.
func hostPoints(h HostSample, fs []FSUsage) []Point {
	ts := h.Time.Unix()
	var pts []Point
	add := func(series string, v float64) { pts = append(pts, Point{HostScope, series, ts, v}) }
	add("cpu", h.CPU)
	if h.Temp != nil {
		add("temp", *h.Temp)
	}
	add("load1", h.Load.One)
	add("load5", h.Load.Five)
	add("load15", h.Load.Fifteen)
	add("mem_total", float64(h.Mem.Total))
	add("mem_used", float64(h.Mem.Used))
	add("mem_apps", float64(h.Mem.Apps))
	add("mem_system", float64(h.Mem.System))
	add("mem_cache", float64(h.Mem.Cache))
	if h.MemPSI != nil {
		add("mem_psi", h.MemPSI.Some.Avg10)
	}
	add("net_rx", h.Net.Rx)
	add("net_tx", h.Net.Tx)
	var rd, wr float64
	for _, d := range h.Disks {
		rd, wr = rd+d.Read, wr+d.Write
		add("disk_read."+d.Name, d.Read)
		add("disk_write."+d.Name, d.Write)
	}
	add("disk_read", rd)
	add("disk_write", wr)
	for i, v := range h.Cores {
		add("core."+strconv.Itoa(i), v)
	}
	for _, n := range h.Interfaces {
		add("net_rx."+n.Name, n.Rx)
		add("net_tx."+n.Name, n.Tx)
	}
	if g := h.Graphics; g != nil {
		for _, v := range []struct {
			series string
			value  *float64
		}{{"gpu_use", g.Use}, {"gpu_mem", g.MemUsed}, {"gpu_temp", g.Temp}, {"gpu_power", g.Power}} {
			if v.value != nil {
				add(v.series, *v.value)
			}
		}
	}
	if len(fs) > 0 {
		t := totals(fs)
		add("storage_used", float64(t.Used))
		add("storage_size", float64(t.Size))
	}
	return pts
}

// sampleContainers reads stats of every running container, a few at a time: each stats call takes about a second
// on a real engine, which waits for a second CPU reading.
func (c *Collector) sampleContainers(ctx context.Context) error {
	if c.opts.Docker == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, max(c.opts.ContainerEvery-5*time.Second, 5*time.Second))
	defer cancel()
	running, err := c.running(ctx)
	if err != nil {
		return err
	}
	now := c.opts.Now()
	stats := c.statsOf(ctx, running, 4, c.opts.Docker.Stats)

	samples := map[string]ContainerSample{}
	var pts []Point
	var metas []ContainerMeta
	var apps uint64
	c.mu.Lock()
	prev := c.prev
	c.prev = map[string]netCounter{}
	c.livePrev = map[string]liveCounter{}
	for i, ct := range running {
		if stats[i] == nil {
			continue // gone between the list and its stats
		}
		u := docker.Summarize(*stats[i])
		c.livePrev[ct.ID] = liveCounter{at: now, cpu: stats[i].CPU, rx: u.NetRx, tx: u.NetTx}
		s := ContainerSample{
			ID: ct.ID, Name: ct.Name(), Project: ct.Labels[docker.LabelProject], Service: ct.Labels[docker.LabelService],
			Time: now, CPU: u.SharePercent, Mem: u.MemoryUsed, MemLimit: u.MemoryLimit, PIDs: u.PIDs,
		}
		if p, ok := prev[ct.ID]; ok {
			dt := now.Sub(p.at).Seconds()
			s.NetRx, s.NetTx = rate(p.rx, u.NetRx, dt), rate(p.tx, u.NetTx, dt)
		}
		c.prev[ct.ID] = netCounter{at: now, rx: u.NetRx, tx: u.NetTx}
		samples[ct.ID] = s
		apps += s.Mem
		scope := shortID(ct.ID)
		ts := now.Unix()
		pts = append(pts, Point{scope, "cpu", ts, s.CPU}, Point{scope, "mem", ts, float64(s.Mem)},
			Point{scope, "net_rx", ts, s.NetRx}, Point{scope, "net_tx", ts, s.NetTx})
		metas = append(metas, ContainerMeta{ID: scope, Name: s.Name, Project: s.Project, Service: s.Service})
	}
	c.containers, c.appsMem = samples, apps
	c.latest.Mem = c.latest.Mem.withApps(apps)
	c.mu.Unlock()

	if err := c.store.SeeContainers(ctx, metas, now); err != nil {
		return err
	}
	if err := c.store.Write(ctx, ResRaw, pts); err != nil {
		return err
	}
	c.broadcast(TopicApps, c.ContainersLatest())
	return nil
}

// running lists the containers docker stats would show: restarting and paused ones still hold memory between runs.
func (c *Collector) running(ctx context.Context) ([]docker.Container, error) {
	list, err := c.opts.Docker.Containers(ctx)
	if err != nil {
		return nil, fmt.Errorf("list containers: %w", err)
	}
	var out []docker.Container
	for _, ct := range list {
		if ct.State == "running" || ct.State == "restarting" || ct.State == "paused" {
			out = append(out, ct)
		}
	}
	return out, nil
}

// statsOf reads each container's stats with read, at most n at a time; a container that vanished meanwhile is nil.
func (c *Collector) statsOf(ctx context.Context, cts []docker.Container, n int, read func(context.Context, string) (docker.Stats, error)) []*docker.Stats {
	out := make([]*docker.Stats, len(cts))
	sem := make(chan struct{}, n)
	var wg sync.WaitGroup
	for i, ct := range cts {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			if st, err := read(ctx, ct.ID); err == nil {
				out[i] = &st
			}
		}()
	}
	wg.Wait()
	return out
}

// sampleContainersLive reads and broadcasts the containers without storing them. One-shot stats answer at once
// (plain stats make the engine wait a second per container), so CPU is measured against each container's previous
// reading. A container seen for the first time has no previous reading, so it gets one plain stats call instead: the
// engine waits its second and fills in the CPU, and a just-started app shows its CPU on the first tick.
func (c *Collector) sampleContainersLive(ctx context.Context) error {
	if c.opts.Docker == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	running, err := c.running(ctx)
	if err != nil {
		return err
	}
	c.mu.RLock()
	known := make(map[string]bool, len(c.livePrev))
	for id := range c.livePrev {
		known[id] = true
	}
	c.mu.RUnlock()
	stats := c.statsOf(ctx, running, 8, func(ctx context.Context, id string) (docker.Stats, error) {
		if known[id] {
			return c.opts.Docker.StatsNow(ctx, id)
		}
		return c.opts.Docker.Stats(ctx, id)
	})
	now := c.opts.Now()

	c.mu.Lock()
	samples := map[string]ContainerSample{}
	livePrev := map[string]liveCounter{}
	var apps uint64
	for i, ct := range running {
		if stats[i] == nil {
			continue
		}
		st := stats[i]
		u := docker.Summarize(*st)
		s := ContainerSample{
			ID: ct.ID, Name: ct.Name(), Project: ct.Labels[docker.LabelProject], Service: ct.Labels[docker.LabelService],
			Time: now, Mem: u.MemoryUsed, MemLimit: u.MemoryLimit, PIDs: u.PIDs,
		}
		if p, ok := c.livePrev[ct.ID]; ok && now.Sub(p.at) < minLiveWindow {
			// A container event right after another reading: the engine counts CPU in clock ticks, so a window this short
			// is mostly noise. Keep the last rates and the old start of the window; memory is still current.
			if old, had := c.containers[ct.ID]; had {
				s.CPU, s.NetRx, s.NetTx = old.CPU, old.NetRx, old.NetTx
			}
			livePrev[ct.ID] = p
			samples[ct.ID] = s
			apps += s.Mem
			continue
		}
		if p, ok := c.livePrev[ct.ID]; ok {
			dt := now.Sub(p.at).Seconds()
			s.CPU = docker.SharePercent(p.cpu, st.CPU)
			s.NetRx, s.NetTx = rate(p.rx, u.NetRx, dt), rate(p.tx, u.NetTx, dt)
		} else {
			s.CPU = u.SharePercent // a plain stats call: the engine measured it
		}
		livePrev[ct.ID] = liveCounter{at: now, cpu: st.CPU, rx: u.NetRx, tx: u.NetTx}
		samples[ct.ID] = s
		apps += s.Mem
	}
	c.containers, c.livePrev, c.appsMem = samples, livePrev, apps
	c.latest.Mem = c.latest.Mem.withApps(apps)
	c.mu.Unlock()

	c.broadcast(TopicApps, c.ContainersLatest())
	return nil
}

func shortID(id string) string {
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

// broadcast sends v to admins subscribed to topic. Custom topics carry no access rules of their own, so the check
// happens here, as for jobs: anyone can subscribe to any name, but only admins receive.
func (c *Collector) broadcast(topic string, v any) {
	clients := c.app.SubscriptionsBroker().Clients()
	if len(clients) == 0 {
		return
	}
	data, err := json.Marshal(v)
	if err != nil {
		return
	}
	msg := subscriptions.Message{Name: topic, Data: data}
	for _, client := range clients {
		if !client.HasSubscription(topic) || !isAdmin(client) {
			continue
		}
		routine.FireAndForget(func() { client.Send(msg) })
	}
}

func isAdmin(client subscriptions.Client) bool {
	rec, _ := client.Get(apis.RealtimeClientAuthKey).(*core.Record)
	return rec != nil && rec.Collection().Name == "users" && rec.GetString("role") == auth.RoleAdmin
}

// devicesTTL bounds how often the storage summary runs lsblk on the host: each run is a host command with an audit
// record, and disks rarely change.
const devicesTTL = 5 * time.Minute

func (c *Collector) devices(ctx context.Context) []disks.Device {
	if c.opts.Devices == nil {
		return nil
	}
	c.devMu.Lock()
	defer c.devMu.Unlock()
	if c.devs != nil && time.Since(c.devAt) < devicesTTL {
		return c.devs
	}
	devs, err := c.opts.Devices(ctx)
	if err != nil {
		c.app.Logger().Warn("Could not list block devices for storage", "error", err)
		return c.devs
	}
	c.devs, c.devAt = devs, time.Now()
	return devs
}

// joinDisks fills in each filesystem's disk, model and label from lsblk, matched by mount point or device path.
func (c *Collector) joinDisks(ctx context.Context, fs []FSUsage) []FSUsage {
	devs := c.devices(ctx)
	for i := range fs {
		for _, d := range devs {
			if n, ok := findFS(d, fs[i]); ok {
				fs[i].Disk, fs[i].Model, fs[i].Label = d.Name, d.Model, n.Label
				break
			}
		}
	}
	return fs
}

func findFS(d disks.Device, f FSUsage) (disks.Device, bool) {
	if d.Path == f.Device {
		return d, true
	}
	for _, m := range d.Mountpoints {
		if m == f.Mount {
			return d, true
		}
	}
	for _, ch := range d.Children {
		if n, ok := findFS(ch, f); ok {
			return n, true
		}
	}
	return disks.Device{}, false
}
