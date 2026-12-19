// @file 003_jobs.go
// @description Long-running jobs: deploys, updates, apt runs, backups, with their status, progress and log file. Written by internal/jobs; read through Yard's API only.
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
		if _, err := app.FindCollectionByNameOrId("jobs"); err == nil {
			return nil
		}
		jobs := core.NewBaseCollection("jobs")
		jobs.Fields.Add(
			&core.AutodateField{Name: "created", OnCreate: true},
			&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
			// What runs, as a dotted name: "app.deploy", "host.apt_upgrade", "backup.run".
			&core.TextField{Name: "kind", Required: true, Max: 100},
			// What it holds a lock on: "app:<id>", "disk:<serial>", "host:apt"; empty for jobs that lock nothing.
			&core.TextField{Name: "resource", Max: 200},
			&core.SelectField{Name: "status", Required: true, MaxSelect: 1, Values: []string{"queued", "running", "succeeded", "failed", "cancelled"}},
			&core.NumberField{Name: "progress", Min: types.Pointer(0.0), Max: types.Pointer(100.0)},
			// The current step, in words, for the UI.
			&core.TextField{Name: "message", Max: 500},
			&core.TextField{Name: "logPath", Max: 1000},
			// "user:<id>", "system", "schedule:<name>".
			&core.TextField{Name: "actor", Max: 100},
			&core.DateField{Name: "started"},
			&core.DateField{Name: "finished"},
			&core.TextField{Name: "error", Max: 2000},
		)
		jobs.AddIndex("idx_jobs_resource_created", false, "resource, created", "")
		jobs.AddIndex("idx_jobs_status", false, "status", "")
		jobs.AddIndex("idx_jobs_created", false, "created", "")
		// No rules: only the server writes and reads it.
		return app.Save(jobs)
	}, nil)
}
