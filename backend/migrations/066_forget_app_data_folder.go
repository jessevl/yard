// @file 066_forget_app_data_folder.go
// @description Forgets the folder record named "App data" at path "apps" that a first-run wizard could make. It sits on the Files disk and, because a folder may not contain another, refuses every apps/<app>/... files folder Yard makes there.
//
// Deletes the record only: no directory and no file on any disk is touched. A record a share or a backup still points at
// is kept (the same test as folders.Service.UsedBy: the `folder` field of `shares`, and the folder ids in a backup's
// `sources`; a backup reads such a folder through its record, so forgetting the record would silently drop the folder
// from the backup), and so is any record with another name or another path. Idempotent: a second run finds nothing.
package migrations

import (
	"slices"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		col, err := app.FindCollectionByNameOrId("folders")
		if err != nil {
			return nil // no folders yet: nothing to forget
		}
		recs, err := app.FindAllRecords(col, dbx.HashExp{"name": "App data", "path": "apps"})
		if err != nil {
			return err
		}
		for _, rec := range recs {
			if folderInUse(app, rec.Id) {
				continue
			}
			if err := app.Delete(rec); err != nil {
				return err
			}
		}
		return nil
	}, nil)
}

// folderInUse is true when a share or a backup job points at the folder. Either collection may not exist yet.
func folderInUse(app core.App, id string) bool {
	if col, err := app.FindCollectionByNameOrId("shares"); err == nil && col.Fields.GetByName("folder") != nil {
		if users, _ := app.FindAllRecords(col, dbx.HashExp{"folder": id}); len(users) > 0 {
			return true
		}
	}
	col, err := app.FindCollectionByNameOrId("backup_jobs")
	if err != nil || col.Fields.GetByName("sources") == nil {
		return false
	}
	jobs, err := app.FindAllRecords(col)
	if err != nil {
		return true // cannot tell: keep the record
	}
	for _, j := range jobs {
		var src struct {
			FolderIDs []string `json:"folderIds"`
		}
		if err := j.UnmarshalJSONField("sources", &src); err != nil {
			return true // cannot tell: keep the record
		}
		if slices.Contains(src.FolderIDs, id) {
			return true
		}
	}
	return false
}
