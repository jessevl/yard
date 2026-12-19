// @file live.go
// @description The example box's moving parts: inspect, stats with deterministic noise, log history and follow, and the paperless restart story in events.
//
// Counters are functions of the clock: cumulative CPU time is a steady rate plus a bounded sine, so two samples a
// second apart give the example box's CPU % with about ±10% wobble, and the counters never run backwards.
package fakehost

import (
	"context"
	"hash/fnv"
	"math"
	"strconv"
	"strings"
	"time"

	"yard/internal/docker"
)

// Restart story of paperless's webserver: it dies (OOM, exit 137) every 20 minutes, so it has restarted 3 times in
// the hour before the box was built ("restarted 3× in 1 h").
const restartPeriod = 20 * time.Minute

func (d *Docker) firstDie() time.Time { return d.start.Add(-50 * time.Minute) }

// restarts is how often the webserver has restarted by now, and when it last died.
func (d *Docker) restarts(now time.Time) (int, time.Time) {
	if now.Before(d.firstDie()) {
		return 0, d.firstDie().Add(-restartPeriod)
	}
	n := int(now.Sub(d.firstDie())/restartPeriod) + 1
	return n, d.firstDie().Add(time.Duration(n-1) * restartPeriod)
}

func seed(s string) uint32 {
	h := fnv.New32a()
	h.Write([]byte(s))
	return h.Sum32()
}

// Inspect implements docker.Engine.
func (d *Docker) Inspect(_ context.Context, id string) (docker.ContainerDetails, error) {
	s, err := d.find(id)
	if err != nil {
		return docker.ContainerDetails{}, err
	}
	now := d.now()
	det := docker.ContainerDetails{
		ID: hexID("container", s.name), Name: "/" + s.name, Created: d.boot.Add(-30 * 24 * time.Hour), Path: "/init",
		Args: []string{}, Image: s.runID(), Platform: "linux", Mounts: s.dockerMounts(),
	}
	det.State = docker.ContainerState{Status: s.state, Running: s.state == "running" || s.state == "restarting", Pid: 1000 + int(seed(s.name)%60000), StartedAt: d.startedAt(s)}
	det.Config = docker.ContainerConfig{Hostname: det.ID[:12], Tty: s.tty, Image: s.image, Labels: s.labels(), StopSignal: "SIGTERM",
		Env: docker.MaskEnv(append(append([]string(nil), baseEnv...), envs[s.name]...))}
	det.HostConfig = docker.HostConfig{NetworkMode: s.network, RestartPolicy: docker.RestartPolicy{Name: "unless-stopped"}, Memory: s.limit}
	if s.project == "" {
		det.HostConfig.RestartPolicy.Name = "always"
	}
	for _, m := range det.Mounts {
		if m.Type == "bind" {
			det.HostConfig.Binds = append(det.HostConfig.Binds, m.Source+":"+m.Destination)
		}
	}
	for _, dev := range s.devices {
		det.HostConfig.Devices = append(det.HostConfig.Devices, docker.DeviceMapping{PathOnHost: dev, PathInContainer: dev, CgroupPermissions: "rwm"})
	}
	det.NetworkSettings.Networks = d.endpoints(s)
	det.NetworkSettings.Ports = map[string][]docker.PortBinding{}
	for _, p := range s.ports {
		key := portKey(p)
		if p.public == 0 || s.state != "running" {
			det.NetworkSettings.Ports[key] = nil
			continue
		}
		pub := strconv.Itoa(int(p.public))
		det.NetworkSettings.Ports[key] = []docker.PortBinding{{HostIP: "0.0.0.0", HostPort: pub}, {HostIP: "::", HostPort: pub}}
	}
	if s.health != "" {
		det.Config.Healthcheck = &docker.Healthcheck{Test: []string{"CMD-SHELL", "healthcheck"}, Interval: int64(30 * time.Second), Timeout: int64(10 * time.Second), Retries: 3}
		det.State.Health = healthLog(s.health, now)
	}
	switch s.state {
	case "exited":
		det.State.Running, det.State.Pid, det.State.FinishedAt = false, 0, d.stoppedFor(s)
		det.State.StartedAt = d.startedAt(s)
	case "restarting":
		n, lastDie := d.restarts(now)
		det.RestartCount = n
		det.State.Restarting, det.State.OOMKilled, det.State.ExitCode, det.State.Pid = true, true, 137, 0
		det.State.FinishedAt, det.State.StartedAt = lastDie, lastDie.Add(-restartPeriod+12*time.Second)
	}
	return det, nil
}

