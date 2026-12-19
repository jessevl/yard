// @file 019_host_updates.go
// @description Host updates: one `host_updates` record holding the last apt check (packages, restart state), the settings (auto restart, unattended upgrades, schedule) and the apps a restart stopped; and the alert rule "host_updates". Written by internal/hostupdates.
//
// Idempotent: the collection is created only when missing, the single record and the rule are seeded only when missing, so a person's settings survive later runs.
package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		col, err := app.FindCollectionByNameOrId("host_updates")
		if err != nil {
			col = core.NewBaseCollection("host_updates")
			col.Fields.Add(
				&core.AutodateField{Name: "created", OnCreate: true},
				&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
				// The last check: when, why it failed (empty when it worked), the pending packages and the removals dist-upgrade would make.
				&core.DateField{Name: "checkedAt"},
				&core.TextField{Name: "checkError", Max: 2000},
				&core.JSONField{Name: "packages", MaxSize: 1 << 20},
				&core.JSONField{Name: "removals", MaxSize: 1 << 16},
				// Docker packages apt would upgrade (held, so apart from the list above), for the Docker update.
				&core.JSONField{Name: "docker", MaxSize: 1 << 16},
				// {running, newest}: the running kernel release and the newest installed one of its flavour.
				&core.JSONField{Name: "kernel", MaxSize: 1 << 10},
				&core.BoolField{Name: "restartRequired"},
				&core.JSONField{Name: "restartReasons", MaxSize: 1 << 14},
				// Settings.
				&core.BoolField{Name: "autoRestart"},
				&core.BoolField{Name: "unattended"},
				// off or nightly; installTime is "HH:MM" local time.
				&core.TextField{Name: "installMode", Max: 10},
				&core.TextField{Name: "installTime", Max: 5},
				// A one-off install a person scheduled, and the last time the nightly schedule started one.
				&core.DateField{Name: "scheduledAt"},
				&core.DateField{Name: "lastScheduled"},
				// {slugs: [...], at}: apps a restart stopped, started again by Yard after the boot because Docker leaves an explicitly stopped container down.
				&core.JSONField{Name: "restartPlan", MaxSize: 1 << 16},
			)
			if err := app.Save(col); err != nil {
				return err
			}
		}
		if _, err := app.FindFirstRecordByFilter(col, "id != ''"); err != nil {
			rec := core.NewRecord(col)
			rec.Set("unattended", true)
			rec.Set("installMode", "off")
			rec.Set("installTime", "03:30")
			rec.Set("packages", []any{})
			rec.Set("removals", []any{})
			rec.Set("restartReasons", []any{})
			if err := app.Save(rec); err != nil {
				return err
			}
		}
		rules, err := app.FindCollectionByNameOrId("alert_rules")
		if err != nil {
			return err
		}
		if _, err := app.FindFirstRecordByData(rules, "key", "host_updates"); err == nil {
			return nil
		}
		rec := core.NewRecord(rules)
		rec.Set("key", "host_updates")
		rec.Set("enabled", true)
		rec.Set("thresholds", map[string]any{})
		// Security updates install by themselves within a day; an alert is for the ones still waiting after that.
		rec.Set("forSeconds", 86400)
		return app.Save(rec)
	}, nil)
}
