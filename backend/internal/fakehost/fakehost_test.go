// @file fakehost_test.go
// @description Tests that the example box tells its own story: nine apps, two unmanaged containers, the example numbers, logs and events.
package fakehost

import (
	"context"
	"errors"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	"yard/internal/disks"
	"yard/internal/docker"
	"yard/internal/hostexec"
)

var t0 = time.Date(2026, 10, 22, 11, 58, 0, 0, time.UTC)

func fixed() time.Time { return t0 }

// ticking is a clock that moves a second each time it is read, for the stream tests.
func ticking() func() time.Time {
	var mu sync.Mutex
	t := t0
	return func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		t = t.Add(time.Second)
		return t
	}
}

func TestGroupsToNineAppsAndTwoUnmanaged(t *testing.T) {
	ctx := context.Background()
	b := New(fixed, hostexec.Options{})
	cs, err := b.Docker.Containers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	g := docker.Group(cs)
	want := map[string]int{"drift": 2, "immich": 4, "jellyfin": 1, "homeassistant": 2, "vaultwarden": 1, "paperless": 4, "adguard": 1, "uptime-kuma": 1, "speedtest": 1}
	apps, inApps := g.Managed(), 0
	if len(apps) != 9 {
		t.Fatalf("got %d apps, want 9", len(apps))
	}
	for _, p := range apps {
		if want[p.Slug()] != len(p.Containers) {
			t.Errorf("%s has %d containers, want %d", p.Slug(), len(p.Containers), want[p.Slug()])
		}
		inApps += len(p.Containers)
	}
	// The per-app counts add up to 17; the header's "23 containers" is a different count and does not match them.
	if inApps != 17 {
		t.Errorf("apps hold %d containers, want 17", inApps)
	}
	if un := g.Unmanaged(); len(un) != 1 || un[0].Name != "portainer" || len(un[0].Containers)+len(g.Standalone) != 2 || g.Standalone[0].Name() != "watchtower" {
		t.Fatalf("unmanaged = %+v, standalone = %+v", un, g.Standalone)
	}
	info, _ := b.Docker.Info(ctx)
	if info.Containers != len(cs) || info.ContainersStopped != 1 || info.Images != 39 {
		t.Fatalf("info counts = %+v", info)
	}
}

func TestHostFacts(t *testing.T) {
	ctx := context.Background()
	d := New(fixed, hostexec.Options{}).Docker
	info, _ := d.Info(ctx)
	if info.Name != "orchard" || info.OperatingSystem != "Ubuntu 24.04.3 LTS" || info.NCPU != 4 || info.ServerVersion != "28.4.0" {
		t.Fatalf("info = %+v", info)
	}
	if gb := float64(info.MemTotal) / 1e9; gb < 15.5 || gb > 16.5 {
		t.Fatalf("memory = %.1f GB", gb)
	}
	v, _ := d.Version(ctx)
	if err := docker.CheckVersion(v); err != nil {
		t.Fatal(err)
	}
}

func TestImagesVolumesNetworks(t *testing.T) {
	ctx := context.Background()
	d := New(fixed, hostexec.Options{}).Docker
	imgs, _ := d.Images(ctx)
	vols, _ := d.Volumes(ctx)
	nets, _ := d.Networks(ctx)
	if len(imgs) != 39 || len(vols) != 16+len(strayVolumes) || len(nets) != 6+1 {
		t.Fatalf("images %d, volumes %d, networks %d; want 39, 16 and the stray ones, 6 and the stray one", len(imgs), len(vols), len(nets))
	}
	ids := map[string]bool{}
	for _, i := range imgs {
		if ids[i.ID] {
			t.Errorf("duplicate image id %s", i.ID)
		}
		ids[i.ID] = true
	}
	cs, _ := d.Containers(ctx)
	mounted, netNames := map[string]bool{}, map[string]bool{}
	for _, n := range nets {
		netNames[n.Name] = true
	}
	for _, c := range cs {
		if !ids[c.ImageID] {
			t.Errorf("%s uses an image not in the list", c.Name())
		}
		for _, m := range c.Mounts {
			mounted[m.Name] = true
		}
		for n := range c.NetworkSettings.Networks {
			if !netNames[n] {
				t.Errorf("%s is on unknown network %s", c.Name(), n)
			}
		}
	}
	stray := map[string]bool{}
	for _, v := range strayVolumes {
		stray[v.name] = true
	}
	for _, v := range vols {
		if !mounted[v.Name] && !stray[v.Name] {
			t.Errorf("volume %s is mounted by no container", v.Name)
		}
	}
	df, _ := d.DiskUsage(ctx)
	if len(df.Images) != 39 || len(df.Volumes) != 16+len(strayVolumes) || df.Volumes[0].UsageData == nil || df.LayersSize <= 0 {
		t.Fatalf("df = %d images, %d volumes", len(df.Images), len(df.Volumes))
	}
}

