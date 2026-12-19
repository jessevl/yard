// @file 032_moves_app_state.go
// @description Lets the moves collection's `kind` hold "app-state": the move of an app's state to another Apps disk. Migration 029 only knew copy-in, folder and app-files.
// Idempotent: the value is added only when missing; nothing else changes.
package migrations

import (
	"slices"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		col, err := app.FindCollectionByNameOrId("moves")
		if err != nil {
			return nil // 029 did not run on this database
		}
		f, ok := col.Fields.GetByName("kind").(*core.SelectField)
		if !ok || slices.Contains(f.Values, "app-state") {
			return nil
		}
		f.Values = append(f.Values, "app-state")
		return app.Save(col)
	}, nil)
}
