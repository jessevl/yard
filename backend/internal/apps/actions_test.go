// @file actions_test.go
// @description Endpoint tests for app and container actions: authorization, the state change on the example box, the exact compose argv for recreate, audit, activity, and the refusals.
package apps

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"

	"yard/internal/auth"
	"yard/internal/docker"
	"yard/internal/fakehost"
	"yard/internal/hostexec"
	"yard/internal/jobs"
	"yard/internal/recreate"
	"yard/internal/testutil"
)

type actionHarness struct {
	srv *testutil.Server
	box *fakehost.Box
	// engine is the box's Docker with a start that can fail and containers that hold ports.
	engine *portEngine
	runner *jobs.Runner
	admin  string
	shares string
	pinned map[string]bool
	// guard is the missing-disk check the actions use; nil means none.
	guard   func(paths []string) []string
	intents *recreate.Store
	act     *Actions
}

func newActionHarness(t *testing.T) *actionHarness {
	t.Helper()
	h := &actionHarness{box: fakehost.New(func() time.Time { return t0 }, hostexec.Options{}), pinned: map[string]bool{}}
	h.srv = testutil.NewServer(t, func(app *tests.TestApp) {
		var err error
		h.runner, err = jobs.New(app, jobs.Options{DataRoot: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		h.runner.ShutdownOnCleanup(t)
		h.engine = &portEngine{Docker: h.box.Docker}
		svc := New(app, h.engine, nil)
		h.intents = recreate.NewStore(app, h.engine)
		h.act = NewActions(svc, ActionOptions{Intents: h.intents, Local: h.box.Local, Jobs: h.runner, Pinned: func(dir string) bool { return h.pinned[dir] }, DiskGuard: func(p []string) []string {
			if h.guard == nil {
				return nil
			}
			return h.guard(p)
		}})
		app.OnServe().BindFunc(func(se *core.ServeEvent) error {
			h.act.Routes(se.Router)
			return se.Next()
		})
	})
	_, h.admin = newUser(t, h.srv.App, "jelle", auth.RoleAdmin)
	_, h.shares = newUser(t, h.srv.App, "sam", auth.RoleMember)
	return h
}

func (h *actionHarness) post(path, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, path, nil)
	if token != "" {
		req.Header.Set("Authorization", token)
	}
	return h.srv.Do(req)
}

// job decodes a 202 answer and waits for the job to end.
func (h *actionHarness) job(t *testing.T, res *httptest.ResponseRecorder) JobStarted {
	t.Helper()
	if res.Code != http.StatusAccepted {
		t.Fatalf("status %d: %s", res.Code, res.Body)
	}
	var js JobStarted
	if err := json.Unmarshal(res.Body.Bytes(), &js); err != nil {
		t.Fatal(err)
	}
	select {
	case <-h.runner.Done(js.JobID):
	case <-time.After(10 * time.Second):
		t.Fatalf("job %s did not finish", js.JobID)
	}
	rec, err := h.srv.App.FindRecordById("jobs", js.JobID)
	if err != nil {
		t.Fatal(err)
	}
	if rec.GetString("status") != "succeeded" {
		t.Fatalf("job %s: %s %s", js.JobID, rec.GetString("status"), rec.GetString("error"))
	}
	return js
}

func (h *actionHarness) states(t *testing.T, prefix string) []string {
	t.Helper()
	cs, err := h.box.Docker.Containers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, c := range cs {
		if len(c.Name()) >= len(prefix) && c.Name()[:len(prefix)] == prefix {
			out = append(out, c.State)
		}
	}
	return out
}

func (h *actionHarness) auditActions(t *testing.T) []string {
	t.Helper()
	recs, err := h.srv.App.FindAllRecords("audit")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, r := range recs {
		out = append(out, r.GetString("action")+" "+r.GetString("target"))
	}
	return out
}

func TestActionsNeedAnAdmin(t *testing.T) {
	h := newActionHarness(t)
	for _, p := range []string{"/api/yard/apps/immich/stop", "/api/yard/apps/immich/recreate", "/api/yard/containers/immich-redis-1/restart"} {
		if res := h.post(p, ""); res.Code != http.StatusUnauthorized {
			t.Errorf("%s anonymous = %d", p, res.Code)
		}
		if res := h.post(p, h.shares); res.Code != http.StatusForbidden {
			t.Errorf("%s as shares = %d", p, res.Code)
		}
	}
	for _, s := range h.states(t, "immich-") {
		if s != "running" {
			t.Fatalf("a refused request changed the box: %v", h.states(t, "immich-"))
		}
	}
}

func TestStopThenStartAnApp(t *testing.T) {
	h := newActionHarness(t)
	js := h.job(t, h.post("/api/yard/apps/immich/stop", h.admin))
	if js.Kind != "app.stop" || js.Resource != "app:immich" {
		t.Fatalf("job = %+v", js)
	}
	if got := h.states(t, "immich-"); !slices.Equal(got, []string{"exited", "exited", "exited", "exited"}) {
		t.Fatalf("after stop: %v", got)
	}
	h.job(t, h.post("/api/yard/apps/immich/start", h.admin))
	if got := h.states(t, "immich-"); !slices.Equal(got, []string{"running", "running", "running", "running"}) {
		t.Fatalf("after start: %v", got)
	}
	if calls := h.box.Local.Calls(); len(calls) != 0 {
		t.Fatalf("start and stop go through the Engine API, not the compose CLI: %v", calls)
	}
	got := h.auditActions(t)
	for _, want := range []string{"app.stop app:immich", "app.start app:immich"} {
		if !slices.Contains(got, want) {
			t.Errorf("audit lacks %q: %v", want, got)
		}
	}
	events, _ := h.srv.App.FindAllRecords("events")
	if len(events) == 0 {
		t.Error("no activity entry")
	}
}

func TestStopOrderIsReverseOfDependencies(t *testing.T) {
	mk := func(service, deps string) docker.Container {
		return docker.Container{ID: service, Names: []string{"/" + service}, Labels: map[string]string{docker.LabelService: service, LabelDependsOn: deps}}
	}
	cs := []docker.Container{mk("server", "db:service_healthy:true,redis:service_started:false"), mk("db", ""), mk("redis", "")}
	var names []string
	for _, c := range startOrder(cs) {
		names = append(names, c.ID)
	}
	if !slices.Equal(names, []string{"db", "redis", "server"}) {
		t.Fatalf("start order = %v", names)
	}
	// A cycle must not hang or lose containers.
	cyc := []docker.Container{mk("a", "b:x:false"), mk("b", "a:x:false")}
	if got := startOrder(cyc); len(got) != 2 {
		t.Fatalf("cycle: %v", got)
	}
}

func TestContainerActionsAreImmediate(t *testing.T) {
	h := newActionHarness(t)
	res := h.post("/api/yard/containers/immich-redis-1/stop", h.admin)
	if res.Code != http.StatusOK {
		t.Fatalf("stop = %d %s", res.Code, res.Body)
	}
	var done ContainerDone
	_ = json.Unmarshal(res.Body.Bytes(), &done)
	if done.Name != "immich-redis-1" || done.Action != "stop" {
		t.Fatalf("done = %+v", done)
	}
	cs, _ := h.box.Docker.Containers(context.Background())
	for _, c := range cs {
		if c.Name() == "immich-redis-1" && c.State != "exited" {
			t.Fatalf("redis is %s", c.State)
		}
	}
	// Start by (12-character) ID works too.
	id := done.ID[:12]
	if res := h.post("/api/yard/containers/"+id+"/start", h.admin); res.Code != http.StatusOK {
		t.Fatalf("start by id = %d %s", res.Code, res.Body)
	}
	if res := h.post("/api/yard/containers/nope/start", h.admin); res.Code != http.StatusNotFound {
		t.Fatalf("missing container = %d", res.Code)
	}
	if !slices.Contains(h.auditActions(t), "container.stop container:immich-redis-1") {
		t.Fatalf("audit = %v", h.auditActions(t))
	}
}

func TestRecreateRunsComposeWithExactArgv(t *testing.T) {
	h := newActionHarness(t)
	js := h.job(t, h.post("/api/yard/apps/drift/recreate", h.admin))
	if js.Kind != "app.recreate" {
		t.Fatalf("job = %+v", js)
	}
	calls := h.box.Local.Calls()
	if len(calls) != 1 {
		t.Fatalf("calls = %v", calls)
	}
	want := []string{"compose", "-p", "drift", "--project-directory", "/srv/yard/apps/drift", "up", "-d", "--force-recreate"}
	if calls[0].Name != "docker" || !slices.Equal(calls[0].Args, want) {
		t.Fatalf("argv = %s %v", calls[0].Name, calls[0].Args)
	}
	if calls[0].Actor == "" {
		t.Error("the command has no actor for the audit record")
	}

	// One container: only its service.
	h.job(t, h.post("/api/yard/containers/immich-redis-1/recreate", h.admin))
	calls = h.box.Local.Calls()
	last := calls[len(calls)-1]
	want = []string{"compose", "-p", "immich", "--project-directory", "/srv/yard/apps/immich", "up", "-d", "--force-recreate", "redis"}
	if !slices.Equal(last.Args, want) {
		t.Fatalf("argv = %v", last.Args)
	}
}

func TestRecreateRefusedForUnmanagedAndStandalone(t *testing.T) {
	h := newActionHarness(t)
	for _, p := range []string{"/api/yard/apps/portainer/recreate", "/api/yard/apps/watchtower/recreate", "/api/yard/containers/watchtower/recreate"} {
		if res := h.post(p, h.admin); res.Code != http.StatusConflict {
			t.Errorf("%s = %d, want 409", p, res.Code)
		}
	}
	if len(h.box.Local.Calls()) != 0 {
		t.Fatal("a refused recreate ran a command")
	}
	if res := h.post("/api/yard/apps/nope/stop", h.admin); res.Code != http.StatusNotFound {
		t.Errorf("unknown app = %d", res.Code)
	}
	// Unmanaged apps can still be stopped through the Engine API.
	h.job(t, h.post("/api/yard/apps/watchtower/stop", h.admin))
}

func TestSystemContainersAreRefused(t *testing.T) {
	h := newActionHarness(t)
	ctx := context.Background()
	if _, err := h.box.Docker.CreateContainer(ctx, docker.CreateSpec{Name: "yard-proxy", Image: "caddy:2"}); err != nil {
		t.Fatal(err)
	}
	_ = h.box.Docker.StartContainer(ctx, "yard-proxy")
	for _, a := range actionNames {
		if res := h.post("/api/yard/containers/yard-proxy/"+a, h.admin); res.Code != http.StatusForbidden {
			t.Errorf("%s yard-proxy = %d, want 403", a, res.Code)
		}
	}
	if res := h.post("/api/yard/apps/yard-proxy/stop", h.admin); res.Code != http.StatusNotFound {
		t.Errorf("yard-proxy is not an app: %d", res.Code)
	}
	cs, _ := h.box.Docker.Containers(ctx)
	for _, c := range cs {
		if c.Name() == "yard-proxy" && c.State != "running" {
			t.Fatal("a system container was stopped")
		}
	}
}

// An app under a rollback pin is recreated with the pin, or the recreate would run the tags again.
func TestRecreateKeepsTheRollbackPin(t *testing.T) {
	h := newActionHarness(t)
	h.pinned["/srv/yard/apps/drift"] = true
	h.job(t, h.post("/api/yard/apps/drift/recreate", h.admin))
	calls := h.box.Local.Calls()
	want := []string{"compose", "-p", "drift", "--project-directory", "/srv/yard/apps/drift",
		"-f", "/srv/yard/apps/drift/compose.yml", "-f", "/srv/yard/apps/drift/yard.rollback.yml", "up", "-d", "--force-recreate"}
	if len(calls) != 1 || !slices.Equal(calls[0].Args, want) {
		t.Fatalf("calls = %v", calls)
	}
}

func TestRecreateAnswers409WhileADiskIsMissing(t *testing.T) {
	h := newActionHarness(t)
	h.guard = func(paths []string) []string {
		for _, p := range paths {
			if strings.HasPrefix(p, "/mnt/photos/") {
				return []string{"photos"}
			}
		}
		return nil
	}
	res := h.post("/api/yard/apps/immich/recreate", h.admin)
	if res.Code != http.StatusConflict || !strings.Contains(res.Body.String(), "Disk photos is not ready. Connect it, then try again.") {
		t.Fatalf("recreate = %d %s", res.Code, res.Body)
	}
	if len(h.box.Local.Calls()) != 0 {
		t.Error("a refused recreate ran a command")
	}
	// An app on no missing disk is unaffected.
	if res := h.post("/api/yard/apps/drift/recreate", h.admin); res.Code != http.StatusAccepted {
		t.Errorf("recreate of another app = %d %s", res.Code, res.Body)
	}
}

// portEngine is the example box's Docker, except that starting can fail and other containers can hold ports.
type portEngine struct {
	*fakehost.Docker
	startErr error
	extra    []docker.Container
}

func (p *portEngine) StartContainer(ctx context.Context, id string) error {
	if p.startErr != nil {
		return p.startErr
	}
	return p.Docker.StartContainer(ctx, id)
}

func (p *portEngine) RestartContainer(ctx context.Context, id string, t time.Duration) error {
	if p.startErr != nil {
		return p.startErr
	}
	return p.Docker.RestartContainer(ctx, id, t)
}

func (p *portEngine) Containers(ctx context.Context) ([]docker.Container, error) {
	cs, err := p.Docker.Containers(ctx)
	return append(cs, p.extra...), err
}

const portTakenText = "Error response from daemon: driver failed programming external connectivity on endpoint x: Bind for 0.0.0.0:8080 failed: port is already allocated"

var watchtowerHoldsPort = docker.Container{ID: "wt1", Names: []string{"/portainer"}, State: "running", Ports: []docker.Port{{PublicPort: 8080, PrivatePort: 8080, Type: "tcp"}}}

// jobFailure waits for a job to end and returns its error text.
func (h *actionHarness) jobFailure(t *testing.T, res *httptest.ResponseRecorder) string {
	t.Helper()
	if res.Code != http.StatusAccepted {
		t.Fatalf("status %d: %s", res.Code, res.Body)
	}
	var js JobStarted
	if err := json.Unmarshal(res.Body.Bytes(), &js); err != nil {
		t.Fatal(err)
	}
	select {
	case <-h.runner.Done(js.JobID):
	case <-time.After(10 * time.Second):
		t.Fatalf("job %s did not finish", js.JobID)
	}
	rec, err := h.srv.App.FindRecordById("jobs", js.JobID)
	if err != nil {
		t.Fatal(err)
	}
	if rec.GetString("status") != "failed" {
		t.Fatalf("job %s: %s", js.JobID, rec.GetString("status"))
	}
	return rec.GetString("error")
}

func TestRecreateSaysWhoHoldsATakenPort(t *testing.T) {
	h := newActionHarness(t)
	h.engine.extra = []docker.Container{watchtowerHoldsPort}
	h.box.Local.On(hostexec.Answer{ExitCode: 1, Stderr: portTakenText}, "docker",
		"compose", "-p", "drift", "--project-directory", "/srv/yard/apps/drift", "up", "-d", "--force-recreate")
	want := "Port 8080 is in use by portainer."
	if got := h.jobFailure(t, h.post("/api/yard/apps/drift/recreate", h.admin)); !strings.HasPrefix(got, want) {
		t.Errorf("app recreate error = %q, want prefix %q", got, want)
	}
	h.box.Local.On(hostexec.Answer{ExitCode: 1, Stderr: portTakenText}, "docker",
		"compose", "-p", "immich", "--project-directory", "/srv/yard/apps/immich", "up", "-d", "--force-recreate", "redis")
	if got := h.jobFailure(t, h.post("/api/yard/containers/immich-redis-1/recreate", h.admin)); !strings.HasPrefix(got, want) {
		t.Errorf("container recreate error = %q, want prefix %q", got, want)
	}
}

func TestStartAndRestartSayWhoHoldsATakenPort(t *testing.T) {
	h := newActionHarness(t)
	h.engine.extra = []docker.Container{watchtowerHoldsPort}
	h.engine.startErr = &docker.APIError{Status: http.StatusInternalServerError, Message: portTakenText}
	for _, action := range []string{"start", "restart"} {
		res := h.post("/api/yard/containers/immich-redis-1/"+action, h.admin)
		if res.Code != http.StatusBadGateway || !strings.Contains(res.Body.String(), "Port 8080 is in use by portainer.") || strings.Contains(res.Body.String(), "already allocated") {
			t.Errorf("%s = %d %s", action, res.Code, res.Body)
		}
	}
	// An app-wide start collects each container's error, so it says it too.
	if got := h.jobFailure(t, h.post("/api/yard/apps/immich/start", h.admin)); !strings.Contains(got, "Port 8080 is in use by portainer.") {
		t.Errorf("app start error = %q", got)
	}
	// Other engine errors are untouched.
	h.engine.startErr = &docker.APIError{Status: http.StatusInternalServerError, Message: "no space left"}
	if res := h.post("/api/yard/containers/immich-redis-1/start", h.admin); !strings.Contains(res.Body.String(), "no space left") {
		t.Errorf("other error = %d %s", res.Code, res.Body)
	}
}

func TestRecreateWritesAndClearsTheNote(t *testing.T) {
	h := newActionHarness(t)
	var during []recreate.Intent
	h.act.opts.Local = upSpy{Runner: h.box.Local, fn: func() { during, _ = h.intents.Pending() }}
	h.job(t, h.post("/api/yard/apps/drift/recreate", h.admin))
	if len(during) != 1 || during[0].Slug != "drift" || during[0].Op != recreate.OpRecreate || during[0].Project != "drift" {
		t.Fatalf("note during up = %+v", during)
	}
	if p, _ := h.intents.Pending(); len(p) != 0 {
		t.Fatalf("note left: %+v", p)
	}
}

// upSpy runs fn before every `compose up` it passes on.
type upSpy struct {
	hostexec.Runner
	fn func()
}

func (s upSpy) Run(ctx context.Context, c hostexec.Cmd) (hostexec.Result, error) {
	if slices.Contains(c.Args, "up") {
		s.fn()
	}
	return s.Runner.Run(ctx, c)
}
