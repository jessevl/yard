// @file 010_routes.go
// @description Routes: one name per app or service with its ways in, plus the public checklist the person acknowledged. Written by internal/network; read through Yard's API only.
//
// Idempotent: returns early when the collection exists. `host` is unique because a name can only go one place.
package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		if _, err := app.FindCollectionByNameOrId("routes"); err == nil {
			return nil
		}
		routes := core.NewBaseCollection("routes")
		routes.Fields.Add(
			&core.AutodateField{Name: "created", OnCreate: true},
			&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
			// The DNS name the proxy answers, lower case: "photos.local", "vault.example.net".
			&core.TextField{Name: "host", Required: true, Max: 253},
			// The app slug this route belongs to; empty for a route that is not an app's.
			&core.TextField{Name: "app", Max: 100},
			// Where it goes: "<container>:<port>" or "host:<port>" for a service on the box itself.
			&core.TextField{Name: "target", Required: true, Max: 300},
			// The three ways in.
			&core.BoolField{Name: "home"},
			&core.BoolField{Name: "tailnet"},
			&core.BoolField{Name: "public"},
			// Yard sign-in in front and slowing down failed sign-ins.
			&core.BoolField{Name: "forwardAuth"},
			&core.BoolField{Name: "rateLimit"},
			// What the person confirmed before going public: {"appLogin": bool, "adminBlocked": bool}.
			&core.JSONField{Name: "checklist", MaxSize: 1_000},
		)
		routes.AddIndex("idx_routes_host", true, "host", "")
		routes.AddIndex("idx_routes_app", false, "app", "")
		// No rules: only the server reads and writes it.
		return app.Save(routes)
	}, nil)
}
