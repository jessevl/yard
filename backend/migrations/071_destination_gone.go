// @file 071_destination_gone.go
// @description Adds destinations.repoGone: Yard opened the destination and found no backups there any more (someone
// deleted them, or the Azure container), so it offers to start again there. False by default; set and cleared by
// internal/backups.
//
// Idempotent: the field is added only when missing; a database without destinations is left alone.
package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		if _, err := app.FindCollectionByNameOrId("destinations"); err != nil {
			return nil
		}
		return addFields(app, "destinations", &core.BoolField{Name: "repoGone"})
	}, nil)
}
