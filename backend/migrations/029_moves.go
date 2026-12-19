// @file 029_moves.go
// @description Moves: one record per mass data move between disks, planned first, run by rsync in a host systemd unit, verified, and listed afterwards with its report. Written by internal/moves; read through Yard's API only.
//
// Idempotent: the collection is created only when missing. Fields: `kind` (copy-in, folder or app-files), `sources` (host
// paths), `destination` (host path), `sourceDisk` and `destDisk` (serials), `app` and `folder` (what the move is about),
// `options` ({verifyChecksum, lowPriority}), `plan` ({files, bytes, conflicts, free per disk before and after, estimate,
// appStops, expires}), `state`, `phase`, `progress` ({bytes, rate, percent, files, etaSeconds, updatedAt}), `report`,
// `error`, `unit` (the systemd unit's name), `actor`, `started` and `finished`. The migration number follows 027 because
// 028 belongs to another branch (the suite's media stack).
package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		if _, err := app.FindCollectionByNameOrId("moves"); err == nil {
			return nil
		}
		col := core.NewBaseCollection("moves")
		col.Fields.Add(
			&core.AutodateField{Name: "created", OnCreate: true},
			&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
			&core.SelectField{Name: "kind", Required: true, MaxSelect: 1, Values: []string{"copy-in", "folder", "app-files"}},
			&core.JSONField{Name: "sources", MaxSize: 1 << 18},
			&core.TextField{Name: "destination", Max: 1000},
			&core.TextField{Name: "sourceDisk", Max: 200},
			&core.TextField{Name: "destDisk", Max: 200},
			&core.TextField{Name: "app", Max: 100},
			&core.TextField{Name: "folder", Max: 50},
			&core.JSONField{Name: "options", MaxSize: 1 << 12},
			&core.JSONField{Name: "plan", MaxSize: 1 << 16},
			&core.SelectField{Name: "state", Required: true, MaxSelect: 1, Values: []string{"planned", "queued", "running", "paused", "verifying", "switching", "done", "failed", "cancelled"}},
			&core.TextField{Name: "phase", Max: 40},
			&core.JSONField{Name: "progress", MaxSize: 1 << 12},
			&core.JSONField{Name: "report", MaxSize: 1 << 20},
			&core.TextField{Name: "error", Max: 2000},
			&core.TextField{Name: "unit", Max: 100},
			&core.TextField{Name: "actor", Max: 100},
			&core.DateField{Name: "started"},
			&core.DateField{Name: "finished"},
		)
		col.AddIndex("idx_moves_state", false, "state", "")
		// No rules: only the server reads and writes it.
		return app.Save(col)
	}, nil)
}
