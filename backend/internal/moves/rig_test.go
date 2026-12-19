// @file rig_test.go
// @description The test rig for moves: a temporary PocketBase app, real folders and hostfs on a scratch tree, a fake rsync and systemd that write the log a unit would, a fake bus for the unit's state, and a stub for apps.
package moves_test

import (
	"context"
	"encoding/json"
	"fmt"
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
	"yard/internal/compose"
	"yard/internal/confirm"
	"yard/internal/disks"
	"yard/internal/folders"
	"yard/internal/hostexec"
	"yard/internal/hostfs"
	"yard/internal/jobs"
	"yard/internal/moves"
	"yard/internal/sysbus"
	"yard/internal/testutil"
)

const (
	planOut   = "\nNumber of files: 3 (reg: 2, dir: 1)\nNumber of created files: 3 (reg: 2, dir: 1)\nNumber of deleted files: 0\nNumber of regular files transferred: 2\nTotal file size: 3,000 bytes\nTotal transferred file size: 3,000 bytes\n\nsent 10 bytes  received 5 bytes  30.00 bytes/sec\ntotal size is 3,000  speedup is 1.00 (DRY RUN)\n"
	copyOut   = "\r      1,000  33%   10.00MB/s    0:00:01 (xfr#1, to-chk=1/3)\r      3,000 100%   10.00MB/s    0:00:02 (xfr#2, to-chk=0/3)\n\nNumber of files: 3\n\nsent 3,100 bytes  received 35 bytes  6,270.00 bytes/sec\ntotal size is 3,000  speedup is 1.00\n"
	verifyEnd = "\nNumber of files: 3\n\nsent 100 bytes  received 5 bytes  210.00 bytes/sec\ntotal size is 3,000  speedup is 28.57 (DRY RUN)\n"
)

// passCall is one systemd-run the fake got.
type passCall struct {
	Unit  string
	Low   bool
	Args  []string // rsync's arguments
	Argv  []string // the whole systemd-run argv
	Phase string   // copy, last or verify
}

type rig struct {
	onSleep func() // called whenever the service waits (a test mounts a disk in it)
	t       *testing.T
	srv     *testutil.Server
	app     *tests.TestApp
	root    string // the host's root (a scratch directory)
	fs      *hostfs.FS
	exec    *hostexec.Fake
	bus     *sysbus.Fake
	tokens  *confirm.Store
	svc     *moves.Service
	fol     *folders.Service
	token   string
	apps    *stubApps
	dir     string

	mu        sync.Mutex
	views     []disks.View
	calls     []passCall
	auto      bool                    // a unit finishes the moment it starts
	verifyOut func(c passCall) string // the itemized lines a verify prints
	copyFail  func(c passCall) string // a log to write instead of a finished copy (errors), "" for the normal one
	planFail  string                  // stderr for the dry run
	rsyncGone bool                    // the host has no rsync until apt-get install rsync runs
	jobs      *jobs.Runner
	switched  []string
	diskIDs   map[string]string // serial -> record id
	appMounts []disks.AppMounts
	appErr    error // Docker cannot be asked
	now       time.Time
	order     []string // passes and app actions, in the order they happened
}

func (r *rig) note(e string) {
	r.mu.Lock()
	r.order = append(r.order, e)
	r.mu.Unlock()
}

func (r *rig) sequence() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.order...)
}

func (r *rig) Views() []disks.View {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]disks.View(nil), r.views...)
}

func (r *rig) setMounted(serial string, mounted bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := range r.views {
		if r.views[i].Serial == serial {
			r.views[i].Mounted = mounted
		}
	}
}

func (r *rig) AppMounts(context.Context) ([]disks.AppMounts, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.appMounts, r.appErr
}

func (r *rig) passes() []passCall {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]passCall(nil), r.calls...)
}

func newRig(t *testing.T) *rig {
	t.Helper()
	r := &rig{t: t, auto: true, diskIDs: map[string]string{}, now: time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)}
	r.root = t.TempDir()
	r.dir = t.TempDir()
	var err error
	r.fs, err = hostfs.New(hostfs.Options{Root: r.root})
	if err != nil {
		t.Fatal(err)
	}
	r.tokens = confirm.New(nil)
	r.bus = sysbus.NewFake(sysbus.Options{})
	r.exec = hostexec.NewFake(hostexec.Options{})
	r.exec.Handle(r.handle)
	r.apps = newStubApps(r)
	r.srv = testutil.NewServer(t, func(app *tests.TestApp) {
		r.app = app
		r.seedDisks()
		r.fol = folders.New(app, folders.Options{FS: r.fs, Disks: r, Apps: r})
		r.svc = r.newService(app)
		app.OnServe().BindFunc(func(se *core.ServeEvent) error {
			r.svc.Routes(se.Router)
			return se.Next()
		})
	})
	t.Cleanup(r.svc.Close)
	users, _ := r.app.FindCollectionByNameOrId("users")
	u := core.NewRecord(users)
	u.Set("linuxName", "jelle")
	u.Set("role", auth.RoleAdmin)
	u.SetPassword("a long password for jelle")
	if err := r.app.Save(u); err != nil {
		t.Fatal(err)
	}
	r.token, _ = u.NewAuthToken()
	return r
}

