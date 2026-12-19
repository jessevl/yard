// @file 063_home_route.go
// @description Adds homeRoute to settings: the /32 Yard advertised to the tailnet for the home domain, so a changed address can withdraw the old route and removing the home domain can take it back.
//
// Idempotent: the field is added only when missing.
package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		return addFields(app, "settings", &core.TextField{Name: "homeRoute", Max: 64})
	}, nil)
}
