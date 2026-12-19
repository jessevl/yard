// @file 028_alert_rule_app_waiting.go
// @description The alert rule "app_waiting" (an app waits for a disk), so it can be switched off and shows in the alert settings list. Read by internal/alerts.
//
// Idempotent: the row is added only when its key is missing, so a person's edit survives later runs. It has no
// thresholds, and it opens at once, so its duration is 0.
package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		rules, err := app.FindCollectionByNameOrId("alert_rules")
		if err != nil {
			return err
		}
		if _, err := app.FindFirstRecordByData(rules, "key", "app_waiting"); err == nil {
			return nil
		}
		rec := core.NewRecord(rules)
		rec.Set("key", "app_waiting")
		rec.Set("enabled", true)
		rec.Set("thresholds", map[string]any{})
		rec.Set("forSeconds", 0)
		return app.Save(rec)
	}, nil)
}
