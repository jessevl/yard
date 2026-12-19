// @file 008_settings_smtp_webhook.go
// @description Adds the SMTP password and the webhook channel to Yard's settings record. Written and read by Yard's code only.
//
// The SMTP password lives here, sealed, instead of in PocketBase's settings: Yard doesn't set PocketBase's
// EncryptionEnv, so PocketBase would store it in plain text. internal/notify hands it to the mailer at send time.
// Idempotent: each field is added only when missing.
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
		fields := []core.Field{
			// Sealed with internal/secrets; never returned by the API.
			&core.TextField{Name: "smtpPassword", Max: 2000, Hidden: true},
			&core.BoolField{Name: "webhookEnabled"},
			&core.TextField{Name: "webhookUrl", Max: 2000},
			// Sealed; the HMAC-SHA256 key that signs each delivery.
			&core.TextField{Name: "webhookSecret", Max: 2000, Hidden: true},
			&core.JSONField{Name: "webhookQuiet", MaxSize: 1_000},
		}
		changed, addedQuiet := false, col.Fields.GetByName("webhookQuiet") == nil
		for _, f := range fields {
			if col.Fields.GetByName(f.GetName()) == nil {
				col.Fields.Add(f)
				changed = true
			}
		}
		if !changed {
			return nil
		}
		if err := app.Save(col); err != nil {
			return err
		}
		rec, err := app.FindFirstRecordByFilter(col, "id != ''")
		if err != nil {
			return nil // no record yet: 007 seeds it with defaults for every field it knows
		}
		if !addedQuiet {
			return nil
		}
		rec.Set("webhookQuiet", defaultQuiet)
		return app.Save(rec)
	}, nil)
}
