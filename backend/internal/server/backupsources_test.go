// @file backupsources_test.go
// @description Tests for the adapters between Storage and backups: which disks count as backup disks and when they have a mount, folders as host paths, and the disk-ready hook.
package server

import (
	"context"
	"testing"

	"yard/internal/disks"
	"yard/internal/folders"
)

type viewsOf []disks.View

func (v viewsOf) Views() []disks.View { return v }

func TestBackupDisksAreByRoleAndMountedOnlyWhenUsable(t *testing.T) {
	u := &disks.Usage{Used: 1000, Size: 4000}
	got, err := backupDisks{viewsOf{
		{Serial: "DATA", Role: disks.RoleData, Attached: true, Mounted: true, Mount: "/mnt/data"},
		{Serial: "USB1", Name: "usb1", Role: disks.RoleBackup, Attached: true, Mounted: true, Mount: "/mnt/usb1", Usage: u},
		{Serial: "USB2", Name: "usb2", Role: disks.RoleBackup, Attached: true, Mounted: true, Mount: "/mnt/usb2", Ejected: true},
		{Serial: "USB3", Name: "usb3", Role: disks.RoleBackup, Mount: "/mnt/usb3"},
	}}.BackupDisks(context.Background())
	if err != nil || len(got) != 3 {
		t.Fatalf("%+v %v", got, err)
	}
	if got[0].Serial != "USB1" || got[0].Mount != "/mnt/usb1" || got[0].FreeBytes != 3000 || got[0].SizeBytes != 4000 {
		t.Errorf("connected disk: %+v", got[0])
	}
	if got[1].Mount != "" || got[2].Mount != "" {
		t.Errorf("an ejected or unplugged disk must have no mount: %+v %+v", got[1], got[2])
	}
}

type foldersOf []folders.View

func (f foldersOf) List(context.Context) ([]folders.View, error) { return f, nil }

func TestBackupFoldersAreHostPaths(t *testing.T) {
	got, err := backupFolders{foldersOf{
		{ID: "a", Name: "Photos", Abs: "/mnt/data/photos", Available: true},
		{ID: "b", Name: "Gone"},
	}}.Folders(context.Background())
	if err != nil || len(got) != 1 || got[0].ID != "a" || got[0].Path != "/mnt/data/photos" || !got[0].Available {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestDiskReadyFiresTheSchedulerOnceItIsSet(t *testing.T) {
	var r diskReady
	r.fire("x") // before wiring: nothing happens
	n := 0
	r.set(func() { n++ })
	r.fire("x")
	if n != 1 {
		t.Errorf("fired %d times", n)
	}
}
