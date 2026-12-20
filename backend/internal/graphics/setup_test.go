// @file setup_test.go
// @description The setup end to end on the fake host: the exact commands and files for a whole setup, what the confirmation says, the restart that makes the card ready, a failed download and the run after it, a package source somebody else added, packages in the way, a driver Yard did not install, a Docker that refused the card, and the endpoints (admins only, 409 with the reason, the audit record).
package graphics

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"

	"yard/internal/auth"
	"yard/internal/fakehost"
	"yard/internal/hostexec"
	"yard/internal/hostfs"
	"yard/internal/jobs"
	"yard/internal/sysbus"
	"yard/internal/testutil"
)

const key = "-----BEGIN PGP PUBLIC KEY BLOCK-----\nx\n"

type harness struct {
	t             *testing.T
	root          string
	box           *fakehost.Box
	bus           *sysbus.Fake
	run           *jobs.Runner
	srv           *testutil.Server
	svc           *Service
	admin, member string
	// fetched are the keys' addresses; fetch answers them.
	fetched []string
	fetch   func() ([]byte, error)
	// refuse answers a command before the example box does.
	refuse func(c hostexec.Cmd) (hostexec.Answer, bool)
}

func newHarness(t *testing.T, scenario string) *harness {
	t.Helper()
	h := &harness{t: t, root: t.TempDir(), fetch: func() ([]byte, error) { return []byte(key), nil }}
	h.write("var/lib/dpkg/status", fakehost.DpkgStatus)
	h.box = fakehost.New(nil, hostexec.Options{})
	if _, err := h.box.Graphics.Use(h.root, scenario, 0); err != nil {
		t.Fatal(err)
	}
	fsys, err := hostfs.New(hostfs.Options{Root: h.root})
	if err != nil {
		t.Fatal(err)
	}
	h.bus = sysbus.NewFake(sysbus.Options{})
	_, proc, sys, _ := fakehost.Tree()
	h.srv = testutil.NewServer(t, func(app *tests.TestApp) {
		if h.run, err = jobs.New(app, jobs.Options{DataRoot: t.TempDir(), ProgressEvery: time.Millisecond}); err != nil {
			t.Fatal(err)
		}
		h.run.ShutdownOnCleanup(t)
		h.svc = New(Options{App: app, Exec: hostRunner{h}, Bus: h.bus, FS: fsys, Jobs: h.run, Proc: h.box.Graphics.Proc(proc), Sys: h.box.Graphics.Sys(sys),
			Fetch: func(_ context.Context, url string) ([]byte, error) {
				h.fetched = append(h.fetched, url)
				return h.fetch()
			}})
		app.OnServe().BindFunc(func(se *core.ServeEvent) error {
			h.svc.Routes(se.Router)
			return se.Next()
		})
	})
	h.admin, h.member = h.user("ada", auth.RoleAdmin), h.user("sam", auth.RoleMember)
	return h
}

// hostRunner is the example box's runner with refuse in front of it.
type hostRunner struct{ h *harness }

func (r hostRunner) Run(ctx context.Context, c hostexec.Cmd) (hostexec.Result, error) {
	if r.h.refuse != nil {
		if a, ok := r.h.refuse(c); ok {
			return hostexec.Result{ExitCode: a.ExitCode, Stderr: []byte(a.Stderr)}, &hostexec.ExitError{Line: c.Line(), Code: a.ExitCode, Stderr: a.Stderr}
		}
	}
	return r.h.box.Exec.Run(ctx, c)
}

func (h *harness) write(rel, text string) {
	h.t.Helper()
	p := filepath.Join(h.root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		h.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		h.t.Fatal(err)
	}
}

func (h *harness) read(rel string) string {
	b, _ := os.ReadFile(filepath.Join(h.root, rel))
	return string(b)
}

func (h *harness) user(name, role string) string {
	h.t.Helper()
	users, err := h.srv.App.FindCollectionByNameOrId("users")
	if err != nil {
		h.t.Fatal(err)
	}
	u := core.NewRecord(users)
	u.Set("linuxName", name)
	u.Set("role", role)
	u.SetPassword("a long password for " + name)
	if err := h.srv.App.Save(u); err != nil {
		h.t.Fatal(err)
	}
	token, err := u.NewAuthToken()
	if err != nil {
		h.t.Fatal(err)
	}
	return token
}

