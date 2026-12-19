// @file tailscale_test.go
// @description Tests for Tailscale management: the exact commands, repository files and unit calls of the install job, sign-in, status, certificates, endpoint access, and the local API client.
package remote

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"

	"yard/internal/auth"
	"yard/internal/hostexec"
	"yard/internal/hostfs"
	"yard/internal/jobs"
	"yard/internal/sysbus"
	"yard/internal/testutil"
)

type harness struct {
	t      *testing.T
	srv    *testutil.Server
	svc    *Service
	exec   *hostexec.Fake
	bus    *sysbus.Fake
	api    *FakeAPI
	jobs   *jobs.Runner
	root   string // the fake host root
	certs  string
	fetch  []string
	changs int
	admin  string
	shares string
}

const osUbuntu = "PRETTY_NAME=\"Ubuntu 24.04.3 LTS\"\nID=ubuntu\nVERSION_CODENAME=noble\n"

func newHarness(t *testing.T, osRelease string) *harness {
	t.Helper()
	h := &harness{t: t, exec: hostexec.NewFake(hostexec.Options{}), bus: sysbus.NewFake(sysbus.Options{}), api: &FakeAPI{}, root: t.TempDir(), certs: t.TempDir()}
	// The directories exist on a real Ubuntu or Debian host; hostfs writes files, not directories.
	for _, d := range []string{"etc/apt/sources.list.d", "usr/share/keyrings"} {
		if err := os.MkdirAll(filepath.Join(h.root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	fsys, err := hostfs.New(hostfs.Options{Root: h.root})
	if err != nil {
		t.Fatal(err)
	}
	if osRelease != "" {
		if err := fsys.WriteFile("test", "/etc/os-release", []byte(osRelease), 0o644, nil); err != nil {
			t.Fatal(err)
		}
	}
	h.srv = testutil.NewServer(t, func(app *tests.TestApp) {
		runner, err := jobs.New(app, jobs.Options{DataRoot: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		runner.ShutdownOnCleanup(t)
		h.jobs = runner
		h.svc = New(Options{
			Exec: h.exec, Bus: h.bus, Files: fsys, API: h.api, Jobs: runner,
			CertDir: h.certs, CertDirInProxy: "/data/ts", PollEvery: time.Millisecond,
			Fetch: func(_ context.Context, url string) ([]byte, error) {
				h.fetch = append(h.fetch, url)
				return []byte(strings.Repeat("k", 200)), nil
			},
			OnCertChange: func(string) { h.changs++ },
		})
		app.OnServe().BindFunc(func(se *core.ServeEvent) error {
			h.svc.Routes(se.Router)
			return se.Next()
		})
	})
	h.admin = newUser(t, h.srv.App, "jelle", auth.RoleAdmin)
	h.shares = newUser(t, h.srv.App, "sam", auth.RoleMember)
	return h
}

func newUser(t *testing.T, app core.App, name, role string) string {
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

func (h *harness) notInstalled() {
	h.bus.SetUnit(sysbus.UnitStatus{Name: Unit, LoadState: "not-found", ActiveState: "inactive", SubState: "dead"})
}

func (h *harness) post(path, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, nil)
	if token != "" {
		req.Header.Set("Authorization", token)
	}
	return h.srv.Do(req)
}

func (h *harness) get(path, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if token != "" {
		req.Header.Set("Authorization", token)
	}
	return h.srv.Do(req)
}

// argv returns the commands the fake runner got, as "name arg arg".
func (h *harness) argv() []string {
	var out []string
	for _, c := range h.exec.Calls() {
		out = append(out, c.Line())
	}
	return out
}

func running(name string, certDomains ...string) APIStatus {
	return APIStatus{
		BackendState: StateRunning, CertDomains: certDomains,
		Self: &Peer{HostName: "orchard", DNSName: name + ".", OS: "linux", TailscaleIPs: []string{"100.64.0.1"}, Online: true},
		CurrentTailnet: &struct {
			Name            string `json:"Name"`
			MagicDNSSuffix  string `json:"MagicDNSSuffix"`
			MagicDNSEnabled bool   `json:"MagicDNSEnabled"`
		}{Name: "jelle@example.com", MagicDNSSuffix: "tail1234.ts.net", MagicDNSEnabled: true},
	}
}

func TestInstallRunsTheExactCommandsAndWritesTheRepository(t *testing.T) {
	h := newHarness(t, osUbuntu)
	h.notInstalled()
	env := []string{"DEBIAN_FRONTEND=noninteractive"}
	h.exec.On(hostexec.Answer{Stdout: "Hit:1 https://pkgs.tailscale.com/stable/ubuntu noble InRelease\n"}, "apt-get", "update",
		"-o", "Dir::Etc::sourcelist=sources.list.d/tailscale.list", "-o", "Dir::Etc::sourceparts=-", "-o", "APT::Get::List-Cleanup=0")
	h.exec.On(hostexec.Answer{Stdout: "Setting up tailscale\n"}, "apt-get", "install", "-y", "tailscale")

	rec := h.post("/api/yard/tailscale/install", h.admin)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var out map[string]string
	json.Unmarshal(rec.Body.Bytes(), &out)
	select {
	case <-h.jobs.Done(out["job"]):
	case <-time.After(20 * time.Second):
		t.Fatal("the install job did not finish")
	}
	job, err := h.srv.App.FindRecordById("jobs", out["job"])
	if err != nil || job.GetString("status") != "succeeded" || job.GetString("resource") != "host:apt" || job.GetString("kind") != "tailscale.install" {
		t.Fatalf("job %v %v: %s", job, err, job.GetString("error"))
	}
	want := []string{
		"apt-get update -o Dir::Etc::sourcelist=sources.list.d/tailscale.list -o Dir::Etc::sourceparts=- -o APT::Get::List-Cleanup=0",
		"apt-get install -y tailscale",
	}
	if got := h.argv(); !reflect.DeepEqual(got, want) {
		t.Fatalf("commands:\n%s", strings.Join(got, "\n"))
	}
	for _, c := range h.exec.Calls() {
		if !reflect.DeepEqual(c.Env, env) || !strings.HasPrefix(c.Actor, "user:") {
			t.Errorf("env %v actor %q", c.Env, c.Actor)
		}
	}
	if !reflect.DeepEqual(h.fetch, []string{"https://pkgs.tailscale.com/stable/ubuntu/noble.noarmor.gpg"}) {
		t.Errorf("fetched %v", h.fetch)
	}
	list, err := os.ReadFile(filepath.Join(h.root, "etc/apt/sources.list.d/tailscale.list"))
	if err != nil || string(list) != "deb [signed-by=/usr/share/keyrings/tailscale-archive-keyring.gpg] https://pkgs.tailscale.com/stable/ubuntu noble main\n" {
		t.Errorf("sources list %q %v", list, err)
	}
	if key, err := os.ReadFile(filepath.Join(h.root, "usr/share/keyrings/tailscale-archive-keyring.gpg")); err != nil || len(key) != 200 {
		t.Errorf("keyring %d bytes %v", len(key), err)
	}
	var started bool
	for _, c := range h.bus.Calls() {
		if c.Method == "StartUnit" && c.Args[0] == Unit && strings.HasPrefix(c.Actor, "user:") {
			started = true
		}
	}
	if !started {
		t.Error("tailscaled was not started over D-Bus")
	}
}

func TestInstallIsANoOpWhenInstalled(t *testing.T) {
	h := newHarness(t, osUbuntu) // the fake box already runs tailscaled
	j, err := h.svc.Install("user:x")
	if err != nil {
		t.Fatal(err)
	}
	<-h.jobs.Done(j.ID)
	if got := h.argv(); len(got) != 0 || len(h.fetch) != 0 {
		t.Errorf("commands %v fetched %v", got, h.fetch)
	}
}

func TestInstallRefusesUnknownDistributions(t *testing.T) {
	for _, osr := range []string{"ID=fedora\nVERSION_CODENAME=\n", "ID=ubuntu\nVERSION_CODENAME=no ble\n", "", "ID=debian\nVERSION_CODENAME=../../etc\n"} {
		h := newHarness(t, osr)
		h.notInstalled()
		j, err := h.svc.Install("user:x")
		if err != nil {
			t.Fatal(err)
		}
		<-h.jobs.Done(j.ID)
		job, _ := h.srv.App.FindRecordById("jobs", j.ID)
		if job.GetString("status") != "failed" || len(h.argv()) != 0 || len(h.fetch) != 0 {
			t.Errorf("os-release %q: status %s, commands %v", osr, job.GetString("status"), h.argv())
		}
	}
}

func TestInstallFailureShowsInTheJob(t *testing.T) {
	h := newHarness(t, osUbuntu)
	h.notInstalled()
	h.exec.On(hostexec.Answer{}, "apt-get", "update", "-o", "Dir::Etc::sourcelist=sources.list.d/tailscale.list", "-o", "Dir::Etc::sourceparts=-", "-o", "APT::Get::List-Cleanup=0")
	h.exec.On(hostexec.Answer{ExitCode: 100, Stderr: "E: Unable to locate package tailscale"}, "apt-get", "install", "-y", "tailscale")
	j, _ := h.svc.Install("user:x")
	<-h.jobs.Done(j.ID)
	job, _ := h.srv.App.FindRecordById("jobs", j.ID)
	if job.GetString("status") != "failed" || !strings.Contains(job.GetString("error"), "Unable to locate package") {
		t.Errorf("%s: %s", job.GetString("status"), job.GetString("error"))
	}
}

func TestLoginReturnsTheAuthURL(t *testing.T) {
	h := newHarness(t, osUbuntu)
	h.exec.On(hostexec.Answer{ExitCode: 1, Stderr: "context deadline exceeded"}, "tailscale", "up", "--timeout=3s")
	// The URL shows up on the third look, as it does when tailscaled is slow to start the login.
	h.api.Set(APIStatus{BackendState: StateStarting}, APIStatus{BackendState: StateNeedsLogin},
		APIStatus{BackendState: StateNeedsLogin, AuthURL: "https://login.tailscale.com/a/abc123"})
	res, err := h.svc.Login(context.Background(), "user:x")
	if err != nil || res.AuthURL != "https://login.tailscale.com/a/abc123" || res.State != StateNeedsLogin {
		t.Fatalf("%+v %v", res, err)
	}
	if got := h.argv(); !reflect.DeepEqual(got, []string{"tailscale up --timeout=3s"}) {
		t.Errorf("commands %v", got)
	}
}

func TestLoginWhenAlreadyConnectedAndWhenNotInstalled(t *testing.T) {
	h := newHarness(t, osUbuntu)
	h.exec.On(hostexec.Answer{}, "tailscale", "up", "--timeout=3s")
	h.api.Set(running("orchard.tail1234.ts.net"))
	if res, err := h.svc.Login(context.Background(), "user:x"); err != nil || res.AuthURL != "" || res.State != StateRunning {
		t.Fatalf("%+v %v", res, err)
	}
	h.notInstalled()
	if _, err := h.svc.Login(context.Background(), "user:x"); !errors.Is(err, ErrNotInstalled) {
		t.Errorf("err = %v", err)
	}
	if rec := h.post("/api/yard/tailscale/login", h.admin); rec.Code != http.StatusConflict {
		t.Errorf("endpoint: %d", rec.Code)
	}
}

func TestLoginGivesUpWithoutAURL(t *testing.T) {
	h := newHarness(t, osUbuntu)
	h.exec.On(hostexec.Answer{ExitCode: 1}, "tailscale", "up", "--timeout=3s")
	h.api.Set(APIStatus{BackendState: StateNeedsLogin})
	h.svc.opts.LoginWait = 30 * time.Millisecond // thirty looks instead of ten seconds
	start := time.Now()
	if _, err := h.svc.Login(context.Background(), "user:x"); err == nil || !strings.Contains(err.Error(), "sign-in link") {
		t.Fatalf("err = %v", err)
	}
	if time.Since(start) > 5*time.Second {
		t.Error("login waited too long")
	}
}

func TestLogout(t *testing.T) {
	h := newHarness(t, osUbuntu)
	h.exec.On(hostexec.Answer{}, "tailscale", "logout")
	if rec := h.post("/api/yard/tailscale/logout", h.admin); rec.Code != http.StatusNoContent {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if got := h.argv(); !reflect.DeepEqual(got, []string{"tailscale logout"}) {
		t.Errorf("commands %v", got)
	}
}

func TestStatusListsDevices(t *testing.T) {
	h := newHarness(t, osUbuntu)
	st := running("orchard.tail1234.ts.net", "orchard.tail1234.ts.net")
	st.Peer = map[string]*Peer{
		"k2": {HostName: "phone", DNSName: "phone.tail1234.ts.net.", OS: "iOS", TailscaleIPs: []string{"100.64.0.3"}, Online: false, LastSeen: time.Date(2026, 10, 20, 8, 0, 0, 0, time.UTC)},
		"k1": {HostName: "laptop", DNSName: "laptop.tail1234.ts.net.", OS: "macOS", TailscaleIPs: []string{"100.64.0.2"}, Online: true},
	}
	h.api.Set(st)
	rec := h.get("/api/yard/tailscale", h.admin)
	var got Status
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if !got.Installed || got.State != StateRunning || got.Name != "orchard.tail1234.ts.net" || got.Tailnet != "jelle@example.com" || !got.HTTPS || got.CertReady {
		t.Errorf("status %+v", got)
	}
	var names []string
	for _, d := range got.Devices {
		names = append(names, d.Name)
	}
	if !reflect.DeepEqual(names, []string{"orchard", "laptop", "phone"}) || !got.Devices[0].Self || got.Devices[2].Online {
		t.Errorf("devices %+v", got.Devices)
	}
}

func TestStatusWhenNotInstalledOrNotRunning(t *testing.T) {
	h := newHarness(t, osUbuntu)
	h.notInstalled()
	if st, _ := h.svc.Status(context.Background()); st.Installed || st.State != "NotInstalled" || st.Devices == nil {
		t.Errorf("%+v", st)
	}
	h2 := newHarness(t, osUbuntu)
	h2.api.Fail(ErrNoDaemon)
	if st, _ := h2.svc.Status(context.Background()); !st.Installed || st.State != "NotRunning" {
		t.Errorf("%+v", st)
	}
}

func writeCert(t *testing.T, dir, name string, notAfter time.Time) {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(3), Subject: pkix.Name{CommonName: name}, NotBefore: time.Now().Add(-time.Hour), NotAfter: notAfter, DNSNames: []string{name}}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, name+".crt"), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644)
	os.WriteFile(filepath.Join(dir, name+".key"), []byte("key"), 0o600)
}

func TestEnsureCertRunsTailscaleCertAndHandsItToTheProxy(t *testing.T) {
	h := newHarness(t, osUbuntu)
	name := "orchard.tail1234.ts.net"
	h.api.Set(running(name, name))
	h.exec.On(hostexec.Answer{}, "tailscale", "cert", "--cert-file", filepath.Join(h.certs, name+".crt"), "--key-file", filepath.Join(h.certs, name+".key"), name)
	if rec := h.post("/api/yard/tailscale/cert", h.admin); rec.Code != http.StatusNoContent {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if h.changs != 1 || len(h.exec.Calls()) != 1 {
		t.Fatalf("changes %d, calls %v", h.changs, h.argv())
	}
	// Until the files exist, the proxy is offered nothing.
	if n, certs := h.svc.Source(context.Background()); n != "" || certs != nil {
		t.Errorf("source before the files: %q %v", n, certs)
	}
	writeCert(t, h.certs, name, time.Now().Add(80*24*time.Hour))
	n, certs := h.svc.Source(context.Background())
	if n != name || len(certs) != 1 || certs[0].CertFile != "/data/ts/"+name+".crt" || certs[0].KeyFile != "/data/ts/"+name+".key" {
		t.Fatalf("source: %q %+v", n, certs)
	}
	// A certificate with plenty of time left is not renewed.
	if err := h.svc.EnsureCert(context.Background(), "system"); err != nil || len(h.exec.Calls()) != 1 {
		t.Errorf("renewed early: %v, %d calls", err, len(h.exec.Calls()))
	}
	// One that expires within 30 days is.
	writeCert(t, h.certs, name, time.Now().Add(10*24*time.Hour))
	h.exec.On(hostexec.Answer{}, "tailscale", "cert", "--cert-file", filepath.Join(h.certs, name+".crt"), "--key-file", filepath.Join(h.certs, name+".key"), name)
	if err := h.svc.EnsureCert(context.Background(), "system"); err != nil || len(h.exec.Calls()) != 2 {
		t.Errorf("not renewed: %v, %d calls", err, len(h.exec.Calls()))
	}
}

func TestEnsureCertExplainsMissingHTTPS(t *testing.T) {
	h := newHarness(t, osUbuntu)
	h.api.Set(running("orchard.tail1234.ts.net")) // no CertDomains: HTTPS is off for the tailnet
	err := h.svc.EnsureCert(context.Background(), "system")
	if err == nil || !strings.Contains(err.Error(), "enable HTTPS") || len(h.exec.Calls()) != 0 {
		t.Errorf("err = %v, calls %v", err, h.argv())
	}
	if rec := h.post("/api/yard/tailscale/cert", h.admin); rec.Code != http.StatusBadGateway {
		t.Errorf("endpoint: %d", rec.Code)
	}
	h.api.Set(APIStatus{BackendState: StateNeedsLogin})
	if err := h.svc.EnsureCert(context.Background(), "system"); !errors.Is(err, ErrNotConnected) {
		t.Errorf("err = %v", err)
	}
	if rec := h.post("/api/yard/tailscale/cert", h.admin); rec.Code != http.StatusConflict {
		t.Errorf("endpoint when not connected: %d", rec.Code)
	}
}

func TestEveryEndpointNeedsAnAdmin(t *testing.T) {
	h := newHarness(t, osUbuntu)
	for _, ep := range []struct{ method, path string }{
		{"GET", "/api/yard/tailscale"}, {"POST", "/api/yard/tailscale/install"}, {"POST", "/api/yard/tailscale/login"},
		{"POST", "/api/yard/tailscale/logout"}, {"POST", "/api/yard/tailscale/cert"},
	} {
		for token, want := range map[string]int{"": http.StatusUnauthorized, h.shares: http.StatusForbidden} {
			req := httptest.NewRequest(ep.method, ep.path, nil)
			if token != "" {
				req.Header.Set("Authorization", token)
			}
			if rec := h.srv.Do(req); rec.Code != want {
				t.Errorf("%s %s: %d, want %d", ep.method, ep.path, rec.Code, want)
			}
		}
	}
	if len(h.exec.Calls()) != 0 {
		t.Errorf("a refused request ran %v", h.argv())
	}
}

func TestSocketAPIReadsStatus(t *testing.T) {
	var host, path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, path = r.Host, r.URL.RequestURI()
		w.Write([]byte(`{"Version":"1.80.0","BackendState":"NeedsLogin","AuthURL":"https://login.tailscale.com/a/x","Peer":{"nodekey:1":{"HostName":"laptop","DNSName":"laptop.t.ts.net.","Online":true,"TailscaleIPs":["100.64.0.2"]}},"CertDomains":["orchard.t.ts.net"]}`))
	}))
	defer srv.Close()
	st, err := (&SocketAPI{client: srv.Client(), base: srv.URL}).Status(context.Background())
	if err != nil || st.BackendState != StateNeedsLogin || st.AuthURL == "" || st.Peer["nodekey:1"].HostName != "laptop" || len(st.CertDomains) != 1 {
		t.Fatalf("%+v %v", st, err)
	}
	if host != "local-tailscaled.sock" || path != "/localapi/v0/status?peers=true" {
		t.Errorf("sent %s %s", host, path)
	}
}

func TestSocketAPIWithoutADaemon(t *testing.T) {
	api := NewSocketAPI(filepath.Join(t.TempDir(), "no.sock"))
	if _, err := api.Status(context.Background()); !errors.Is(err, ErrNoDaemon) {
		t.Errorf("err = %v", err)
	}
}
