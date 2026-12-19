// @file 065_local_names.go
// @description Adds the localNamesOff setting to settings: true while Yard does not announce .local names for the apps. Stored as "off" so the default (false) means they are announced; it only counts while a home domain is set.
//
// Idempotent: the field is added only when missing.
package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		return addFields(app, "settings", &core.BoolField{Name: "localNamesOff"})
	}, nil)
}
