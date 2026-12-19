// @file admin_test.go
// @description Tests for the Caddy admin client against a local HTTP server, and for the proxy container's command.
package network

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"

	"yard/internal/hostexec"
)

func TestHTTPAdminLoadAndReady(t *testing.T) {
	var gotBody, gotPath, gotType string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/load":
			b, _ := io.ReadAll(r.Body)
			gotBody, gotPath, gotType = string(b), r.Method+" "+r.URL.Path, r.Header.Get("Content-Type")
			if strings.Contains(gotBody, "bad") {
				http.Error(w, "loading config: bad", http.StatusBadRequest)
			}
		case "/config/":
			w.Write([]byte("{}"))
		case "/pki/ca/local":
			w.Write([]byte(`{"id":"local","root_certificate":"-----BEGIN CERTIFICATE-----\nAAA\n-----END CERTIFICATE-----\n"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	a, err := NewHTTPAdmin(srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if !a.Ready(ctx) {
		t.Error("not ready")
	}
	if err := a.Load(ctx, []byte(`{"apps":{}}`)); err != nil {
		t.Fatal(err)
	}
	if gotPath != "POST /load" || gotBody != `{"apps":{}}` || gotType != "application/json" {
		t.Errorf("load sent %q %q %q", gotPath, gotBody, gotType)
	}
	if err := a.Load(ctx, []byte(`bad`)); err == nil || !strings.Contains(err.Error(), "400") {
		t.Errorf("invalid config: %v", err)
	}
	pem, err := a.RootCertificate(ctx)
	if err != nil || !strings.Contains(string(pem), "BEGIN CERTIFICATE") {
		t.Errorf("root: %q %v", pem, err)
	}
}

func TestHTTPAdminIsLoopbackOnly(t *testing.T) {
	for _, bad := range []string{"http://192.168.1.5:2019", "http://example.com:2019", "https://127.0.0.1:2019", "127.0.0.1:2019"} {
		if _, err := NewHTTPAdmin(bad, nil); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if _, err := NewHTTPAdmin(DefaultAdminURL, nil); err != nil {
		t.Error(err)
	}
}

func TestHTTPAdminDown(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	a, _ := NewHTTPAdmin(url, nil)
	if a.Ready(context.Background()) {
		t.Error("closed server reads as ready")
	}
	if err := a.Load(context.Background(), []byte("{}")); err == nil || !strings.Contains(err.Error(), ErrProxyDown.Error()) {
		t.Errorf("err = %v", err)
	}
}

func dockerAllow() hostexec.Allowlist {
	return hostexec.Allowlist{"docker": {Path: "/usr/local/bin/docker"}}
}

func TestProxyRestartArgv(t *testing.T) {
	fake := hostexec.NewFake(hostexec.Options{Allow: dockerAllow()})
	p := NewProxy(fake, t.TempDir())
	fake.On(hostexec.Answer{}, "docker", "compose", "-p", "yard-proxy", "-f", p.ComposePath(), "restart")
	if err := p.Restart(context.Background(), "system"); err != nil {
		t.Fatal(err)
	}
	want := []string{"compose", "-p", "yard-proxy", "-f", p.ComposePath(), "restart"}
	if calls := fake.Calls(); len(calls) != 1 || !reflect.DeepEqual(calls[0].Args, want) || calls[0].Actor != "system" {
		t.Fatalf("calls = %+v", calls)
	}
}

func TestProxyEnsureRunningArgvAndComposeFile(t *testing.T) {
	dir := t.TempDir()
	fake := hostexec.NewFake(hostexec.Options{Allow: dockerAllow()})
	p := NewProxy(fake, dir)
	fake.On(hostexec.Answer{}, "docker", "compose", "-p", "yard-proxy", "-f", p.ComposePath(), "up", "-d")
	if err := p.EnsureRunning(context.Background(), "system"); err != nil {
		t.Fatal(err)
	}
	calls := fake.Calls()
	want := []string{"compose", "-p", "yard-proxy", "-f", p.ComposePath(), "up", "-d"}
	if len(calls) != 1 || calls[0].Name != "docker" || !reflect.DeepEqual(calls[0].Args, want) || calls[0].Actor != "system" {
		t.Fatalf("calls = %+v", calls)
	}
	b, err := os.ReadFile(p.ComposePath())
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"image: " + CaddyImage, "network_mode: host", "container_name: yard-proxy", p.DataDir() + ":/data", `"--resume"`} {
		if !strings.Contains(string(b), s) {
			t.Errorf("compose file lacks %q:\n%s", s, b)
		}
	}
	// A second call rewrites nothing and runs up -d again, which is a no-op for a matching container.
	if err := p.EnsureRunning(context.Background(), "system"); err != nil {
		t.Fatal(err)
	}
}

func TestProxyEnsureRunningReportsDockerFailure(t *testing.T) {
	fake := hostexec.NewFake(hostexec.Options{Allow: dockerAllow()})
	p := NewProxy(fake, t.TempDir())
	fake.On(hostexec.Answer{ExitCode: 1, Stderr: "port is already allocated"}, "docker", "compose", "-p", "yard-proxy", "-f", p.ComposePath(), "up", "-d")
	err := p.EnsureRunning(context.Background(), "system")
	if err == nil || !strings.Contains(err.Error(), "port is already allocated") {
		t.Errorf("err = %v", err)
	}
}

// The pinned image tag and proxy/VERSION (which the release workflow publishes under) must never drift apart.
func TestCaddyImageMatchesProxyVersion(t *testing.T) {
	raw, err := os.ReadFile("../../../proxy/VERSION")
	if err != nil {
		t.Fatal(err)
	}
	if want := "ghcr.io/jessevl/yard-proxy:" + strings.TrimSpace(string(raw)); CaddyImage != want {
		t.Errorf("CaddyImage %q, proxy/VERSION says %q", CaddyImage, want)
	}
	df, err := os.ReadFile("../../../proxy/Dockerfile")
	if err != nil {
		t.Fatal(err)
	}
	tag := strings.TrimSpace(string(raw))
	caddy := tag[:strings.LastIndex(tag, "-")]
	if !strings.Contains(string(df), "caddy:"+caddy+"-builder") || !strings.Contains(string(df), "xcaddy build v"+caddy) {
		t.Errorf("proxy/Dockerfile does not build Caddy %s", caddy)
	}
	for _, p := range Providers {
		if !strings.Contains(string(df), "github.com/caddy-dns/"+p.CaddyModule+"@") {
			t.Errorf("proxy/Dockerfile lacks the module for %s", p.ID)
		}
	}
}
