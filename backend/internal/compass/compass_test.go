// @file compass_test.go
// @description Compass under Yard: the compose file on the processor, the card and a local image, and the lifecycle end to end on the example box's Compass behind the fake command runner (exact argv): switching on (file, up, Compass joined to the app's own network, admin token made by exec and sealed, apps connected), the move to a card that became usable, a card Docker refuses (back on the processor), a failed start kept for the page and not retried until Start again, an app's switch (token revoked, app synced), a token Compass forgot or an old one (renewed from the token list alone, without moving last asked), an update saved only when it answers, a local image never pulled, the app networks left and swept, the off tick, off (tokens revoked, apps disconnected, down), remove (files, models on request) and the endpoints (admins only, no token in any answer, log or audit record).
package compass

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"

	"yard/internal/auth"
	"yard/internal/hostexec"
	"yard/internal/jobs"
	"yard/internal/secrets"
	"yard/internal/suite"
	"yard/internal/testutil"
)

func TestComposeFileProcessorAndCard(t *testing.T) {
	cpu := ComposeFile(Spec{Image: "ghcr.io/jessevl/compass:0.1.0", DataDir: "/srv/yard/compass/data"})
	for _, want := range []string{"name: yard-compass\n", "    image: ghcr.io/jessevl/compass:0.1.0\n    container_name: yard-compass\n", "      COMPASS_DEVICE: cpu\n", "      - /srv/yard/compass/data:/data\n"} {
		if !strings.Contains(cpu, want) {
			t.Errorf("cpu file lacks %q:\n%s", want, cpu)
		}
	}
	// Never a published port, never the card on the processor, no app's network in the file (joined at run time).
	if strings.Contains(cpu, "ports:") || strings.Contains(cpu, "nvidia") || strings.Contains(cpu, "networks:") || strings.Contains(cpu, "pull_policy") {
		t.Errorf("cpu file:\n%s", cpu)
	}
	// An image built on this box is never pulled.
	if local := ComposeFile(Spec{Image: "compass:dev", DataDir: "/d", Local: true}); !strings.Contains(local, "    image: compass:dev\n    pull_policy: never\n    container_name: yard-compass\n") {
		t.Errorf("local file:\n%s", local)
	}
	gpu := ComposeFile(Spec{Image: "ghcr.io/jessevl/compass:0.1.0-cuda", DataDir: "/d", GPU: true})
	if !strings.Contains(gpu, "    deploy:\n      resources:\n        reservations:\n          devices:\n            - driver: nvidia\n              count: 1\n              capabilities: [gpu]\n") || !strings.Contains(gpu, "COMPASS_DEVICE: auto") {
		t.Errorf("gpu file:\n%s", gpu)
	}
}

// fakeSuite records what Compass asks of the suite.
type fakeSuite struct {
	mu     sync.Mutex
	apps   []suite.CompassApp
	tokens map[string]string
	syncs  []string
}

func (f *fakeSuite) CompassApps() []suite.CompassApp {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.apps)
}
func (f *fakeSuite) CompassToken(id string) (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	t, ok := f.tokens[id]
	return t, ok
}
func (f *fakeSuite) SyncCompass(_, id string, renew bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r := ""
	if renew {
		r = "!"
	}
	f.syncs = append(f.syncs, id+r)
}
func (f *fakeSuite) took() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.syncs
	f.syncs = nil
	return out
}

