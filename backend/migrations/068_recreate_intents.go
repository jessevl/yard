// @file 068_recreate_intents.go
// @description The note Yard writes before it recreates an app's containers and strikes out when the operation ends. A note still there at start-up means Yard was stopped in the middle of it. Written by internal/recreate; read through no API.
//
// Idempotent: returns early when the collection exists.
package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		if _, err := app.FindCollectionByNameOrId("recreate_intents"); err == nil {
			return nil
		}
		c := core.NewBaseCollection("recreate_intents")
		c.Fields.Add(
			&core.AutodateField{Name: "created", OnCreate: true},
			&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
			&core.TextField{Name: "slug", Required: true, Max: 100},
			// The compose project, the app's directory and the -f files the operation used.
			&core.TextField{Name: "project", Required: true, Max: 200},
			&core.TextField{Name: "dir", Max: 1000},
			&core.JSONField{Name: "files", MaxSize: 20000},
			// "update", "rollback", "settings", "install" or "recreate".
			&core.TextField{Name: "op", Required: true, Max: 40},
			// Whether the app had running containers before the operation began: a stopped app stays stopped.
			&core.BoolField{Name: "wasRunning"},
			&core.TextField{Name: "actor", Max: 100},
			// What the operation itself keeps for going back (an update: the images it started from).
			&core.JSONField{Name: "before", MaxSize: 200000},
			&core.DateField{Name: "started"},
		)
		c.AddIndex("idx_recreate_intents_slug", true, "slug", "")
		// No rules: only the server writes and reads it.
		return app.Save(c)
	}, nil)
}