func portKey(p port) string { return strconv.Itoa(int(p.private)) + "/" + p.proto }

// healthLog is the last three checks, 30 s apart, passing or failing to match the status.
func healthLog(status string, now time.Time) *docker.Health {
	h := &docker.Health{Status: status}
	for i := 3; i >= 1; i-- {
		start := now.Add(-time.Duration(i) * 30 * time.Second).Truncate(time.Second)
		r := docker.HealthResult{Start: start, End: start.Add(180 * time.Millisecond)}
		if status == docker.HealthUnhealthy {
			r.ExitCode, r.Output, r.End = 1, "curl: (7) Failed to connect to localhost port 8000 after 0 ms: Couldn't connect to server\n", start.Add(5*time.Second)
			h.FailingStreak++
		}
		h.Log = append(h.Log, r)
	}
	return h
}

// sample is the stats of one container at time t, with its CPU sample a second earlier as PreCPU.
func (d *Docker) sample(s spec, t time.Time) docker.Stats {
	st := docker.Stats{Name: "/" + s.name, ID: hexID("container", s.name)}
	if s.down() {
		return st // the engine answers zeros for a stopped container
	}
	st.Read, st.PreRead = t, t.Add(-time.Second)
	st.CPU, st.PreCPU = d.cpuAt(s, t), d.cpuAt(s, t.Add(-time.Second))
	secs := t.Sub(d.startedAt(s)).Seconds()
	phase := float64(seed(s.name)%1000) / 1000 * 2 * math.Pi

	used := s.memMiB * mib * (1 + 0.02*math.Sin(secs*2*math.Pi/90+phase))
	cache := used * 0.08
	st.Memory = docker.MemoryStats{Usage: uint64(used + cache), Limit: uint64(hostMemTotal), Stats: map[string]uint64{
		"anon": uint64(used), "file": uint64(cache * 2), "inactive_file": uint64(cache), "active_file": uint64(cache),
	}}
	if s.limit > 0 {
		st.Memory.Limit = uint64(s.limit)
	}
	readRate, writeRate := s.memMiB*40, 50+s.cpu*3000 // bytes per second
	st.BlkIO.IOServiceBytesRecursive = []docker.BlkioEntry{
		{Major: 259, Minor: 0, Op: "read", Value: uint64(secs * readRate)},
		{Major: 259, Minor: 0, Op: "write", Value: uint64(secs * writeRate)},
	}
	if s.network != "host" {
		rx := 1500 + s.cpu*20000
		st.Networks = map[string]docker.NetworkStats{"eth0": {RxBytes: uint64(secs * rx), RxPackets: uint64(secs * rx / 900), TxBytes: uint64(secs * rx / 3), TxPackets: uint64(secs * rx / 1800)}}
	}
	st.PIDs = docker.PidsStats{Current: uint64(4 + seed(s.name)%40)}
	return st
}

// cpuAt is the cumulative CPU counters at t. The derivative of rate·x + A·sin(ωx) is rate·(1 ± 0.1), never negative.
func (d *Docker) cpuAt(s spec, t time.Time) docker.CPUStats {
	sys := t.Sub(d.boot).Seconds() * hostCPUs * 1e9
	secs := t.Sub(d.startedAt(s)).Seconds()
	rate := s.cpu / 100 * hostCPUs * 1e9
	omega := 2 * math.Pi / 47
	phase := float64(seed(s.name)%997) / 997 * 2 * math.Pi
	use := rate*secs + 0.1*rate/omega*math.Sin(omega*secs+phase)
	if use < 0 {
		use = 0
	}
	return docker.CPUStats{CPUUsage: docker.CPUUsage{TotalUsage: uint64(use), UsageInUsermode: uint64(use * 0.85), UsageInKernelmode: uint64(use * 0.15)},
		SystemCPUUsage: uint64(sys), OnlineCPUs: hostCPUs}
}

