// @file 010_routes_settings.go
// @description Adds the ACME settings routes need to Yard's settings record: the certificate authority's directory URL and a contact address.
//
// Idempotent: each field is added only when missing. An empty acmeCA means "the default" (internal/network decides which),
// so a changed default reaches everyone who never chose one.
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
		changed := false
		for _, f := range []core.Field{
			&core.TextField{Name: "acmeCA", Max: 500},
			&core.TextField{Name: "acmeEmail", Max: 320},
		} {
			if col.Fields.GetByName(f.GetName()) == nil {
				col.Fields.Add(f)
				changed = true
			}
		}
		if !changed {
			return nil
		}
		return app.Save(col)
	}, nil)
}
