// @file folders_test.go
// @description Tests of the folders registry and usage view against a temporary PocketBase app and the example box: creating folders (and refusing bad ones), the delete guard for shares, measuring, largest-first usage, per-app sizes, and history.
package folders_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"

	"yard/internal/auth"
	"yard/internal/confirm"
	"yard/internal/disks"
	"yard/internal/fakehost"
	"yard/internal/folders"
	"yard/internal/hostexec"
	"yard/internal/hostfs"
	"yard/internal/jobs"
	"yard/internal/testutil"
)

type apps []disks.AppMounts

func (a apps) AppMounts(context.Context) ([]disks.AppMounts, error) { return a, nil }

type history struct{ pts map[string][][2]float64 }

func (h *history) Record(_ context.Context, id string, at time.Time, b uint64) error {
	h.pts[id] = append(h.pts[id], [2]float64{float64(at.Unix()), float64(b)})
	return nil
}
func (h *history) Points(_ context.Context, id, _ string, _ time.Time) ([][2]float64, error) {
	return h.pts[id], nil
}

type rig struct {
	t                     *testing.T
	srv                   *testutil.Server
	app                   *tests.TestApp
	svc                   *folders.Service
	token                 string
	hist                  *history
	apps                  apps
	data1, backup, system string
	fs                    *hostfs.FS
}

func newRig(t *testing.T) *rig { return newRigWith(t, nil) }