func (r *rig) newService(app core.App) *moves.Service {
	r.jobs, _ = jobs.New(app, jobs.Options{DataRoot: r.t.TempDir()})
	return moves.New(app, moves.Options{Exec: r.exec, Jobs: r.jobs, Bus: r.bus, FS: r.fs, Disks: r, Folders: r.fol, Apps: r.apps, AppMounts: r,
		Confirm: r.tokens, Dir: r.dir, Now: func() time.Time {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.now = r.now.Add(3 * time.Millisecond)
			return r.now
		},
		Tick: 2 * time.Millisecond, ProgressEvery: time.Millisecond, HealthWait: 20 * time.Second,
		Sleep: func(ctx context.Context, d time.Duration) error {
			r.advance(d)
			if r.onSleep != nil {
				r.onSleep()
			}
			return ctx.Err()
		},
		OnSwitched: func(_ context.Context, id string) { r.mu.Lock(); r.switched = append(r.switched, id); r.mu.Unlock() }})
}

func (r *rig) advance(d time.Duration) {
	r.mu.Lock()
	r.now = r.now.Add(d)
	r.mu.Unlock()
}

// seedDisks records four disks: usb (backup, a source), data1 and data2 (data) and the system disk.
func (r *rig) seedDisks() {
	col, _ := r.app.FindCollectionByNameOrId("disks")
	add := func(serial, name, role, mount, kind string, size, used uint64) {
		rec := core.NewRecord(col)
		rec.Set("serial", serial)
		rec.Set("name", name)
		rec.Set("role", role)
		rec.Set("mount", mount)
		if err := r.app.Save(rec); err != nil {
			r.t.Fatal(err)
		}
		r.diskIDs[serial] = rec.Id
		r.views = append(r.views, disks.View{ID: rec.Id, Serial: serial, Name: name, Role: role, Mount: mount, Mounted: true, Attached: true, Kind: kind,
			Size: size, Usage: &disks.Usage{Size: size, Used: used}})
		if mount != "/" {
			if err := os.MkdirAll(filepath.Join(r.root, mount), 0o755); err != nil {
				r.t.Fatal(err)
			}
		}
	}
	add("USB1", "usb", disks.RoleBackup, "/mnt/usb", "USB", 4e12, 3e12)
	add("DATA1", "data1", disks.RoleData, "/mnt/data1", "HDD", 8e12, 1e12)
	add("DATA2", "data2", disks.RoleData, "/mnt/data2", "SSD", 2e12, 1e11)
	add("SYS", "system", disks.RoleSystem, "/", "NVMe", 1e12, 2e11)
}

// mkfiles makes a directory under the host root with files in it.
func (r *rig) mkfiles(dir string, files map[string]string) {
	r.t.Helper()
	for name, content := range files {
		p := filepath.Join(r.root, dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			r.t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			r.t.Fatal(err)
		}
	}
}

func (r *rig) exists(host string) bool {
	_, err := os.Stat(filepath.Join(r.root, host))
	return err == nil
}

