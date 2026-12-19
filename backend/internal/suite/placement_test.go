// @file placement_test.go
// @description Placement at install: files on another disk get a folder record and a guarded mount, the same disk or an opt-out gets none, and a failed install forgets the records it made.
package suite

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"yard/internal/disks"
	"yard/internal/folders"
)

type fakeStorage struct{ views []disks.View }

func (f fakeStorage) Views() []disks.View { return f.views }
func (f fakeStorage) StoragePlaces() disks.Places {
	var p disks.Places
	for _, v := range f.views {
		pl := &disks.Place{Serial: v.Serial, Name: v.Name}
		for _, u := range v.Use {
			if u == disks.UseApps && p.Apps == nil {
				p.Apps = pl
			}
			if u == disks.UseFiles && v.Role == disks.RoleData && p.Files == nil {
				p.Files = pl
			}
		}
	}
	return p
}

type fakeFolders struct {
	made    map[string]folders.Input // id -> input
	deleted []string
	// list is what List returns.
	list []folders.View
}

func (f *fakeFolders) Ensure(_ string, in folders.Input) (folders.View, bool, error) {
	if f.made == nil {
		f.made = map[string]folders.Input{}
	}
	id := "f" + in.Name
	f.made[id] = in
	return folders.View{ID: id, Name: in.Name, Path: in.Path}, true, nil
}
func (f *fakeFolders) List(context.Context) ([]folders.View, error) { return f.list, nil }
func (f *fakeFolders) Delete(id string) error {
	f.deleted = append(f.deleted, id)
	delete(f.made, id)
	return nil
}

func systemDisk(use ...string) disks.View {
	return disks.View{ID: "d0", Serial: "SYS", Name: "system", Role: disks.RoleSystem, Use: use, Mount: "/", Attached: true, Mounted: true}
}
func dataDisk(use ...string) disks.View {
	return disks.View{ID: "d1", Serial: "DATA1", Name: "data1", Role: disks.RoleData, Use: use, Mount: "/mnt/data1", Attached: true, Mounted: true}
}

func installPlaced(t *testing.T, h *harness, id string, body map[string]any) (int, map[string]any) {
	t.Helper()
	res := h.do("POST", "/api/yard/suite/"+id+"/install", h.admin, body)
	var out map[string]any
	_ = json.Unmarshal(res.Body.Bytes(), &out)
	if res.Code == http.StatusAccepted {
		jobs := out["jobs"].(map[string]any)
		h.await(t, jobs["deploy"].(string))
		h.await(t, jobs["claim"].(string))
	}
	return res.Code, out
}

func TestFilesOnAnotherDiskGetAGuardedMount(t *testing.T) {
	app := newFakeApp(t, okAnswer)
	h := newHarness(t, map[string]int{"drift": app.port()})
	ff := &fakeFolders{}
	h.svc.opts.Storage = fakeStorage{[]disks.View{systemDisk(disks.UseApps), dataDisk(disks.UseFiles)}}
	h.svc.opts.Folders = ff

	code, out := installPlaced(t, h, "drift", installBody())
	if code != http.StatusAccepted {
		t.Fatalf("install = %d %v", code, out)
	}
	pl, _ := json.Marshal(out["placement"])
	if string(pl) != `{"files":{"name":"data1","serial":"DATA1"},"filesInState":false,"state":{"name":"system","serial":"SYS"}}` {
		t.Errorf("placement %s", pl)
	}
	in, ok := ff.made["fDrift files"]
	if !ok || in.Disk != "d1" || in.Path != "apps/drift/storage" {
		t.Errorf("folder %+v", ff.made)
	}
	ups := h.upsBy["drift"]
	if len(ups) == 0 {
		t.Fatal("drift was never started")
	}
	for _, want := range []string{"      - ./data:/app/pb_data\n", "source: /mnt/data1/apps/drift/storage\n", "target: /app/pb_data/storage\n", "create_host_path: false\n"} {
		if !strings.Contains(ups[0].Compose, want) {
			t.Errorf("compose lacks %q:\n%s", want, ups[0].Compose)
		}
	}
	var list struct {
		Apps []View `json:"apps"`
	}
	_ = json.Unmarshal(h.do("GET", "/api/yard/suite", h.admin, nil).Body.Bytes(), &list)
	for _, a := range list.Apps {
		if a.ID == "drift" && (a.Placement.Files == nil || a.Placement.Files.Name != "data1") {
			t.Errorf("status placement of the installed app %+v", a.Placement)
		}
	}
}