func appUsage(t *testing.T, d *Docker, cs []docker.Container) (share float64, mem uint64) {
	t.Helper()
	for _, c := range cs {
		s, err := d.Stats(context.Background(), c.ID)
		if err != nil {
			t.Fatal(err)
		}
		u := docker.Summarize(s)
		share += u.SharePercent
		mem += u.MemoryUsed
	}
	return share, mem
}

func TestStatsNearTheBoard(t *testing.T) {
	ctx := context.Background()
	d := New(fixed, hostexec.Options{}).Docker
	cs, _ := d.Containers(ctx)
	g := docker.Group(cs)
	var total uint64
	for _, p := range g.Projects {
		share, mem := appUsage(t, d, p.Containers)
		total += mem
		if p.Name == "immich" {
			if math.Abs(share-11.4) > 1.2 {
				t.Errorf("immich CPU = %.2f%%, want about 11.4%%", share)
			}
			if gib := float64(mem) / (1 << 30); math.Abs(gib-2.6) > 0.1 {
				t.Errorf("immich memory = %.2f GiB, want about 2.6", gib)
			}
		}
	}
	_, mem := appUsage(t, d, g.Standalone)
	total += mem
	if gb := float64(total) / 1e9; gb < 7.0 || gb > 7.3 {
		t.Errorf("all containers use %.2f GB, want about 7.1", gb)
	}

	// Same clock, same numbers; a second later, different noise but still near.
	a, _ := d.Stats(ctx, "immich-immich-machine-learning-1")
	b, _ := New(fixed, hostexec.Options{}).Docker.Stats(ctx, "immich-immich-machine-learning-1")
	if docker.Summarize(a) != docker.Summarize(b) {
		t.Fatal("stats are not deterministic")
	}
	stopped, _ := d.Stats(ctx, "speedtest-speedtest-tracker-1")
	if u := docker.Summarize(stopped); u != (docker.Usage{}) || !stopped.Read.IsZero() {
		t.Fatalf("stopped container stats = %+v", u)
	}
}

func TestCPUCountersNeverGoBackwards(t *testing.T) {
	d := New(fixed, hostexec.Options{}).Docker
	s, _ := d.find("immich-immich-machine-learning-1")
	prev := d.cpuAt(s, t0)
	for i := 1; i < 600; i++ {
		cur := d.cpuAt(s, t0.Add(time.Duration(i)*time.Second))
		if p := docker.SharePercent(prev, cur); p < 7.6*0.85 || p > 7.6*1.15 {
			t.Fatalf("second %d: %.2f%%, want 7.6 ± 10%%", i, p)
		}
		prev = cur
	}
}

