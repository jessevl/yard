// @file 005_events.go
// @description The activity feed: what happened on the box, newest first, for Overview's Activity card. Written by internal/activity; read through Yard's API only.
//
// Idempotent: returns early when the collection exists.
package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/types"
)

func init() {
	m.Register(func(app core.App) error {
		if _, err := app.FindCollectionByNameOrId("events"); err == nil {
			return nil
		}
		events := core.NewBaseCollection("events")
		events.Fields.Add(
			&core.AutodateField{Name: "created", OnCreate: true},
			// When a repeat last merged into the entry.
			&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
			// What happened, as a dotted name: "container.restart", "app.update_available", "backup.finished".
			&core.TextField{Name: "kind", Required: true, Max: 100},
			&core.SelectField{Name: "level", Required: true, MaxSelect: 1, Values: []string{"info", "watch", "failed"}},
			// One line, as the feed shows it: "paperless-webserver restarted: out of memory (exit 137)".
			&core.TextField{Name: "title", Required: true, Max: 300},
			&core.TextField{Name: "detail", Max: 2000},
			// Where the entry leads in the UI: "/apps/paperless".
			&core.TextField{Name: "link", Max: 300},
			// "user:<id>", "system", "schedule:<name>".
			&core.TextField{Name: "actor", Max: 100},
			// How many times it happened: repeats with the same key within five minutes merge into one entry.
			&core.NumberField{Name: "count", OnlyInt: true, Min: types.Pointer(1.0)},
			// What makes two events repeats of each other ("container.restart:<container id>"); empty never merges.
			&core.TextField{Name: "key", Max: 200},
		)
		events.AddIndex("idx_events_created", false, "created", "")
		events.AddIndex("idx_events_key_created", false, "key, created", "")
		// No rules: only the server writes and reads it.
		return app.Save(events)
	}, nil)
}
