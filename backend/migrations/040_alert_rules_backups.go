// @file 040_alert_rules_backups.go
// @description The alert rules "backup_failed" (a run failed) and "backup_missed" (a scheduled run did not start), both on by default. Read by internal/alerts.
//
// Idempotent: a row is added only when its key is missing, so a person's edit survives later runs. Neither has
// thresholds. A failed run opens at once; a missed run opens after a grace period of six hours past its scheduled moment.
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
		for key, grace := range map[string]int{"backup_failed": 0, "backup_missed": 6 * 3600} {
			if _, err := app.FindFirstRecordByData(rules, "key", key); err == nil {
				continue
			}
			rec := core.NewRecord(rules)
			rec.Set("key", key)
			rec.Set("enabled", true)
			rec.Set("thresholds", map[string]any{})
			rec.Set("forSeconds", grace)
			if err := app.Save(rec); err != nil {
				return err
			}
		}
		return nil
	}, nil)
}
