// @file api_test.go
// @description Endpoint tests for apps, logs, container inspect and the Docker pages against the example box, with access checks on every route.
package apps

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
	"yard/internal/fakehost"
	"yard/internal/testutil"
)

type harness struct {
	srv    *testutil.Server
	svc    *Service
	fake   *fakehost.Docker
	admin  string
	shares string
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{fake: fakeDocker()}
	h.fake.LogEvery = 10 * time.Millisecond
	h.srv = testutil.NewServer(t, func(app *tests.TestApp) {
		h.svc = New(app, h.fake, nil)
		app.OnServe().BindFunc(func(se *core.ServeEvent) error {
			h.svc.Routes(se.Router)
			return se.Next()
		})
	})
	_, h.admin = newUser(t, h.srv.App, "jelle", auth.RoleAdmin)
	_, h.shares = newUser(t, h.srv.App, "sam", auth.RoleMember)
	return h
}

func newUser(t *testing.T, app core.App, name, role string) (*core.Record, string) {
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
	return u, token
}

func (h *harness) get(ctx context.Context, path, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, path, nil)
	if token != "" {
		req.Header.Set("Authorization", token)
	}
	return h.srv.Do(req)
}

func (h *harness) getJSON(t *testing.T, path string, out any) {
	t.Helper()
	res := h.get(context.Background(), path, h.admin)
	if res.Code != http.StatusOK {
		t.Fatalf("GET %s = %d %s", path, res.Code, res.Body)
	}
	if err := json.Unmarshal(res.Body.Bytes(), out); err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
}

func TestEveryEndpointNeedsAnAdmin(t *testing.T) {
	h := newHarness(t)
	paths := []string{
		"/api/yard/apps", "/api/yard/apps/immich", "/api/yard/apps/immich/logs", "/api/yard/apps/immich/logs/stream",
		"/api/yard/containers/immich-immich-server-1", "/api/yard/docker/containers", "/api/yard/docker/images",
		"/api/yard/docker/volumes", "/api/yard/docker/networks", "/api/yard/docker/df",
	}
	for _, p := range paths {
		for _, c := range []struct {
			who, token string
			want       int
		}{{"nobody", "", http.StatusUnauthorized}, {"shares", h.shares, http.StatusForbidden}, {"admin", h.admin, http.StatusOK}} {
			// The stream only ends when the client goes; a short deadline stands in for that.
			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
			res := h.get(ctx, p, c.token)
			cancel()
			if res.Code != c.want {
				t.Errorf("%s as %s = %d, want %d", p, c.who, res.Code, c.want)
			}
		}
	}
}

func TestAppsEndpoints(t *testing.T) {
	h := newHarness(t)
	var l List
	h.getJSON(t, "/api/yard/apps", &l)
	if l.Counts.All != 9 || l.Counts.Attention != 1 || l.Counts.Unmanaged != 2 || l.System == nil {
		t.Errorf("list counts = %+v system=%v", l.Counts, l.System)
	}
	var a App
	h.getJSON(t, "/api/yard/apps/paperless", &a)
	if a.Slug != "paperless" || a.State != Restarting || len(a.Containers) != 4 || len(a.Containers[0].Mounts) == 0 {
		t.Errorf("paperless = %+v", a)
	}
	if res := h.get(context.Background(), "/api/yard/apps/nope", h.admin); res.Code != http.StatusNotFound {
		t.Errorf("unknown app = %d", res.Code)
	}
}

