// @file server_test.go
// @description Tests the server wiring: health, security headers, the hidden dashboard, static serving and the placeholder page.
package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"
	kitmw "github.com/jessevl/frameer/go/middleware"
	kitstatic "github.com/jessevl/frameer/go/static"

	"yard/internal/config"
	"yard/internal/docker"
	"yard/internal/selfupdate"
	"yard/internal/testutil"
)

var testFrontend = fstest.MapFS{
	"index.html":             {Data: []byte("<!doctype html><title>Yard</title>")},
	"assets/index-abc123.js": {Data: []byte("console.log('yard')")},
}

func newTestServer(t *testing.T, cfg config.Config, frontend fstest.MapFS) *testutil.Server {
	t.Helper()
	if cfg.SecretKeyFile == "" {
		cfg.SecretKeyFile = filepath.Join(t.TempDir(), "secret.key")
	}
	if cfg.DataRoot == "" {
		cfg.DataRoot = t.TempDir() // metrics.db and the jobs logs stay out of the shared temp directory
	}
	// Server tests run on Windows and in CI without a host: always the example box.
	cfg.Host = config.HostFake
	return testutil.NewServer(t, func(app *tests.TestApp) { Setup(app, cfg, "1.2.3", frontend) })
}

func TestHealth(t *testing.T) {
	s := newTestServer(t, config.Config{}, testFrontend)
	rec := s.Get("/api/health")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("not JSON: %v (%s)", err, rec.Body)
	}
	if body["status"] != "ok" || body["version"] != "1.2.3" {
		t.Fatalf("unexpected body %v", body)
	}
	if rec.Header().Get("X-Frame-Options") != "DENY" || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("security headers missing: %v", rec.Header())
	}
}

func TestDashboardHiddenOutsideDev(t *testing.T) {
	s := newTestServer(t, config.Config{}, testFrontend)
	for _, p := range []string{"/_/", "/_", "/_/images/logo.svg"} {
		if rec := s.Get(p); rec.Code != http.StatusNotFound {
			t.Errorf("%s: status %d, want 404", p, rec.Code)
		}
	}
}

func TestDashboardAllowedWhenConfigured(t *testing.T) {
	s := newTestServer(t, config.Config{AllowAdminUI: true}, testFrontend)
	if rec := s.Get("/_/"); rec.Code == http.StatusNotFound {
		t.Fatalf("dashboard still hidden with AllowAdminUI")
	}
}

func TestAppRoutesGetIndex(t *testing.T) {
	s := newTestServer(t, config.Config{}, testFrontend)
	for _, p := range []string{"/", "/apps", "/storage/disks/data2"} {
		rec := s.Get(p)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<title>Yard</title>") {
			t.Errorf("%s: status %d body %q", p, rec.Code, rec.Body)
		}
		if got := rec.Header().Get("Cache-Control"); got != kitstatic.CacheRevalidate {
			t.Errorf("%s: cache %q", p, got)
		}
	}
}

func TestAssetsAreImmutable(t *testing.T) {
	s := newTestServer(t, config.Config{}, testFrontend)
	rec := s.Get("/assets/index-abc123.js")
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != kitstatic.CacheImmutable {
		t.Fatalf("status %d cache %q", rec.Code, rec.Header().Get("Cache-Control"))
	}
}

func TestMissingFileIs404(t *testing.T) {
	s := newTestServer(t, config.Config{}, testFrontend)
	if rec := s.Get("/assets/index-old999.js"); rec.Code != http.StatusNotFound {
		t.Fatalf("stale asset: status %d, want 404", rec.Code)
	}
}

func TestUnknownAPIIsJSON404(t *testing.T) {
	s := newTestServer(t, config.Config{}, testFrontend)
	rec := s.Get("/api/yard/nothing-here")
	if rec.Code != http.StatusNotFound || !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("status %d type %q", rec.Code, rec.Header().Get("Content-Type"))
	}
}

func TestPlaceholderWithoutFrontend(t *testing.T) {
	s := newTestServer(t, config.Config{}, fstest.MapFS{})
	rec := s.Get("/")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "backend is running") {
		t.Fatalf("status %d body %q", rec.Code, rec.Body)
	}
}

func TestAppIsNamedYard(t *testing.T) {
	s := newTestServer(t, config.Config{}, testFrontend)
	if name := s.App.Settings().Meta.AppName; name != "Yard" {
		t.Fatalf("app name %q", name)
	}
}

func TestAppsAndActivityAreWired(t *testing.T) {
	s := newTestServer(t, config.Config{}, testFrontend)
	for _, p := range []string{"/api/yard/apps", "/api/yard/docker/images", "/api/yard/activity", "/api/yard/updates", "/api/yard/apps/immich/history", "/api/yard/host/updates", "/api/yard/host/updates/docker"} {
		// 401, not 404: the route exists and asks for a sign-in.
		if rec := s.Get(p); rec.Code != http.StatusUnauthorized {
			t.Errorf("GET %s = %d, want 401", p, rec.Code)
		}
	}
}

// The wizard's footer: Docker and OS versions are for signed-in people only. The session check that sets
// e.Auth is exercised in internal/auth; here the middleware gets a request with and without an account.
func TestHealthVersionsOnlyWhenSignedIn(t *testing.T) {
	info := func(context.Context) (docker.Info, error) {
		return docker.Info{ServerVersion: "28.4.0", OperatingSystem: "Ubuntu 24.04.3 LTS"}, nil
	}
	answer := func(auth *core.Record) map[string]string {
		rec := httptest.NewRecorder()
		e := &core.RequestEvent{Event: router.Event{Request: httptest.NewRequest(http.MethodGet, "/api/health", nil), Response: rec}, Auth: auth}
		if err := kitmw.Health("1.2.3", healthInfo(info))(e); err != nil {
			t.Fatal(err)
		}
		var body map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("not JSON: %v (%s)", err, rec.Body)
		}
		return body
	}
	if body := answer(nil); body["docker"] != "" || body["os"] != "" || body["version"] != "1.2.3" {
		t.Fatalf("anonymous health leaks versions: %v", body)
	}
	app := testutil.NewApp(t)
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	if body := answer(core.NewRecord(users)); body["docker"] != "28.4.0" || body["os"] != "Ubuntu 24.04.3 LTS" {
		t.Fatalf("signed-in health = %v", body)
	}
}

// install.sh's token becomes the ghcr.io sign-in during start-up, before the first proxy start, and the file is gone.
func TestInstallTokenBecomesTheGhcrSignIn(t *testing.T) {
	root := t.TempDir()
	file := selfupdate.InstallTokenFile(root)
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("ghp_wiringToken\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := newTestServer(t, config.Config{DataRoot: root}, testFrontend)
	rec, err := s.App.FindFirstRecordByData("registry_credentials", "host", "ghcr.io")
	if err != nil {
		t.Fatalf("no ghcr.io sign-in after start-up: %v", err)
	}
	if rec.GetString("username") != "yard" || strings.Contains(rec.GetString("secret"), "ghp_wiringToken") {
		t.Fatalf("username %q, secret %q", rec.GetString("username"), rec.GetString("secret"))
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("the token file is still there: %v", err)
	}
}
