// @file 016_shares.go
// @description Shares and who may open them: `shares` (name, folder, guests, recycle bin, browseable, Time Machine) and `share_access` (one row per person and share, read or write). Written by internal/shares; read through Yard's API only.
//
// Idempotent: each collection is created only when missing. `folder` is a relation to `folders` when that collection
// exists (migration 014) and a plain text field holding the folder id when it does not. internal/shares reads both the
// same way (the id as a string).
package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/types"

	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// Access levels of share_access.
const (
	AccessRead  = "read"
	AccessWrite = "write"
)

func init() {
	m.Register(func(app core.App) error {
		shares, err := app.FindCollectionByNameOrId("shares")
		if err != nil {
			shares = core.NewBaseCollection("shares")
			shares.Fields.Add(
				&core.AutodateField{Name: "created", OnCreate: true},
				&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
				// The name people see: \host\Name. SMB share names are case-insensitive; internal/shares enforces that.
				&core.TextField{Name: "name", Required: true, Min: 1, Max: 80},
			)
			if folders, ferr := app.FindCollectionByNameOrId("folders"); ferr == nil {
				// A folder in use cannot be deleted from under its share (no cascade).
				shares.Fields.Add(&core.RelationField{Name: "folder", Required: true, MaxSelect: 1, CollectionId: folders.Id})
			} else {
				shares.Fields.Add(&core.TextField{Name: "folder", Required: true, Max: 100})
			}
			shares.Fields.Add(
				// Guests (no password) may read; off by default.
				&core.BoolField{Name: "guests"},
				// Deleted files wait this many days in the share's recycle bin; 0 means no recycle bin.
				&core.NumberField{Name: "recycleDays", OnlyInt: true, Min: types.Pointer(float64(0)), Max: types.Pointer(float64(3650))},
				// Visible in the network browser.
				&core.BoolField{Name: "browseable"},
				// Offered to Macs as a Time Machine destination; tmQuotaGB is its size limit in GB, 0 for none.
				&core.BoolField{Name: "timeMachine"},
				&core.NumberField{Name: "tmQuotaGB", OnlyInt: true, Min: types.Pointer(float64(0)), Max: types.Pointer(float64(1_000_000))},
			)
			shares.AddIndex("idx_shares_name", true, "name", "")
			// No rules: only the server reads and writes it.
			if err := app.Save(shares); err != nil {
				return err
			}
		}

		if _, err := app.FindCollectionByNameOrId("share_access"); err == nil {
			return nil
		}
		users, err := app.FindCollectionByNameOrId("users")
		if err != nil {
			return err
		}
		access := core.NewBaseCollection("share_access")
		access.Fields.Add(
			&core.AutodateField{Name: "created", OnCreate: true},
			&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
			// Removing a share or a person removes the access with it.
			&core.RelationField{Name: "share", Required: true, MaxSelect: 1, CollectionId: shares.Id, CascadeDelete: true},
			&core.RelationField{Name: "user", Required: true, MaxSelect: 1, CollectionId: users.Id, CascadeDelete: true},
			&core.SelectField{Name: "level", Required: true, MaxSelect: 1, Values: []string{AccessRead, AccessWrite}},
		)
		access.AddIndex("idx_share_access_pair", true, "share, user", "")
		return app.Save(access)
	}, nil)
}
