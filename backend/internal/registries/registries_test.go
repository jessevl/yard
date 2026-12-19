// @file registries_test.go
// @description Tests for private registry sign-ins: sealed at rest, masked in reads, never in the audit log, the docker config file, the endpoint guards, the registry test, and the exact env docker commands get.
package registries

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"

	"yard/internal/auth"
	"yard/internal/hostexec"
	"yard/internal/hostfs"
	"yard/internal/secrets"
	"yard/internal/testutil"
	"yard/internal/updates"
)

const token = "ghp_SuperSecretToken123"

type harness struct {
	srv   *testutil.Server
	svc   *Service
	root  string
	admin string
	other string
	reg   *httptest.Server
}

// registryDouble accepts user:ghp_… through a Bearer token endpoint.
func registryDouble(t *testing.T) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		u, p, ok := r.BasicAuth()
		if !ok || u != "jelle" || p != token {
			http.Error(w, "denied", http.StatusUnauthorized)
			return
		}
		w.Write([]byte(`{"token":"ok"}`))
	})
	mux.HandleFunc("/v2/", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer ok" {
			w.Header().Set("WWW-Authenticate", `Bearer realm="`+srv.URL+`/token",service="reg"`)
			w.WriteHeader(http.StatusUnauthorized)
		}
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{root: t.TempDir()}
	h.reg = registryDouble(t)
	fsys, err := hostfs.New(hostfs.Options{Root: h.root})
	if err != nil {
		t.Fatal(err)
	}
	box, err := secrets.New(bytes.Repeat([]byte{9}, 32))
	if err != nil {
		t.Fatal(err)
	}
	client := &updates.Registry{BaseURL: func(string) string { return h.reg.URL }}
	h.srv = testutil.NewServer(t, func(app *tests.TestApp) {
		h.svc = New(app, box, fsys, client, "")
		app.OnServe().BindFunc(func(se *core.ServeEvent) error {
			h.svc.Routes(se.Router)
			return se.Next()
		})
	})
	h.admin = user(t, h.srv.App, "jelle", auth.RoleAdmin)
	h.other = user(t, h.srv.App, "sam", auth.RoleMember)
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
	tok, err := u.NewAuthToken()
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func (h *harness) do(method, path, tok string, body any) *httptest.ResponseRecorder {
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest(method, path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	if tok != "" {
		req.Header.Set("Authorization", tok)
	}
	return h.srv.Do(req)
}

func TestEveryEndpointNeedsAnAdmin(t *testing.T) {
	h := newHarness(t)
	for _, ep := range []struct{ method, path string }{
		{"GET", "/api/yard/registries"}, {"POST", "/api/yard/registries"},
		{"POST", "/api/yard/registries/ghcr.io/test"}, {"DELETE", "/api/yard/registries/ghcr.io"},
	} {
		if rec := h.do(ep.method, ep.path, "", map[string]string{}); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without a token: %d", ep.method, ep.path, rec.Code)
		}
		if rec := h.do(ep.method, ep.path, h.other, map[string]string{}); rec.Code != http.StatusForbidden {
			t.Errorf("%s %s as shares: %d", ep.method, ep.path, rec.Code)
		}
	}
}

func TestAddSealsMasksAndWritesTheDockerConfig(t *testing.T) {
	h := newHarness(t)
	rec := h.do("POST", "/api/yard/registries", h.admin, map[string]string{"host": "https://GHCR.io/", "username": "jelle", "secret": token})
	if rec.Code != 200 || strings.Contains(rec.Body.String(), token) || !strings.Contains(rec.Body.String(), `"host":"ghcr.io"`) {
		t.Fatalf("add: %d %s", rec.Code, rec.Body)
	}
	list := h.do("GET", "/api/yard/registries", h.admin, nil)
	if list.Code != 200 || strings.Contains(list.Body.String(), token) || !strings.Contains(list.Body.String(), Mask) {
		t.Fatalf("list: %d %s", list.Code, list.Body)
	}
	// Sealed at rest, and not under the plain value anywhere in the database record.
	r, err := h.srv.App.FindFirstRecordByData("registry_credentials", "host", "ghcr.io")
	if err != nil {
		t.Fatal(err)
	}
	if sealed := r.GetString("secret"); sealed == "" || strings.Contains(sealed, token) {
		t.Errorf("stored secret = %q", sealed)
	}
	// The docker config has the auth entry, and only in Yard's directory.
	cfgPath := filepath.Join(h.root, "srv/yard/registries/config.json")
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Auths map[string]struct{ Auth string }
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	want := base64.StdEncoding.EncodeToString([]byte("jelle:" + token))
	if cfg.Auths["ghcr.io"].Auth != want {
		t.Errorf("config auths = %s", raw)
	}
	if runtime.GOOS != "windows" {
		if fi, _ := os.Stat(cfgPath); fi.Mode().Perm() != 0o600 {
			t.Errorf("config.json mode = %v", fi.Mode().Perm())
		}
		if fi, _ := os.Stat(filepath.Dir(cfgPath)); fi.Mode().Perm() != 0o700 {
			t.Errorf("directory mode = %v", fi.Mode().Perm())
		}
	}
	// The audit log names the registry and user, never the secret.
	audits, err := h.srv.App.FindAllRecords("audit")
	if err != nil || len(audits) == 0 {
		t.Fatalf("audit: %d %v", len(audits), err)
	}
	for _, a := range audits {
		if b, _ := json.Marshal(a); strings.Contains(string(b), token) || strings.Contains(string(b), want) {
			t.Errorf("audit record leaks the secret: %s", b)
		}
	}
}

