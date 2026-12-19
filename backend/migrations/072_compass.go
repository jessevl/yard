// @file 072_compass.go
// @description Compass's settings on the settings record: compassOn (off until the owner switches it on),
// compassAdmin (Compass's admin token, sealed), compassAppsOff (the suite apps switched off), compassTag (the release
// Yard last updated it to), compassLatest and compassCheckedAt (the daily update check), compassError (why the last
// start failed, in plain words; Yard does not start Compass by itself while it is set). Read and written by
// internal/compass.
//
// Idempotent: each field is added only when missing.
package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		return addFields(app, "settings",
			&core.BoolField{Name: "compassOn"},
			&core.TextField{Name: "compassAdmin", Hidden: true},
			&core.JSONField{Name: "compassAppsOff", MaxSize: 4096},
			&core.TextField{Name: "compassTag"},
			&core.TextField{Name: "compassLatest"},
			&core.DateField{Name: "compassCheckedAt"},
			&core.TextField{Name: "compassError"},
		)
	}, nil)
}
