// @file 067_backups_azure.go
// @description Lets the destinations collection's `kind` hold "azure": Azure Blob Storage as a backup destination. Migration 017 only knew local, usb, s3 and sftp.
// Idempotent: the value is added only when missing; nothing else changes.
package migrations

import (
	"slices"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		col, err := app.FindCollectionByNameOrId("destinations")
		if err != nil {
			return nil // 017 did not run on this database
		}
		f, ok := col.Fields.GetByName("kind").(*core.SelectField)
		if !ok || slices.Contains(f.Values, "azure") {
			return nil
		}
		f.Values = append(f.Values, "azure")
		return app.Save(col)
	}, nil)
}
