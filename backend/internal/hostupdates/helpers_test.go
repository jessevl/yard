// @file helpers_test.go
// @description Test doubles for the host updates tests: a host root with dpkg status, os-release and the reboot marker, apps that can be stopped and started, a Docker engine that answers Info, and a harness wiring the service to a temporary PocketBase app, the fake runner and the fake bus.
package hostupdates

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"

	"yard/internal/auth"
	"yard/internal/confirm"
	"yard/internal/docker"
	"yard/internal/hostexec"
	"yard/internal/hostfs"
	"yard/internal/jobs"
	"yard/internal/power"
	"yard/internal/sysbus"
	"yard/internal/testutil"
)

// fakeApps is AppControl over a map; Stop and Start change it and are recorded in order.
type fakeApps struct {
	mu    sync.Mutex
	apps  map[string]*AppInfo
	calls []string
	// unhealthy lists apps that start but never become healthy; noStart lists apps whose start fails.
	unhealthy map[string]bool
	noStart   map[string]bool
}

func newFakeApps(slugs ...string) *fakeApps {
	f := &fakeApps{apps: map[string]*AppInfo{}, unhealthy: map[string]bool{}, noStart: map[string]bool{}}
	for _, s := range slugs {
		f.apps[s] = &AppInfo{Slug: s, Name: s, Running: true, Healthy: true}
	}
	return f
}

func (f *fakeApps) List(context.Context) ([]AppInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []AppInfo
	for _, a := range f.apps {
		out = append(out, *a)
	}
	return out, nil
}

func (f *fakeApps) Stop(_ context.Context, slug, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "stop:"+slug)
	f.apps[slug].Running, f.apps[slug].Healthy = false, false
	return nil
}

func (f *fakeApps) Start(_ context.Context, slug, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "start:"+slug)
	if f.noStart[slug] {
		return errors.New("compose failed")
	}
	f.apps[slug].Running, f.apps[slug].Healthy = true, !f.unhealthy[slug]
	return nil
}

func (f *fakeApps) log() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

// engine answers Info; failing makes the first n calls fail, like an engine that is restarting.
type engine struct {
	docker.Engine
	mu      sync.Mutex
	failing int
	// list are the containers Containers reports; events record the stops and starts power makes.
	list   []docker.Container
	events []string
}

func (e *engine) Info(context.Context) (docker.Info, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.failing > 0 {
		e.failing--
		return docker.Info{}, errors.New("engine is down")
	}
	return docker.Info{Name: "orchard"}, nil
}

type harness struct {
	tokens *confirm.Store
	power  *power.Service
	t      *testing.T
	app    *tests.TestApp
	srv    *testutil.Server
	svc    *Service
	api    *API
	exec   *hostexec.Fake
	bus    *sysbus.Fake
	jobs   *jobs.Runner
	apps   *fakeApps
	eng    *engine
	root   string
	now    time.Time
	admin  string
}

const dpkgDebian = "Package: docker-ce\nStatus: install ok installed\nVersion: 5:27.3.1-1~debian.12~bookworm\n\n" +
	"Package: docker-ce-cli\nStatus: install ok installed\nVersion: 5:27.3.1-1~debian.12~bookworm\n\n" +
	"Package: containerd.io\nStatus: install ok installed\nVersion: 1.7.22-1\n\n" +
	"Package: linux-image-6.1.0-25-amd64\nStatus: install ok installed\nVersion: 6.1.106-3\n\n" +
	"Package: unattended-upgrades\nStatus: install ok installed\nVersion: 2.9.1+nmu3\n\n"

var dockerPkgs = []string{"docker-ce", "docker-ce-cli", "containerd.io"}

func (h *harness) writeHost(rel, content string) {
	h.t.Helper()
	p := filepath.Join(h.root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		h.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		h.t.Fatal(err)
	}
}

func (h *harness) readHost(rel string) (string, bool) {
	b, err := os.ReadFile(filepath.Join(h.root, filepath.FromSlash(rel)))
	return string(b), err == nil
}