// newRigWith is newRig with a say over the service's options (a fake clock, a Size that counts or blocks).
func newRigWith(t *testing.T, tweak func(*folders.Options)) *rig {
	t.Helper()
	r := &rig{t: t, hist: &history{pts: map[string][][2]float64{}}}
	now := time.Date(2026, 10, 29, 12, 0, 0, 0, time.UTC)
	tokens := confirm.New(nil)
	box := fakehost.New(func() time.Time { return now }, hostexec.Options{Confirm: tokens.Check})
	var err error
	r.fs, err = hostfs.New(hostfs.Options{Root: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	box.UseFiles(r.fs.ReadFile)
	r.srv = testutil.NewServer(t, func(app *tests.TestApp) {
		r.app = app
		runner, jerr := jobs.New(app, jobs.Options{DataRoot: t.TempDir()})
		if jerr != nil {
			t.Fatal(jerr)
		}
		runner.ShutdownOnCleanup(t)
		dsvc := disks.New(app, disks.Options{Exec: box.Exec, FS: r.fs, Jobs: runner, Confirm: tokens, Now: func() time.Time { return now }})
		opts := folders.Options{FS: r.fs, Disks: dsvc, Apps: appSource{r}, History: r.hist, Now: func() time.Time { return now },
			Size: func(_ context.Context, p string) (uint64, error) {
				return map[string]uint64{"/mnt/data1/Media": 3e12, "/mnt/data1/Photos": 5e11, "/mnt/data1/Media/jellyfin-cache": 1e9, "/srv/yard/apps/jellyfin/config": 2e8}[p], nil
			}}
		if tweak != nil {
			tweak(&opts)
		}
		r.svc = folders.New(app, opts)
		app.OnServe().BindFunc(func(se *core.ServeEvent) error {
			r.svc.Routes(se.Router)
			return se.Next()
		})
		r.seedDisks(dsvc)
	})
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

type appSource struct{ r *rig }

func (a appSource) AppMounts(ctx context.Context) ([]disks.AppMounts, error) {
	return a.r.apps.AppMounts(ctx)
}

// seedDisks records data1 (mounted in the fake box), the unmounted backup disk and the system disk, and reads the inventory.
func (r *rig) seedDisks(d *disks.Service) {
	col, _ := r.app.FindCollectionByNameOrId("disks")
	add := func(serial, name, role, mount string) string {
		rec := core.NewRecord(col)
		rec.Set("serial", serial)
		rec.Set("name", name)
		rec.Set("role", role)
		rec.Set("mount", mount)
		if err := r.app.Save(rec); err != nil {
			r.t.Fatal(err)
		}
		return rec.Id
	}
	r.data1 = add(fakehost.SerialData1, "data1", disks.RoleData, "/mnt/data1")
	r.backup = add(fakehost.SerialBackup, "backup-usb", disks.RoleBackup, "/mnt/backup-usb")
	r.system = add(fakehost.SerialSystem, "system", disks.RoleSystem, "/")
	if err := d.Refresh(context.Background()); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) do(method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", r.token)
	return r.srv.Do(req)
}

func (r *rig) create(name, disk, path string) *httptest.ResponseRecorder {
	b, _ := json.Marshal(map[string]string{"name": name, "disk": disk, "path": path})
	return r.do(http.MethodPost, "/api/yard/folders", string(b))
}

func TestCreateFolder(t *testing.T) {
	r := newRig(t)
	rec := r.create("Media", r.data1, "Media")
	var v folders.View
	if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &v) != nil || v.Abs != "/mnt/data1/Media" || !v.Available || v.DiskName != "data1" {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	if fi, err := r.fs.Stat("/mnt/data1/Media"); err != nil || !fi.IsDir() {
		t.Errorf("directory not made: %v", err)
	}
	for name, c := range map[string]struct {
		disk, path string
		code       int
	}{
		"Media":    {r.data1, "Other", http.StatusConflict},       // name taken
		"Again":    {r.data1, "Media", http.StatusConflict},       // place taken
		"Inside":   {r.data1, "Media/Shows", http.StatusConflict}, // overlaps Media
		"Climb":    {r.data1, "../etc", http.StatusBadRequest},    // leaves the disk
		"Absolute": {r.data1, "/etc", http.StatusBadRequest},      // starts with a slash
		"Empty":    {r.data1, "", http.StatusBadRequest},          // nothing
		"Dot":      {r.data1, ".", http.StatusBadRequest},         // the disk itself
		"Away":     {r.backup, "Backups", http.StatusConflict},    // disk not mounted
		"Root":     {r.system, "etc", http.StatusBadRequest},      // system disk outside srv/
		"Nowhere":  {"nope", "x", http.StatusBadRequest},          // unknown disk
		"A/B":      {r.data1, "Fine", http.StatusBadRequest},      // slash in a name
	} {
		if got := r.create(name, c.disk, c.path); got.Code != c.code {
			t.Errorf("%s at %q: %d %s, want %d", name, c.path, got.Code, got.Body, c.code)
		}
	}
	if got := r.create("Srv", r.system, "srv/data"); got.Code != http.StatusCreated {
		t.Errorf("system disk under srv/: %d %s", got.Code, got.Body)
	}
	if rec := r.do(http.MethodGet, "/api/yard/folders", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"Media"`) {
		t.Errorf("list: %d %s", rec.Code, rec.Body)
	}
}

func TestEndpointsNeedAnAdmin(t *testing.T) {
	r := newRig(t)
	for _, p := range []string{"/api/yard/folders", "/api/yard/storage/usage"} {
		if rec := r.srv.Get(p); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s without a token: %d", p, rec.Code)
		}
	}
}

func TestRenameAndDeleteGuard(t *testing.T) {
	r := newRig(t)
	var v folders.View
	_ = json.Unmarshal(r.create("Media", r.data1, "Media").Body.Bytes(), &v)
	if rec := r.do(http.MethodPut, "/api/yard/folders/"+v.ID, `{"name":"Films"}`); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"Films"`) {
		t.Fatalf("rename: %d %s", rec.Code, rec.Body)
	}
	// A share that points at the folder keeps it from being removed (the shares feature owns this collection).
	shares, err := r.app.FindCollectionByNameOrId("shares")
	if err != nil {
		t.Fatal(err)
	}
	sh := core.NewRecord(shares)
	sh.Set("name", "Movies")
	sh.Set("folder", v.ID)
	if err := r.app.Save(sh); err != nil {
		t.Fatal(err)
	}
	rec := r.do(http.MethodDelete, "/api/yard/folders/"+v.ID, "")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "Movies") {
		t.Fatalf("delete while shared: %d %s", rec.Code, rec.Body)
	}
	if err := r.app.Delete(sh); err != nil {
		t.Fatal(err)
	}
	// So does a backup: it holds the folder as an id in its sources and reads the path through the record, so a
	// forgotten folder would silently leave the backup.
	jobs, err := r.app.FindCollectionByNameOrId("backup_jobs")
	if err != nil {
		t.Fatal(err)
	}
	job := core.NewRecord(jobs)
	job.Set("name", "Nightly")
	job.Set("sources", map[string]any{"apps": []any{}, "folders": []string{}, "folderIds": []string{v.ID}})
	if err := r.app.Save(job); err != nil {
		t.Fatal(err)
	}
	rec = r.do(http.MethodDelete, "/api/yard/folders/"+v.ID, "")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "Nightly") {
		t.Fatalf("delete while backed up: %d %s", rec.Code, rec.Body)
	}
	if err := r.app.Delete(job); err != nil {
		t.Fatal(err)
	}
	if rec := r.do(http.MethodDelete, "/api/yard/folders/"+v.ID, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	// Only the record goes; the directory and its files stay.
	if _, err := r.fs.Stat("/mnt/data1/Media"); err != nil {
		t.Errorf("directory removed with the folder: %v", err)
	}
}

func TestUsageLargestFirstAndApps(t *testing.T) {
	r := newRig(t)
	var media, photos folders.View
	_ = json.Unmarshal(r.create("Media", r.data1, "Media").Body.Bytes(), &media)
	_ = json.Unmarshal(r.create("Photos", r.data1, "Photos").Body.Bytes(), &photos)
	r.apps = apps{
		{Slug: "jellyfin", Name: "Jellyfin", Paths: []string{"/mnt/data1/Media", "/mnt/data1/Media/jellyfin-cache", "/srv/yard/apps/jellyfin/config", "/var/run/docker.sock"}},
		{Slug: "paperless", Name: "Paperless-ngx", Paths: []string{"/mnt/data1/Photos"}},
	}
	r.svc.Measure(context.Background())

	rec := r.do(http.MethodGet, "/api/yard/storage/usage", "")
	var u folders.UsageView
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &u) != nil {
		t.Fatalf("usage: %d %s", rec.Code, rec.Body)
	}
	if len(u.Folders) != 2 || u.Folders[0].Name != "Media" || *u.Folders[0].Bytes != 3e12 || u.Folders[1].Name != "Photos" {
		t.Errorf("folders: %+v", u.Folders)
	}
	if len(u.Folders[0].Apps) != 1 || u.Folders[0].Apps[0] != "Jellyfin" {
		t.Errorf("apps on Media: %v", u.Folders[0].Apps)
	}
	// The cache folder is inside the library: counted once; the config folder under the apps directory is counted, and
	// the Docker socket is not app data.
	if len(u.Apps) != 2 || u.Apps[0].Slug != "jellyfin" || u.Apps[0].Bytes != 3e12+2e8 || len(u.Apps[0].Paths) != 2 || !u.Apps[0].Measured || !u.AppsKnown {
		t.Errorf("apps: %+v", u.Apps)
	}
	if len(u.Disks) == 0 {
		t.Log("no disk usage without a usage source")
	}
	// History records one point per measurement.
	rec = r.do(http.MethodGet, "/api/yard/folders/"+media.ID+"/history?range=30d", "")
	var h struct{ Points [][2]float64 }
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &h) != nil || len(h.Points) != 1 || h.Points[0][1] != 3e12 {
		t.Errorf("history: %d %s", rec.Code, rec.Body)
	}
	if rec := r.do(http.MethodGet, "/api/yard/folders/"+media.ID+"/history?range=5y", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("bad range: %d", rec.Code)
	}
}

