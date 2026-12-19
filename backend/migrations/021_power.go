// @file 021_power.go
// @description Adds the power settings to Yard's settings record: a JSON field holding the scheduled restart and the list of apps stopped for a restart that must be started again after boot. Written and read by internal/power only.
//
// Idempotent. The field starts empty, which means "no scheduled restart, nothing pending".
package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		col, err := app.FindCollectionByNameOrId("settings")
		if err != nil {
			return err
		}
		if col.Fields.GetByName("power") != nil {
			return nil
		}
		// {"schedule": {"enabled", "time": "04:00", "days": [0..6], "lastRun": "2026-10-30"},
		//  "pending": {"at": RFC 3339, "reason", "containers": [{"id", "name"}...]}}
		col.Fields.Add(&core.JSONField{Name: "power", MaxSize: 100_000})
		return app.Save(col)
	}, nil)
}
