// @file 062_home_domain.go
// @description Adds the home domain setting to settings: homeDomain, homeProvider, homeCreds (the provider's credentials as sealed JSON, hidden), homeCertProd (the wildcard moved from Let's Encrypt staging to production) and homeIP (the address the wildcard record was last written with). Off by default, so an existing box changes nothing.
//
// Idempotent: each field is added only when missing.
package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		return addFields(app, "settings",
			&core.TextField{Name: "homeDomain", Max: 253},
			&core.TextField{Name: "homeProvider", Max: 40},
			// The credentials as JSON, sealed with internal/secrets. Never returned by the API.
			&core.TextField{Name: "homeCreds", Max: 20000, Hidden: true},
			&core.BoolField{Name: "homeCertProd"},
			&core.TextField{Name: "homeIP", Max: 64},
		)
	}, nil)
}
