// @file apps_test.go
// @description Tests for apps derived from Docker: grouping and rollup on the example box, Yard's own containers, and the pure helpers.
package apps

import (
	"context"
	"math"
	"testing"
	"time"

	"yard/internal/docker"
	"yard/internal/fakehost"
	"yard/internal/hostexec"
)

var t0 = time.Date(2026, 10, 22, 13, 58, 0, 0, time.UTC)

func fakeDocker() *fakehost.Docker {
	return fakehost.New(func() time.Time { return t0 }, hostexec.Options{}).Docker
}

func byslug(t *testing.T, l List, slug string) App {
	t.Helper()
	for _, a := range l.Apps {
		if a.Slug == slug {
			return a
		}
	}
	t.Fatalf("no app %q in %d apps", slug, len(l.Apps))
	return App{}
}

func TestListGroupsTheExampleBox(t *testing.T) {
	s := New(nil, fakeDocker(), nil)
	l, err := s.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if want := (Counts{All: 9, Running: 7, Attention: 1, Stopped: 1, Updates: 0, Unmanaged: 2}); l.Counts != want {
		t.Errorf("counts = %+v, want %+v", l.Counts, want)
	}
	if len(l.Apps) != 11 || len(l.System) != 0 || l.Totals.Containers != 17 {
		t.Fatalf("%d apps, %d system, totals %+v", len(l.Apps), len(l.System), l.Totals)
	}
	// Yard's apps first, by name, then the unmanaged ones.
	if l.Apps[0].Name != "AdGuard Home" || l.Apps[8].Name != "Vaultwarden" || l.Apps[9].Name != "Portainer" || l.Apps[10].Name != "Watchtower" {
		t.Errorf("order = %s … %s, %s, %s", l.Apps[0].Name, l.Apps[8].Name, l.Apps[9].Name, l.Apps[10].Name)
	}

	pa := byslug(t, l, "paperless")
	if pa.State != Restarting || pa.Name != "Paperless-ngx" || pa.Icon.Initials != "Pa" || pa.Version != "2.18.4" || len(pa.Containers) != 4 {
		t.Errorf("paperless = %s %q %q %q %d containers", pa.State, pa.Name, pa.Icon.Initials, pa.Version, len(pa.Containers))
	}
	web := pa.Containers[3] // broker, db, gotenberg, webserver
	if web.Service != "webserver" || web.Condition != Restarting || web.RestartCount != 3 || !web.OOMKilled || web.ExitCode != 137 || web.Health != "" {
		t.Errorf("paperless webserver = %+v", web)
	}

	sp := byslug(t, l, "speedtest")
	if sp.State != Stopped || sp.Usage != nil || sp.WebPort != 0 || sp.Icon.Initials != "ST" {
		t.Errorf("speedtest = %s usage=%v port=%d icon=%q", sp.State, sp.Usage, sp.WebPort, sp.Icon.Initials)
	}

	im := byslug(t, l, "immich")
	if im.State != Running || im.Healthy != 4 || im.Version != "1.131.3" || im.WebPort != 2283 || !im.GPU || im.Icon.Initials != "Im" || !im.Managed {
		t.Errorf("immich = %+v", im)
	}
	// Immich at 11.4% CPU and 2.6 GB; the fake wobbles about ±10%.
	if im.Usage == nil || math.Abs(im.Usage.CPUPercent-11.4) > 2 || im.Usage.MemBytes < 2500<<20 || im.Usage.MemBytes > 2800<<20 {
		t.Errorf("immich usage = %+v", im.Usage)
	}
	if ha := byslug(t, l, "homeassistant"); ha.Name != "Home Assistant" || ha.Icon.Initials != "HA" || !ha.HostNetwork {
		t.Errorf("home assistant = %+v", ha)
	}
	if dr := byslug(t, l, "drift"); dr.Version != "2.4.1" || dr.WebPort != 0 || dr.Image != "ghcr.io/jessevl/drift:2.4.1" {
		t.Errorf("drift = %q %d %q (published ports only)", dr.Version, dr.WebPort, dr.Image)
	}
	if ag := byslug(t, l, "adguard"); ag.WebPort != 0 {
		t.Errorf("adguard web port = %d; 53 is DNS", ag.WebPort)
	}

	po := byslug(t, l, "portainer")
	if po.Managed || po.Kind != "compose" || !po.Adoptable || po.WorkingDir != "/opt/portainer" || po.WebPort != 9443 {
		t.Errorf("portainer = %+v", po)
	}
	wt := byslug(t, l, "watchtower")
	if wt.Managed || wt.Kind != "container" || wt.Adoptable {
		t.Errorf("watchtower = %+v", wt)
	}
}

