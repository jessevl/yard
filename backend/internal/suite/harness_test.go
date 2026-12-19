// @file harness_test.go
// @description Test harness for the suite: a temporary PocketBase app, the real deploy service on a fake host root and fake compose runner, and a fake suite app listening on 127.0.0.1 that records every claim call it gets.
package suite

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"

	"yard/internal/auth"
	"yard/internal/deploy"
	"yard/internal/docker"
	"yard/internal/hostexec"
	"yard/internal/hostfs"
	"yard/internal/jobs"
	"yard/internal/secrets"
	"yard/internal/testutil"
	"yard/internal/updates"
)

type stubEngine struct{ docker.Engine }

func (stubEngine) Containers(context.Context) ([]docker.Container, error) { return nil, nil }

// fakeApp is a suite app's side of the claim: it records the calls it gets and answers by a script.
type fakeApp struct {
	*httptest.Server
	mu    sync.Mutex
	calls []fakeCall
	// answer decides the reply to call number n (0-based).
	answer func(n int, w http.ResponseWriter, r *http.Request)
}

type fakeCall struct {
	Token  string
	Remote string
	Host   string
	Body   claimRequest
}

const fakeLink = "https://harbour.local/claim/ZmFrZS1jbGFpbS1zZWNyZXQ"

// okAnswer is the answer of an app that accepts the claim.
func okAnswer(_ int, w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"url": fakeLink, "expiresAt": time.Now().Add(time.Hour).UTC().Format(time.RFC3339)})
}

func newFakeApp(t *testing.T, answer func(int, http.ResponseWriter, *http.Request)) *fakeApp {
	t.Helper()
	f := &fakeApp{answer: answer}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body claimRequest
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		n := len(f.calls)
		f.calls = append(f.calls, fakeCall{Token: r.Header.Get("X-Setup-Token"), Remote: r.RemoteAddr, Host: r.Host, Body: body})
		f.mu.Unlock()
		if r.URL.Path != "/api/setup/claim" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		f.answer(n, w, r)
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeApp) port() int {
	u, _ := url.Parse(f.URL)
	_, p, _ := net.SplitHostPort(u.Host)
	n, _ := strconv.Atoi(p)
	return n
}

func (f *fakeApp) hits() []fakeCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]fakeCall(nil), f.calls...)
}

type harness struct {
	srv   *testutil.Server
	svc   *Service
	dep   *deploy.Service
	exec  *hostexec.Fake
	root  string
	run   *jobs.Runner
	box   *secrets.Box
	admin string
	other string
	// ownerTok caches ownerToken.
	ownerTok string
	// ups records the .env and compose.yml of lighthouse at each `compose up`.
	ups []upSnapshot
	// upsBy is the same for every app, by id.
	upsBy map[string][]upSnapshot
	// upFails makes `compose up` fail.
	upFails bool
	// missing names the disks the deploy service's missing-disk check reports; nil means none.
	missing func(paths []string) []string
	// folders is what the folders service lists.
	folders *fakeFolders
}

func newHarness(t *testing.T, ports map[string]int) *harness {
	return newHarnessWith(t, ports, nil)
}