func TestStatusAndInspect(t *testing.T) {
	ctx := context.Background()
	d := New(fixed, hostexec.Options{}).Docker
	cs, _ := d.Containers(ctx)
	byName := map[string]docker.Container{}
	for _, c := range cs {
		byName[c.Name()] = c
	}
	if s := byName["immich-immich-server-1"].Status; s != "Up 3 weeks (healthy)" {
		t.Errorf("immich-server status = %q", s)
	}
	if s := byName["paperless-webserver-1"].Status; !strings.HasPrefix(s, "Restarting (137) ") {
		t.Errorf("webserver status = %q", s)
	}
	if s := byName["speedtest-speedtest-tracker-1"].Status; s != "Exited (0) 10 days ago" {
		t.Errorf("speedtest status = %q", s)
	}
	web, err := d.Inspect(ctx, byName["paperless-webserver-1"].ID)
	if err != nil {
		t.Fatal(err)
	}
	if web.RestartCount != 3 || !web.State.OOMKilled || web.State.ExitCode != 137 || web.State.Health.Status != docker.HealthUnhealthy || web.HostConfig.Memory != 2<<30 {
		t.Fatalf("webserver = %+v restarts=%d", web.State, web.RestartCount)
	}
	srv, _ := d.Inspect(ctx, "immich-immich-server-1")
	if srv.State.Health.Status != docker.HealthHealthy || len(srv.HostConfig.Devices) != 1 || srv.NetworkSettings.Ports["2283/tcp"][0].HostPort != "2283" {
		t.Fatalf("immich-server = %+v", srv)
	}
	if _, err := d.Inspect(ctx, "nope"); !errors.Is(err, docker.ErrNotFound) {
		t.Fatalf("missing container err = %v", err)
	}
	// An hour later it has restarted three more times.
	later := &Docker{now: func() time.Time { return t0.Add(time.Hour) }, start: d.start, boot: d.boot, specs: d.specs}
	if w, _ := later.Inspect(ctx, "paperless-webserver-1"); w.RestartCount != 6 {
		t.Fatalf("an hour later restarts = %d, want 6", w.RestartCount)
	}
}

func TestLogs(t *testing.T) {
	ctx := context.Background()
	d := New(fixed, hostexec.Options{}).Docker
	var got []docker.LogLine
	collect := func(l docker.LogLine) error { got = append(got, l); return nil }
	if err := d.Logs(ctx, "paperless-webserver-1", docker.LogOptions{Tail: 50, Timestamps: true}, collect); err != nil {
		t.Fatal(err)
	}
	stderr := 0
	for i, l := range got {
		if l.Time.After(t0) || (i > 0 && l.Time.Before(got[i-1].Time)) || l.Text == "" || strings.Contains(l.Text, "{") && strings.Contains(l.Text, "{n}") {
			t.Fatalf("line %d = %+v", i, l)
		}
		if l.Stream == docker.Stderr {
			stderr++
		}
	}
	if len(got) != 50 || stderr == 0 {
		t.Fatalf("got %d lines, %d on stderr", len(got), stderr)
	}

	got = nil
	_ = d.Logs(ctx, "jellyfin-jellyfin-1", docker.LogOptions{Since: t0.Add(-10 * time.Minute)}, collect)
	if len(got) < 7 || len(got) > 39 || !got[0].Time.IsZero() {
		t.Fatalf("since 10 min: %d lines, time %v", len(got), got[0].Time)
	}

	// Following emits new lines until cancelled; a stopped container's follow ends after its history.
	fd := New(ticking(), hostexec.Options{}).Docker
	fd.LogEvery = time.Millisecond
	fctx, cancel := context.WithCancel(ctx)
	defer cancel()
	n := 0
	err := fd.Logs(fctx, "drift-drift-1", docker.LogOptions{Tail: 2, Follow: true}, func(docker.LogLine) error {
		if n++; n == 5 {
			cancel()
		}
		return nil
	})
	if !errors.Is(err, context.Canceled) || n != 5 {
		t.Fatalf("follow err = %v after %d lines", err, n)
	}
	if err := fd.Logs(ctx, "speedtest-speedtest-tracker-1", docker.LogOptions{Tail: 3, Follow: true}, func(docker.LogLine) error { return nil }); err != nil {
		t.Fatalf("stopped follow = %v", err)
	}
}

