// @file 002_audit.go
// @description The audit log: who did what, when, from where. Written by internal/audit; readable through Yard's API only.
//
// Idempotent: returns early when the collection exists.
package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		if _, err := app.FindCollectionByNameOrId("audit"); err == nil {
			return nil
		}
		audit := core.NewBaseCollection("audit")
		audit.Fields.Add(
			&core.AutodateField{Name: "created", OnCreate: true},
			// "user:<id>", "setup", "system", "job:<id>".
			&core.TextField{Name: "actor", Required: true, Max: 100},
			// What happened, as a dotted name: "auth.login", "auth.login_failed", "setup.admin_created", "host.run".
			&core.TextField{Name: "action", Required: true, Max: 100},
			&core.TextField{Name: "target", Max: 500},
			&core.TextField{Name: "ip", Max: 64},
			&core.JSONField{Name: "detail", MaxSize: 20000},
		)
		audit.AddIndex("idx_audit_created", false, "created", "")
		// No rules: only the server writes and reads it.
		return app.Save(audit)
	}, nil)
}