// handle answers the commands the moves send: rsync's dry run for the plan, and systemd-run, which "starts" the unit by writing what rsync would have written.
func (r *rig) handle(c hostexec.Cmd) (hostexec.Answer, bool) {
	switch c.Name {
	case "apt-get":
		if len(c.Args) > 0 && c.Args[0] == "install" {
			r.mu.Lock()
			r.rsyncGone = false
			r.mu.Unlock()
		}
		return hostexec.Answer{Stdout: "done\n"}, true
	case "rsync":
		r.mu.Lock()
		gone := r.rsyncGone
		r.mu.Unlock()
		if gone {
			return hostexec.Answer{ExitCode: 127, Stderr: "nsenter: failed to execute /usr/bin/rsync: No such file or directory"}, true
		}
		if r.planFail != "" {
			return hostexec.Answer{ExitCode: 23, Stderr: r.planFail}, true
		}
		return hostexec.Answer{Stdout: planOut}, true
	case "systemd-run":
		call := passCall{Argv: c.Args, Unit: strings.TrimPrefix(c.Args[0], "--unit="), Low: strings.Contains(strings.Join(c.Args, " "), "Nice=10")}
		for i, a := range c.Args {
			if a == "/usr/bin/rsync" {
				call.Args = c.Args[i+1:]
			}
		}
		joined := strings.Join(call.Args, " ")
		switch {
		case strings.Contains(joined, "--dry-run"):
			call.Phase = "verify"
		case strings.Contains(joined, "--delete"):
			call.Phase = "last"
		default:
			call.Phase = "copy"
		}
		r.mu.Lock()
		r.calls = append(r.calls, call)
		r.order = append(r.order, call.Phase)
		auto := r.auto
		r.mu.Unlock()
		service := call.Unit + ".service"
		r.bus.SetUnit(sysbus.UnitStatus{Name: service, LoadState: "loaded", ActiveState: "active", SubState: "running"})
		id := strings.TrimPrefix(call.Unit, "yard-move-")
		if auto {
			r.endUnit(id, call)
		} else {
			r.appendLog(id, "\r      500  16%   10.00MB/s    0:00:01 (xfr#1, to-chk=2/3)")
		}
		return hostexec.Answer{}, true
	}
	return hostexec.Answer{}, false
}

func (r *rig) logOf(id string) string { return filepath.Join(r.dir, "moves", id, "log") }

func (r *rig) appendLog(id, text string) {
	if err := os.MkdirAll(filepath.Dir(r.logOf(id)), 0o755); err != nil {
		r.t.Error(err)
		return
	}
	f, err := os.OpenFile(r.logOf(id), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		r.t.Error(err)
		return
	}
	defer f.Close()
	_, _ = f.WriteString(text)
}

// endUnit writes the end of a pass and marks its unit gone, as --collect does.
func (r *rig) endUnit(id string, c passCall) {
	switch {
	case r.copyFail != nil && r.copyFail(c) != "":
		r.appendLog(id, r.copyFail(c))
	case c.Phase == "verify":
		out := ""
		if r.verifyOut != nil {
			out = r.verifyOut(c)
		}
		r.appendLog(id, out+verifyEnd)
	default:
		r.appendLog(id, copyOut)
	}
	r.bus.SetUnit(sysbus.UnitStatus{Name: c.Unit + ".service", LoadState: "not-found", ActiveState: "inactive", SubState: "dead"})
}

// finishUnit ends the newest pass by hand, for the tests that run units manually.
func (r *rig) finishUnit() {
	cs := r.passes()
	c := cs[len(cs)-1]
	r.endUnit(strings.TrimPrefix(c.Unit, "yard-move-"), c)
}

func (r *rig) do(method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", r.token)
	return r.srv.Do(req)
}

func (r *rig) plan(body string) (moves.Move, *httptest.ResponseRecorder) {
	rec := r.do(http.MethodPost, "/api/yard/moves/plan", body)
	var m moves.Move
	_ = json.Unmarshal(rec.Body.Bytes(), &m)
	return m, rec
}

func (r *rig) start(id string) *httptest.ResponseRecorder {
	return r.do(http.MethodPost, "/api/yard/moves", fmt.Sprintf(`{"plan":%q}`, id))
}

func (r *rig) get(id string) moves.Move {
	r.t.Helper()
	m, err := r.svc.Get(id)
	if err != nil {
		r.t.Fatal(err)
	}
	return m
}

// settle waits for every follower to end (the units finish by themselves).
func (r *rig) settle() { r.svc.Wait() }

