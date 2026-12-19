// @file 014_disks_folders.go
// @description Disks and folders: the disks Yard knows by serial number with their role and mount, and the named folders that apps, shares and backups point at. Written by internal/disks and internal/folders; read through Yard's API only.
//
// Idempotent: each collection is created only when missing. Fields that need a word:
// `name` (the /mnt/<name> label), `uuid` (what fstab names the filesystem by), `schedule` (SMART self-test times),
// `size`, `lastUsed`, `managed` (Yard writes its fstab line), `lastSeen` and `ejected` (a USB disk the person ejected must not be
// mounted again while it stays plugged in).
package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		disks, err := app.FindCollectionByNameOrId("disks")
		if err != nil {
			disks = core.NewBaseCollection("disks")
			disks.Fields.Add(
				&core.AutodateField{Name: "created", OnCreate: true},
				&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
				// The label the person gave: "data1". The disk is mounted at /mnt/<name>. Empty for a disk the person chose to ignore.
				&core.TextField{Name: "name", Max: 40},
				// Serial number, or a model-and-size stand-in for a disk that reports none. Unique: it is how a disk is recognised.
				&core.TextField{Name: "serial", Required: true, Max: 200},
				&core.TextField{Name: "model", Max: 200},
				&core.SelectField{Name: "role", Required: true, MaxSelect: 1, Values: []string{"data", "system", "backup", "ignored"}},
				// Where it is mounted ("/mnt/data1", "/" for the system disk).
				&core.TextField{Name: "mount", Max: 300},
				&core.TextField{Name: "fs", Max: 40},
				// The filesystem UUID, which the fstab line names the disk by.
				&core.TextField{Name: "uuid", Max: 100},
				&core.NumberField{Name: "size", OnlyInt: true},
				// Used bytes when the disk was last mounted, for a USB disk that is not attached ("2.6 of 5 TB at last use").
				&core.NumberField{Name: "lastUsed", OnlyInt: true},
				// Yard owns this disk's fstab line. False for a filesystem adopted where it already was mounted.
				&core.BoolField{Name: "managed"},
				// The first SMART reading and a daily trend of the watched counts.
				&core.JSONField{Name: "smartBaseline", MaxSize: 100_000},
				// Self-test times and when each last ran.
				&core.JSONField{Name: "schedule", MaxSize: 5_000},
				&core.DateField{Name: "lastSeen"},
				&core.BoolField{Name: "ejected"},
			)
			disks.AddIndex("idx_disks_serial", true, "serial", "")
			disks.AddIndex("idx_disks_name", true, "name", "name != ''")
			// No rules: only the server reads and writes it.
			if err := app.Save(disks); err != nil {
				return err
			}
		}
		if _, err := app.FindCollectionByNameOrId("folders"); err == nil {
			return nil
		}
		folders := core.NewBaseCollection("folders")
		folders.Fields.Add(
			&core.AutodateField{Name: "created", OnCreate: true},
			&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
			&core.TextField{Name: "name", Required: true, Max: 80},
			// Shares and backups point at folders by this relation. A disk with folders cannot be deleted from Yard's records.
			&core.RelationField{Name: "disk", Required: true, MaxSelect: 1, CollectionId: disks.Id},
			// The folder's place on its disk, relative to the disk's mount: "Media", "photos/2024". Never starts with a slash or climbs.
			&core.TextField{Name: "path", Required: true, Max: 500},
		)
		folders.AddIndex("idx_folders_name", true, "name", "")
		folders.AddIndex("idx_folders_place", true, "disk, path", "")
		return app.Save(folders)
	}, nil)
}
