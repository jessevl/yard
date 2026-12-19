// @file 013_registry_credentials.go
// @description The registry_credentials collection: one sign-in per private registry, with the password or token sealed. Written by internal/registries; read through Yard's API only, which masks the secret.
//
// Idempotent: returns early when the collection exists.
package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		if _, err := app.FindCollectionByNameOrId("registry_credentials"); err == nil {
			return nil
		}
		col := core.NewBaseCollection("registry_credentials")
		col.Fields.Add(
			&core.AutodateField{Name: "created", OnCreate: true},
			&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
			// The registry as an image reference names it: "ghcr.io", "docker.io", "nas.lan:5000".
			&core.TextField{Name: "host", Required: true, Max: 260},
			&core.TextField{Name: "username", Required: true, Max: 200},
			// The password or access token, sealed with internal/secrets. Never returned by the API.
			&core.TextField{Name: "secret", Required: true, Max: 4000, Hidden: true},
		)
		col.AddIndex("idx_registry_credentials_host", true, "host", "")
		// No rules: only the server reads and writes it.
		return app.Save(col)
	}, nil)
}
