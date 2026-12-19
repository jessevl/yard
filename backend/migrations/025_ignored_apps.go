// @file 025_ignored_apps.go
// @description The ignored_apps collection: the unmanaged apps (compose projects or standalone containers Yard did not start) the person chose to leave alone, by the slug the apps list gives them. Written by internal/apps; the list only marks them, Docker stays the truth for what runs.
//
// Idempotent: returns early when the collection exists.
package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		if _, err := app.FindCollectionByNameOrId("ignored_apps"); err == nil {
			return nil
		}
		col := core.NewBaseCollection("ignored_apps")
		col.Fields.Add(
			&core.AutodateField{Name: "created", OnCreate: true},
			&core.TextField{Name: "slug", Required: true, Max: 200},
			// Who chose to ignore it, as the audit log names them.
			&core.TextField{Name: "actor", Max: 200},
		)
		col.AddIndex("idx_ignored_apps_slug", true, "slug", "")
		// No rules: only the server reads and writes it.
		return app.Save(col)
	}, nil)
}
