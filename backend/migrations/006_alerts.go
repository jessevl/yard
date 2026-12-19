// @file 006_alerts.go
// @description Alert rules and alerts: the built-in rules with editable thresholds, seeded here, and the alerts they open and resolve. Written by internal/alerts; read through Yard's API only.
//
// Idempotent: each collection is created only when missing, and a rule is seeded only when its key is missing, so a
// person's edits survive later runs.
package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/types"
)

// builtinRules are the first rules. internal/alerts reads the same keys and threshold names.
var builtinRules = []struct {
	key        string
	thresholds map[string]any
	forSeconds int
}{
	// A container unhealthy, or restarting, for 2 minutes: failed.
	{"container_unhealthy", map[string]any{}, 120},
	// A filesystem over 80% full: watch; over 90%: failed.
	{"disk_usage", map[string]any{"watchPercent": 80, "failedPercent": 90}, 0},
	// Memory pressure: PSI "some" avg10 over 20% for 5 minutes, or less than 5% available: watch.
	{"memory_pressure", map[string]any{"psiSomePercent": 20, "availablePercent": 5}, 300},
}

func init() {
	m.Register(func(app core.App) error {
		rules, err := app.FindCollectionByNameOrId("alert_rules")
		if err != nil {
			rules = core.NewBaseCollection("alert_rules")
			rules.Fields.Add(
				&core.AutodateField{Name: "created", OnCreate: true},
				&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
				// The built-in rule this record configures: container_unhealthy, disk_usage, memory_pressure.
				&core.TextField{Name: "key", Required: true, Max: 100},
				&core.BoolField{Name: "enabled"},
				// Rule-specific numbers, such as {"watchPercent": 80, "failedPercent": 90}.
				&core.JSONField{Name: "thresholds", MaxSize: 10_000},
				// How long the condition must hold before the alert opens; 0 opens at once.
				&core.NumberField{Name: "forSeconds", OnlyInt: true, Min: types.Pointer(0.0), Max: types.Pointer(86400.0)},
			)
			rules.AddIndex("idx_alert_rules_key", true, "key", "")
			// No rules: only the server reads and writes it.
			if err := app.Save(rules); err != nil {
				return err
			}
		}
		for _, r := range builtinRules {
			if _, err := app.FindFirstRecordByData(rules, "key", r.key); err == nil {
				continue
			}
			rec := core.NewRecord(rules)
			rec.Set("key", r.key)
			rec.Set("enabled", true)
			rec.Set("thresholds", r.thresholds)
			rec.Set("forSeconds", r.forSeconds)
			if err := app.Save(rec); err != nil {
				return err
			}
		}

		if _, err := app.FindCollectionByNameOrId("alerts"); err == nil {
			return nil
		}
		alerts := core.NewBaseCollection("alerts")
		alerts.Fields.Add(
			&core.AutodateField{Name: "created", OnCreate: true},
			&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
			// The rule key that opened it.
			&core.TextField{Name: "rule", Required: true, Max: 100},
			// What it is about, for deduplication: "container:paperless-webserver-1", "disk:/srv/data", "memory".
			&core.TextField{Name: "key", Required: true, Max: 300},
			&core.SelectField{Name: "level", Required: true, MaxSelect: 1, Values: []string{"watch", "failed"}},
			&core.TextField{Name: "title", Required: true, Max: 300},
			&core.TextField{Name: "detail", Max: 2000},
			// The screen that fixes it: "/apps/paperless", "/storage", "/resources".
			&core.TextField{Name: "link", Max: 500},
			&core.DateField{Name: "opened", Required: true},
			&core.DateField{Name: "resolved"},
			// When the first channel delivered the opening notification.
			&core.DateField{Name: "notified"},
			&core.DateField{Name: "acked"},
			// "user:<id>" of whoever acknowledged it.
			&core.TextField{Name: "ackedBy", Max: 100},
		)
		// At most one open alert per key: the database backs the engine's deduplication.
		alerts.AddIndex("idx_alerts_open_key", true, "key", "resolved = ''")
		alerts.AddIndex("idx_alerts_opened", false, "opened", "")
		alerts.AddIndex("idx_alerts_resolved", false, "resolved", "")
		// No rules: only the server reads and writes it.
		return app.Save(alerts)
	}, nil)
}
