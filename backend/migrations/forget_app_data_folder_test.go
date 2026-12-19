// @file forget_app_data_folder_test.go
// @description Migration test for 066: the first-run "App data" folder record (name "App data", path "apps") is deleted, unless a share or a backup points at it; look-alikes stay; a second run and a box without shares or backups work.
package migrations_test

import (
	"strings"
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/testutil"
)

func run066(t *testing.T, app core.App) {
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

func saveFolder(t *testing.T, app core.App, disk, name, path string) *core.Record {
	t.Helper()
	col, err := app.FindCollectionByNameOrId("folders")
	if err != nil {
		t.Fatal(err)
	}
	r := core.NewRecord(col)
	r.Set("name", name)
	r.Set("disk", disk)
	r.Set("path", path)
	if err := app.Save(r); err != nil {
		t.Fatal(err)
	}
	return r
}

func saveDisk(t *testing.T, app core.App, serial string) string {
	t.Helper()
	col, err := app.FindCollectionByNameOrId("disks")
	if err != nil {
		t.Fatal(err)
	}
	r := core.NewRecord(col)
	r.Set("serial", serial)
	r.Set("role", "data")
	r.Set("mount", "/mnt/data1")
	if err := app.Save(r); err != nil {
		t.Fatal(err)
	}
	return r.Id
}

func exists(app core.App, id string) bool {
	_, err := app.FindRecordById("folders", id)
	return err == nil
}

func TestForgetAppDataFolder(t *testing.T) {
	app := testutil.NewApp(t)
	disk := saveDisk(t, app, "S1")
	wizard := saveFolder(t, app, disk, "App data", "apps")
	// Names are unique, so the folder at another path is made after the wizard's is gone.
	disk2 := saveDisk(t, app, "S2")
	otherName := saveFolder(t, app, disk2, "Stuff", "apps") // another name at apps
	otherCase := saveFolder(t, app, disk, "app data", "srv/x")
	run066(t, app)
	otherPath := saveFolder(t, app, disk, "App data", "srv/app-data")
	if exists(app, wizard.Id) {
		t.Error("the wizard's App data folder record was not deleted")
	}
	run066(t, app)
	if !exists(app, otherPath.Id) || !exists(app, otherName.Id) || !exists(app, otherCase.Id) {
		t.Error("a look-alike folder was deleted")
	}
	run066(t, app) // twice: nothing left to do, no error
	if !exists(app, otherPath.Id) || !exists(app, otherName.Id) || !exists(app, otherCase.Id) {
		t.Error("a look-alike folder was deleted on the second run")
	}
}

func TestForgetAppDataFolderKeepsOneAShareUses(t *testing.T) {
	app := testutil.NewApp(t)
	disk := saveDisk(t, app, "S1")
	wizard := saveFolder(t, app, disk, "App data", "apps")
	shares, err := app.FindCollectionByNameOrId("shares")
	if err != nil {
		t.Fatal(err)
	}
	s := core.NewRecord(shares)
	s.Set("name", "Family")
	s.Set("folder", wizard.Id)
	if err := app.Save(s); err != nil {
		t.Fatal(err)
	}
	run066(t, app)
	if !exists(app, wizard.Id) {
		t.Error("a folder a share uses was deleted")
	}
}

func TestForgetAppDataFolderKeepsOneABackupUses(t *testing.T) {
	app := testutil.NewApp(t)
	disk := saveDisk(t, app, "S1")
	wizard := saveFolder(t, app, disk, "App data", "apps")
	// A backup holds a known folder as its record's id (sources.folderIds) and reads the path through the record.
	jobs, err := app.FindCollectionByNameOrId("backup_jobs")
	if err != nil {
		t.Fatal(err)
	}
	j := core.NewRecord(jobs)
	j.Set("name", "Nightly")
	j.Set("sources", map[string]any{"apps": []any{}, "folders": []string{}, "folderIds": []string{wizard.Id}})
	if err := app.Save(j); err != nil {
		t.Fatal(err)
	}
	run066(t, app)
	if !exists(app, wizard.Id) {
		t.Error("a folder a backup uses was deleted")
	}
}

func TestForgetAppDataFolderIgnoresABackupOfOtherFolders(t *testing.T) {
	app := testutil.NewApp(t)
	disk := saveDisk(t, app, "S1")
	wizard := saveFolder(t, app, disk, "App data", "apps")
	media := saveFolder(t, app, disk, "Media", "Media")
	jobs, err := app.FindCollectionByNameOrId("backup_jobs")
	if err != nil {
		t.Fatal(err)
	}
	j := core.NewRecord(jobs)
	j.Set("name", "Nightly")
	j.Set("sources", map[string]any{"apps": []any{}, "folders": []string{"/srv/other"}, "folderIds": []string{media.Id}})
	if err := app.Save(j); err != nil {
		t.Fatal(err)
	}
	run066(t, app)
	if exists(app, wizard.Id) {
		t.Error("the folder stayed although the backup is of another folder")
	}
	if !exists(app, media.Id) {
		t.Error("another folder was deleted")
	}
}

func TestForgetAppDataFolderWithoutSharesOrBackups(t *testing.T) {
	app := testutil.NewApp(t)
	disk := saveDisk(t, app, "S1")
	wizard := saveFolder(t, app, disk, "App data", "apps")
	for _, name := range []string{"share_access", "shares", "backup_jobs"} {
		if col, err := app.FindCollectionByNameOrId(name); err == nil {
			if err := app.Delete(col); err != nil {
				t.Fatalf("delete %s: %v", name, err)
			}
		}
	}
	run066(t, app)
	if exists(app, wizard.Id) {
		t.Error("the folder stayed on a box without shares or backups")
	}
}
