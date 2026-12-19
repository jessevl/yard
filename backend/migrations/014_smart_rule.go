// @file 014_smart_rule.go
// @description Seeds the built-in alert rule "smart_health": a disk whose SMART counts rose, or that reports it is failing, opens a Watch or Failed alert. Written by internal/alerts.
//
// Idempotent: the rule is seeded only when its key is missing, so a person's edits survive later runs.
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
		if _, err := app.FindFirstRecordByData(rules, "key", "smart_health"); err == nil {
			return nil
		}
		rec := core.NewRecord(rules)
		rec.Set("key", "smart_health")
		rec.Set("enabled", true)
		rec.Set("thresholds", map[string]any{})
		rec.Set("forSeconds", 0)
		return app.Save(rec)
	}, nil)
}
