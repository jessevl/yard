// @file 007_settings.go
// @description Yard's one-record settings collection, starting with the notification channels: e-mail through PocketBase's mailer, ntfy, and a quiet time per channel. Written and read by Yard's code only.
//
// Idempotent: the collection is created when missing and the record seeded when the collection is empty. Later
// migrations add the other settings (host name, local domain, ports, feature switches) as fields of the same record.
package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// defaultQuiet is a channel's quiet time until a person sets one: off, 22:00 to 07:00 when turned on.
var defaultQuiet = map[string]any{"enabled": false, "start": "22:00", "end": "07:00", "urgent": false}

func init() {
	m.Register(func(app core.App) error {
		col, err := app.FindCollectionByNameOrId("settings")
		if err != nil {
			col = core.NewBaseCollection("settings")
			col.Fields.Add(
				&core.AutodateField{Name: "created", OnCreate: true},
				&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
				// E-mail goes out through PocketBase's mailer and its SMTP settings.
				&core.BoolField{Name: "emailEnabled"},
				// Recipient addresses, as a JSON array of strings.
				&core.JSONField{Name: "emailTo", MaxSize: 10_000},
				// {"enabled", "start": "22:00", "end": "07:00", "urgent"}: times in the server's time zone.
				&core.JSONField{Name: "emailQuiet", MaxSize: 1_000},
				&core.BoolField{Name: "ntfyEnabled"},
				&core.TextField{Name: "ntfyServer", Max: 500},
				&core.TextField{Name: "ntfyTopic", Max: 200},
				// Sealed with internal/secrets; never returned by the API.
				&core.TextField{Name: "ntfyToken", Max: 2000, Hidden: true},
				&core.JSONField{Name: "ntfyQuiet", MaxSize: 1_000},
				// Also notify when an alert resolves, not only when it opens.
				&core.BoolField{Name: "notifyResolved"},
			)
			// No rules: only the server reads and writes it.
			if err := app.Save(col); err != nil {
				return err
			}
		}
		if n, err := app.CountRecords(col); err != nil || n > 0 {
			return err
		}
		rec := core.NewRecord(col)
		rec.Set("emailEnabled", false)
		rec.Set("emailTo", []string{})
		rec.Set("emailQuiet", defaultQuiet)
		rec.Set("ntfyEnabled", false)
		rec.Set("ntfyServer", "https://ntfy.sh")
		rec.Set("ntfyQuiet", defaultQuiet)
		rec.Set("notifyResolved", true)
		return app.Save(rec)
	}, nil)
}