// Stats implements docker.Engine.
func (d *Docker) Stats(_ context.Context, id string) (docker.Stats, error) {
	s, err := d.find(id)
	if err != nil {
		return docker.Stats{}, err
	}
	return d.sample(s, d.now()), nil
}

// StatsNow implements docker.Engine: like the engine with one-shot, the previous CPU sample is left empty.
func (d *Docker) StatsNow(ctx context.Context, id string) (docker.Stats, error) {
	s, err := d.Stats(ctx, id)
	s.PreCPU = docker.CPUStats{}
	return s, err
}

// StreamStats implements docker.Engine.
func (d *Docker) StreamStats(ctx context.Context, id string, fn func(docker.Stats) error) error {
	s, err := d.find(id)
	if err != nil {
		return err
	}
	return every(ctx, orDefault(d.StatsEvery, time.Second), func() error { return fn(d.sample(s, d.now())) })
}

func orDefault(v, def time.Duration) time.Duration {
	if v > 0 {
		return v
	}
	return def
}

// every calls fn now and then once per interval until fn fails or ctx ends.
func every(ctx context.Context, interval time.Duration, fn func() error) error {
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		if err := fn(); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
}

// Events implements docker.Engine. Since replays the restart story from the schedule; live events then cycle
// through the same story every EventEvery, stamped with the clock.
func (d *Docker) Events(ctx context.Context, f docker.EventFilter, fn func(docker.Event) error) error {
	web, _ := d.find("paperless-webserver-1")
	emit := func(e docker.Event) error {
		if !matches(f, e) {
			return nil
		}
		return fn(e)
	}
	now := d.now()
	if !f.Since.IsZero() {
		for die := d.firstDie(); !die.After(now); die = die.Add(restartPeriod) {
			for _, e := range storyAt(web, die) {
				if !e.When().Before(f.Since) && !e.When().After(now) {
					if err := emit(e); err != nil {
						return err
					}
				}
			}
		}
	}
	tick := time.NewTicker(orDefault(d.EventEvery, 45*time.Second))
	defer tick.Stop()
	for i := 0; ; i++ {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
		story := storyAt(web, d.now())
		e := story[i%len(story)]
		e.Time, e.TimeNano = d.now().Unix(), d.now().UnixNano()
		if err := emit(e); err != nil {
			return err
		}
	}
}

// storyAt is one restart of the webserver around its death at die: OOM, die, start, then failing health checks.
func storyAt(s spec, die time.Time) []docker.Event {
	ev := func(action string, at time.Time, extra map[string]string) docker.Event {
		attrs := s.labels()
		attrs["name"], attrs["image"] = s.name, s.image
		for k, v := range extra {
			attrs[k] = v
		}
		return docker.Event{Type: "container", Action: action, Scope: "local", Time: at.Unix(), TimeNano: at.UnixNano(),
			Actor: docker.EventActor{ID: hexID("container", s.name), Attributes: attrs}}
	}
	return []docker.Event{
		ev("oom", die.Add(-time.Millisecond), nil),
		ev("die", die, map[string]string{"exitCode": "137"}),
		ev("start", die.Add(12*time.Second), nil),
		ev("health_status: unhealthy", die.Add(2*time.Minute), nil),
	}
}

// matches applies the engine's filter rules: alternatives within a field, all fields must match.
func matches(f docker.EventFilter, e docker.Event) bool {
	oneOf := func(vals []string, ok func(string) bool) bool {
		if len(vals) == 0 {
			return true
		}
		for _, v := range vals {
			if ok(v) {
				return true
			}
		}
		return false
	}
	return oneOf(f.Types, func(v string) bool { return v == e.Type }) &&
		oneOf(f.Actions, func(v string) bool { a, _, _ := strings.Cut(e.Action, ":"); return v == e.Action || v == a }) &&
		oneOf(f.Containers, func(v string) bool { return v == e.Actor.ID || v == e.Actor.Attributes["name"] }) &&
		oneOf(f.Labels, func(v string) bool {
			k, val, hasVal := strings.Cut(v, "=")
			got, ok := e.Actor.Attributes[k]
			return ok && (!hasVal || got == val)
		})
}
