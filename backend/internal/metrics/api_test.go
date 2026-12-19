// @file api_test.go
// @description Endpoint tests for the metrics API against a temporary PocketBase app and the example box: authorization, answers, history and the storage estimate.
package metrics

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"

	"yard/internal/auth"
	"yard/internal/disks"
	"yard/internal/fakehost"
	"yard/internal/hostexec"
	"yard/internal/sysbus"
	"yard/internal/testutil"
)

type harness struct {
	srv           *testutil.Server
	c             *Collector
	admin, shares string
}

// newHarness builds a collector on the example box without starting its loops; tests sample by hand.
func newHarness(t *testing.T, now func() time.Time) *harness {
	t.Helper()
	h := &harness{}
	box := fakehost.New(now, hostexec.Options{})
	h.srv = testutil.NewServer(t, func(app *tests.TestApp) {
		c, err := New(app, Options{
			DataRoot: t.TempDir(), Source: NewFakeSource(now), Docker: box.Docker, Bus: sysbus.NewFake(sysbus.Options{}),
			Devices: func(ctx context.Context) ([]disks.Device, error) { return disks.Inventory(ctx, box.Exec, "system") },
			Fake:    true, Now: now,
		})
		if err != nil {
			t.Fatal(err)
		}
		h.c = c
		app.OnServe().BindFunc(func(se *core.ServeEvent) error {
			c.Routes(se.Router)
			return se.Next()
		})
	})
	t.Cleanup(func() { _ = h.c.Close() })
	h.admin = user(t, h.srv.App, "jelle", auth.RoleAdmin)
	h.shares = user(t, h.srv.App, "sam", auth.RoleMember)
	return h
}

func user(t *testing.T, app core.App, name, role string) string {
	t.Helper()
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	u := core.NewRecord(users)
	u.Set("linuxName", name)
	u.Set("role", role)
	u.SetPassword("a long password for " + name)
	if err := app.Save(u); err != nil {
		t.Fatal(err)
	}
	token, err := u.NewAuthToken()
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func (h *harness) get(t *testing.T, path, token string, out any) int {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if token != "" {
		req.Header.Set("Authorization", token)
	}
	rec := h.srv.Do(req)
	if out != nil && rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
	}
	return rec.Code
}

