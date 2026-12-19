// @file placement_overlap_test.go
// @description The real failure of a first run with a Files disk, against the real folders service: a recorded folder "App data" at apps refuses every apps/<app>/... files folder on that disk, the refusal says what to do, and once migration 066 has forgotten the record the install places the files and writes the mount.
package suite

import (
	"net/http"
	"strings"
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/disks"
	"yard/internal/folders"
	"yard/internal/hostfs"
)

// mountedDisks says every disk it is given is mounted, as the folders service asks its disks service.
type mountedDisks struct{ views []disks.View }

func (m mountedDisks) Views() []disks.View { return m.views }

// realFolders wires the real folders service onto the harness's database with a data disk used for Files, and returns
// it with the disk's record id.
func realFolders(t *testing.T, h *harness) (*folders.Service, disks.View) {
	t.Helper()
	app := h.srv.App
	col, err := app.FindCollectionByNameOrId(disks.Collection)
	if err != nil {
		t.Fatal(err)
	}
	rec := core.NewRecord(col)
	rec.Set("serial", "DATA1")
	rec.Set("name", "data1")
	rec.Set("role", disks.RoleData)
	rec.Set("mount", "/mnt/data1")
	if err := app.Save(rec); err != nil {
		t.Fatal(err)
	}
	data := dataDisk(disks.UseFiles)
	data.ID = rec.Id
	fsys, err := hostfs.New(hostfs.Options{Root: h.root})
	if err != nil {
		t.Fatal(err)
	}
	svc := folders.New(app, folders.Options{FS: fsys, Disks: mountedDisks{[]disks.View{systemDisk(disks.UseApps), data}}})
	h.svc.opts.Storage = fakeStorage{[]disks.View{systemDisk(disks.UseApps), data}}
	h.svc.opts.Folders = svc
	return svc, data
}

func runMigration066(t *testing.T, app core.App) {
	t.Helper()
	ran := false
	for _, mg := range core.AppMigrations.Items() {
		if strings.HasPrefix(mg.File, "066_forget_app_data_folder") {
			ran = true
			if err := mg.Up(app); err != nil {
				t.Fatal(err)
			}
		}
	}
	if !ran {
		t.Fatal("migration 066 is not registered")
	}
}

func TestAWizardAppDataFolderBlocksFilesOnThatDiskUntilItIsForgotten(t *testing.T) {
	app := newFakeApp(t, okAnswer)
	h := newHarness(t, map[string]int{"drift": app.port()})
	svc, data := realFolders(t, h)
	// A folder record "App data" at path "apps", as some installs have on the Files disk.
	if _, err := svc.Create("jelle", folders.Input{Name: "App data", Disk: data.ID, Path: "apps"}); err != nil {
		t.Fatal(err)
	}

	// (a) The install is refused, and the answer says what to do.
	code, out := installPlaced(t, h, "drift", installBody())
	if code != http.StatusUnprocessableEntity {
		t.Fatalf("install = %d %v", code, out)
	}
	want := `Yard could not make the files folder of Drift on data1: the folder "App data" already covers that place. Remove that folder in Storage first (its files stay on the disk), then install again.`
	if msg, _ := out["message"].(string); msg != want {
		t.Errorf("refusal = %q\nwant      %q", out["message"], want)
	}
	if len(h.upsBy["drift"]) != 0 {
		t.Error("drift was started although its files folder could not be made")
	}

	// (b) The migration forgets the record; the same install now places the files.
	runMigration066(t, h.srv.App)
	if left, _ := svc.List(t.Context()); len(left) != 0 {
		t.Fatalf("folders after the migration: %+v", left)
	}
	code, out = installPlaced(t, h, "drift", installBody())
	if code != http.StatusAccepted {
		t.Fatalf("install after the migration = %d %v", code, out)
	}
	list, _ := svc.List(t.Context())
	if len(list) != 1 || list[0].Path != "apps/drift/storage" || list[0].Name == "App data" {
		t.Errorf("folders = %+v", list)
	}
	ups := h.upsBy["drift"]
	if len(ups) == 0 {
		t.Fatal("drift was never started")
	}
	if !strings.Contains(ups[0].Compose, "source: /mnt/data1/apps/drift/storage\n") {
		t.Errorf("compose lacks the files mount:\n%s", ups[0].Compose)
	}
}
