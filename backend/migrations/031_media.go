// @file 031_media.go
// @description The media stack's records: `media_apps` holds one row per media app Yard set up (the user name Yard made, the app's API key sealed with internal/secrets, and whether its first configuration ran), `media_links` one row per link between two apps (who hosts the entry, whether Yard ever made it, the last check). Written by internal/media; read through Yard's API only, with the key masked.
//
// Idempotent: each collection is created only when missing. 030 belongs to another branch.
package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		if _, err := app.FindCollectionByNameOrId("media_apps"); err != nil {
			col := core.NewBaseCollection("media_apps")
			col.Fields.Add(
				&core.AutodateField{Name: "created", OnCreate: true},
				&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
				&core.TextField{Name: "app", Required: true, Max: 40},
				&core.TextField{Name: "user", Max: 80},
				&core.TextField{Name: "apiKey", Max: 2000},
				&core.BoolField{Name: "configured"},
			)
			col.AddIndex("idx_media_apps_app", true, "app", "")
			if err := app.Save(col); err != nil {
				return err
			}
		}
		if _, err := app.FindCollectionByNameOrId("media_links"); err != nil {
			col := core.NewBaseCollection("media_links")
			col.Fields.Add(
				&core.AutodateField{Name: "created", OnCreate: true},
				&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
				&core.TextField{Name: "host", Required: true, Max: 40},
				&core.TextField{Name: "other", Required: true, Max: 40},
				&core.BoolField{Name: "made"},
				&core.SelectField{Name: "state", MaxSelect: 1, Values: []string{"connected", "not-connected", "waiting", "removed"}},
				&core.TextField{Name: "error", Max: 1000},
				&core.DateField{Name: "checkedAt"},
			)
			col.AddIndex("idx_media_links_pair", true, "host, other", "")
			return app.Save(col)
		}
		return nil
	}, nil)
}
