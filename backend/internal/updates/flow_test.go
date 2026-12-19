// @file flow_test.go
// @description The update flow and rollback against a fake runner that asserts the exact docker compose argv, with a fake engine that changes when the commands "run": success, nothing to update, unhealthy then rolled back, rollback that fails too, manual rollback, the backup hook and the app lock.
package updates

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"

	"yard/internal/activity"
	"yard/internal/compose"
	"yard/internal/docker"
	"yard/internal/hostexec"
	"yard/internal/jobs"
	"yard/internal/notify"
	"yard/internal/testutil"
)

var (
	oldServer = "sha256:" + strings.Repeat("a", 64)
	oldDB     = "sha256:" + strings.Repeat("b", 64)
	newServer = "sha256:" + strings.Repeat("e", 64)
)

type jobResult struct {
	Status jobs.Status
	Error  string
}

// scripted wraps a Fake and lets a test change the world when a command runs.
type scripted struct {
	*hostexec.Fake
	onRun func(c hostexec.Cmd)
}

func (s *scripted) Run(ctx context.Context, c hostexec.Cmd) (hostexec.Result, error) {
	res, err := s.Fake.Run(ctx, c)
	if s.onRun != nil {
		s.onRun(c)
	}
	return res, err
}

type recordedBackup struct {
	mu       sync.Mutex
	calls    []string
	point    string
	beforeEr error
}

func (b *recordedBackup) Before(_ context.Context, slug string, _ func(string, ...any)) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.calls = append(b.calls, "before:"+slug)
	return b.point, b.beforeEr
}

func (b *recordedBackup) Restore(_ context.Context, slug, point string, _ func(string, ...any)) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.calls = append(b.calls, "restore:"+slug+":"+point)
	return nil
}

type recordedNotifier struct {
	mu   sync.Mutex
	msgs []notify.Message
}

func (n *recordedNotifier) Enqueue(m notify.Message) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.msgs = append(n.msgs, m)
}

type flowHarness struct {
	t      *testing.T
	app    core.App
	dir    string // the apps directory
	eng    *engine
	fake   *hostexec.Fake
	run    *scripted
	jobs   *jobs.Runner
	up     *Updater
	backup *recordedBackup
	notes  *recordedNotifier
	rd     *registryDouble
	srv    *testutil.Server
	api    *API
}

func (h *flowHarness) appDir() string { return filepath.Join(h.dir, "immich") }

// base is the argv prefix of every compose command for the test app.
func (h *flowHarness) base(extra ...string) []string {
	return append([]string{"compose", "-p", "immich", "--project-directory", h.appDir()}, extra...)
}

func (h *flowHarness) compose() string { return filepath.Join(h.appDir(), "compose.yml") }