func (h *harness) sample(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	if err := h.c.sampleContainers(ctx); err != nil {
		t.Fatal(err)
	}
	if err := h.c.sampleHost(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestEndpointsNeedAdmin(t *testing.T) {
	h := newHarness(t, time.Now)
	h.sample(t)
	id := h.c.ContainersLatest()[0].ID
	for _, p := range []string{
		"/api/yard/host/summary", "/api/yard/metrics/host/current", "/api/yard/metrics/host?range=1h",
		"/api/yard/metrics/containers/" + id, "/api/yard/metrics/projects/immich",
		"/api/yard/storage/summary",
	} {
		if code := h.get(t, p, "", nil); code != http.StatusUnauthorized {
			t.Errorf("%s without a session: %d", p, code)
		}
		if code := h.get(t, p, h.shares, nil); code != http.StatusForbidden {
			t.Errorf("%s as shares-only: %d", p, code)
		}
		if code := h.get(t, p, h.admin, nil); code != http.StatusOK {
			t.Errorf("%s as admin: %d", p, code)
		}
	}
}

func TestCurrentBeforeFirstSample(t *testing.T) {
	h := newHarness(t, time.Now)
	if code := h.get(t, "/api/yard/metrics/host/current", h.admin, nil); code != http.StatusServiceUnavailable {
		t.Errorf("before the first sample: %d", code)
	}
}

func TestSummaryAndCurrent(t *testing.T) {
	h := newHarness(t, time.Now)
	var subs []HostSample
	h.c.OnHostSample(func(s HostSample) { subs = append(subs, s) })
	h.sample(t)
	if len(subs) != 1 {
		t.Errorf("subscribers got %d samples", len(subs))
	}

	var s Summary
	h.get(t, "/api/yard/host/summary", h.admin, &s)
	if s.Hostname != "orchard" || s.OS != "Ubuntu 24.04.3 LTS" || s.Docker != "28.4.0" || s.CPU.Model != "Intel N100" ||
		s.CPU.Cores != 4 || s.MemTotal != fakeMemTotal || s.Interface != "enp1s0" || s.Speed != 1000 || !s.ExampleBox {
		t.Errorf("summary: %+v", s)
	}
	if days := s.Uptime / 86400; days != 23 {
		t.Errorf("uptime %d days", days)
	}

	var cur HostSample
	h.get(t, "/api/yard/metrics/host/current", h.admin, &cur)
	// Apps memory comes from the containers: internal/fakehost's add up to about 7.1 GB.
	near(t, "apps GB", float64(cur.Mem.Apps)/1e9, 7.1, 0.1)
	near(t, "system GB", float64(cur.Mem.System)/1e9, 1.4, 0.1)

	cs := h.c.ContainersLatest()
	var immichCPU float64
	for _, c := range cs {
		if c.Project == "immich" {
			immichCPU += c.CPU
		}
	}
	// Immich at 11.4 % CPU.
	near(t, "immich CPU", immichCPU, 11.4, 1.5)
	got, ok := h.c.ContainerLatest(cs[0].ID[:12])
	if !ok || got.Name != cs[0].Name {
		t.Errorf("ContainerLatest by short ID: %v %+v", ok, got)
	}
}

func TestHistory(t *testing.T) {
	now := time.Now()
	clock := func() time.Time { return now }
	h := newHarness(t, clock)
	for i := 0; i < 3; i++ {
		h.sample(t)
		now = now.Add(30 * time.Second)
	}
	var hist History
	if code := h.get(t, "/api/yard/metrics/host?range=1h&series=cpu,mem_used,core.0", h.admin, &hist); code != http.StatusOK {
		t.Fatalf("host history: %d", code)
	}
	if hist.Res != ResRaw || hist.Step != 10 || len(hist.Series["cpu"]) != 3 || len(hist.Series["core.0"]) != 3 {
		t.Errorf("host history: %+v", hist)
	}
	if code := h.get(t, "/api/yard/metrics/projects/immich?range=24h", h.admin, &hist); code != http.StatusOK {
		t.Fatalf("project history: %d", code)
	}
	if hist.Res != ResRaw || hist.Step != 300 || len(hist.Series["cpu"]) == 0 || len(hist.Series["mem"]) == 0 {
		t.Errorf("project history: %+v", hist)
	}
	for path, want := range map[string]int{
		"/api/yard/metrics/host?range=2h":                                                      http.StatusBadRequest,
		"/api/yard/metrics/host?series=cpu,Mem%20used":                                         http.StatusBadRequest,
		"/api/yard/metrics/host?series=" + strings.Repeat("a,", 30) + strings.Repeat("b,", 30): http.StatusOK, // duplicates collapse
		"/api/yard/metrics/containers/nothex":                                                  http.StatusBadRequest,
		"/api/yard/metrics/containers/0123456789ab":                                            http.StatusNotFound,
		"/api/yard/metrics/projects/nosuchapp":                                                 http.StatusNotFound,
	} {
		if code := h.get(t, path, h.admin, nil); code != want {
			t.Errorf("%s: %d, want %d", path, code, want)
		}
	}
}

func TestStorageSummaryWithExampleHistory(t *testing.T) {
	now := time.Date(2026, 10, 22, 9, 0, 0, 0, time.UTC)
	h := newHarness(t, func() time.Time { return now })
	h.sample(t)
	if err := h.c.backfill(context.Background()); err != nil {
		t.Fatal(err)
	}
	var s StorageSummary
	if code := h.get(t, "/api/yard/storage/summary", h.admin, &s); code != http.StatusOK {
		t.Fatalf("storage summary: %d", code)
	}
	near(t, "storage TB", float64(s.Total.Size)/1e12, 12.5, 0.05)
	near(t, "used TB", float64(s.Total.Used)/1e12, 7.4, 0.05)
	if s.FullInMonths == nil || *s.FullInMonths != 9 {
		t.Errorf("full in %v months, want about 9", s.FullInMonths)
	}
	var data1 FSUsage
	for _, f := range s.Filesystems {
		if f.Mount == "/mnt/data1" {
			data1 = f
		}
	}
	if data1.Disk != "sda" || data1.Model != "WDC WD80EFZZ-68BTXN0" {
		t.Errorf("data1 not joined with lsblk: %+v", data1)
	}

	// The backfill gives every range something to draw, and does not run twice.
	for _, r := range []string{"24h", "7d", "30d", "1y"} {
		var hist History
		h.get(t, "/api/yard/metrics/host?range="+r, h.admin, &hist)
		if len(hist.Series["cpu"]) < 20 {
			t.Errorf("%s: %d points", r, len(hist.Series["cpu"]))
		}
	}
	if empty, _ := h.c.store.empty(context.Background()); empty {
		t.Error("store still empty after the backfill")
	}
}