func TestEvents(t *testing.T) {
	d := New(fixed, hostexec.Options{}).Docker
	d.EventEvery = time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var replay, live []docker.Event
	f := docker.EventFilter{Types: []string{"container"}, Actions: []string{"die", "health_status"}, Since: t0.Add(-time.Hour)}
	err := d.Events(ctx, f, func(e docker.Event) error {
		if len(replay) == 6 {
			live = append(live, e)
		} else {
			replay = append(replay, e)
		}
		if len(live) == 2 {
			cancel()
		}
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	// Three deaths in the last hour, each followed by a failing health check; live events come after the replay.
	dies := 0
	for _, e := range replay {
		if e.Action == "die" {
			dies++
			if e.Actor.Attributes["exitCode"] != "137" || e.Actor.Attributes["name"] != "paperless-webserver-1" {
				t.Errorf("die event = %+v", e)
			}
		} else if e.HealthStatus() != docker.HealthUnhealthy {
			t.Errorf("unexpected event %q", e.Action)
		}
	}
	if dies != 3 || len(replay) != 6 {
		t.Fatalf("replayed %d events with %d deaths", len(replay), dies)
	}
	for _, e := range live {
		if e.Action != "die" && e.HealthStatus() == "" {
			t.Errorf("live event %q passed the filter", e.Action)
		}
	}
	other := docker.EventFilter{Labels: []string{"com.docker.compose.project=immich"}, Since: t0.Add(-time.Hour)}
	ctx2, cancel2 := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel2()
	_ = d.Events(ctx2, other, func(e docker.Event) error { t.Errorf("immich filter let through %q", e.Action); return nil })
}

func TestExecAnswersLsblk(t *testing.T) {
	b := New(fixed, hostexec.Options{})
	devs, err := disks.Inventory(context.Background(), b.Exec, "test")
	if err != nil {
		t.Fatal(err)
	}
	if len(disks.PhysicalDisks(devs)) < 4 {
		t.Fatalf("physical disks = %d", len(disks.PhysicalDisks(devs)))
	}
	if calls := b.Exec.Calls(); len(calls) != 1 || calls[0].Name != "lsblk" {
		t.Fatalf("calls = %+v", calls)
	}
}

func TestHumanDuration(t *testing.T) {
	for d, want := range map[time.Duration]string{
		0: "Less than a second", time.Second: "1 second", 12 * time.Second: "12 seconds", 90 * time.Second: "About a minute",
		10 * time.Minute: "10 minutes", 70 * time.Minute: "About an hour", 5 * time.Hour: "5 hours", 10 * 24 * time.Hour: "10 days",
		23 * 24 * time.Hour: "3 weeks", 90 * 24 * time.Hour: "3 months", 3 * 365 * 24 * time.Hour: "3 years",
	} {
		if got := humanDuration(d); got != want {
			t.Errorf("humanDuration(%v) = %q, want %q", d, got, want)
		}
	}
}

// The disk and account handlers are both installed on the same runner; neither may replace the other.
func TestDiskAndAccountHandlersCoexist(t *testing.T) {
	b := New(fixed, hostexec.Options{})
	if err := b.UseAccounts(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if _, err := disks.Inventory(context.Background(), b.Exec, "test"); err != nil {
		t.Fatalf("lsblk after UseAccounts: %v", err)
	}
	if _, err := b.Exec.Run(context.Background(), hostexec.Cmd{Name: "chpasswd", Stdin: []byte("nobody:x")}); err != nil && strings.Contains(err.Error(), "no answer") {
		t.Fatalf("account command after disks: %v", err)
	}
}

// The disk box once answered every apt-get with "done", so Host > Updates showed nothing pending although the
// example box is meant to wait on three security updates.
func TestExampleBoxHasThreeSecurityUpdatesPending(t *testing.T) {
	b := New(fixed, hostexec.Options{})
	res, err := b.Exec.Run(context.Background(), hostexec.Cmd{Name: "apt-get", Args: []string{"-s", "dist-upgrade"}})
	if err != nil {
		t.Fatal(err)
	}
	out := string(res.Stdout)
	if n := strings.Count(out, "-security"); n != 3 {
		t.Fatalf("want three security updates in %q, got %d", out, n)
	}
	if !strings.Contains(out, "Inst tzdata") {
		t.Fatalf("want a regular update too: %q", out)
	}
}