type harness struct {
	// fail answers a command with an error instead of the example box (exit 1 with the stderr it returns).
	fail  func(c hostexec.Cmd) string
	srv   *testutil.Server
	svc   *Service
	run   *jobs.Runner
	box   *FakeBox
	exec  *hostexec.Fake
	suite *fakeSuite
	dir   string
	// chowned is every folder Yard gave away, as "path uid:gid".
	chowned []string
	admin   string
	member  string
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{box: NewFakeBox(nil), dir: filepath.Join(t.TempDir(), "compass"), suite: &fakeSuite{apps: []suite.CompassApp{{ID: "lighthouse", Name: "Lighthouse", Connected: true, UsesNetwork: true}, {ID: "drift", Name: "Drift"}}}}
	h.exec = hostexec.NewFake(hostexec.Options{Allow: hostexec.Allowlist{"docker": {Path: "/usr/bin/docker"}}})
	h.exec.Handle(func(c hostexec.Cmd) (hostexec.Answer, bool) {
		if h.fail != nil {
			if msg := h.fail(c); msg != "" {
				return hostexec.Answer{ExitCode: 1, Stderr: msg}, true
			}
		}
		res, _ := h.box.Runner().Run(context.Background(), c)
		return hostexec.Answer{ExitCode: res.ExitCode, Stderr: string(res.Stderr)}, true
	})
	sealer, err := secrets.New(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	h.srv = testutil.NewServer(t, func(app *tests.TestApp) {
		runner, err := jobs.New(app, jobs.Options{DataRoot: t.TempDir(), ProgressEvery: time.Millisecond})
		if err != nil {
			t.Fatal(err)
		}
		runner.ShutdownOnCleanup(t)
		h.run = runner
		h.svc = New(app, sealer, runner, Options{Dir: h.dir, Run: h.exec, Engine: h.box, Exec: h.box, API: h.box, GPU: h.box.GPU, Usage: h.box.Usage,
			Chown: func(path string, uid, gid int) error {
				h.chowned = append(h.chowned, fmt.Sprintf("%s %d:%d", path, uid, gid))
				return nil
			}, WaitEvery: time.Millisecond, WaitFor: time.Second})
		h.svc.SetSuite(h.suite)
		app.OnServe().BindFunc(func(se *core.ServeEvent) error {
			h.svc.Routes(se.Router)
			return se.Next()
		})
	})
	h.admin = h.token(t, "jelle", auth.RoleAdmin)
	h.member = h.token(t, "sam", auth.RoleMember)
	return h
}

func (h *harness) token(t *testing.T, name, role string) string {
	t.Helper()
	users, err := h.srv.App.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	u := core.NewRecord(users)
	u.Set("linuxName", name)
	u.Set("role", role)
	u.SetPassword("a long password for " + name)
	if err := h.srv.App.Save(u); err != nil {
		t.Fatal(err)
	}
	tok, err := u.NewAuthToken()
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func (h *harness) do(method, path, token string, body any) *httptest.ResponseRecorder {
	b, _ := json.Marshal(body)
	req := httptest.NewRequest(method, path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", token)
	}
	return h.srv.Do(req)
}

// job waits for the job an answer names and checks it succeeded.
func (h *harness) job(t *testing.T, res *httptest.ResponseRecorder) {
	t.Helper()
	if res.Code != http.StatusAccepted {
		t.Fatalf("answer %d: %s", res.Code, res.Body)
	}
	var out struct {
		Job struct{ ID string } `json:"job"`
	}
	_ = json.Unmarshal(res.Body.Bytes(), &out)
	select {
	case <-h.run.Done(out.Job.ID):
	case <-time.After(10 * time.Second):
		t.Fatal("job did not end")
	}
	rec, err := h.srv.App.FindRecordById("jobs", out.Job.ID)
	if err != nil || rec.GetString("status") != "succeeded" {
		t.Fatalf("job: %v %s %s", err, rec.GetString("status"), rec.GetString("error"))
	}
}

func (h *harness) status(t *testing.T) Status {
	t.Helper()
	res := h.do("GET", "/api/yard/compass", h.admin, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("status %d: %s", res.Code, res.Body)
	}
	var st Status
	if err := json.Unmarshal(res.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	return st
}

func (h *harness) argv() []string {
	var out []string
	for _, c := range h.exec.Calls() {
		out = append(out, c.Line())
	}
	return out
}

// leaks is every place a token could reach: job logs and records, audit records, the settings record as the API
// would read it.
func (h *harness) leaks(t *testing.T) string {
	t.Helper()
	var b strings.Builder
	for _, col := range []string{"jobs", "audit"} {
		recs, _ := h.srv.App.FindAllRecords(col)
		for _, r := range recs {
			j, _ := json.Marshal(r)
			b.Write(j)
			if col == "jobs" {
				if log, err := os.ReadFile(r.GetString("logPath")); err == nil {
					b.Write(log)
				}
			}
		}
	}
	return b.String()
}

func TestOffByDefault(t *testing.T) {
	h := newHarness(t)
	st := h.status(t)
	if st.On || st.State != StateOff || st.Installed || st.Version != Version {
		t.Errorf("status: %+v", st)
	}
	if !st.GPU.Present || st.GPU.Usable {
		t.Errorf("gpu: %+v", st.GPU)
	}
	if url, on := h.svc.Want("lighthouse"); on || url != URL {
		t.Error("an app is connected while Compass is off")
	}
	if res := h.do("GET", "/api/yard/compass", h.member, nil); res.Code != http.StatusForbidden {
		t.Errorf("member read %d", res.Code)
	}
	if res := h.do("PUT", "/api/yard/compass", h.member, map[string]bool{"on": true}); res.Code != http.StatusForbidden {
		t.Errorf("member switch %d", res.Code)
	}
	if res := h.do("PUT", "/api/yard/compass", h.admin, map[string]any{}); res.Code != http.StatusBadRequest {
		t.Errorf("empty body %d", res.Code)
	}
	if res := h.do("POST", "/api/yard/compass/update", h.admin, nil); res.Code != http.StatusConflict {
		t.Errorf("update while off %d", res.Code)
	}
}

func TestOnAppSwitchOffRemove(t *testing.T) {
	h := newHarness(t)
	h.job(t, h.do("PUT", "/api/yard/compass", h.admin, map[string]bool{"on": true}))
	file := filepath.Join(h.dir, "compose.yml")
	// Up, then Compass joins the network of the app whose file names it: no recreate, its own network otherwise.
	want := []string{"docker compose -p yard-compass -f " + file + " up -d --remove-orphans", "docker network connect --alias compass yard-compass-lighthouse yard-compass"}
	if got := h.argv(); !slices.Equal(got, want) {
		t.Fatalf("argv %q, want %q", got, want)
	}
	if got := h.box.Joined(); !slices.Equal(got, []string{"yard-compass-lighthouse"}) {
		t.Fatalf("joined %q", got)
	}
	// Joining is done once: a second EnsureNetwork changes nothing.
	if err := h.svc.EnsureNetwork(context.Background(), "lighthouse"); err != nil || len(h.argv()) != 2 {
		t.Fatalf("second join: %v %q", err, h.argv())
	}
	b, err := os.ReadFile(file)
	if err != nil || !strings.Contains(string(b), "image: "+Repo+":"+Version+"\n") || strings.Contains(string(b), "nvidia") {
		t.Fatalf("compose file (the card cannot be used without the toolkit): %v\n%s", err, b)
	}
	if got := h.suite.took(); !slices.Equal(got, []string{""}) {
		t.Errorf("syncs after on: %q", got)
	}
	// The admin token is sealed, never stored plainly.
	sealed := h.svc.load().Admin
	admin, err := h.svc.openAdmin()
	if err != nil || admin == "" || strings.Contains(sealed, admin) {
		t.Fatalf("admin token: %v", err)
	}
	if url, on := h.svc.Want("lighthouse"); !on || url != "http://compass:8040" {
		t.Error("lighthouse not wanted")
	}
	tok, err := h.svc.IssueToken(context.Background(), "lighthouse")
	if err != nil || tok == "" {
		t.Fatalf("issue: %v", err)
	}
	if _, err := h.svc.IssueToken(context.Background(), "nope"); err == nil {
		t.Error("issued a token for an unknown app")
	}
	h.suite.tokens = map[string]string{"lighthouse": tok}

	st := h.status(t)
	if !st.On || st.State != StateLoading || len(st.Loading) == 0 || !st.Installed || len(st.Apps) != 2 || !st.Apps[0].Connected || !st.Apps[0].On {
		t.Errorf("status: %+v", st)
	}

	// Lighthouse's switch off: its token goes, the suite takes it out.
	res := h.do("PUT", "/api/yard/compass/apps/lighthouse", h.admin, map[string]bool{"on": false})
	if res.Code != http.StatusOK {
		t.Fatalf("app off %d %s", res.Code, res.Body)
	}
	if _, on := h.svc.Want("lighthouse"); on {
		t.Error("still wanted")
	}
	if _, err := h.box.Capabilities(context.Background(), "", tok); err != ErrUnauthorized {
		t.Error("the token still works")
	}
	if got := h.suite.took(); !slices.Equal(got, []string{"lighthouse"}) {
		t.Errorf("syncs after app off: %q", got)
	}
	if res := h.do("PUT", "/api/yard/compass/apps/nope", h.admin, map[string]bool{"on": false}); res.Code != http.StatusNotFound {
		t.Errorf("unknown app %d", res.Code)
	}
	h.do("PUT", "/api/yard/compass/apps/lighthouse", h.admin, map[string]bool{"on": true})
	h.suite.took()

	// Compass forgot Lighthouse's token (a restore): the watch loop has it renewed when Compass comes back.
	h.svc.setReachable(false)
	h.svc.tick(context.Background())
	if got := h.suite.took(); !slices.Equal(got, []string{"lighthouse!", ""}) {
		t.Errorf("syncs after compass came back: %q", got)
	}
	// Compass forgot Yard's own token: a new one is made inside the container.
	h.box.mu.Lock()
	h.box.tokens = map[string]fakeToken{}
	h.box.mu.Unlock()
	if _, err := h.svc.IssueToken(context.Background(), "drift"); err != nil {
		t.Fatalf("issue after the store was lost: %v", err)
	}

	if strings.Contains(h.leaks(t), tok) || strings.Contains(h.leaks(t), admin) || strings.Contains(h.do("GET", "/api/yard/compass", h.admin, nil).Body.String(), sealed) {
		t.Error("a token leaked")
	}

	// Off: down, apps disconnected, nothing wanted.
	h.job(t, h.do("PUT", "/api/yard/compass", h.admin, map[string]bool{"on": false}))
	if got := h.argv(); got[len(got)-1] != "docker compose -p yard-compass -f "+file+" down --remove-orphans" {
		t.Errorf("argv %q", got)
	}
	if _, on := h.svc.Want("drift"); on {
		t.Error("wanted after off")
	}
	if st := h.status(t); st.On || st.State != StateOff || !st.Installed {
		t.Errorf("status after off: %+v", st)
	}

	// Remove with the models: the folder goes.
	if err := os.MkdirAll(filepath.Join(h.dir, "data", "models"), 0o755); err != nil {
		t.Fatal(err)
	}
	h.job(t, h.do("POST", "/api/yard/compass/remove", h.admin, map[string]bool{"models": true}))
	if _, err := os.Stat(h.dir); !os.IsNotExist(err) {
		t.Errorf("folder left: %v", err)
	}
	if h.svc.load().Admin != "" {
		t.Error("admin token kept")
	}
	if st := h.status(t); st.Installed {
		t.Error("still installed")
	}
}

func TestRemoveKeepsModelsWhenAsked(t *testing.T) {
	h := newHarness(t)
	h.job(t, h.do("PUT", "/api/yard/compass", h.admin, map[string]bool{"on": true}))
	for _, p := range []string{"models/text.gguf", "cache/x", "compass.db"} {
		full := filepath.Join(h.dir, "data", p)
		_ = os.MkdirAll(filepath.Dir(full), 0o755)
		if err := os.WriteFile(full, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	h.job(t, h.do("POST", "/api/yard/compass/remove", h.admin, map[string]bool{"models": false}))
	if _, err := os.Stat(filepath.Join(h.dir, "data", "models", "text.gguf")); err != nil {
		t.Error("model deleted")
	}
	for _, p := range []string{"cache", "compass.db", "../compose.yml"} {
		if _, err := os.Stat(filepath.Join(h.dir, "data", p)); !os.IsNotExist(err) {
			t.Errorf("%s left", p)
		}
	}
}

func TestReconcileStartsACompassThatIsOnButDown(t *testing.T) {
	h := newHarness(t)
	h.job(t, h.do("PUT", "/api/yard/compass", h.admin, map[string]bool{"on": true}))
	calls := len(h.exec.Calls())
	// Running and current: nothing to do.
	h.svc.Reconcile(context.Background())
	if len(h.exec.Calls()) != calls || h.svc.currentJob() != nil {
		t.Fatal("reconcile restarted a running compass")
	}
	// The container went away (Yard's box restarted without it): started again.
	_, _ = h.box.Runner().Run(context.Background(), hostexec.Cmd{Args: []string{"down"}})
	h.svc.Reconcile(context.Background())
	// The job may already have ended: find it among the records, newest first.
	recs, err := h.srv.App.FindRecordsByFilter("jobs", "kind = 'compass.on' && actor = 'system'", "-created", 1, 0)
	if err != nil || len(recs) != 1 {
		t.Fatalf("no job: %v", err)
	}
	<-h.run.Done(recs[0].Id)
	// The new container is joined to the app's network again.
	if got := h.argv()[calls:]; !slices.Equal(got, []string{"docker compose -p yard-compass -f " + filepath.Join(h.dir, "compose.yml") + " up -d --remove-orphans", "docker network connect --alias compass yard-compass-lighthouse yard-compass"}) {
		t.Errorf("argv %q", got)
	}
}

// jobOf waits for the newest job of a kind and returns its record.
func (h *harness) jobOf(t *testing.T, res *httptest.ResponseRecorder) *core.Record {
	t.Helper()
	var out struct {
		Job struct{ ID string } `json:"job"`
	}
	_ = json.Unmarshal(res.Body.Bytes(), &out)
	select {
	case <-h.run.Done(out.Job.ID):
	case <-time.After(10 * time.Second):
		t.Fatal("job did not end")
	}
	rec, err := h.srv.App.FindRecordById("jobs", out.Job.ID)
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

// Yard makes the data folder as root; Compass runs as 10001 and stops at once if it cannot write there, so every
// start gives the folder to it.
func TestStartGivesTheDataFolderToCompass(t *testing.T) {
	h := newHarness(t)
	h.job(t, h.do("PUT", "/api/yard/compass", h.admin, map[string]bool{"on": true}))
	want := []string{filepath.Join(h.dir, "data") + " 10001:10001"}
	if !slices.Equal(h.chowned, want) {
		t.Fatalf("chowned %q, want %q", h.chowned, want)
	}
}

func TestAFailedStartIsShownAndNotRetriedByYard(t *testing.T) {
	h := newHarness(t)
	unpublished := "Error response from daemon: pull access denied for ghcr.io/jessevl/compass, repository does not exist"
	h.fail = func(c hostexec.Cmd) string {
		if slices.Contains(c.Args, "up") {
			return unpublished
		}
		return ""
	}
	if rec := h.jobOf(t, h.do("PUT", "/api/yard/compass", h.admin, map[string]bool{"on": true})); rec.GetString("status") != "failed" {
		t.Fatalf("job %s", rec.GetString("status"))
	}
	st := h.status(t)
	if !st.On || st.State != StateStopped || !strings.Contains(st.Error, "could not be downloaded") {
		t.Fatalf("status: %+v", st)
	}
	if h.svc.Ready() {
		t.Error("ready after a failed start")
	}
	if got := h.suite.took(); len(got) != 0 {
		t.Errorf("apps synced after a failed start: %q", got)
	}
	// Yard's own start does not try again.
	calls := len(h.exec.Calls())
	h.svc.Reconcile(context.Background())
	if len(h.exec.Calls()) != calls || h.svc.currentJob() != nil {
		t.Fatal("reconcile retried a failed start")
	}
	// Start again: the error goes and Compass starts.
	h.fail = nil
	h.job(t, h.do("PUT", "/api/yard/compass", h.admin, map[string]bool{"on": true}))
	if st := h.status(t); st.Error != "" || st.State == StateStopped {
		t.Fatalf("status after start again: %+v", st)
	}
	if !h.svc.Ready() {
		t.Error("not ready after start again")
	}
}

func TestStartProblemWords(t *testing.T) {
	for in, want := range map[string]string{
		"docker compose up: manifest unknown":                          "could not be downloaded",
		"docker compose up: write /var/lib/x: no space left on device": "The system disk is full",
		"compass did not answer in time; its log in Apps":              "did not answer in time",
		"docker compose up: Error response from daemon: disk is full":  "Compass did not start: docker compose up: Error response from daemon: disk is full",
	} {
		if got := startProblem(errors.New(in)); !strings.Contains(got, want) {
			t.Errorf("%q -> %q", in, got)
		}
	}
}

func TestUpdateSavesTheReleaseOnlyWhenItAnswers(t *testing.T) {
	h := newHarness(t)
	h.job(t, h.do("PUT", "/api/yard/compass", h.admin, map[string]bool{"on": true}))
	if err := h.svc.save(func(r *core.Record) { r.Set("compassLatest", "9.0.0") }); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(h.dir, "compose.yml")
	calls := len(h.exec.Calls())
	h.fail = func(c hostexec.Cmd) string {
		if slices.Contains(c.Args, "pull") {
			return "Error response from daemon: manifest unknown"
		}
		return ""
	}
	if rec := h.jobOf(t, h.do("POST", "/api/yard/compass/update", h.admin, nil)); rec.GetString("status") != "failed" {
		t.Fatalf("update job %s", rec.GetString("status"))
	}
	// The pull failed: the file names the running release again (compose up then changes nothing), the offer stays.
	want := []string{"docker compose -p yard-compass -f " + file + " pull", "docker compose -p yard-compass -f " + file + " up -d --remove-orphans"}
	if got := h.argv()[calls:]; !slices.Equal(got, want) {
		t.Fatalf("argv %q, want %q", got, want)
	}
	b, _ := os.ReadFile(file)
	if st := h.status(t); st.Version != Version || st.Update != "9.0.0" || !strings.Contains(string(b), Repo+":"+Version+"\n") {
		t.Fatalf("after a failed update: %+v\n%s", st, b)
	}
	// It works: the new release is saved and the offer goes.
	h.fail = nil
	h.job(t, h.do("POST", "/api/yard/compass/update", h.admin, nil))
	b, _ = os.ReadFile(file)
	if st := h.status(t); st.Version != "9.0.0" || st.Update != "" || !strings.Contains(string(b), Repo+":9.0.0\n") {
		t.Fatalf("after the update: %+v\n%s", st, b)
	}
}

func TestLocalImageIsNeverPulled(t *testing.T) {
	h := newHarness(t)
	h.svc.opts.Image = "compass:dev"
	h.job(t, h.do("PUT", "/api/yard/compass", h.admin, map[string]bool{"on": true}))
	h.job(t, h.do("POST", "/api/yard/compass/update", h.admin, nil))
	for _, l := range h.argv() {
		if strings.Contains(l, " pull") {
			t.Errorf("pulled: %q", l)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(h.dir, "compose.yml")); !strings.Contains(string(b), "pull_policy: never") {
		t.Errorf("file:\n%s", b)
	}
}

func TestTokenCheckReadsOnlyTheList(t *testing.T) {
	h := newHarness(t)
	h.job(t, h.do("PUT", "/api/yard/compass", h.admin, map[string]bool{"on": true}))
	tok, err := h.svc.IssueToken(context.Background(), "lighthouse")
	if err != nil {
		t.Fatal(err)
	}
	h.suite.tokens = map[string]string{"lighthouse": tok}
	h.suite.took()
	used := func() time.Time {
		h.box.mu.Lock()
		defer h.box.mu.Unlock()
		return h.box.tokens[tok].used
	}
	before := used()
	// Known token: nothing renewed, and the check does not count as the app asking.
	h.svc.setReachable(false)
	h.svc.tick(context.Background())
	if got := h.suite.took(); !slices.Equal(got, []string{""}) {
		t.Errorf("syncs %q", got)
	}
	if !used().Equal(before) {
		t.Error("the check moved last asked")
	}
	// The app holds an older token (restored from a backup): Compass lists another fingerprint, so it is renewed.
	h.suite.tokens = map[string]string{"lighthouse": "cmp_old"}
	h.svc.setReachable(false)
	h.svc.tick(context.Background())
	if got := h.suite.took(); !slices.Equal(got, []string{"lighthouse!", ""}) {
		t.Errorf("syncs for an old token %q", got)
	}
	// A Compass that lists no fingerprint is trusted for a listed app.
	if !(TokenInfo{App: "x"}).matches("anything") || (TokenInfo{Fingerprint: "ab"}).matches("x") {
		t.Error("matches")
	}
}

func TestAppNetworksJoinedLeftAndSwept(t *testing.T) {
	h := newHarness(t)
	h.job(t, h.do("PUT", "/api/yard/compass", h.admin, map[string]bool{"on": true}))
	if !h.box.HasNetwork("yard-compass-lighthouse") || h.box.HasNetwork("yard-compass-drift") {
		t.Fatal("networks after on")
	}
	calls := len(h.exec.Calls())
	// Lighthouse no longer names its network (its switch went off): Compass leaves it and it goes.
	h.svc.DropNetwork(context.Background(), "lighthouse")
	if got := h.argv()[calls:]; !slices.Equal(got, []string{"docker network disconnect yard-compass-lighthouse yard-compass"}) {
		t.Fatalf("argv %q", got)
	}
	if h.box.HasNetwork("yard-compass-lighthouse") || len(h.box.Joined()) != 0 {
		t.Fatal("network left")
	}
	// A network left over (a removed app) is swept; one an app names stays.
	_ = h.svc.EnsureNetwork(context.Background(), "drift")
	_ = h.svc.EnsureNetwork(context.Background(), "lighthouse")
	h.svc.sweepNetworks(context.Background())
	if h.box.HasNetwork("yard-compass-drift") || !h.box.HasNetwork("yard-compass-lighthouse") {
		t.Fatal("sweep")
	}
	if err := h.svc.EnsureNetwork(context.Background(), "nope"); err == nil {
		t.Error("a network for an unknown app")
	}
}

func TestImageFollowsCardAndUpdates(t *testing.T) {
	h := newHarness(t)
	st := stored{}
	if got := h.svc.image(st, true); got != Repo+":"+Version+"-cuda" {
		t.Errorf("cuda image %q", got)
	}
	if got := h.svc.image(stored{Tag: "99.0.0"}, false); got != Repo+":99.0.0" {
		t.Errorf("updated image %q", got)
	}
	if got := h.svc.image(stored{Tag: "0.0.9"}, false); got != Repo+":"+Version {
		t.Errorf("older stored tag wins: %q", got)
	}
	h.svc.opts.Image = "compass:dev"
	if got := h.svc.image(st, true); got != "compass:dev" {
		t.Errorf("override %q", got)
	}
}

func TestOffTickCatchesUpOnlyWhereCompassWas(t *testing.T) {
	h := newHarness(t)
	h.suite.apps = []suite.CompassApp{{ID: "lighthouse", Name: "Lighthouse"}}
	// Never set up, no app names a network: nothing to do.
	h.svc.tick(context.Background())
	if got := h.suite.took(); len(got) != 0 {
		t.Fatalf("syncs on a box without Compass: %q", got)
	}
	// A stopped app still names its network after Off: the apps are brought up to date every ten minutes.
	h.suite.apps[0].UsesNetwork = true
	h.svc.checkedTokens = time.Time{}
	h.svc.tick(context.Background())
	if got := h.suite.took(); !slices.Equal(got, []string{""}) {
		t.Fatalf("syncs %q", got)
	}
}

// The card became usable while Yard was away (its driver came with a restart): Yard's check at start writes the file
// with the card and starts Compass again on it.
func TestReconcileMovesCompassToACardThatBecameUsable(t *testing.T) {
	h := newHarness(t)
	card := GPU{Present: true, Name: "NVIDIA RTX A2000"}
	h.svc.opts.GPU = func(context.Context) GPU { return card }
	h.job(t, h.do("PUT", "/api/yard/compass", h.admin, map[string]bool{"on": true}))
	file := filepath.Join(h.dir, "compose.yml")
	if b, _ := os.ReadFile(file); strings.Contains(string(b), "nvidia") {
		t.Fatalf("a card that is not usable:\n%s", b)
	}
	calls := len(h.exec.Calls())
	card.Usable = true
	h.svc.Reconcile(context.Background())
	recs, err := h.srv.App.FindRecordsByFilter("jobs", "kind = 'compass.on' && actor = 'system'", "-created", 1, 0)
	if err != nil || len(recs) != 1 {
		t.Fatalf("no job: %v", err)
	}
	<-h.run.Done(recs[0].Id)
	if got := h.argv()[calls:]; len(got) == 0 || got[0] != "docker compose -p yard-compass -f "+file+" up -d --remove-orphans" {
		t.Errorf("argv %q", got)
	}
	b, _ := os.ReadFile(file)
	if !strings.Contains(string(b), "driver: nvidia") || !strings.Contains(string(b), "-cuda") {
		t.Errorf("file:\n%s", b)
	}
	if st := h.status(t); st.State != StateLoading || st.Device != "cuda" {
		t.Errorf("status: %+v", st)
	}
}

func TestACardDockerRefusesLeavesCompassOnTheProcessor(t *testing.T) {
	h := newHarness(t)
	usable, refused := true, 0
	h.svc.opts.GPU = func(context.Context) GPU { return GPU{Present: true, Name: "NVIDIA RTX A2000", Usable: usable} }
	h.svc.opts.CardRefused = func() { refused++; usable = false }
	file := filepath.Join(h.dir, "compose.yml")
	h.fail = func(c hostexec.Cmd) string {
		if b, _ := os.ReadFile(file); slices.Contains(c.Args, "up") && strings.Contains(string(b), "driver: nvidia") {
			// What Compose prints before the reason is longer than a short error line.
			return strings.Repeat(" Container yard-compass  Recreate \n", 20) + `Error response from daemon: could not select device driver "nvidia" with capabilities: [[gpu]]`
		}
		return ""
	}
	h.job(t, h.do("PUT", "/api/yard/compass", h.admin, map[string]bool{"on": true}))
	if b, _ := os.ReadFile(file); refused != 1 || strings.Contains(string(b), "nvidia") || strings.Contains(string(b), "-cuda") {
		t.Errorf("refused %d times, file:\n%s", refused, b)
	}
	if st := h.status(t); st.State != StateLoading || st.Device != "cpu" || st.Error != "" {
		t.Errorf("status: %+v", st)
	}
}

func TestCardRefused(t *testing.T) {
	for msg, want := range map[string]bool{
		`Error response from daemon: could not select device driver "nvidia" with capabilities: [[gpu]]`: true,
		"nvidia-container-cli: initialization error: nvml error: driver not loaded":                      true,
		"CDI device injection failed: unresolvable CDI devices nvidia.com/gpu=0":                         true,
		"pull access denied for ghcr.io/jessevl/compass":                                                 false,
		"Bind for 127.0.0.1:8095 failed: port is already allocated":                                      false,
	} {
		if cardRefused(&hostexec.ExitError{Code: 1, Stderr: msg}) != want || cardRefused(errors.New(msg)) != want {
			t.Errorf("%s: want %v", msg, want)
		}
	}
}
