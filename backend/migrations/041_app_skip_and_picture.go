// @file 041_app_skip_and_picture.go
// @description Three small fields on the apps collection. skippedUpdate keeps, per service, the image digest the person chose to skip ("Skip this version"), so the update check stops offering it until a newer one appears. iconGlyph and iconHue are the picture the person chose for the app in its Settings: a Lucide icon name and one of Drift's named hues. Both empty keeps the tinted monogram.
//
// Idempotent: each field is added only when it is missing.
package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		apps, err := app.FindCollectionByNameOrId("apps")
		if err != nil {
			return err
		}
		changed := false
		add := func(f core.Field) {
			if apps.Fields.GetByName(f.GetName()) == nil {
				apps.Fields.Add(f)
				changed = true
			}
		}
		add(&core.JSONField{Name: "skippedUpdate", MaxSize: 10_000})
		add(&core.TextField{Name: "iconGlyph", Max: 60, Pattern: `^[A-Z][A-Za-z0-9]*$`})
		add(&core.TextField{Name: "iconHue", Max: 20})
		if !changed {
			return nil
		}
		return app.Save(apps)
	}, nil)
}