func TestDockerHubUsesItsHistoricalConfigKey(t *testing.T) {
	h := newHarness(t)
	if _, err := h.svc.Add(context.Background(), "t", "index.docker.io", "me", "pw"); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(h.root, "srv/yard/registries/config.json"))
	if !strings.Contains(string(raw), `"https://index.docker.io/v1/"`) {
		t.Errorf("config = %s", raw)
	}
	if _, ok := h.svc.Lookup("docker.io"); !ok {
		t.Error("Lookup(docker.io) found nothing")
	}
}

func TestAddValidatesAndKeepsTheSecretOnEdit(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	for _, bad := range [][3]string{{"not a host", "u", "p"}, {"ghcr.io", "", "p"}, {"ghcr.io", "a:b", "p"}, {"ghcr.io", "u", ""}, {"ghcr.io", "u", "a\nb"}} {
		if _, err := h.svc.Add(ctx, "t", bad[0], bad[1], bad[2]); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
	if _, err := h.svc.Add(ctx, "t", "ghcr.io", "jelle", token); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.Add(ctx, "t", "ghcr.io", "renamed", Mask); err != nil {
		t.Fatal(err)
	}
	c, ok := h.svc.Lookup("ghcr.io")
	if !ok || c.Username != "renamed" || c.Secret != token {
		t.Errorf("after edit: %+v %v", c, ok)
	}
	if n, _ := h.srv.App.CountRecords("registry_credentials"); n != 1 {
		t.Errorf("%d records, want 1", n)
	}
}

func TestTestUsesTheStoredSignIn(t *testing.T) {
	h := newHarness(t)
	if rec := h.do("POST", "/api/yard/registries/ghcr.io/test", h.admin, nil); rec.Code != 404 {
		t.Errorf("no sign-in stored: %d", rec.Code)
	}
	h.do("POST", "/api/yard/registries", h.admin, map[string]string{"host": "ghcr.io", "username": "jelle", "secret": token})
	rec := h.do("POST", "/api/yard/registries/ghcr.io/test", h.admin, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Errorf("good sign-in: %d %s", rec.Code, rec.Body)
	}
	h.do("POST", "/api/yard/registries", h.admin, map[string]string{"host": "ghcr.io", "username": "jelle", "secret": "wrong"})
	rec = h.do("POST", "/api/yard/registries/ghcr.io/test", h.admin, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"ok":false`) || strings.Contains(rec.Body.String(), "wrong") {
		t.Errorf("bad sign-in: %d %s", rec.Code, rec.Body)
	}
}

func TestRemoveDeletesTheRecordAndTheFile(t *testing.T) {
	h := newHarness(t)
	h.do("POST", "/api/yard/registries", h.admin, map[string]string{"host": "ghcr.io", "username": "jelle", "secret": token})
	if h.svc.ConfigDir() != DefaultDir {
		t.Errorf("ConfigDir = %q", h.svc.ConfigDir())
	}
	if rec := h.do("DELETE", "/api/yard/registries/ghcr.io", h.admin, nil); rec.Code != 204 {
		t.Fatalf("remove: %d %s", rec.Code, rec.Body)
	}
	if rec := h.do("DELETE", "/api/yard/registries/ghcr.io", h.admin, nil); rec.Code != 404 {
		t.Errorf("remove twice: %d", rec.Code)
	}
	if _, err := os.Stat(filepath.Join(h.root, "srv/yard/registries/config.json")); !os.IsNotExist(err) {
		t.Errorf("config.json still there: %v", err)
	}
	if h.svc.ConfigDir() != "" {
		t.Errorf("ConfigDir = %q after removing the last sign-in", h.svc.ConfigDir())
	}
}

func TestRunnerPointsDockerAtYardsConfigOnly(t *testing.T) {
	h := newHarness(t)
	fake := hostexec.NewFake(hostexec.Options{Allow: hostexec.Allowlist{"docker": {Path: "/usr/bin/docker"}, "restic": {Path: "/usr/bin/restic"}}})
	pull := []string{"compose", "-p", "app", "--project-directory", "/srv/yard/apps/app", "pull"}
	fake.On(hostexec.Answer{}, "docker", pull...)
	fake.On(hostexec.Answer{}, "restic", "version")
	run := Runner{Inner: fake, Dir: h.svc}
	ctx := context.Background()

	// No sign-in stored: the command is exactly what it was, with no Env.
	if _, err := run.Run(ctx, hostexec.Cmd{Name: "docker", Args: pull}); err != nil {
		t.Fatal(err)
	}
	if got := fake.Calls()[0].Env; len(got) != 0 {
		t.Errorf("env without sign-ins = %v", got)
	}
	if _, err := h.svc.Add(ctx, "t", "ghcr.io", "jelle", token); err != nil {
		t.Fatal(err)
	}
	if _, err := run.Run(ctx, hostexec.Cmd{Name: "docker", Args: pull}); err != nil {
		t.Fatal(err)
	}
	if _, err := run.Run(ctx, hostexec.Cmd{Name: "restic", Args: []string{"version"}}); err != nil {
		t.Fatal(err)
	}
	calls := fake.Calls()
	if got := calls[1].Env; len(got) != 1 || got[0] != "DOCKER_CONFIG=/srv/yard/registries" {
		t.Errorf("docker env = %v", got)
	}
	if strings.Join(calls[1].Args, " ") != strings.Join(pull, " ") {
		t.Errorf("argv changed: %v", calls[1].Args)
	}
	if len(calls[2].Env) != 0 {
		t.Errorf("restic env = %v", calls[2].Env)
	}
	for _, c := range calls {
		if strings.Contains(c.Line(), token) {
			t.Errorf("secret in %q", c.Line())
		}
	}
}

func TestAddFromInstallStoresTheGhcrSignInSealedAndWritesTheConfig(t *testing.T) {
	h := newHarness(t)
	if h.svc.ConfigDir() != "" {
		t.Fatal("config dir set before any sign-in")
	}
	if err := h.svc.AddFromInstall(context.Background(), token); err != nil {
		t.Fatal(err)
	}
	views, _ := h.svc.List()
	if len(views) != 1 || views[0].Host != "ghcr.io" || views[0].Username != "yard" || views[0].Secret != Mask {
		t.Fatalf("list = %+v", views)
	}
	rec, err := h.srv.App.FindFirstRecordByData("registry_credentials", "host", "ghcr.io")
	if err != nil || strings.Contains(rec.GetString("secret"), token) || rec.GetString("secret") == "" {
		t.Fatalf("secret not sealed: %v", err)
	}
	if cred, ok := h.svc.Lookup("ghcr.io"); !ok || cred.Secret != token || cred.Username != "yard" {
		t.Fatalf("lookup = %+v %v", cred, ok)
	}
	if h.svc.ConfigDir() == "" {
		t.Fatal("DOCKER_CONFIG would not be set")
	}
	raw, err := os.ReadFile(filepath.Join(h.root, DefaultDir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Auths map[string]map[string]string `json:"auths"`
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	want := base64.StdEncoding.EncodeToString([]byte("yard:" + token))
	if cfg.Auths["ghcr.io"]["auth"] != want {
		t.Fatalf("config = %s", raw)
	}
	logs, _ := h.srv.App.FindAllRecords("audit")
	found := false
	for _, r := range logs {
		if strings.Contains(fmt.Sprint(r.PublicExport()), token) {
			t.Fatal("the token is in an audit record")
		}
		found = found || (r.GetString("action") == "registry.save" && r.GetString("actor") == "install" && r.GetString("target") == "ghcr.io")
	}
	if !found {
		t.Error("no registry.save audit record with actor install")
	}
}

func TestAddFromInstallLeavesAnExistingGhcrSignInAndOtherRegistriesAlone(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	if _, err := h.svc.Add(ctx, "jelle", "docker.io", "hubuser", "hub-secret"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.Add(ctx, "jelle", "ghcr.io", "jelle", "own-token"); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.AddFromInstall(ctx, token); err != nil {
		t.Fatal(err)
	}
	if c, ok := h.svc.Lookup("ghcr.io"); !ok || c.Username != "jelle" || c.Secret != "own-token" {
		t.Fatalf("ghcr.io sign-in changed: %+v", c)
	}
	if c, ok := h.svc.Lookup("docker.io"); !ok || c.Username != "hubuser" || c.Secret != "hub-secret" {
		t.Fatalf("docker.io sign-in changed: %+v", c)
	}

	// Another registry present, no ghcr.io: the new sign-in is added next to it.
	h2 := newHarness(t)
	if _, err := h2.svc.Add(ctx, "jelle", "docker.io", "hubuser", "hub-secret"); err != nil {
		t.Fatal(err)
	}
	if err := h2.svc.AddFromInstall(ctx, token); err != nil {
		t.Fatal(err)
	}
	views, _ := h2.svc.List()
	if len(views) != 2 {
		t.Fatalf("list = %+v", views)
	}
	if c, _ := h2.svc.Lookup("docker.io"); c.Secret != "hub-secret" {
		t.Fatalf("docker.io sign-in changed: %+v", c)
	}
}

func TestAddFromInstallRefusesAnUnusableToken(t *testing.T) {
	h := newHarness(t)
	if err := h.svc.AddFromInstall(context.Background(), "a\nb"); err == nil {
		t.Fatal("a token with a newline was stored")
	}
	if views, _ := h.svc.List(); len(views) != 0 {
		t.Fatalf("list = %+v", views)
	}
}
