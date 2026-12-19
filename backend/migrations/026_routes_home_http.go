// @file 026_routes_home_http.go
// @description Adds homeHttp to routes: a route's .local name also answers plain HTTP to home-network clients, as
// an opt-in per route. Off by default, so every existing route stays HTTPS-only.
//
// Idempotent: the field is added only when missing.
package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		col, err := app.FindCollectionByNameOrId("routes")
		if err != nil {
			return err
		}
		if col.Fields.GetByName("homeHttp") != nil {
			return nil
		}
		col.Fields.Add(&core.BoolField{Name: "homeHttp"})
		return app.Save(col)
	}, nil)
}