func TestNoSecondMountWhenTheDisksAreTheSameOrTheChoiceIsKeep(t *testing.T) {
	for name, c := range map[string]struct {
		views []disks.View
		body  map[string]any
	}{
		"same disk":  {[]disks.View{dataDisk(disks.UseApps, disks.UseFiles)}, installBody()},
		"one system": {[]disks.View{systemDisk(disks.UseApps, disks.UseFiles)}, installBody()},
		"opt out": {[]disks.View{systemDisk(disks.UseApps), dataDisk(disks.UseFiles)}, func() map[string]any {
			b := installBody()
			b["keepFilesWithState"] = true
			return b
		}()},
	} {
		t.Run(name, func(t *testing.T) {
			app := newFakeApp(t, okAnswer)
			h := newHarness(t, map[string]int{"drift": app.port()})
			ff := &fakeFolders{}
			h.svc.opts.Storage = fakeStorage{c.views}
			h.svc.opts.Folders = ff
			if code, out := installPlaced(t, h, "drift", c.body); code != http.StatusAccepted {
				t.Fatalf("install = %d %v", code, out)
			} else if out["placement"].(map[string]any)["files"] != nil {
				t.Errorf("placement %v", out["placement"])
			}
			if len(ff.made) != 0 || strings.Contains(h.upsBy["drift"][0].Compose, "create_host_path") {
				t.Errorf("a second mount was made: %v\n%s", ff.made, h.upsBy["drift"][0].Compose)
			}
		})
	}
}

func TestAnExplicitFilesDiskMustBeUsable(t *testing.T) {
	app := newFakeApp(t, okAnswer)
	h := newHarness(t, map[string]int{"drift": app.port()})
	h.svc.opts.Storage = fakeStorage{[]disks.View{systemDisk(disks.UseApps), dataDisk(disks.UseApps)}}
	h.svc.opts.Folders = &fakeFolders{}
	b := installBody()
	b["filesDisk"] = "DATA1"
	if code, out := installPlaced(t, h, "drift", b); code != http.StatusUnprocessableEntity || !strings.Contains(out["message"].(string), "not in use for files") {
		t.Errorf("install = %d %v", code, out)
	}
	b["filesDisk"] = "NOPE"
	if code, _ := installPlaced(t, h, "drift", b); code != http.StatusUnprocessableEntity {
		t.Errorf("unknown disk = %d", code)
	}
}

func TestAFailedInstallForgetsTheFolderRecords(t *testing.T) {
	app := newFakeApp(t, okAnswer)
	h := newHarness(t, map[string]int{"drift": app.port()})
	ff := &fakeFolders{}
	h.svc.opts.Storage = fakeStorage{[]disks.View{systemDisk(disks.UseApps), dataDisk(disks.UseFiles)}}
	h.svc.opts.Folders = ff
	b := installBody()
	b["folders"] = []string{"/not/a/folder/of/this/file"} // deploy refuses it after the placement was made
	if code, _ := installPlaced(t, h, "drift", b); code != http.StatusUnprocessableEntity {
		t.Fatalf("install = %d", code)
	}
	if len(ff.made) != 0 || len(ff.deleted) != 1 {
		t.Errorf("made %v deleted %v", ff.made, ff.deleted)
	}
	if _, exists := h.dep.State("drift"); exists {
		t.Error("the app record is still there")
	}
}

func TestInstallAnswers409WhenTheFilesDiskGoesMissingAndForgetsItsFolders(t *testing.T) {
	app := newFakeApp(t, okAnswer)
	h := newHarness(t, map[string]int{"drift": app.port()})
	ff := &fakeFolders{}
	h.svc.opts.Storage = fakeStorage{[]disks.View{systemDisk(disks.UseApps), dataDisk(disks.UseFiles)}}
	h.svc.opts.Folders = ff
	h.missing = func(paths []string) []string {
		for _, p := range paths {
			if strings.HasPrefix(p, "/mnt/data1/") {
				return []string{"data1"}
			}
		}
		return nil
	}
	code, out := installPlaced(t, h, "drift", installBody())
	if code != http.StatusConflict || out["message"] != "Disk data1 is not ready. Connect it, then try again." {
		t.Fatalf("install = %d %v", code, out)
	}
	if len(ff.made) != 0 || len(ff.deleted) != 1 {
		t.Errorf("made %v deleted %v", ff.made, ff.deleted)
	}
	if _, exists := h.dep.State("drift"); exists {
		t.Error("the app record is still there")
	}
}
