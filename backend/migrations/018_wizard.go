// @file 018_wizard.go
// @description Adds the first-run wizard's progress to Yard's settings record: a JSON field with the state of each step and whether the wizard is finished. Written and read by internal/firstrun only.
//
// Idempotent. On a box that already has an admin (an upgrade from before the wizard) the wizard is marked finished, so people who
// set Yard up before the wizard existed are not shown it; a fresh box has no admin yet, so its wizard starts open.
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
		if col.Fields.GetByName("wizard") != nil {
			return nil
		}
		// {"finished": bool, "steps": {"name": "done" | "skipped", ...}}
		col.Fields.Add(&core.JSONField{Name: "wizard", MaxSize: 10_000})
		if err := app.Save(col); err != nil {
			return err
		}
		return finishWizardOnSetUpBox(app)
	}, nil)
}

// finishWizardOnSetUpBox marks the wizard finished when an account already exists.
func finishWizardOnSetUpBox(app core.App) error {
	rec, err := app.FindFirstRecordByFilter("settings", "id != ''")
	if err != nil {
		return nil // no record yet: 007 seeds it
	}
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		return nil
	}
	if n, err := app.CountRecords(users); err != nil || n == 0 {
		return err
	}
	rec.Set("wizard", map[string]any{"finished": true, "steps": map[string]string{}})
	return app.Save(rec)
}
