// @file 070_backup_runs_cancelled.go
// @description Lets the backup_runs collection's `status` hold "cancelled": a run a person stopped. Migration 017 only knew running, succeeded, warning, failed and waiting, so a stopped run was saved as failed and sent a failure notice.
// Idempotent: the value is added only when missing; nothing else changes.
package migrations

import (
	"slices"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		col, err := app.FindCollectionByNameOrId("backup_runs")
		if err != nil {
			return nil // 017 did not run on this database
		}
		f, ok := col.Fields.GetByName("status").(*core.SelectField)
		if !ok || slices.Contains(f.Values, "cancelled") {
			return nil
		}
		f.Values = append(f.Values, "cancelled")
		return app.Save(col)
	}, nil)
}
