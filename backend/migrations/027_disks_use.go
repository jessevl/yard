// @file 027_disks_use.go
// @description Adds `use` to disks: what a system or data disk is for, "apps" (databases and app state),
// "files" (media, downloads, documents) or both. It sits beside `role`, which keeps saying what kind of disk this is.
// Every existing system or data disk becomes ["apps","files"], so nothing changes until a person decides.
//
// Idempotent: the field is added only when missing, and the backfill touches only records whose `use` is still empty.
package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		col, err := app.FindCollectionByNameOrId("disks")
		if err != nil {
			return err
		}
		if col.Fields.GetByName("use") == nil {
			col.Fields.Add(&core.SelectField{Name: "use", MaxSelect: 2, Values: []string{"apps", "files"}})
			if err := app.Save(col); err != nil {
				return err
			}
		}
		recs, err := app.FindAllRecords("disks")
		if err != nil {
			return err
		}
		for _, r := range recs {
			role := r.GetString("role")
			if (role != "system" && role != "data") || len(r.GetStringSlice("use")) > 0 {
				continue
			}
			r.Set("use", []string{"apps", "files"})
			if err := app.Save(r); err != nil {
				return err
			}
		}
		return nil
	}, nil)
}