// waitFor polls until cond holds.
func (r *rig) waitFor(what string, cond func() bool) {
	r.t.Helper()
	for i := 0; i < 2000; i++ {
		if cond() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	r.t.Fatalf("timed out waiting for %s", what)
}

func (r *rig) audited() []string {
	recs, _ := r.app.FindAllRecords("audit")
	var out []string
	for _, rec := range recs {
		if strings.HasPrefix(rec.GetString("action"), "move.") {
			out = append(out, rec.GetString("action"))
		}
	}
	return out
}

// stubApps is the apps a move may touch: one app with a compose file, a stopped/started flag and a health answer.
type stubApps struct {
	r          *rig
	mu         sync.Mutex
	compose    string
	events     []string
	health     func(compose string) (bool, string)
	stopErr    error
	onRecreate func() // runs as the app is recreated (Docker makes the empty mount point)
	onStop     func() // runs as the app stops (a test makes the app write its first file)
	// wantFiles are the container paths the catalogue knows hold files (a suite app's), for Splits.
	wantFiles []compose.Mount
	// others are the other apps Yard manages, by slug (the media stack and the like); immich is the one in compose.
	others map[string]*otherApp
}

// otherApp is an app besides immich: a name and a compose file.
type otherApp struct {
	name, compose string
}

// addApp makes another managed app with a compose file that mounts the given host paths as /data, /data2 and so on.
func (a *stubApps) addApp(slug, name, image string, sources ...string) {
	var b strings.Builder
	b.WriteString("services:\n  web:\n    image: " + image + "\n    volumes:\n")
	for i, src := range sources {
		target := "/data"
		if i > 0 {
			target = fmt.Sprintf("/data%d", i+1)
		}
		b.WriteString("      - " + src + ":" + target + "\n")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.others == nil {
		a.others = map[string]*otherApp{}
	}
	a.others[slug] = &otherApp{name: name, compose: b.String()}
}

func (a *stubApps) composeOf(slug string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if o, ok := a.others[slug]; ok {
		return o.compose
	}
	return a.compose
}

// tag names an app's event: plain for immich (what the older tests expect), "event:slug" for the others.
func tag(event, slug string) string {
	if slug == "immich" || slug == "" {
		return event
	}
	return event + ":" + slug
}

const appCompose = "services:\n  web:\n    image: example/web:1\n    labels:\n      yard.files: /data\n    volumes:\n      - /mnt/data1/apps/immich/library:/data\n"

func newStubApps(r *rig) *stubApps { return &stubApps{r: r, compose: appCompose} }

func (a *stubApps) note(e string) {
	a.mu.Lock()
	a.events = append(a.events, e)
	a.mu.Unlock()
	a.r.note(e)
}

func (a *stubApps) log() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.events...)
}

func (a *stubApps) Name(_ context.Context, slug string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if o, ok := a.others[slug]; ok {
		return o.name, nil
	}
	if slug != "immich" {
		return "", fmt.Errorf("no app %s", slug)
	}
	return "Immich", nil
}

func (a *stubApps) Binds(_ context.Context, slug string) ([]moves.Bind, error) {
	text := a.composeOf(slug)
	an := compose.Analyze(context.Background(), text, compose.Options{Slug: slug})
	files := map[string]bool{}
	for _, sv := range an.Services {
		for _, p := range sv.Files {
			files[sv.Name+" "+p] = true
		}
	}
	var out []moves.Bind
	for _, f := range an.Folders {
		for i := range f.Services {
			out = append(out, moves.Bind{Service: f.Services[i], Target: f.Targets[i], Source: f.Path, Files: files[f.Services[i]+" "+f.Targets[i]], ReadOnly: f.ReadOnly})
		}
	}
	return out, nil
}

// Splits finds the files paths in wantFiles that sit inside another bind of the text, like the server's suite adapter.
func (a *stubApps) Splits(_, text string) []compose.FilesSplit {
	a.mu.Lock()
	want := a.wantFiles
	a.mu.Unlock()
	return compose.FindSplits(compose.Analyze(context.Background(), text, compose.Options{Slug: "immich"}), want)
}

func (a *stubApps) Compose(slug string) (string, error) { return a.composeOf(slug), nil }

func (a *stubApps) WriteCompose(_, slug, text string) error {
	a.mu.Lock()
	if o, ok := a.others[slug]; ok {
		o.compose = text
	} else {
		a.compose = text
	}
	a.mu.Unlock()
	a.note(tag("write-compose", slug))
	return nil
}

func (a *stubApps) Stop(_ context.Context, slug string) error {
	if a.onStop != nil {
		a.onStop()
	}
	a.note(tag("stop", slug))
	return a.stopErr
}
func (a *stubApps) Start(_ context.Context, slug string) error {
	a.note(tag("start", slug))
	return nil
}
func (a *stubApps) Recreate(_ context.Context, slug, _ string) error {
	a.note(tag("recreate", slug))
	if a.onRecreate != nil {
		a.onRecreate()
	}
	return nil
}

func (a *stubApps) Healthy(_ context.Context, slug string) (bool, string, error) {
	text := a.composeOf(slug)
	a.mu.Lock()
	fn := a.health
	a.mu.Unlock()
	if fn == nil {
		return true, "", nil
	}
	ok, why := fn(text)
	return ok, why, nil
}

func newRequest(method, path string) *http.Request {
	return httptest.NewRequest(method, path, nil)
}

// tokens2 mints a token of another action for a target, as another feature would.
func (r *rig) tokens2(action, target string) (string, time.Time) {
	return r.tokens.IssueTarget(action, target)
}
