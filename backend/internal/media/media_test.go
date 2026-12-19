// @file media_test.go
// @description The media stack end to end against a temporary PocketBase app: the real deploy service on a fake host root and fake compose runner, a fake Docker engine, and one replay server per app that answers from the recorded exchanges of the real apps (internal/catalogue/testdata/media). Checks the refusals, the folders and network a setup makes, the jobs, that the setup password and every key stay out of every record and log, the one-app endpoints with their auth, a second setup that changes nothing, a password reset, key rotation and the cleanup on removal.
package media

import (
	"bytes"
	"context"
	"encoding/json"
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
	"yard/internal/deploy"
	"yard/internal/disks"
	"yard/internal/docker"
	"yard/internal/folders"
	"yard/internal/hostexec"
	"yard/internal/hostfs"
	"yard/internal/jobs"
	"yard/internal/secrets"
	"yard/internal/testutil"
)

const (
	pass1 = "Yard-Test-Pass1"
	pass2 = "Yard-Test-Pass2"
)

const sabKey = "00000000000000000000000sab00001"

// held says whether the vault still holds a sealed setup password.
func (v *vault) held() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.sealed != ""
}

// engine is a Docker engine that records the networks made and the containers stopped and started.
type engine struct {
	docker.Engine
	mu     sync.Mutex
	nets   []string
	events []string
}

func (e *engine) CreateNetwork(_ context.Context, name string, _ map[string]string) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.nets = append(e.nets, name)
	return "net-" + name, nil
}

