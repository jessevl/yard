// @file use_test.go
// @description Tests of what a disk is for against the temporary PocketBase app and the example box: the use, suggestion and hint in the views, PUT /disks/{serial}/use (admin only, validation, the system disk keeps apps, the 409 naming apps, the audit record), the setup request's use, and the storage places (Service.StoragePlaces).
package disks_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/auth"
	"yard/internal/disks"
	"yard/internal/fakehost"
)

func (r *rig) viewOf(serial string) disks.View {
	r.t.Helper()
	rec := r.do(http.MethodGet, "/api/yard/disks/"+serial, "")
	var v disks.View
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &v) != nil {
		r.t.Fatalf("get %s: %d %s", serial, rec.Code, rec.Body)
	}
	return v
}

func (r *rig) seedData(serial, name, mount, uuid string) *core.Record {
	rec := r.seed(serial, name, disks.RoleData, mount, uuid, "ext4", true)
	rec.Set("use", []string{"apps", "files"})
	if err := r.app.Save(rec); err != nil {
		r.t.Fatal(err)
	}
	if err := r.svc.Refresh(context.Background()); err != nil {
		r.t.Fatal(err)
	}
	return rec
}

func (r *rig) putUse(serial, body string) *httptest.ResponseRecorder {
	return r.do(http.MethodPut, "/api/yard/disks/"+serial+"/use", body)
}

func TestViewsCarryUseAndSuggestion(t *testing.T) {
	r := newRig(t)
	sys := r.viewOf(fakehost.SerialSystem)
	if !reflect.DeepEqual(sys.Use, []string{"apps", "files"}) || !reflect.DeepEqual(sys.SuggestedUse, []string{"apps"}) || sys.UseHint != "Fast. Best for app databases." {
		t.Errorf("system: %+v %+v %q", sys.Use, sys.SuggestedUse, sys.UseHint)
	}
	hdd := r.viewOf(fakehost.SerialNew)
	if len(hdd.Use) != 0 || !reflect.DeepEqual(hdd.SuggestedUse, []string{"files"}) || !strings.HasPrefix(hdd.UseHint, "Large and slower") {
		t.Errorf("new hdd: %+v %+v %q", hdd.Use, hdd.SuggestedUse, hdd.UseHint)
	}
	usb := r.viewOf(fakehost.SerialBackup)
	if !reflect.DeepEqual(usb.SuggestedUse, []string{"backup"}) || usb.UseHint != "Removable. Best for backups." {
		t.Errorf("usb: %+v %q", usb.SuggestedUse, usb.UseHint)
	}
}