func newHarnessWith(t *testing.T, ports map[string]int, reg *updates.Registry) *harness {
	t.Helper()
	fsys, err := hostfs.New(hostfs.Options{Root: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	box, err := secrets.New(bytes.Repeat([]byte{9}, 32))
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{exec: hostexec.NewFake(hostexec.Options{Allow: hostexec.Allowlist{"docker": {Path: "/usr/bin/docker"}}}), root: fsys.Root(), box: box, folders: &fakeFolders{}}
	h.exec.Handle(func(c hostexec.Cmd) (hostexec.Answer, bool) {
		for _, a := range c.Args {
			if a == "up" {
				h.snapshotUp(c)
			}
			if a == "up" && h.upFails {
				return hostexec.Answer{ExitCode: 1, Stderr: "boom"}, true
			}
		}
		return hostexec.Answer{Stdout: "ok\n"}, true
	})
	h.srv = testutil.NewServer(t, func(app *tests.TestApp) {
		runner, err := jobs.New(app, jobs.Options{DataRoot: t.TempDir(), ProgressEvery: time.Millisecond})
		if err != nil {
			t.Fatal(err)
		}
		// Cleanups run last-in-first-out: the runner shuts down first (a finishing job may still start a push through
		// Sync), then the pushes in flight are waited for, then the app goes away.
		t.Cleanup(func() { h.svc.Flush() })
		runner.ShutdownOnCleanup(t)
		h.run = runner
		h.dep = deploy.New(app, runner, h.exec, fsys, box, stubEngine{}, deploy.Options{DiskGuard: func(p []string) []string {
			if h.missing == nil {
				return nil
			}
			return h.missing(p)
		},
			// As internal/server wires them: a deployed or removed suite app updates the other apps' lists.
			OnDeployed: func(_ context.Context, actor, slug string) { h.svc.Sync(actor, slug) },
			OnRemoved:  func(_ context.Context, actor, slug string) { h.svc.Sync(actor, slug) },
			BeforeUp:   func(ctx context.Context, slug string) { h.svc.PrepareUp(ctx, slug) }})
		h.svc = New(app, h.dep, runner, Options{Ports: ports, Registry: reg, Folders: h.folders, RetryEvery: 5 * time.Millisecond, RetryFor: 2 * time.Second})
		app.OnServe().BindFunc(func(se *core.ServeEvent) error {
			h.svc.Routes(se.Router)
			// The deploy endpoints too, so a test can edit or remove a suite app as a person would.
			h.dep.Routes(se.Router)
			return se.Next()
		})
	})
	h.admin = h.token(t, "jelle", auth.RoleAdmin)
	h.other = h.token(t, "sam", auth.RoleMember)
	return h
}

// ownerToken is a session of a new admin who is the owner (the person who set Yard up); made once.
func (h *harness) ownerToken(t *testing.T) string {
	t.Helper()
	if h.ownerTok == "" {
		_, h.ownerTok = h.person(t, "owner", auth.RoleAdmin, true)
	}
	return h.ownerTok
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

// install answers the form the wizard sends.
func installBody() map[string]any {
	return map[string]any{
		"household": map[string]any{"name": "The Bakkers", "timeZone": "Europe/Amsterdam"},
		"admin":     map[string]any{"name": "Jelle", "email": "jelle@example.com"},
	}
}

// installApp installs id as the admin and waits for both jobs.
func (h *harness) installApp(t *testing.T, id string) (deployJob, claimJob *core.Record) {
	t.Helper()
	res := h.do("POST", "/api/yard/suite/"+id+"/install", h.admin, installBody())
	if res.Code != http.StatusAccepted {
		t.Fatalf("install %s = %d: %s", id, res.Code, res.Body)
	}
	var out struct {
		Jobs map[string]string `json:"jobs"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return h.await(t, out.Jobs["deploy"]), h.await(t, out.Jobs["claim"])
}

func (h *harness) await(t *testing.T, id string) *core.Record {
	t.Helper()
	select {
	case <-h.run.Done(id):
	case <-time.After(10 * time.Second):
		t.Fatal("job did not finish")
	}
	rec, err := h.srv.App.FindRecordById("jobs", id)
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

func (h *harness) envOf(t *testing.T, id string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(h.root, "srv", "yard", "apps", id, ".env"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// everythingYardKeeps is the text of every place a secret could leak to: job records and logs, audit records, app
// records without their sealed values, and the answers of the list endpoint.
func (h *harness) everythingYardKeeps(t *testing.T) string {
	t.Helper()
	var all bytes.Buffer
	for _, col := range []string{"jobs", "audit", "apps"} {
		recs, err := h.srv.App.FindAllRecords(col)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range recs {
			b, _ := json.Marshal(r)
			all.Write(b)
			if col == "jobs" {
				if log, err := os.ReadFile(r.GetString("logPath")); err == nil {
					all.Write(log)
				}
			}
		}
	}
	all.Write(h.do("GET", "/api/yard/suite", h.admin, nil).Body.Bytes())
	return all.String()
}

type upSnapshot struct{ Env, Compose string }

// snapshotUp keeps what the files of the app being started hold at the moment compose starts it: in upsBy for every
// app, and in ups for Lighthouse.
func (h *harness) snapshotUp(c hostexec.Cmd) {
	id := "lighthouse"
	for i, a := range c.Args {
		if a == "--project-directory" && i+1 < len(c.Args) {
			id = filepath.Base(c.Args[i+1])
		}
	}
	dir := filepath.Join(h.root, "srv", "yard", "apps", id)
	env, _ := os.ReadFile(filepath.Join(dir, ".env"))
	text, _ := os.ReadFile(filepath.Join(dir, "compose.yml"))
	snap := upSnapshot{Env: string(env), Compose: string(text)}
	if h.upsBy == nil {
		h.upsBy = map[string][]upSnapshot{}
	}
	h.upsBy[id] = append(h.upsBy[id], snap)
	if id == "lighthouse" {
		h.ups = append(h.ups, snap)
	}
}

// writeCompose replaces the compose file Yard wrote for an app, to stand in for an app that runs another release.
func (h *harness) writeCompose(t *testing.T, id, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(h.root, "srv", "yard", "apps", id, "compose.yml"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}
