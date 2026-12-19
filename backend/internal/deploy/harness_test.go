// @file harness_test.go
// @description Test harness for the deploy endpoints: a temporary PocketBase app, a fake host root, a fake runner that records compose argv, a stub Docker engine and a recording route hook.
package deploy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"

	"yard/internal/auth"
	"yard/internal/docker"
	"yard/internal/hostexec"
	"yard/internal/hostfs"
	"yard/internal/jobs"
	"yard/internal/secrets"
	"yard/internal/testutil"
)

// stubEngine answers only the call deploy makes; any other call panics on the nil embedded engine, which is the point.
type stubEngine struct {
	docker.Engine
	containers []docker.Container
}

func (s *stubEngine) Containers(context.Context) ([]docker.Container, error) {
	return s.containers, nil
}

type recRoutes struct {
	mu       sync.Mutex
	deployed []AppInfo
	removed  []string
	err      error
	// hooked are the OnDeployed calls, as "actor slug".
	hooked []string
}

func (r *recRoutes) onDeployed(_ context.Context, actor, slug string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.hooked = append(r.hooked, actor+" "+slug)
}

func (r *recRoutes) AppDeployed(_ context.Context, a AppInfo) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.deployed = append(r.deployed, a)
	return r.err
}

func (r *recRoutes) AppRemoved(_ context.Context, _, slug string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.removed = append(r.removed, slug)
	return nil
}

type harness struct {
	srv     *testutil.Server
	svc     *Service
	exec    *hostexec.Fake
	fsys    *hostfs.FS
	root    string
	runner  *jobs.Runner
	engine  *stubEngine
	routes  *recRoutes
	box     *secrets.Box
	admin   string
	shares  string
	visible map[string]bool
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	root := t.TempDir()
	fsys, err := hostfs.New(hostfs.Options{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	box, err := secrets.New(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{
		exec: hostexec.NewFake(hostexec.Options{Allow: hostexec.Allowlist{"docker": {Path: "/usr/bin/docker"}}}),
		fsys: fsys, root: fsys.Root(), engine: &stubEngine{}, routes: &recRoutes{}, box: box, visible: map[string]bool{},
	}
	h.srv = testutil.NewServer(t, func(app *tests.TestApp) {
		runner, err := jobs.New(app, jobs.Options{DataRoot: t.TempDir(), ProgressEvery: time.Millisecond})
		if err != nil {
			t.Fatal(err)
		}
		runner.ShutdownOnCleanup(t)
		h.runner = runner
		h.svc = New(app, runner, h.exec, fsys, box, h.engine, Options{Routes: h.routes, OnDeployed: h.routes.onDeployed, Visible: func(d string) bool { return h.visible[d] }})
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

// do sends a JSON request as the given token.
func (h *harness) do(method, path, token string, body any) *httptest.ResponseRecorder {
	var rd *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, rd)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", token)
	}
	return h.srv.Do(req)
}

// as sends a request as the admin and decodes the answer.
func (h *harness) as(t *testing.T, method, path string, body any, wantCode int) map[string]any {
	t.Helper()
	res := h.do(method, path, h.admin, body)
	if res.Code != wantCode {
		t.Fatalf("%s %s = %d, want %d: %s", method, path, res.Code, wantCode, res.Body)
	}
	var out map[string]any
	if res.Body.Len() > 0 {
		if err := json.Unmarshal(res.Body.Bytes(), &out); err != nil {
			t.Fatalf("%s %s: %v: %s", method, path, err, res.Body)
		}
	}
	return out
}

// await waits for the job in an answer and returns its record.
func (h *harness) await(t *testing.T, answer map[string]any) *core.Record {
	t.Helper()
	id := answer["job"].(map[string]any)["id"].(string)
	select {
	case <-h.runner.Done(id):
	case <-time.After(10 * time.Second):
		t.Fatal("job did not finish")
	}
	rec, err := h.srv.App.FindRecordById("jobs", id)
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

// hostPath maps a host path to the fake root.
func (h *harness) hostPath(p string) string { return filepath.Join(h.root, filepath.FromSlash(p)) }

func (h *harness) readHost(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(h.hostPath(p))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func (h *harness) hostExists(p string) bool {
	_, err := os.Lstat(h.hostPath(p))
	return err == nil
}

// argv lists the docker arguments of every command the fake received.
func (h *harness) argv() [][]string {
	var out [][]string
	for _, c := range h.exec.Calls() {
		out = append(out, append([]string{c.Name}, c.Args...))
	}
	return out
}

// answerOK registers empty successes for the compose commands of a project.
func (h *harness) answerOK(project, dir string, extra ...[]string) {
	base := []string{"compose", "-p", project, "--project-directory", dir}
	for _, tail := range append([][]string{{"pull"}, {"up", "-d", "--wait"}, {"up", "-d", "--wait", "--remove-orphans"}, {"down", "--remove-orphans"}, {"down", "--remove-orphans", "--volumes"}}, extra...) {
		h.exec.On(hostexec.Answer{Stdout: "ok\n"}, "docker", append(append([]string{}, base...), tail...)...)
	}
}

func (h *harness) jobLog(t *testing.T, job *core.Record) string {
	t.Helper()
	b, err := os.ReadFile(job.GetString("logPath"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

var errHook = errors.New("the proxy is not running")

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

// runningWithPort is a running container of another compose project that publishes a host port.
func runningWithPort(project, name string, port uint16) docker.Container {
	return docker.Container{
		ID: name, Names: []string{"/" + name}, State: "running",
		Labels: map[string]string{docker.LabelProject: project, docker.LabelWorkingDir: "/srv/yard/apps/" + project},
		Ports:  []docker.Port{{PrivatePort: port, PublicPort: port, Type: "tcp"}},
	}
}