func (h *harness) call(method, path, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	if token != "" {
		req.Header.Set("Authorization", token)
	}
	return h.srv.Do(req)
}

func get[T any](h *harness, path string) T {
	h.t.Helper()
	res := h.call("GET", path, h.admin)
	if res.Code != http.StatusOK {
		h.t.Fatalf("GET %s: %d %s", path, res.Code, res.Body)
	}
	var v T
	if err := json.Unmarshal(res.Body.Bytes(), &v); err != nil {
		h.t.Fatal(err)
	}
	return v
}

func (h *harness) status() Status { return get[Status](h, "/api/yard/host/graphics") }

// setUp starts a setup through the endpoint, waits for it and returns its record and log.
func (h *harness) setUp() (*core.Record, string) {
	h.t.Helper()
	res := h.call("POST", "/api/yard/host/graphics/setup", h.admin)
	var out struct {
		Job struct{ ID string } `json:"job"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &out); res.Code != http.StatusAccepted || err != nil || out.Job.ID == "" {
		h.t.Fatalf("setup: %d %s", res.Code, res.Body)
	}
	select {
	case <-h.run.Done(out.Job.ID):
	case <-time.After(10 * time.Second):
		h.t.Fatal("the setup did not end")
	}
	rec, err := h.srv.App.FindRecordById(jobs.Collection, out.Job.ID)
	if err != nil {
		h.t.Fatal(err)
	}
	log, _ := os.ReadFile(h.run.LogPath(out.Job.ID))
	return rec, string(log)
}

func (h *harness) lines() []string {
	var out []string
	for _, c := range h.box.Exec.Calls() {
		out = append(out, c.Line())
	}
	return out
}

const (
	offersModules = "apt-get download --print-uris ^linux-modules-nvidia-[0-9]+-server-open-generic$"
	offersDriver  = "apt-get download --print-uris ^nvidia-(headless-no-dkms-[0-9]+-server-open|utils-[0-9]+-server)$"
	offersToolkit = "apt-get download --print-uris nvidia-container-toolkit"
	everything    = "nvidia-headless-no-dkms-620-server-open linux-modules-nvidia-620-server-open-generic nvidia-utils-620-server nvidia-container-toolkit"
	installs      = "apt-get install -y --no-install-recommends --no-remove -o Dpkg::Options::=--force-confold -o DPkg::Lock::Timeout=300 "
)

func TestSetupInstallsTheDriverAndTheToolkitThenWaitsForARestart(t *testing.T) {
	h := newHarness(t, "missing")
	st := h.status()
	if st.State != DriverMissing || !st.CanSetUp || st.Card.Name != "NVIDIA RTX A2000" || st.Job != nil {
		t.Fatalf("before: %+v", st)
	}
	p := get[Plan](h, "/api/yard/host/graphics/plan")
	if p.Driver != "620" || !p.NeedsDriver || !p.AddsSource || p.Problem != "" || p.Download < 150_000_000 || strings.Join(p.Packages, " ") != everything {
		t.Fatalf("plan: %+v", p)
	}
	before := len(h.lines())
	rec, log := h.setUp()
	if rec.GetString("status") != "succeeded" || rec.GetString("resource") != Lane {
		t.Fatalf("job %s on %s: %s\n%s", rec.GetString("status"), rec.GetString("resource"), rec.GetString("error"), log)
	}
	want := []string{
		"apt-get update",
		offersToolkit,
		"apt-get update -o Dir::Etc::sourcelist=sources.list.d/nvidia-container-toolkit.list -o Dir::Etc::sourceparts=- -o APT::Get::List-Cleanup=0",
		offersToolkit, offersModules, offersDriver,
		"apt-get install --print-uris -y --no-install-recommends --no-remove " + everything,
		installs + everything,
	}
	if got := h.lines()[before:]; !slices.Equal(got, want) {
		t.Errorf("commands:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	calls := h.box.Exec.Calls()
	if env := calls[len(calls)-1].Env; !slices.Contains(env, "DEBIAN_FRONTEND=noninteractive") || !slices.Contains(env, "NEEDRESTART_SUSPEND=1") {
		t.Errorf("environment %v", env)
	}
	if h.read("usr/share/keyrings/nvidia-container-toolkit-keyring.asc") != key || h.read("etc/apt/sources.list.d/nvidia-container-toolkit.list") != toolkitSource {
		t.Error("the package source's files")
	}
	if !slices.Equal(h.fetched, []string{"https://nvidia.github.io/libnvidia-container/gpgkey"}) {
		t.Errorf("fetched %v", h.fetched)
	}
	if got := h.read("etc/systemd/system/nvidia-persistenced.service.d/yard.conf"); !strings.Contains(got, "\nExecStart=\nExecStart=/usr/bin/nvidia-persistenced --user nvidia-persistenced --persistence-mode --verbose\n") {
		t.Errorf("persistence mode: %q", got)
	}
	if got := h.read("run/udev/rules.d/71-nvidia.rules"); got != rulesPauseText {
		t.Errorf("the driver's rules until the restart: %q", got)
	}
	if _, err := os.Stat(filepath.Join(h.root, "etc/docker/daemon.json")); err == nil {
		t.Error("the setup wrote Docker's settings")
	}
	if !strings.Contains(log, "Installing NVIDIA driver 620") || !strings.Contains(log, "Restart the server") {
		t.Errorf("log:\n%s", log)
	}
	if st := h.status(); st.State != Restart || st.CanSetUp || st.Job != nil {
		t.Errorf("after: %+v", st)
	}
	if slices.ContainsFunc(h.bus.Calls(), func(c sysbus.Call) bool {
		return strings.Contains(c.Method, "Reboot") || strings.Contains(c.Method, "Restart")
	}) {
		t.Errorf("the setup restarted something: %+v", h.bus.Calls())
	}
	h.box.Graphics.Boot()
	h.bus.Boot(time.Now())
	if st := h.status(); st.State != Ready || st.Driver.Running != "620.70.06" {
		t.Errorf("after the restart: %+v", st)
	}
}

func TestSetupCarriesOnAfterAFailure(t *testing.T) {
	h := newHarness(t, "fail")
	rec, log := h.setUp()
	if rec.GetString("status") != "failed" || !strings.Contains(rec.GetString("error"), "internet connection") || !strings.Contains(log, "E: Failed to fetch") {
		t.Fatalf("%s %q\n%s", rec.GetString("status"), rec.GetString("error"), log)
	}
	st := h.status()
	if st.State != DriverMissing || !st.CanSetUp || st.Job == nil || st.Job.Status != "failed" || st.Job.Error == "" {
		t.Fatalf("after the failure: %+v %+v", st, st.Job)
	}
	if rec, log := h.setUp(); rec.GetString("status") != "succeeded" || strings.Contains(log, "Downloading the key") {
		t.Fatalf("second run: %s\n%s", rec.GetString("error"), log)
	}
	if st := h.status(); st.State != Restart || st.Job != nil {
		t.Errorf("after the second run: %+v", st)
	}
}

func TestSetupAddsOnlyTheMissingToolkit(t *testing.T) {
	h := newHarness(t, "toolkit")
	if st := h.status(); st.State != ToolkitMissing || !st.CanSetUp {
		t.Fatalf("before: %+v", st)
	}
	rec, log := h.setUp()
	if rec.GetString("status") != "succeeded" {
		t.Fatalf("%s\n%s", rec.GetString("error"), log)
	}
	if got := h.lines(); got[len(got)-1] != installs+"nvidia-container-toolkit" {
		t.Errorf("install: %s", got[len(got)-1])
	}
	// Docker started before the toolkit came.
	if st := h.status(); st.State != Restart {
		t.Errorf("after: %+v", st)
	}
	h.bus.Boot(time.Now())
	if st := h.status(); st.State != Ready {
		t.Errorf("after the restart: %+v", st)
	}
}

func TestSetupCompletesADriverThatDidNotStart(t *testing.T) {
	h := newHarness(t, "stuck")
	if st := h.status(); st.State != NotRunning || !st.CanSetUp {
		t.Fatalf("before: %+v", st)
	}
	rec, _ := h.setUp()
	if got := h.lines(); rec.GetString("status") != "succeeded" || got[len(got)-1] != installs+strings.TrimSuffix(everything, " nvidia-container-toolkit") {
		t.Errorf("%s: %s", rec.GetString("error"), got[len(got)-1])
	}
}

func TestSetupProblemsInWords(t *testing.T) {
	for name, c := range map[string]struct {
		prepare func(h *harness)
		says    string
	}{
		"another package source": {func(h *harness) {
			h.write("etc/apt/sources.list.d/nvidia-container-toolkit.list", "deb [signed-by=/x.gpg] https://example.org /\n")
		}, "leaves that file alone"},
		"no internet for the key": {func(h *harness) {
			h.fetch = func() ([]byte, error) { return nil, errors.New("dial tcp: no route to host") }
		}, "could not be downloaded"},
		"a page instead of the key": {func(h *harness) {
			h.fetch = func() ([]byte, error) { return []byte("<!doctype html>"), nil }
		}, "is not a key"},
		"packages in the way": {func(h *harness) {
			h.refuse = func(c hostexec.Cmd) (hostexec.Answer, bool) {
				return hostexec.Answer{ExitCode: 100, Stderr: "E: Packages need to be removed but remove is disabled.\n"}, c.Args[0] == "install"
			}
		}, "in the way"},
		"a half-done dpkg": {func(h *harness) {
			h.refuse = func(c hostexec.Cmd) (hostexec.Answer, bool) {
				return hostexec.Answer{ExitCode: 100, Stderr: "E: dpkg was interrupted, you must manually run 'dpkg --configure -a' to correct the problem.\n"}, strings.HasPrefix(c.Line(), installs)
			}
		}, "dpkg --configure -a"},
		"no driver for the kernel": {func(h *harness) {
			h.refuse = func(c hostexec.Cmd) (hostexec.Answer, bool) {
				return hostexec.Answer{ExitCode: 100, Stderr: "E: Unable to locate package\n"}, strings.Contains(c.Line(), "modules-nvidia-[0-9]")
			}
		}, "restricted"},
	} {
		h := newHarness(t, "missing")
		c.prepare(h)
		list := h.read("etc/apt/sources.list.d/nvidia-container-toolkit.list")
		rec, log := h.setUp()
		if rec.GetString("status") != "failed" || !strings.Contains(rec.GetString("error"), c.says) {
			t.Errorf("%s: %s %q\n%s", name, rec.GetString("status"), rec.GetString("error"), log)
		}
		if name == "another package source" && h.read("etc/apt/sources.list.d/nvidia-container-toolkit.list") != list {
			t.Errorf("%s: the file was changed", name)
		}
	}
}

func TestABrokenSourceElsewhereDoesNotStopTheSetup(t *testing.T) {
	h := newHarness(t, "missing")
	h.refuse = func(c hostexec.Cmd) (hostexec.Answer, bool) {
		return hostexec.Answer{ExitCode: 100, Stderr: "E: The repository 'http://example.org x Release' does not have a Release file.\n"}, c.Line() == "apt-get update"
	}
	if rec, log := h.setUp(); rec.GetString("status") != "succeeded" || !strings.Contains(log, "Not every package source") {
		t.Errorf("%s\n%s", rec.GetString("error"), log)
	}
}

func TestPlanSaysWhatIsInTheWay(t *testing.T) {
	h := newHarness(t, "missing")
	h.refuse = func(c hostexec.Cmd) (hostexec.Answer, bool) {
		return hostexec.Answer{ExitCode: 100, Stderr: "E: Packages need to be removed but remove is disabled.\n"}, c.Args[0] == "install"
	}
	if p := get[Plan](h, "/api/yard/host/graphics/plan"); !strings.Contains(p.Problem, "in the way") {
		t.Errorf("plan: %+v", p)
	}
	// The package list was never read: the setup reads it first, so this is no problem yet.
	h.refuse = func(c hostexec.Cmd) (hostexec.Answer, bool) { return hostexec.Answer{ExitCode: 100}, true }
	if p := get[Plan](h, "/api/yard/host/graphics/plan"); p.Problem != "" || p.Driver != "" || !p.NeedsDriver || !p.AddsSource {
		t.Errorf("plan without lists: %+v", p)
	}
}

func TestNothingToSetUp(t *testing.T) {
	for scenario, want := range map[string]State{"none": None, "old": TooOld, "debian": Unsupported, "driverold": DriverOld, "restart": Restart, "ready": Ready} {
		h := newHarness(t, scenario)
		if scenario == "ready" {
			h.bus.Boot(time.Now())
		}
		if st := h.status(); st.State != want || st.CanSetUp {
			t.Errorf("%s: %+v", scenario, st)
		}
		for _, req := range [][2]string{{"POST", "/api/yard/host/graphics/setup"}, {"GET", "/api/yard/host/graphics/plan"}} {
			if res := h.call(req[0], req[1], h.admin); res.Code != http.StatusConflict {
				t.Errorf("%s: %s %d %s", scenario, req[1], res.Code, res.Body)
			}
		}
		if got := h.lines(); len(got) != 0 {
			t.Errorf("%s ran %v", scenario, got)
		}
	}
}

func TestARefusedCardNeedsARestart(t *testing.T) {
	h := newHarness(t, "ready")
	if st := h.status(); st.State != Ready {
		t.Fatalf("before: %+v", st)
	}
	h.svc.Refused()
	if st := h.status(); st.State != Restart || !strings.Contains(st.Message, "Docker") {
		t.Errorf("refused: %+v", st)
	}
	h.bus.Boot(time.Now().Add(time.Second))
	if st := h.status(); st.State != Ready {
		t.Errorf("after the restart: %+v", st)
	}
}

func TestTheCardIsReadyOnlyWhenTheDriverHasIt(t *testing.T) {
	h := newHarness(t, "ready")
	proc := fstest.MapFS{"driver/nvidia/version": {Data: golden(t, "proc-version.txt")}}
	h.svc.o.Proc = proc
	if st := h.status(); st.State == Ready || st.Driver.Running != "" {
		t.Errorf("a driver without the card: %+v", st)
	}
}

func TestOneSetupAtATimeAndAudited(t *testing.T) {
	h := newHarness(t, "missing")
	hold := make(chan struct{})
	h.refuse = func(c hostexec.Cmd) (hostexec.Answer, bool) {
		if c.Line() == "apt-get update" {
			<-hold
		}
		return hostexec.Answer{}, false
	}
	res := h.call("POST", "/api/yard/host/graphics/setup", h.admin)
	if res.Code != http.StatusAccepted {
		t.Fatalf("%d %s", res.Code, res.Body)
	}
	if st := h.status(); st.CanSetUp || st.Job == nil || (st.Job.Status != "running" && st.Job.Status != "queued") {
		t.Errorf("while it runs: %+v", st)
	}
	if res := h.call("POST", "/api/yard/host/graphics/setup", h.admin); res.Code != http.StatusConflict || !strings.Contains(res.Body.String(), "already") {
		t.Errorf("second setup: %d %s", res.Code, res.Body)
	}
	id := h.status().Job.ID
	close(hold)
	<-h.run.Done(id)
	recs, err := h.srv.App.FindRecordsByFilter("audit", "action = 'graphics.setup'", "", 0, 0)
	if err != nil || len(recs) != 1 || recs[0].GetString("target") != "NVIDIA RTX A2000" {
		t.Errorf("audit: %v %v", recs, err)
	}
}

func TestAdminsOnly(t *testing.T) {
	h := newHarness(t, "missing")
	for _, req := range [][2]string{{"GET", "/api/yard/host/graphics"}, {"GET", "/api/yard/host/graphics/plan"}, {"POST", "/api/yard/host/graphics/setup"}} {
		if res := h.call(req[0], req[1], ""); res.Code != http.StatusUnauthorized {
			t.Errorf("signed out %s: %d", req[1], res.Code)
		}
		if res := h.call(req[0], req[1], h.member); res.Code != http.StatusForbidden {
			t.Errorf("member %s: %d", req[1], res.Code)
		}
	}
}
