// @file 060_yard_gate.go
// @description Adds the Yard gate's setting and the keyed-doors switch of a route: settings.gateEnabled and settings.gateHost (the public sign-in name), routes.keyedDoors ("let share links, sync and Cast through"). Everything is off by default, so an existing box changes nothing.
//
// Idempotent: each field is added only when missing.
package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func addFields(app core.App, collection string, fields ...core.Field) error {
	col, err := app.FindCollectionByNameOrId(collection)
	if err != nil {
		return err
	}
	changed := false
	for _, f := range fields {
		if col.Fields.GetByName(f.GetName()) == nil {
			col.Fields.Add(f)
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return app.Save(col)
}

func init() {
	m.Register(func(app core.App) error {
		if err := addFields(app, "settings", &core.BoolField{Name: "gateEnabled"}, &core.TextField{Name: "gateHost", Max: 253}); err != nil {
			return err
		}
		return addFields(app, "routes", &core.BoolField{Name: "keyedDoors"})
	}, nil)
}