// withYard adds Yard's own container and its proxy to the example box.
type withYard struct{ *fakehost.Docker }

func (w withYard) Containers(ctx context.Context) ([]docker.Container, error) {
	cs, err := w.Docker.Containers(ctx)
	return append(cs,
		docker.Container{ID: "yard1", Names: []string{"/yard"}, State: "running", Labels: map[string]string{LabelRunSchema: "1"}},
		docker.Container{ID: "proxy1", Names: []string{"/yard-proxy"}, State: "running", Labels: map[string]string{
			docker.LabelProject: "yard", docker.LabelService: "proxy", docker.LabelWorkingDir: "/srv/yard/apps/yard"}},
	), err
}

func TestYardsOwnContainersAreNotApps(t *testing.T) {
	s := New(nil, withYard{fakeDocker()}, nil)
	l, err := s.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(l.System) != 2 || l.System[0].Name != "yard" || l.System[1].Name != "yard-proxy" {
		t.Fatalf("system = %+v", l.System)
	}
	if l.Counts.All != 9 || l.Counts.Unmanaged != 2 || len(l.Apps) != 11 {
		t.Errorf("counts = %+v with %d apps", l.Counts, len(l.Apps))
	}
	if _, err := s.Get(context.Background(), "yard"); err != ErrNoApp {
		t.Errorf("Get(yard) = %v, want ErrNoApp", err)
	}
}

func TestGetAddsMountsAndNetworks(t *testing.T) {
	s := New(nil, fakeDocker(), nil)
	a, err := s.Get(context.Background(), "immich")
	if err != nil {
		t.Fatal(err)
	}
	srv := a.Containers[1] // database, immich-machine-learning? sorted by service
	for _, c := range a.Containers {
		if c.Service == "immich-server" {
			srv = c
		}
	}
	if len(srv.Mounts) != 2 || srv.Mounts[0].Source != "/mnt/photos/library" || len(srv.Networks) != 1 || srv.Networks[0] != "immich_default" {
		t.Errorf("immich-server = mounts %+v networks %v", srv.Mounts, srv.Networks)
	}
	if _, err := s.Get(context.Background(), "nope"); err != ErrNoApp {
		t.Errorf("Get(nope) = %v", err)
	}
}

func TestStatsSourceWins(t *testing.T) {
	src := StatsFunc(func(id string) (Sample, bool) { return Sample{CPUPercent: 1, MemBytes: 10}, true })
	s := New(nil, fakeDocker(), src)
	a, err := s.Get(context.Background(), "drift")
	if err != nil {
		t.Fatal(err)
	}
	if a.Usage == nil || a.Usage.CPUPercent != 2 || a.Usage.MemBytes != 20 {
		t.Errorf("usage = %+v, want two containers of the source's sample", a.Usage)
	}
}

func TestRollupPrecedence(t *testing.T) {
	cases := []struct {
		in   []State
		want State
	}{
		{[]State{Running, Stopped}, Running},
		{[]State{Stopped, Stopped}, Stopped},
		{[]State{Running, Restarting}, Restarting},
		{[]State{Restarting, Unhealthy}, Unhealthy},
		{[]State{Unhealthy, Failed, Updating}, Failed},
		{[]State{Running, Updating}, Updating},
	}
	for _, c := range cases {
		if got := rollup(c.in); got != c.want {
			t.Errorf("rollup(%v) = %s, want %s", c.in, got, c.want)
		}
	}
}

