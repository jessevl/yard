// @file 020_docker_updates.go
// @description The Docker engine update's progress: one record per run, with the last finished step, the apps it stopped and each app's result, so the update resumes after Yard restarts with the engine. Written by internal/hostupdates.
//
// Idempotent: the collection is created only when missing.
package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		if _, err := app.FindCollectionByNameOrId("docker_updates"); err == nil {
			return nil
		}
		col := core.NewBaseCollection("docker_updates")
		col.Fields.Add(
			&core.AutodateField{Name: "created", OnCreate: true},
			&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
			&core.SelectField{Name: "status", Required: true, MaxSelect: 1, Values: []string{"running", "succeeded", "failed"}},
			// The last finished step (planned, apps-stopped, unheld, upgraded, held, engine-up, apps-started, verified); empty before the first.
			&core.TextField{Name: "step", Max: 40},
			// Slugs of the apps that ran when the update began, in start order.
			&core.JSONField{Name: "apps", MaxSize: 1 << 16},
			// [{slug, ok, detail}] after the verify step.
			&core.JSONField{Name: "results", MaxSize: 1 << 16},
			&core.TextField{Name: "fromVersion", Max: 100},
			&core.TextField{Name: "toVersion", Max: 100},
			&core.TextField{Name: "error", Max: 2000},
			// How many times Yard started this run after a restart; a run that keeps failing to finish is stopped, not looped.
			&core.NumberField{Name: "attempts"},
			&core.TextField{Name: "actor", Max: 100},
			&core.DateField{Name: "startedAt"},
			&core.DateField{Name: "finishedAt"},
		)
		return app.Save(col)
	}, nil)
}