func (e *engine) Containers(context.Context) ([]docker.Container, error) {
	var out []docker.Container
	for _, id := range []string{"sabnzbd"} {
		out = append(out, docker.Container{ID: "c-" + id, Labels: map[string]string{docker.LabelProject: id, docker.LabelService: id}})
	}
	return out, nil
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

type storage struct{ view disks.View }

func (s storage) StoragePlaces() disks.Places {
	return disks.Places{Apps: &disks.Place{Serial: "SYS", Name: "system"}, Files: &disks.Place{Serial: s.view.Serial, Name: s.view.Name}}
}
func (s storage) Views() []disks.View { return []disks.View{s.view} }

type folderStore struct {
	fs    *hostfs.FS
	mount string
	calls []folders.Input
}

func (f *folderStore) Ensure(actor string, in folders.Input) (folders.View, bool, error) {
	f.calls = append(f.calls, in)
	_, err := f.fs.MkdirAll(actor, folders.HostPath(f.mount, in.Path), 0o755, nil)
	return folders.View{}, true, err
}

type harness struct {
	srv     *testutil.Server
	svc     *Service
	dep     *deploy.Service
	exec    *hostexec.Fake
	eng     *engine
	fol     *folderStore
	root    string
	run     *jobs.Runner
	admin   string
	other   string
	nextKey int
	keyList []string
	rel     *fakeReleases
	sab     *fakeSAB
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	root := t.TempDir()
	fsys, err := hostfs.New(hostfs.Options{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	// The yardshare account exists with the ids of whoever runs the test, so owning folders needs no privilege.
	passwd := "root:x:0:0::/root:/bin/sh\nyardshare:x:" + itoa(os.Getuid()) + ":" + itoa(os.Getgid()) + "::/:/usr/sbin/nologin\n"
	if err := os.MkdirAll(filepath.Join(root, "etc"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "etc", "passwd"), []byte(passwd), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "mnt", "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	box, err := secrets.New(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{root: root, eng: &engine{}, keyList: []string{sabKey}, rel: &fakeReleases{}}
	h.exec = hostexec.NewFake(hostexec.Options{Allow: hostexec.Allowlist{"docker": {Path: "/usr/bin/docker"}, "useradd": {Path: "/usr/sbin/useradd"}}})
	h.exec.Handle(func(hostexec.Cmd) (hostexec.Answer, bool) { return hostexec.Answer{Stdout: "ok\n"}, true })
	h.fol = &folderStore{fs: fsys, mount: "/mnt/data"}
	h.sab = newFakeSAB(t)
	urls := map[string]string{"sabnzbd": h.sab.srv.URL}
	h.srv = testutil.NewServer(t, func(app *tests.TestApp) {
		runner, err := jobs.New(app, jobs.Options{DataRoot: t.TempDir(), ProgressEvery: time.Millisecond})
		if err != nil {
			t.Fatal(err)
		}
		runner.ShutdownOnCleanup(t)
		h.run = runner
		h.dep = deploy.New(app, runner, h.exec, fsys, box, h.eng, deploy.Options{})
		view := disks.View{ID: "d1", Serial: "S1", Name: "data", Role: disks.RoleData, Use: []string{disks.UseFiles}, Mount: "/mnt/data", Attached: true, Mounted: true}
		svc, err := New(app, Options{Deploy: h.dep, Jobs: runner, Box: box, Engine: h.eng, FS: fsys, Exec: h.exec, Storage: storage{view}, Folders: h.fol, Releases: h.rel,
			URL: func(id string) string { return urls[id] }, HealthEvery: 5 * time.Millisecond, HealthFor: 5 * time.Second,
			NewKey: func() (string, error) {
				k := h.keyList[h.nextKey%len(h.keyList)]
				h.nextKey++
				return k, nil
			}})
		if err != nil {
			t.Fatal(err)
		}
		h.svc = svc
		app.OnServe().BindFunc(func(se *core.ServeEvent) error {
			svc.Routes(se.Router)
			return se.Next()
		})
	})
	h.admin = h.token(t, "jelle", auth.RoleAdmin)
	h.other = h.token(t, "sam", auth.RoleMember)
	return h
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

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

func (h *harness) await(t *testing.T, id string) *core.Record {
	t.Helper()
	select {
	case <-h.run.Done(id):
	case <-time.After(30 * time.Second):
		t.Fatal("job did not finish")
	}
	rec, err := h.srv.App.FindRecordById("jobs", id)
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

func (h *harness) jobOK(t *testing.T, res *httptest.ResponseRecorder, want int) {
	t.Helper()
	if res.Code != want {
		t.Fatalf("status %d: %s", res.Code, res.Body)
	}
	var out struct{ Job struct{ ID string } }
	_ = json.Unmarshal(res.Body.Bytes(), &out)
	rec := h.await(t, out.Job.ID)
	if rec.GetString("status") != "succeeded" {
		t.Fatalf("job %s: %s %s", rec.GetString("kind"), rec.GetString("status"), rec.GetString("error"))
	}
}

var mediaApps = []string{"sabnzbd"}

func setupBody(apps ...string) map[string]any {
	return map[string]any{"apps": apps, "user": "yard", "password": pass1}
}

func (h *harness) setup(t *testing.T, apps ...string) SetupResult {
	t.Helper()
	res := h.do("POST", "/api/yard/media/setup", h.admin, setupBody(apps...))
	if res.Code != http.StatusAccepted {
		t.Fatalf("setup = %d: %s", res.Code, res.Body)
	}
	var out SetupResult
	if err := json.Unmarshal(res.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	for _, j := range out.Jobs {
		if rec := h.await(t, j.JobID); rec.GetString("status") != "succeeded" {
			t.Fatalf("setup of %s: %s %s", j.App, rec.GetString("status"), rec.GetString("error"))
		}
	}
	return out
}

// keepsNothing is the text of every place a secret could leak to: job records and logs, audit records, the media
// records with the sealed key (which must be sealed), and the answers of the endpoints.
func (h *harness) leaks(t *testing.T, secretsToFind ...string) {
	t.Helper()
	var all bytes.Buffer
	for _, col := range []string{"jobs", "audit", "media_apps", "apps"} {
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
	for _, id := range mediaApps {
		all.Write(h.do("GET", "/api/yard/media/"+id, h.admin, nil).Body.Bytes())
	}
	for _, s := range secretsToFind {
		if strings.Contains(all.String(), s) {
			t.Errorf("%q is in a record, a log or an answer", s)
		}
	}
}

func TestSetupRefusesWhatItCannotDo(t *testing.T) {
	h := newHarness(t)
	cases := []struct {
		apps []string
		want string
	}{
		{[]string{}, "Choose at least one app"},
		{[]string{"plex"}, "not one of the media apps"},
		{[]string{"sabnzbd", "sabnzbd"}, "listed twice"},
	}
	for _, c := range cases {
		res := h.do("POST", "/api/yard/media/setup", h.admin, setupBody(c.apps...))
		if res.Code != http.StatusBadRequest || !strings.Contains(res.Body.String(), c.want) {
			t.Errorf("%v: %d %s, want 400 with %q", c.apps, res.Code, res.Body, c.want)
		}
	}
	short := setupBody("sabnzbd")
	short["password"] = "short"
	if res := h.do("POST", "/api/yard/media/setup", h.admin, short); res.Code != http.StatusBadRequest {
		t.Errorf("short password = %d", res.Code)
	}
	bad := setupBody("sabnzbd")
	bad["user"] = "has space"
	if res := h.do("POST", "/api/yard/media/setup", h.admin, bad); res.Code != http.StatusBadRequest {
		t.Errorf("bad user = %d", res.Code)
	}
	// A refusal changes nothing: no network, no folder, no job.
	if len(h.eng.nets) != 0 || len(h.fol.calls) != 0 {
		t.Errorf("a refused setup made a network %v or folders %v", h.eng.nets, h.fol.calls)
	}
	if jobs, _ := h.srv.App.FindAllRecords("jobs"); len(jobs) != 0 {
		t.Errorf("a refused setup started %d jobs", len(jobs))
	}
}

func TestEndpointsNeedAnAdmin(t *testing.T) {
	h := newHarness(t)
	for _, c := range []struct{ method, path string }{
		{"POST", "/api/yard/media/setup"}, {"GET", "/api/yard/media/sabnzbd"},
		{"POST", "/api/yard/media/sabnzbd/password"}, {"POST", "/api/yard/media/sabnzbd/key/reveal"},
		{"POST", "/api/yard/media/sabnzbd/key/rotate"},
	} {
		if res := h.do(c.method, c.path, "", nil); res.Code != http.StatusUnauthorized && res.Code != http.StatusForbidden {
			t.Errorf("%s %s without a sign-in = %d", c.method, c.path, res.Code)
		}
		if res := h.do(c.method, c.path, h.other, nil); res.Code != http.StatusForbidden {
			t.Errorf("%s %s as a person without the admin role = %d", c.method, c.path, res.Code)
		}
		if res := h.do(c.method, c.path, h.admin, map[string]any{}); res.Code != http.StatusNotFound && res.Code != http.StatusBadRequest {
			t.Errorf("%s %s for an app that is not installed = %d, want 404 or 400", c.method, c.path, res.Code)
		}
	}
}

func TestMediaStackEndToEnd(t *testing.T) {
	h := newHarness(t)
	out := h.setup(t, mediaApps...)
	if len(out.Jobs) != 1 {
		t.Fatalf("setup = %+v", out)
	}

	// The network and the folders.
	if len(h.eng.nets) != 1 || h.eng.nets[0] != "yard-media" {
		t.Errorf("networks made = %v", h.eng.nets)
	}
	if len(h.fol.calls) != 1 || h.fol.calls[0].Name != "Media stack" || h.fol.calls[0].Path != "media-stack" || h.fol.calls[0].Disk != "d1" {
		t.Errorf("folder calls = %+v", h.fol.calls)
	}
	for _, d := range []string{"usenet/incomplete", "usenet/complete/reel-series", "usenet/complete/reel-films", "media/tv", "media/movies"} {
		fi, err := os.Stat(filepath.Join(h.root, "mnt", "data", "media-stack", d))
		if err != nil || !fi.IsDir() {
			t.Errorf("%s was not made: %v", d, err)
		}
	}
	// The compose file Yard wrote: the pinned image, the tree as /data without creating it, the network.
	text, err := os.ReadFile(filepath.Join(h.root, "srv", "yard", "apps", "sabnzbd", "compose.yml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"lscr.io/linuxserver/sabnzbd:5.1.3-ls278", "source: /mnt/data/media-stack", "target: /data", "create_host_path: false", "yard-media", "- sabnzbd", "UMASK: \"002\"", "yard.web-port: \"8080\"", "./config:/config"} {
		if !strings.Contains(string(text), want) {
			t.Errorf("sabnzbd's compose file lacks %q", want)
		}
	}
	env, _ := os.ReadFile(filepath.Join(h.root, "srv", "yard", "apps", "sabnzbd", ".env"))
	if !strings.Contains(string(env), "YARD_PUID="+itoa(os.Getuid())) {
		t.Errorf("sabnzbd's .env:\n%s", env)
	}

	// The password's short life, and no secret anywhere.
	if h.svc.pass.held() {
		t.Error("the setup password is still held after the jobs")
	}
	h.leaks(t, pass1, sabKey)

	// One app: the key is masked.
	res := h.do("GET", "/api/yard/media/sabnzbd", h.admin, nil)
	var d Detail
	_ = json.Unmarshal(res.Body.Bytes(), &d)
	if d.User != "yard" || d.APIKey != "••••"+sabKey[len(sabKey)-4:] {
		t.Errorf("detail = %+v", d)
	}
	if strings.Contains(res.Body.String(), sabKey) {
		t.Error("the detail carries the key")
	}
	// Revealing is audited, not logged, never cached.
	res = h.do("POST", "/api/yard/media/sabnzbd/key/reveal", h.admin, nil)
	if res.Code != 200 || !strings.Contains(res.Body.String(), sabKey) || res.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("reveal = %d %s %v", res.Code, res.Body, res.Header())
	}
	audits, _ := h.srv.App.FindAllRecords("audit")
	seen := map[string]bool{}
	for _, a := range audits {
		seen[a.GetString("action")] = true
		if b, _ := json.Marshal(a); strings.Contains(string(b), sabKey) || strings.Contains(string(b), pass1) {
			t.Errorf("audit record %s carries a secret: %s", a.GetString("action"), b)
		}
	}
	if !seen["media.setup"] || !seen["media.key.reveal"] {
		t.Errorf("audit actions = %v", seen)
	}

	// A second setup of the same choice changes nothing in any app.
	h.sab.mu.Lock()
	sets := h.sab.sets
	h.sab.mu.Unlock()
	h.setup(t, mediaApps...)
	h.sab.mu.Lock()
	if h.sab.sets != sets {
		t.Errorf("the second setup changed SABnzbd's categories (%d writes)", h.sab.sets-sets)
	}
	h.sab.mu.Unlock()
	if len(h.eng.nets) != 2 {
		t.Errorf("the network is asked for again (it is safe to): %v", h.eng.nets)
	}

	// Passwords: SABnzbd's goes into its file with the app stopped.
	h.jobOK(t, h.do("POST", "/api/yard/media/sabnzbd/password", h.admin, map[string]string{"password": pass2}), 202)
	if strings.Join(h.eng.events, ",") != "stop c-sabnzbd,start c-sabnzbd" {
		t.Errorf("engine events = %v", h.eng.events)
	}
	ini0, _ := os.ReadFile(filepath.Join(h.root, "srv", "yard", "apps", "sabnzbd", "config", "sabnzbd.ini"))
	if !strings.Contains(string(ini0), "password = "+pass2) {
		t.Errorf("sabnzbd.ini after the reset:\n%s", ini0)
	}
	if res := h.do("POST", "/api/yard/media/sabnzbd/password", h.admin, map[string]string{"password": "short"}); res.Code != 400 {
		t.Errorf("short password = %d", res.Code)
	}
	if h.svc.pass.held() {
		t.Error("a reset's password is still held")
	}
	h.leaks(t, pass1, pass2)

	// Rotating SABnzbd's key writes its file with the app stopped and seals the new key.
	h.keyList = []string{"1111111111111111111111sab000002"}
	h.nextKey = 0
	h.eng.events = nil
	h.jobOK(t, h.do("POST", "/api/yard/media/sabnzbd/key/rotate", h.admin, nil), 202)
	if k, _ := h.svc.key("sabnzbd"); k != "1111111111111111111111sab000002" {
		t.Errorf("the sealed key = %q", k)
	}
	ini, _ := os.ReadFile(filepath.Join(h.root, "srv", "yard", "apps", "sabnzbd", "config", "sabnzbd.ini"))
	if !strings.Contains(string(ini), "api_key = 1111111111111111111111sab000002") {
		t.Errorf("sabnzbd.ini after the rotation:\n%s", ini)
	}

	// Removing an app makes Yard forget it; the media tree is never deleted.
	h.svc.AppRemoved(context.Background(), "user:test", "sabnzbd")
	if h.svc.appRecord("sabnzbd") != nil {
		t.Error("Yard still has a record of the removed app")
	}
	if _, err := os.Stat(filepath.Join(h.root, "mnt", "data", "media-stack", "usenet")); err != nil {
		t.Error("the media tree is never deleted")
	}
}

// The share account is made through hostexec with the argv shares uses, when it is not there yet.
func TestSetupMakesTheShareAccount(t *testing.T) {
	h := newHarness(t)
	if err := os.WriteFile(filepath.Join(h.root, "etc", "passwd"), []byte("root:x:0:0::/root:/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h.exec.Handle(func(c hostexec.Cmd) (hostexec.Answer, bool) {
		if c.Name == "useradd" {
			line := "yardshare:x:" + itoa(os.Getuid()) + ":" + itoa(os.Getgid()) + "::/:/usr/sbin/nologin\n"
			f, _ := os.OpenFile(filepath.Join(h.root, "etc", "passwd"), os.O_APPEND|os.O_WRONLY, 0o644)
			_, _ = f.WriteString(line)
			_ = f.Close()
		}
		return hostexec.Answer{Stdout: "ok\n"}, true
	})
	h.setup(t, "sabnzbd")
	var got []string
	for _, c := range h.exec.Calls() {
		if c.Name == "useradd" {
			got = c.Args
		}
	}
	want := "--system --no-create-home --user-group --shell /usr/sbin/nologin yardshare"
	if strings.Join(got, " ") != want {
		t.Errorf("useradd argv = %v, want %s", got, want)
	}
}

// fakeSAB is a SABnzbd that keeps its categories, with the quirk Yard works around: the first set_config of a
// category makes the default set and loses the dir. The exchanges of the real app are replayed in the catalogue tests.
type fakeSAB struct {
	srv  *httptest.Server
	mu   sync.Mutex
	cats map[string]string
	sets int
}

func newFakeSAB(t *testing.T) *fakeSAB {
	f := &fakeSAB{cats: map[string]string{}}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		q := r.URL.Query()
		switch q.Get("mode") {
		case "version":
			_, _ = w.Write([]byte(`{"version":"5.1.3"}`))
		case "set_config":
			f.sets++
			name := q.Get("keyword")
			if _, had := f.cats[name]; had {
				f.cats[name] = q.Get("dir")
			} else {
				f.cats[name] = "" // the first set loses the dir
			}
			fallthrough
		default:
			var list []map[string]any
			for n, d := range f.cats {
				list = append(list, map[string]any{"name": n, "dir": d})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"config": map[string]any{"categories": list}})
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}