func TestPutUseRequiresAdmin(t *testing.T) {
	r := newRig(t)
	path := "/api/yard/disks/" + fakehost.SerialSystem + "/use"
	if rec := r.srv.Do(httptest.NewRequest(http.MethodPut, path, strings.NewReader(`{"use":["apps"]}`))); rec.Code != http.StatusUnauthorized {
		t.Errorf("without a token: %d", rec.Code)
	}
	users, _ := r.app.FindCollectionByNameOrId("users")
	u := core.NewRecord(users)
	u.Set("linuxName", "sam")
	u.Set("role", auth.RoleMember)
	u.SetPassword("a long password for sam")
	if err := r.app.Save(u); err != nil {
		t.Fatal(err)
	}
	tok, _ := u.NewAuthToken()
	for _, c := range []struct{ method, path, body string }{{http.MethodPut, path, `{"use":["apps"]}`}} {
		req := httptest.NewRequest(c.method, c.path, strings.NewReader(c.body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", tok)
		if rec := r.srv.Do(req); rec.Code != http.StatusForbidden {
			t.Errorf("%s %s as a non-admin: %d", c.method, c.path, rec.Code)
		}
	}
	if got, _ := r.app.FindFirstRecordByData("disks", "role", "system"); !reflect.DeepEqual(got.GetStringSlice("use"), []string{"apps", "files"}) {
		t.Error("a refused call changed the disk")
	}
}

func TestPutUseValidation(t *testing.T) {
	r := newRig(t)
	r.seedData(fakehost.SerialData1, "data1", "/mnt/data1", fakehost.UUIDData1)
	r.seed(fakehost.SerialBackup, "backup-usb", disks.RoleBackup, "/mnt/backup-usb", fakehost.UUIDBackup, "ext4", true)
	for _, c := range []struct {
		serial, body string
		code         int
		msg          string
	}{
		{fakehost.SerialData1, `{"use":[]}`, 400, "Choose what"},
		{fakehost.SerialData1, `{"use":["media"]}`, 400, "apps, files, or both"},
		{fakehost.SerialData1, `{"use":["apps","apps"]}`, 400, "once"},
		{fakehost.SerialData1, `nope`, 400, "JSON"},
		{fakehost.SerialSystem, `{"use":["files"]}`, 400, "keeps apps"},
		{fakehost.SerialBackup, `{"use":["files"]}`, 400, "system or data disk"},
		{fakehost.SerialNew, `{"use":["files"]}`, 400, "Set this disk up first"},
		{"nope", `{"use":["files"]}`, 404, ""},
	} {
		rec := r.putUse(c.serial, c.body)
		if rec.Code != c.code || !strings.Contains(rec.Body.String(), c.msg) {
			t.Errorf("%s %s: %d %s", c.serial, c.body, rec.Code, rec.Body)
		}
	}
}

func TestPutUseChangesAndAudits(t *testing.T) {
	r := newRig(t)
	rec := r.seedData(fakehost.SerialData1, "data1", "/mnt/data1", fakehost.UUIDData1)
	out := r.putUse(fakehost.SerialData1, `{"use":["files"]}`)
	var v disks.View
	if out.Code != 200 || json.Unmarshal(out.Body.Bytes(), &v) != nil || !reflect.DeepEqual(v.Use, []string{"files"}) {
		t.Fatalf("put: %d %s", out.Code, out.Body)
	}
	got, _ := r.app.FindRecordById("disks", rec.Id)
	if !reflect.DeepEqual(got.GetStringSlice("use"), []string{"files"}) {
		t.Errorf("stored: %v", got.GetStringSlice("use"))
	}
	// Order does not matter, and the system disk may drop files.
	if out := r.putUse(fakehost.SerialSystem, `{"use":["apps"]}`); out.Code != 200 {
		t.Fatalf("system apps only: %d %s", out.Code, out.Body)
	}
	if out := r.putUse(fakehost.SerialData1, `{"use":["files","apps"]}`); out.Code != 200 {
		t.Fatalf("both: %d %s", out.Code, out.Body)
	}
	if v := r.viewOf(fakehost.SerialData1); !reflect.DeepEqual(v.Use, []string{"apps", "files"}) {
		t.Errorf("normalized: %v", v.Use)
	}
	recs, err := r.app.FindRecordsByFilter("audit", "action = 'disk.use' && target = {:t}", "created", 10, 0, map[string]any{"t": fakehost.SerialData1})
	if err != nil || len(recs) != 2 {
		t.Fatalf("audit records: %d %v", len(recs), err)
	}
	var d struct {
		Before []string `json:"before"`
		After  []string `json:"after"`
	}
	if err := recs[0].UnmarshalJSONField("detail", &d); err != nil || !reflect.DeepEqual(d.Before, []string{"apps", "files"}) || !reflect.DeepEqual(d.After, []string{"files"}) || recs[0].GetString("actor") == "" {
		t.Errorf("audit detail: %+v %v actor %q", d, err, recs[0].GetString("actor"))
	}
	// A refused change is not audited.
	r.putUse(fakehost.SerialSystem, `{"use":["files"]}`)
	if n, _ := r.app.CountRecords("audit", dbx.HashExp{"action": "disk.use"}); n != 3 {
		t.Errorf("disk.use audit records: %d", n)
	}
}

func TestPutUseRefusesWhileAnAppKeepsFilesThere(t *testing.T) {
	r := newRig(t)
	rec := r.seedData(fakehost.SerialData1, "data1", "/mnt/data1", fakehost.UUIDData1)
	r.apps.apps = []disks.AppMounts{
		{Slug: "drift", Name: "Drift", Paths: []string{"/mnt/data1/apps/drift/storage", "/srv/yard/apps/drift/data"}, Files: []string{"/mnt/data1/apps/drift/storage"}},
		{Slug: "harbour", Name: "Harbour", Paths: []string{"/mnt/data1/mail"}, Files: []string{"/mnt/data1/mail"}},
		{Slug: "lighthouse", Name: "Lighthouse", Paths: []string{"/srv/yard/apps/lighthouse/data"}},
	}
	out := r.putUse(fakehost.SerialData1, `{"use":["apps"]}`)
	if out.Code != http.StatusConflict || !strings.Contains(out.Body.String(), "Drift and Harbour keep files") || strings.Contains(out.Body.String(), "Lighthouse") {
		t.Fatalf("409: %d %s", out.Code, out.Body)
	}
	if got, _ := r.app.FindRecordById("disks", rec.Id); !reflect.DeepEqual(got.GetStringSlice("use"), []string{"apps", "files"}) {
		t.Error("a refused change was stored")
	}
	if n, _ := r.app.CountRecords("audit", dbx.HashExp{"action": "disk.use"}); n != 0 {
		t.Errorf("a refused change was audited: %d", n)
	}
	// Taking away apps is fine: no app keeps state there, and keeping files needs no check.
	if out := r.putUse(fakehost.SerialData1, `{"use":["files"]}`); out.Code != 200 {
		t.Errorf("files only: %d %s", out.Code, out.Body)
	}
	r.apps.apps = nil
	if out := r.putUse(fakehost.SerialData1, `{"use":["apps"]}`); out.Code != 200 {
		t.Errorf("no apps: %d %s", out.Code, out.Body)
	}
}

func TestSetupUse(t *testing.T) {
	r := newRig(t)
	path := "/api/yard/disks/" + fakehost.SerialNew + "/setup"
	for _, body := range []string{
		`{"mode":"keep","name":"data3","use":["media"]}`,
		`{"mode":"keep","name":"data3","use":["apps","apps"]}`,
		`{"mode":"keep","name":"data3","role":"backup","use":["files"]}`,
	} {
		if rec := r.do(http.MethodPost, path, body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", body, rec.Code, rec.Body)
		}
	}
	tok := r.eraseToken(fakehost.SerialNew, "")
	rec := r.do(http.MethodPost, path, `{"mode":"format","name":"data3","fs":"ext4","use":["files"],"confirm":"`+tok+`"}`)
	if got := r.wait(rec); got.Status != "succeeded" {
		t.Fatalf("job: %+v", got)
	}
	if v := r.viewOf(fakehost.SerialNew); !reflect.DeepEqual(v.Use, []string{"files"}) {
		t.Errorf("use after setup: %v", v.Use)
	}
}

func TestSetupUseDefaultsToBoth(t *testing.T) {
	r := newRig(t)
	tok := r.eraseToken(fakehost.SerialNew, "")
	rec := r.do(http.MethodPost, "/api/yard/disks/"+fakehost.SerialNew+"/setup", `{"mode":"format","name":"data3","confirm":"`+tok+`"}`)
	if got := r.wait(rec); got.Status != "succeeded" {
		t.Fatalf("job: %+v", got)
	}
	if v := r.viewOf(fakehost.SerialNew); !reflect.DeepEqual(v.Use, []string{"apps", "files"}) {
		t.Errorf("default use: %v", v.Use)
	}
}

func TestStoragePlaces(t *testing.T) {
	r := newRig(t)
	get := func() disks.Places { return r.svc.StoragePlaces() }
	r.usage.fs = []disks.FSUsage{{Mount: "/", Size: 500e9, Used: 100e9}, {Mount: "/mnt/data1", Size: 8e12, Used: 1e12}, {Mount: "/mnt/data2", Size: 4e12, Used: 1e12}}
	// Only the system disk is known: it holds both.
	p := get()
	if p.Apps == nil || p.Apps.Name != "system" || p.Apps.Free != 400e9 || p.Files == nil || p.Files.Name != "system" || p.Reason != "" {
		t.Errorf("system only: %+v %+v %q", p.Apps, p.Files, p.Reason)
	}
	// Two files disks: the one with most free space wins, ahead of the system disk.
	r.seedData(fakehost.SerialData1, "data1", "/mnt/data1", fakehost.UUIDData1)
	r.seedData(fakehost.SerialData2, "data2", "/mnt/data2", fakehost.UUIDData2)
	if p := get(); p.Files == nil || p.Files.Name != "data1" || p.Files.Free != 7e12 || p.Apps.Name != "system" {
		t.Errorf("two data disks: %+v %+v", p.Apps, p.Files)
	}
	// The system disk keeps apps; data1 no longer takes files, so data2 does.
	r.putUse(fakehost.SerialData1, `{"use":["apps"]}`)
	if p := get(); p.Files.Name != "data2" || p.Apps.Name != "system" {
		t.Errorf("data1 apps only: %+v %+v", p.Apps, p.Files)
	}
	// Files on the system disk only when no other disk can take them.
	r.putUse(fakehost.SerialData2, `{"use":["apps"]}`)
	if p := get(); p.Files == nil || p.Files.Name != "system" {
		t.Errorf("fallback to system: %+v", p.Files)
	}
	r.putUse(fakehost.SerialSystem, `{"use":["apps"]}`)
	p = get()
	if p.Files != nil || p.Apps == nil || !strings.Contains(p.Reason, "files") {
		t.Errorf("no files disk: %+v %q", p.Files, p.Reason)
	}
	// Ejecting the files disk leaves a reason, not a guess.
	r.putUse(fakehost.SerialData2, `{"use":["files"]}`)
	if p := get(); p.Files == nil || p.Files.Name != "data2" {
		t.Fatalf("data2 files: %+v", p.Files)
	}
	if out := r.do(http.MethodPost, "/api/yard/disks/"+fakehost.SerialData2+"/eject", ""); out.Code != http.StatusNoContent {
		t.Fatalf("eject: %d %s", out.Code, out.Body)
	}
	if p := get(); p.Files != nil || p.Reason == "" {
		t.Errorf("ejected: %+v %q", p.Files, p.Reason)
	}
}
