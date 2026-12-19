// @file 069_ipv6_home.go
// @description Adds the ipv6HomeOff setting to settings: true when the admin has turned off counting this network's IPv6 addresses as home. Stored as "off" so the default (false) means they count.
//
// Idempotent: the field is added only when missing.
package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		return addFields(app, "settings", &core.BoolField{Name: "ipv6HomeOff"})
	}, nil)
}