func newFlowHarness(t *testing.T) *flowHarness {
	t.Helper()
	h := &flowHarness{t: t, dir: t.TempDir(), eng: &engine{}, backup: &recordedBackup{}, notes: &recordedNotifier{}}
	if err := os.MkdirAll(h.appDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(h.compose(), []byte("services: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h.setRunning(oldServer, oldDB)
	h.fake = hostexec.NewFake(hostexec.Options{Allow: hostexec.Allowlist{"docker": {Path: "/usr/bin/docker"}}})
	h.run = &scripted{Fake: h.fake}
	h.rd = newRegistryDouble(t)
	h.srv = testutil.NewServer(t, func(app *tests.TestApp) {
		h.app = app
		var err error
		h.jobs, err = jobs.New(app, jobs.Options{DataRoot: t.TempDir(), ProgressEvery: time.Millisecond})
		if err != nil {
			t.Fatal(err)
		}
		h.jobs.ShutdownOnCleanup(t)
		checker := NewChecker(app, h.eng, h.rd.registry(), nil)
		h.up = NewUpdater(Options{
			App: app, Docker: h.eng, Exec: h.run, Jobs: h.jobs, Checker: checker, Backup: h.backup, Notifier: h.notes,
			AppsDir: h.dir, HealthTimeout: 300 * time.Second,
		})
		h.api = &API{Checker: checker, Updater: h.up}
		app.OnServe().BindFunc(func(se *core.ServeEvent) error {
			h.api.Routes(se.Router)
			return se.Next()
		})
	})
	return h
}

// setRunning makes the engine show immich's two services running the given image IDs, with the matching images.
func (h *flowHarness) setRunning(serverID, dbID string) {
	files := filepath.Join(h.dir, "immich", "compose.yml")
	s := ctr("immich", "server", "ghcr.io/immich-app/immich-server:v1", serverID, "running", "healthy")
	d := ctr("immich", "database", "postgres:16", dbID, "running", "healthy")
	s.Labels[docker.LabelConfigFiles], d.Labels[docker.LabelConfigFiles] = files, files
	h.eng.mu.Lock()
	defer h.eng.mu.Unlock()
	h.eng.containers = []docker.Container{s, d}
	if !hasImage(h.eng.images, serverID) {
		h.eng.images = append(h.eng.images, docker.Image{ID: serverID, RepoDigests: []string{"ghcr.io/immich-app/immich-server@" + digest(serverID[7:8])}})
	}
	if !hasImage(h.eng.images, dbID) {
		h.eng.images = append(h.eng.images, docker.Image{ID: dbID, RepoDigests: []string{"postgres@" + digest(dbID[7:8])}})
	}
	// The tags point at the running images until a pull moves them.
	h.retag("ghcr.io/immich-app/immich-server:v1", serverID)
	h.retag("postgres:16", dbID)
}

func hasImage(imgs []docker.Image, id string) bool {
	_, ok := imageByID(imgs, id)
	return ok
}

// retag moves a tag to an image (adding the image when new); callers hold no lock.
func (h *flowHarness) retag(tag, id string) {
	for i := range h.eng.images {
		var keep []string
		for _, t := range h.eng.images[i].RepoTags {
			if t != tag {
				keep = append(keep, t)
			}
		}
		h.eng.images[i].RepoTags = keep
		if h.eng.images[i].ID == id {
			h.eng.images[i].RepoTags = append(h.eng.images[i].RepoTags, tag)
		}
	}
}

// pull simulates `docker compose pull` fetching a new server image for the tag.
func (h *flowHarness) pullNewServer() {
	h.eng.mu.Lock()
	defer h.eng.mu.Unlock()
	h.eng.images = append(h.eng.images, docker.Image{ID: newServer, RepoDigests: []string{"ghcr.io/immich-app/immich-server@" + digest("e")}})
	h.retag("ghcr.io/immich-app/immich-server:v1", newServer)
}

// recreate simulates `up` recreating the server on whatever image the tag (or the pin) names.
func (h *flowHarness) recreate(id string) {
	h.eng.mu.Lock()
	defer h.eng.mu.Unlock()
	for i := range h.eng.containers {
		if h.eng.containers[i].Labels[docker.LabelService] == "server" {
			h.eng.containers[i].ImageID = id
		}
	}
}

func (h *flowHarness) wait(j *jobs.Job) jobResult {
	h.t.Helper()
	select {
	case <-h.jobs.Done(j.ID):
	case <-time.After(10 * time.Second):
		h.t.Fatal("the job did not finish")
	}
	rec, err := h.app.FindRecordById(jobs.Collection, j.ID)
	if err != nil {
		h.t.Fatal(err)
	}
	return jobResult{Status: jobs.Status(rec.GetString("status")), Error: rec.GetString("error")}
}

func (h *flowHarness) commands() [][]string {
	var out [][]string
	for _, c := range h.fake.Calls() {
		out = append(out, c.Args)
	}
	return out
}

func (h *flowHarness) versions() []*core.Record {
	recs, err := h.app.FindAllRecords(VersionsCollection)
	if err != nil {
		h.t.Fatal(err)
	}
	return recs
}

func argvEq(a, b []string) bool { return strings.Join(a, "\x00") == strings.Join(b, "\x00") }

func ok() hostexec.Answer { return hostexec.Answer{} }

func fail(msg string) hostexec.Answer { return hostexec.Answer{ExitCode: 1, Stderr: msg} }

func who() Who { return Who{Actor: "user:abc", IP: "10.0.0.2"} }

func TestUpdateSucceeds(t *testing.T) {
	h := newFlowHarness(t)
	h.backup.point = "rp-1"
	pull, up := h.base("pull"), h.base("up", "-d", "--wait", "--wait-timeout", "300")
	h.fake.On(ok(), "docker", pull...)
	h.fake.On(ok(), "docker", up...)
	h.run.onRun = func(c hostexec.Cmd) {
		switch c.Args[len(c.Args)-1] {
		case "pull":
			h.pullNewServer()
		case "300":
			h.recreate(newServer)
		}
	}
	// An old pin from an earlier rollback must be gone after a successful update.
	if _, err := writePin(h.appDir(), []ImageRef{{Service: "server", ImageID: oldServer}}); err != nil {
		t.Fatal(err)
	}

	j, err := h.up.StartUpdateWith(who(), "immich", LimitUpdate)
	if err != nil {
		t.Fatal(err)
	}
	if v := h.wait(j); v.Status != jobs.Succeeded {
		t.Fatalf("job = %+v", v)
	}
	if got := h.commands(); len(got) != 2 || !argvEq(got[0], pull) || !argvEq(got[1], up) {
		t.Fatalf("commands = %v", got)
	}
	if compose.HasPin(h.appDir()) {
		t.Error("the old pin is still there")
	}
	vs := h.versions()
	if len(vs) != 1 {
		t.Fatalf("history = %d records", len(vs))
	}
	v := vs[0]
	var from, to []ImageRef
	_ = v.UnmarshalJSONField("from", &from)
	_ = v.UnmarshalJSONField("to", &to)
	if v.GetString("result") != "updated" || v.GetString("kind") != "update" || !v.GetBool("healthy") || v.GetString("restorePoint") != "rp-1" ||
		v.GetString("createdBy") != "user:abc" || v.GetString("jobId") != j.ID {
		t.Errorf("record = %v", v.FieldsData())
	}
	if len(from) != 2 || from[0].Service != "database" || from[1].ImageID != oldServer || from[1].Digest != digest("a") {
		t.Errorf("from = %+v", from)
	}
	if len(to) != 2 || to[1].ImageID != newServer || to[1].Digest != digest("e") {
		t.Errorf("to = %+v", to)
	}
	if strings.Join(h.backup.calls, ",") != "before:immich" {
		t.Errorf("backup calls = %v", h.backup.calls)
	}
	if len(h.notes.msgs) != 1 || !h.notes.msgs[0].Resolved || h.notes.msgs[0].Level != "" {
		t.Errorf("notifications = %+v", h.notes.msgs)
	}
	if n := activityCount(t, h.app, "app.update.updated"); n != 1 {
		t.Errorf("activity entries = %d", n)
	}
	if auditCount(t, h.app, "app.update") != 1 {
		t.Error("the update was not audited")
	}
}

func auditCount(t *testing.T, app core.App, action string) int {
	t.Helper()
	recs, err := app.FindAllRecords("audit")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, r := range recs {
		if r.GetString("action") == action {
			n++
		}
	}
	return n
}

func TestUpdateWithNothingNewDoesNotRecreate(t *testing.T) {
	h := newFlowHarness(t)
	h.fake.On(ok(), "docker", h.base("pull")...)
	j, err := h.up.StartUpdateWith(who(), "immich", LimitUpdate)
	if err != nil {
		t.Fatal(err)
	}
	if v := h.wait(j); v.Status != jobs.Succeeded {
		t.Fatalf("job = %+v", v)
	}
	if got := h.commands(); len(got) != 1 {
		t.Errorf("commands = %v, want only the pull", got)
	}
	if len(h.versions()) != 0 || len(h.notes.msgs) != 0 {
		t.Error("an update that changed nothing left a record or a notification")
	}
}

func TestUnhealthyUpdateRollsBackToThePreviousImages(t *testing.T) {
	h := newFlowHarness(t)
	h.backup.point = "rp-2"
	plain := h.base("up", "-d", "--wait", "--wait-timeout", "300")
	pinned := h.base("-f", h.compose(), "-f", filepath.Join(h.appDir(), PinFile), "up", "-d", "--wait", "--wait-timeout", "300")
	h.fake.On(ok(), "docker", h.base("pull")...)
	h.fake.On(fail("container immich-server-1 is unhealthy"), "docker", plain...)
	h.fake.On(ok(), "docker", pinned...)
	h.run.onRun = func(c hostexec.Cmd) {
		switch {
		case c.Args[len(c.Args)-1] == "pull":
			h.pullNewServer()
		case argvEq(c.Args, plain):
			h.recreate(newServer)
		case argvEq(c.Args, pinned):
			h.recreate(oldServer)
		}
	}

	j, err := h.up.StartUpdateWith(who(), "immich", LimitUpdate)
	if err != nil {
		t.Fatal(err)
	}
	v := h.wait(j)
	if v.Status != jobs.Failed || !strings.Contains(v.Error, "rolled back") {
		t.Fatalf("job = %+v", v)
	}
	got := h.commands()
	if len(got) != 3 || !argvEq(got[2], pinned) {
		t.Fatalf("commands = %v", got)
	}
	pin, err := os.ReadFile(filepath.Join(h.appDir(), PinFile))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"server":`, `image: "` + oldServer + `"`, `"database":`, `image: "` + oldDB + `"`} {
		if !strings.Contains(string(pin), want) {
			t.Errorf("pin file lacks %q:\n%s", want, pin)
		}
	}
	vs := h.versions()
	if len(vs) != 1 || vs[0].GetString("result") != "rolled_back" || !strings.Contains(vs[0].GetString("error"), "unhealthy") {
		t.Fatalf("history = %+v", vs)
	}
	var to []ImageRef
	_ = vs[0].UnmarshalJSONField("to", &to)
	if len(to) != 2 || to[1].ImageID != oldServer {
		t.Errorf("to = %+v, want the old images running", to)
	}
	if strings.Join(h.backup.calls, ",") != "before:immich,restore:immich:rp-2" {
		t.Errorf("backup calls = %v", h.backup.calls)
	}
	if len(h.notes.msgs) != 1 || h.notes.msgs[0].Level != notify.LevelWatch {
		t.Errorf("notifications = %+v", h.notes.msgs)
	}
	if !compose.HasPin(h.appDir()) {
		t.Error("the app should run under the pin after a rollback")
	}
	rec, _ := h.app.FindFirstRecordByData(activity.Collection, "kind", "app.update.rolled_back")
	if rec == nil || rec.GetString("level") != "watch" {
		t.Error("no watch entry in the activity feed")
	}
}

func TestRollbackThatFailsToo(t *testing.T) {
	h := newFlowHarness(t)
	plain := h.base("up", "-d", "--wait", "--wait-timeout", "300")
	pinned := h.base("-f", h.compose(), "-f", filepath.Join(h.appDir(), PinFile), "up", "-d", "--wait", "--wait-timeout", "300")
	h.fake.On(ok(), "docker", h.base("pull")...)
	h.fake.On(fail("unhealthy"), "docker", plain...)
	h.fake.On(fail("no space left"), "docker", pinned...)
	h.run.onRun = func(c hostexec.Cmd) {
		if c.Args[len(c.Args)-1] == "pull" {
			h.pullNewServer()
		}
	}
	j, _ := h.up.StartUpdateWith(who(), "immich", LimitUpdate)
	if v := h.wait(j); v.Status != jobs.Failed || !strings.Contains(v.Error, "so did the rollback") {
		t.Fatalf("job = %+v", v)
	}
	vs := h.versions()
	if len(vs) != 1 || vs[0].GetString("result") != "rollback_failed" || vs[0].GetBool("healthy") {
		t.Fatalf("history = %+v", vs)
	}
	if len(h.notes.msgs) != 1 || h.notes.msgs[0].Level != notify.LevelFailed {
		t.Errorf("notifications = %+v", h.notes.msgs)
	}
}

func TestPullFailureChangesNothing(t *testing.T) {
	h := newFlowHarness(t)
	h.fake.On(fail("toomanyrequests: rate limit"), "docker", h.base("pull")...)
	j, _ := h.up.StartUpdateWith(who(), "immich", LimitUpdate)
	if v := h.wait(j); v.Status != jobs.Failed || !strings.Contains(v.Error, "rate limit") {
		t.Fatalf("job = %+v", v)
	}
	if len(h.versions()) != 0 || len(h.commands()) != 1 {
		t.Error("a failed pull must not recreate anything or write history")
	}
}

func TestBackupFailureStopsBeforeAnythingChanges(t *testing.T) {
	h := newFlowHarness(t)
	h.backup.beforeEr = errors.New("destination offline")
	j, _ := h.up.StartUpdateWith(who(), "immich", LimitUpdate)
	if v := h.wait(j); v.Status != jobs.Failed || !strings.Contains(v.Error, "destination offline") {
		t.Fatalf("job = %+v", v)
	}
	if len(h.commands()) != 0 {
		t.Errorf("commands ran after a failed backup: %v", h.commands())
	}
}

func TestManualRollback(t *testing.T) {
	h := newFlowHarness(t)
	// An update history: it went from oldServer to newServer, and the box now runs newServer.
	h.pullNewServer()
	h.setRunning(newServer, oldDB)
	col, _ := h.app.FindCachedCollectionByNameOrId(VersionsCollection)
	rec := core.NewRecord(col)
	rec.Set("slug", "immich")
	rec.Set("kind", "update")
	rec.Set("result", "updated")
	rec.Set("from", []ImageRef{{Service: "server", Image: "ghcr.io/immich-app/immich-server:v1", ImageID: oldServer}, {Service: "database", Image: "postgres:16", ImageID: oldDB}})
	rec.Set("to", []ImageRef{})
	if err := h.app.Save(rec); err != nil {
		t.Fatal(err)
	}
	// The old server image is still on the box, just untagged.
	h.eng.mu.Lock()
	h.eng.images = append(h.eng.images, docker.Image{ID: oldServer})
	h.eng.mu.Unlock()

	pinned := h.base("-f", h.compose(), "-f", filepath.Join(h.appDir(), PinFile), "up", "-d", "--wait", "--wait-timeout", "300")
	h.fake.On(ok(), "docker", pinned...)
	h.run.onRun = func(c hostexec.Cmd) { h.recreate(oldServer) }

	if _, err := h.up.StartRollback(who(), "immich", "nosuchversion", false); !errors.Is(err, ErrNoVersion) {
		t.Errorf("unknown version: %v", err)
	}
	j, err := h.up.StartRollback(who(), "immich", rec.Id, false)
	if err != nil {
		t.Fatal(err)
	}
	if v := h.wait(j); v.Status != jobs.Succeeded {
		t.Fatalf("job = %+v", v)
	}
	if got := h.commands(); len(got) != 1 || !argvEq(got[0], pinned) {
		t.Fatalf("commands = %v", got)
	}
	vs := h.versions()
	last := vs[len(vs)-1]
	if last.GetString("kind") != "rollback" || last.GetString("result") != "restored" {
		t.Errorf("record = %v", last.FieldsData())
	}
	var from, to []ImageRef
	_ = last.UnmarshalJSONField("from", &from)
	_ = last.UnmarshalJSONField("to", &to)
	if from[1].ImageID != newServer || to[1].ImageID != oldServer {
		t.Errorf("from %+v to %+v", from, to)
	}
	if auditCount(t, h.app, "app.rollback") != 1 {
		t.Error("the rollback was not audited")
	}
}

// A manual rollback restores the data from the run's pre-update backup only when the person asked, and only when that
// run made one.
func TestManualRollbackRestoresTheDataOnlyWhenAsked(t *testing.T) {
	for _, tc := range []struct {
		name    string
		ask     bool
		point   string
		wantRun bool
	}{
		{"asked and a backup exists", true, "dest1:snap9", true},
		{"not asked", false, "dest1:snap9", false},
		{"asked but the run made no backup", true, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newFlowHarness(t)
			h.pullNewServer()
			h.setRunning(newServer, oldDB)
			col, _ := h.app.FindCachedCollectionByNameOrId(VersionsCollection)
			rec := core.NewRecord(col)
			rec.Set("slug", "immich")
			rec.Set("kind", "update")
			rec.Set("result", "updated")
			rec.Set("restorePoint", tc.point)
			rec.Set("from", []ImageRef{{Service: "server", Image: "ghcr.io/immich-app/immich-server:v1", ImageID: oldServer}, {Service: "database", Image: "postgres:16", ImageID: oldDB}})
			rec.Set("to", []ImageRef{})
			if err := h.app.Save(rec); err != nil {
				t.Fatal(err)
			}
			h.eng.mu.Lock()
			h.eng.images = append(h.eng.images, docker.Image{ID: oldServer})
			h.eng.mu.Unlock()
			h.fake.On(ok(), "docker", h.base("-f", h.compose(), "-f", filepath.Join(h.appDir(), PinFile), "up", "-d", "--wait", "--wait-timeout", "300")...)
			h.run.onRun = func(c hostexec.Cmd) { h.recreate(oldServer) }
			j, err := h.up.StartRollback(who(), "immich", rec.Id, tc.ask)
			if err != nil {
				t.Fatal(err)
			}
			if v := h.wait(j); v.Status != jobs.Succeeded {
				t.Fatalf("job = %+v", v)
			}
			h.backup.mu.Lock()
			defer h.backup.mu.Unlock()
			restored := slices.Contains(h.backup.calls, "restore:immich:"+tc.point)
			if restored != tc.wantRun {
				t.Errorf("restore ran = %v, want %v (calls %v)", restored, tc.wantRun, h.backup.calls)
			}
		})
	}
}

func TestManualRollbackNeedsTheImages(t *testing.T) {
	h := newFlowHarness(t)
	col, _ := h.app.FindCachedCollectionByNameOrId(VersionsCollection)
	rec := core.NewRecord(col)
	rec.Set("slug", "immich")
	rec.Set("kind", "update")
	rec.Set("result", "updated")
	rec.Set("from", []ImageRef{{Service: "server", Image: "x", ImageID: "sha256:" + strings.Repeat("9", 64)}})
	rec.Set("to", []ImageRef{})
	if err := h.app.Save(rec); err != nil {
		t.Fatal(err)
	}
	if _, err := h.up.StartRollback(who(), "immich", rec.Id, false); !errors.Is(err, ErrImagesGone) {
		t.Errorf("err = %v, want ErrImagesGone", err)
	}
	if len(h.commands()) != 0 {
		t.Error("nothing should run")
	}
}

func TestManualRollbackFailureRestoresTheCurrentState(t *testing.T) {
	h := newFlowHarness(t)
	col, _ := h.app.FindCachedCollectionByNameOrId(VersionsCollection)
	rec := core.NewRecord(col)
	rec.Set("slug", "immich")
	rec.Set("kind", "update")
	rec.Set("result", "updated")
	rec.Set("from", []ImageRef{{Service: "database", Image: "postgres:16", ImageID: oldDB}})
	rec.Set("to", []ImageRef{})
	_ = h.app.Save(rec)
	pinned := h.base("-f", h.compose(), "-f", filepath.Join(h.appDir(), PinFile), "up", "-d", "--wait", "--wait-timeout", "300")
	// Both pinned runs use the same argv; the first fails, the second (putting things back) must be tried too.
	h.fake.On(fail("unhealthy"), "docker", pinned...)
	j, err := h.up.StartRollback(who(), "immich", rec.Id, false)
	if err != nil {
		t.Fatal(err)
	}
	if v := h.wait(j); v.Status != jobs.Failed {
		t.Fatalf("job = %+v", v)
	}
	if len(h.commands()) != 2 {
		t.Errorf("commands = %v, want the rollback and the attempt to restore", h.commands())
	}
	vs := h.versions()
	if got := vs[len(vs)-1].GetString("result"); got != "rollback_failed" {
		t.Errorf("result = %q", got)
	}
}

func TestOneRunPerApp(t *testing.T) {
	h := newFlowHarness(t)
	release := make(chan struct{})
	h.fake.On(ok(), "docker", h.base("pull")...)
	h.run.onRun = func(c hostexec.Cmd) { <-release }
	j, err := h.up.StartUpdateWith(who(), "immich", LimitUpdate)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.up.StartUpdateWith(who(), "immich", LimitUpdate); !errors.Is(err, ErrBusy) {
		t.Errorf("second update: %v", err)
	}
	close(release)
	h.wait(j)
	if _, err := h.up.StartUpdateWith(who(), "nope", LimitUpdate); !errors.Is(err, ErrNoApp) {
		t.Errorf("unknown app: %v", err)
	}
}

func TestPinYAML(t *testing.T) {
	got, err := PinYAML([]ImageRef{
		{Service: "web", Image: "nginx:1", ImageID: "sha256:" + strings.Repeat("a", 64)},
		{Service: "db", Image: "ghcr.io/x/pg:16", Digest: "sha256:" + strings.Repeat("b", 64)},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := "# Written by Yard. It pins the images this app ran before its last update or rollback.\n" +
		"# Delete it to follow the tags in compose.yml again; Yard removes it on the next update.\n" +
		"services:\n" +
		"  \"db\":\n    image: \"ghcr.io/x/pg@sha256:" + strings.Repeat("b", 64) + "\"\n" +
		"  \"web\":\n    image: \"sha256:" + strings.Repeat("a", 64) + "\"\n    labels:\n      \"yard.image\": \"nginx:1\"\n"
	if got != want {
		t.Errorf("PinYAML =\n%s\nwant\n%s", got, want)
	}
	if _, err := PinYAML([]ImageRef{{Service: "bad name", ImageID: "sha256:" + strings.Repeat("a", 64)}}); err == nil {
		t.Error("a service name with a space should be refused")
	}
	if _, err := PinYAML([]ImageRef{{Service: "web", Image: "built-here"}}); err == nil {
		t.Error("a service with nothing to pin should be refused")
	}
	if _, err := PinYAML(nil); err == nil {
		t.Error("an empty pin should be refused")
	}
}

func TestComposeFilesAddsThePin(t *testing.T) {
	dir := t.TempDir()
	if compose.Files(dir, nil) != nil {
		t.Error("no pin, no files")
	}
	if _, err := writePin(dir, []ImageRef{{Service: "web", ImageID: "sha256:" + strings.Repeat("a", 64)}}); err != nil {
		t.Fatal(err)
	}
	got := compose.Files(dir, nil)
	if len(got) != 2 || got[0] != dir+"/compose.yml" || got[1] != dir+"/"+PinFile {
		t.Errorf("compose.Files = %v", got)
	}
}
