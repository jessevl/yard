// @file 064_public_names.go
// @description Adds the settings that keep public names current: publicIPURL (the address lookup, empty = the default), publicIPManual (a fixed public address, empty = learn it) and publicDNS (JSON: the names Yard wrote an A record for, with the address and zone, so only those are ever changed or removed).
//
// Idempotent: each field is added only when missing. Off by default: with none set, an existing box changes nothing.
package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		return addFields(app, "settings",
			&core.TextField{Name: "publicIPURL", Max: 300},
			&core.TextField{Name: "publicIPManual", Max: 45},
			&core.TextField{Name: "publicDNS", Max: 100_000},
		)
	}, nil)
}