func newHarness(t *testing.T, apps ...string) *harness {
	t.Helper()
	h := &harness{t: t, root: t.TempDir(), apps: newFakeApps(apps...), eng: &engine{}, now: time.Date(2026, 11, 2, 3, 40, 0, 0, time.UTC)}
	h.writeHost("/etc/os-release", "PRETTY_NAME=\"Debian GNU/Linux 12 (bookworm)\"\nID=debian\n")
	h.writeHost("/var/lib/dpkg/status", dpkgDebian)
	h.writeHost("/proc/sys/kernel/osrelease", "6.1.0-25-amd64\n")
	fsys, err := hostfs.New(hostfs.Options{Root: h.root})
	if err != nil {
		t.Fatal(err)
	}
	tokens := confirm.New(func() time.Time { return h.now })
	h.bus = sysbus.NewFake(sysbus.Options{Confirm: func(token, action string) bool { return tokens.Valid(token, action, confirm.TargetHost) }})
	if err := h.bus.SetTimezone(context.Background(), "test", "UTC"); err != nil {
		t.Fatal(err)
	}
	h.exec = hostexec.NewFake(hostexec.Options{})
	h.srv = testutil.NewServer(t, func(app *tests.TestApp) {
		h.app = app
		var err error
		h.jobs, err = jobs.New(app, jobs.Options{DataRoot: t.TempDir(), ProgressEvery: time.Millisecond})
		if err != nil {
			t.Fatal(err)
		}
		h.jobs.ShutdownOnCleanup(t)
		h.svc = New(Options{App: app, Exec: h.exec, FS: fsys, Bus: h.bus, Docker: h.eng, Jobs: h.jobs, Apps: h.apps, Confirm: tokens,
			Now: func() time.Time { return h.now }, BackupPoll: 5 * time.Millisecond, WarnDelay: 20 * time.Millisecond,
			HealthTimeout: 50 * time.Millisecond, EngineTimeout: 200 * time.Millisecond, Poll: 5 * time.Millisecond})
		h.tokens = tokens
		h.power = power.New(app, power.Options{Docker: h.eng, Bus: h.bus, Confirm: tokens, Jobs: h.jobs, Now: func() time.Time { return h.now }, ResumeAttempts: 2, ResumeEvery: time.Millisecond})
		h.svc.SetRestarter(h.power)
		h.api = &API{S: h.svc}
		app.OnServe().BindFunc(func(se *core.ServeEvent) error {
			h.api.Routes(se.Router)
			return se.Next()
		})
	})
	h.admin = h.user("ada", auth.RoleAdmin)
	return h
}

func (h *harness) user(name, role string) string {
	h.t.Helper()
	users, err := h.app.FindCollectionByNameOrId("users")
	if err != nil {
		h.t.Fatal(err)
	}
	u := core.NewRecord(users)
	u.Set("linuxName", name)
	u.Set("role", role)
	u.SetPassword("a long password for " + name)
	if err := h.app.Save(u); err != nil {
		h.t.Fatal(err)
	}
	token, err := u.NewAuthToken()
	if err != nil {
		h.t.Fatal(err)
	}
	return token
}

func (h *harness) call(method, path, token, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", token)
	}
	return h.srv.Do(req)
}

// wait blocks until a job finishes and returns its record.
func (h *harness) wait(j *jobs.Job) *core.Record {
	h.t.Helper()
	select {
	case <-h.jobs.Done(j.ID):
	case <-time.After(10 * time.Second):
		h.t.Fatalf("job %s did not finish", j.Kind)
	}
	rec, err := h.app.FindRecordById(jobs.Collection, j.ID)
	if err != nil {
		h.t.Fatal(err)
	}
	return rec
}

func (h *harness) log(j *jobs.Job) string {
	b, _ := os.ReadFile(h.jobs.LogPath(j.ID))
	return string(b)
}

// lines returns the recorded host commands as "name arg arg".
func (h *harness) lines() []string {
	var out []string
	for _, c := range h.exec.Calls() {
		out = append(out, c.Line())
	}
	return out
}

func (h *harness) ok(code int, rec *httptest.ResponseRecorder) {
	h.t.Helper()
	if rec.Code != code {
		h.t.Fatalf("status %d, want %d: %s", rec.Code, code, rec.Body.String())
	}
}

var _ = http.StatusOK

// answerApt gives the fake host the apt answers of a Debian box with pending updates and Docker held.
func (h *harness) answerApt(simulation string) {
	h.exec.On(hostexec.Answer{Stdout: "docker-ce\ndocker-ce-cli\ncontainerd.io\n"}, "apt-mark", "showhold")
	h.exec.On(hostexec.Answer{Stdout: "Hit:1 http://deb.debian.org/debian bookworm InRelease\nReading package lists...\n"}, "apt-get", "update")
	h.exec.On(hostexec.Answer{Stdout: simulation}, "apt-get", "-s", "dist-upgrade")
	h.exec.On(hostexec.Answer{Stdout: "Inst docker-ce [5:27.3.1-1~debian.12~bookworm] (5:27.4.0-1~debian.12~bookworm Docker:bookworm/stable [amd64])\n"},
		"apt-get", "-s", "install", "--only-upgrade", "--allow-change-held-packages", "docker-ce", "docker-ce-cli", "containerd.io")
}

func (e *engine) Containers(context.Context) ([]docker.Container, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]docker.Container(nil), e.list...), nil
}

func (e *engine) StopContainer(_ context.Context, id string, _ time.Duration) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.events = append(e.events, "stop "+id)
	return nil
}

func (e *engine) StartContainer(_ context.Context, id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.events = append(e.events, "start "+id)
	return nil
}

func (e *engine) log() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.events...)
}

// runApps makes the engine report one running container per app, in a compose project of the app's name.
func (h *harness) runApps(slugs ...string) {
	h.eng.mu.Lock()
	defer h.eng.mu.Unlock()
	for _, s := range slugs {
		h.eng.list = append(h.eng.list, docker.Container{ID: s + "-web", Names: []string{"/" + s + "-web"}, State: "running",
			Labels: map[string]string{docker.LabelProject: s, docker.LabelService: "web"}})
	}
}