func TestEnsureIsCreateOnceAndKeepsAnExistingRecord(t *testing.T) {
	r := newRig(t)
	in := folders.Input{Name: "Drift files", Disk: r.data1, Path: "apps/drift/storage"}
	v, created, err := r.svc.Ensure("jelle", in)
	if err != nil || !created || v.Abs != "/mnt/data1/apps/drift/storage" {
		t.Fatalf("first: %+v %v %v", v, created, err)
	}
	if fi, err := r.fs.Stat("/mnt/data1/apps/drift/storage"); err != nil || !fi.IsDir() {
		t.Errorf("directory not made: %v", err)
	}
	again, created, err := r.svc.Ensure("jelle", folders.Input{Name: "Other name", Disk: r.data1, Path: "apps/drift/storage"})
	if err != nil || created || again.ID != v.ID {
		t.Errorf("second: %+v %v %v", again, created, err)
	}
	if _, _, err := r.svc.Ensure("jelle", folders.Input{Name: "Drift files", Disk: r.data1, Path: "apps/x/y"}); err == nil {
		t.Error("a name taken by another path should be refused")
	}
}

func TestRepointAndGet(t *testing.T) {
	r := newRig(t)
	var v folders.View
	if err := json.Unmarshal(r.create("Media", r.data1, "Media").Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	r.create("Other", r.data1, "Other")
	if _, err := r.svc.Repoint(v.ID, r.data1, "Other"); err == nil {
		t.Error("repointed onto another folder")
	}
	if _, err := r.svc.Repoint(v.ID, r.data1, "Other/inside"); err == nil {
		t.Error("repointed into another folder")
	}
	if _, err := r.svc.Repoint(v.ID, r.backup, "../x"); err == nil {
		t.Error("repointed outside the disk")
	}
	if _, err := r.svc.Repoint(v.ID, r.system, "etc"); err == nil {
		t.Error("repointed onto the system disk outside srv/")
	}
	got, err := r.svc.Repoint(v.ID, r.backup, "Media")
	if err != nil || got.DiskID != r.backup || got.Path != "Media" {
		t.Fatalf("repoint = %+v, %v", got, err)
	}
	if again, err := r.svc.Get(v.ID); err != nil || again.DiskID != r.backup {
		t.Errorf("get = %+v, %v", again, err)
	}
	if _, err := r.svc.Get("nope"); err == nil {
		t.Error("got a folder that does not exist")
	}
}