func TestInspectMasksSecrets(t *testing.T) {
	h := newHarness(t)
	res := h.get(context.Background(), "/api/yard/containers/paperless-webserver-1", h.admin)
	if res.Code != http.StatusOK {
		t.Fatalf("inspect = %d %s", res.Code, res.Body)
	}
	if strings.Contains(res.Body.String(), "do-not-leak") {
		t.Fatal("inspect answer carries a secret")
	}
	var v Inspect
	if err := json.Unmarshal(res.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{}
	masked := map[string]bool{}
	for _, e := range v.Env {
		env[e.Name], masked[e.Name] = e.Value, e.Masked
	}
	if !masked["PAPERLESS_SECRET_KEY"] || !masked["PAPERLESS_DBPASS"] || env["PAPERLESS_URL"] != "https://docs.local" || masked["TZ"] {
		t.Errorf("env = %+v", v.Env)
	}
	if v.App != "paperless" || v.Service != "webserver" || v.System || !v.State.OOMKilled || v.RestartCount != 3 || v.Limits.MemBytes != 2<<30 {
		t.Errorf("inspect = %+v", v)
	}
	if res := h.get(context.Background(), "/api/yard/containers/nope", h.admin); res.Code != http.StatusNotFound {
		t.Errorf("unknown container = %d", res.Code)
	}
}

func TestLogs(t *testing.T) {
	h := newHarness(t)
	var lines []LogLine
	h.getJSON(t, "/api/yard/apps/immich/logs?service=immich-server&tail=5", &lines)
	if len(lines) != 5 {
		t.Fatalf("%d lines, want 5", len(lines))
	}
	for i, l := range lines {
		if l.Service != "immich-server" || l.Container != "immich-immich-server-1" || l.Time.IsZero() || l.Text == "" {
			t.Errorf("line %d = %+v", i, l)
		}
	}

	lines = nil
	h.getJSON(t, "/api/yard/apps/immich/logs?tail=40", &lines)
	services := map[string]bool{}
	for i, l := range lines {
		services[l.Service] = true
		if i > 0 && l.Time.Before(lines[i-1].Time) {
			t.Fatalf("lines out of order at %d: %v before %v", i, l.Time, lines[i-1].Time)
		}
	}
	if len(lines) != 40 || len(services) < 2 {
		t.Errorf("merged: %d lines from %v", len(lines), services)
	}

	since := t0.Add(-2 * time.Minute)
	lines = nil
	h.getJSON(t, "/api/yard/apps/immich/logs?service=redis&since="+since.Format(time.RFC3339), &lines)
	for _, l := range lines {
		if l.Time.Before(since) {
			t.Errorf("line before since: %+v", l)
		}
	}

	for path, want := range map[string]int{
		"/api/yard/apps/immich/logs?service=nope":   http.StatusNotFound,
		"/api/yard/apps/nope/logs":                  http.StatusNotFound,
		"/api/yard/apps/immich/logs?tail=0":         http.StatusBadRequest,
		"/api/yard/apps/immich/logs?tail=9999999":   http.StatusBadRequest,
		"/api/yard/apps/immich/logs?since=tomorrow": http.StatusBadRequest,
	} {
		if res := h.get(context.Background(), path, h.admin); res.Code != want {
			t.Errorf("%s = %d, want %d", path, res.Code, want)
		}
	}
}

func TestLogStream(t *testing.T) {
	h := newHarness(t)
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	res := h.get(ctx, "/api/yard/apps/immich/logs/stream?service=immich-server", h.admin)
	if res.Code != http.StatusOK || res.Header().Get("Content-Type") != "text/event-stream" {
		t.Fatalf("stream = %d %q", res.Code, res.Header().Get("Content-Type"))
	}
	var n int
	for _, block := range strings.Split(res.Body.String(), "\n\n") {
		data, ok := strings.CutPrefix(block, "event: log\ndata: ")
		if !ok {
			continue
		}
		var l LogLine
		if err := json.Unmarshal([]byte(data), &l); err != nil || l.Service != "immich-server" {
			t.Fatalf("event %q: %v", block, err)
		}
		n++
	}
	if n < 3 {
		t.Errorf("%d lines in 300 ms with a line every 10 ms:\n%s", n, res.Body)
	}
}

func TestDockerPages(t *testing.T) {
	h := newHarness(t)
	var cs struct {
		Containers []DockerContainer `json:"containers"`
		Counts     ContainerCounts   `json:"counts"`
	}
	h.getJSON(t, "/api/yard/docker/containers", &cs)
	if cs.Counts != (ContainerCounts{Total: 19, Running: 17, Restarting: 1, Stopped: 1}) || len(cs.Containers) != 19 {
		t.Errorf("containers counts = %+v", cs.Counts)
	}
	for _, c := range cs.Containers {
		if c.Name == "watchtower" && (c.App != "watchtower" || c.Managed) {
			t.Errorf("watchtower row = %+v", c)
		}
		if c.Name == "drift-drift-1" && (c.App != "drift" || !c.Managed) {
			t.Errorf("drift row = %+v", c)
		}
	}

	var imgs struct {
		Images []DockerImage `json:"images"`
		Counts ImageCounts   `json:"counts"`
	}
	h.getJSON(t, "/api/yard/docker/images", &imgs)
	if imgs.Counts.Total != 39 || imgs.Counts.Dangling != 4 || imgs.Counts.InUse+imgs.Counts.Unused != 39 || imgs.Counts.Reclaimable <= 0 {
		t.Errorf("image counts = %+v", imgs.Counts)
	}
	for _, img := range imgs.Images {
		if len(img.Tags) == 1 && img.Tags[0] == "valkey/valkey:8-bookworm" && (img.Containers != 2 || len(img.Apps) != 2) {
			t.Errorf("valkey = %+v, used by drift and immich", img)
		}
	}

	var vols struct {
		Volumes []DockerVolume `json:"volumes"`
		Counts  VolumeCounts   `json:"counts"`
	}
	h.getJSON(t, "/api/yard/docker/volumes", &vols)
	if vols.Counts.Total != 18 || vols.Counts.InUse != 16 || vols.Counts.Unused != 2 || vols.Counts.Size <= 0 {
		t.Errorf("volume counts = %+v", vols.Counts)
	}
	for _, v := range vols.Volumes {
		if v.Name == "paperless_media" && (v.Apps[0] != "paperless" || v.Containers[0] != "paperless-webserver-1" || v.Size != 9400<<20) {
			t.Errorf("paperless_media = %+v", v)
		}
	}

	var nets struct {
		Networks []DockerNetwork `json:"networks"`
		Counts   NetworkCounts   `json:"counts"`
	}
	h.getJSON(t, "/api/yard/docker/networks", &nets)
	if nets.Counts.Total != 7 || nets.Counts.Unused != 1 {
		t.Errorf("network counts = %+v", nets.Counts)
	}
	for _, n := range nets.Networks {
		if n.Name == "none" && (!n.Builtin || n.InUse) {
			t.Errorf("none = %+v", n)
		}
		if n.Name == "immich_default" && (len(n.Containers) != 4 || n.Apps[0] != "immich" || n.Subnet != "172.19.0.0/16") {
			t.Errorf("immich_default = %+v", n)
		}
	}

	var df DF
	h.getJSON(t, "/api/yard/docker/df", &df)
	if df.Images.Count != 39 || df.Volumes.Count != 18 || df.Containers.Count != 19 || df.Total <= 0 || df.Images.Reclaimable <= 0 {
		t.Errorf("df = %+v", df)
	}
}