func TestCondition(t *testing.T) {
	cases := []struct {
		state, health string
		exit          int
		oom           bool
		want          State
	}{
		{"running", "healthy", 0, false, Running},
		{"running", "starting", 0, false, Running},
		{"running", "unhealthy", 0, false, Unhealthy},
		{"restarting", "", 137, true, Restarting},
		{"exited", "", 0, false, Stopped},
		{"exited", "", 143, false, Stopped},
		{"exited", "", 1, false, Failed},
		{"exited", "", 137, true, Failed},
		{"dead", "", 0, false, Failed},
		{"created", "", 0, false, Stopped},
		{"paused", "", 0, false, Stopped},
	}
	for _, c := range cases {
		if got := condition(c.state, c.health, c.exit, c.oom); got != c.want {
			t.Errorf("condition(%s, %s, %d, %v) = %s, want %s", c.state, c.health, c.exit, c.oom, got, c.want)
		}
	}
}

func TestNamesIconsVersionsAndPorts(t *testing.T) {
	for in, want := range map[string]string{"uptime-kuma": "Uptime Kuma", "my_app.v2": "My App V2", "immich": "Immich"} {
		if got := prettify(in); got != want {
			t.Errorf("prettify(%q) = %q, want %q", in, got, want)
		}
	}
	for name, want := range map[string]string{"Home Assistant": "HA", "Immich": "Im", "X": "X", "uptime kuma": "UK", "Ölmühle": "Öl"} {
		if got := icon(name, "slug").Initials; got != want {
			t.Errorf("icon(%q) = %q, want %q", name, got, want)
		}
	}
	if a, b := icon("A", "immich"), icon("B", "immich"); a.Hue != b.Hue || a.Hue == "" {
		t.Errorf("hue follows the slug: %q %q", a.Hue, b.Hue)
	}
	for img, want := range map[string]string{
		"ghcr.io/immich-app/immich-server:v1.131.3":         "1.131.3",
		"docker.io/valkey/valkey:8-bookworm":                "8-bookworm",
		"localhost:5000/app":                                "latest",
		"redis:7.4@sha256:abc":                              "7.4",
		"docker.io/library/eclipse-mosquitto:version-2.0.1": "version-2.0.1",
	} {
		if got := version(img); got != want {
			t.Errorf("version(%q) = %q, want %q", img, got, want)
		}
	}
	main := Container{Ports: []Port{{Private: 53, Public: 53, Proto: "tcp"}, {Private: 53, Public: 53, Proto: "udp"}, {Private: 80, Public: 8080, Proto: "tcp"}}}
	other := Container{Ports: []Port{{Private: 3000, Public: 3000, Proto: "tcp"}}}
	if got := webPort(main, []Container{other, main}); got != 8080 {
		t.Errorf("webPort = %d, want 8080", got)
	}
	if got := ports([]docker.Port{{IP: "::", PrivatePort: 80, PublicPort: 8080, Type: "tcp"}, {IP: "0.0.0.0", PrivatePort: 80, PublicPort: 8080, Type: "tcp"}, {PrivatePort: 22, Type: "tcp"}}); len(got) != 2 || got[0].Private != 22 {
		t.Errorf("ports = %+v", got)
	}
	// Published on 127.0.0.1 and ::1 only: loopback. Also on 0.0.0.0: reachable, so not loopback.
	local := ports([]docker.Port{{IP: "127.0.0.1", PrivatePort: 3011, PublicPort: 3011, Type: "tcp"}, {IP: "::1", PrivatePort: 3011, PublicPort: 3011, Type: "tcp"}})
	if len(local) != 1 || !local[0].Loopback {
		t.Errorf("loopback ports = %+v", local)
	}
	mixed := ports([]docker.Port{{IP: "127.0.0.1", PrivatePort: 80, PublicPort: 8080, Type: "tcp"}, {IP: "0.0.0.0", PrivatePort: 80, PublicPort: 8080, Type: "tcp"}})
	if len(mixed) != 1 || mixed[0].Loopback {
		t.Errorf("mixed ports = %+v", mixed)
	}
}
