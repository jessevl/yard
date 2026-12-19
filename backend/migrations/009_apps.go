// @file 009_apps.go
// @description The apps collection: the apps Yard deploys and adopts, with their source, project name and sealed secrets. Written by internal/deploy; read through Yard's API only.
//
// Idempotent: returns early when the collection exists.
//
// `secrets` is a JSON object of variable name → value sealed with internal/secrets. It holds the values of an app's
// secret variables so the UI can keep them across edits while the API returns them masked; the plain values also live
// in the app's 600-mode .env, because Docker Compose reads them there.
package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		if _, err := app.FindCollectionByNameOrId("apps"); err == nil {
			return nil
		}
		apps := core.NewBaseCollection("apps")
		apps.Fields.Add(
			&core.AutodateField{Name: "created", OnCreate: true},
			&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
			&core.TextField{Name: "name", Required: true, Max: 100},
			// The directory name under /srv/yard/apps and Yard's key for the app.
			&core.TextField{Name: "slug", Required: true, Max: 40, Pattern: `^[a-z0-9][a-z0-9-]*$`},
			// How Yard got the app: a compose file, the single-container form, or adopted from outside.
			&core.SelectField{Name: "source", Required: true, MaxSelect: 1, Values: []string{"compose", "single", "adopted"}},
			// The last deploy's outcome. Whether the app is running now comes from Docker, not from here.
			&core.SelectField{Name: "state", Required: true, MaxSelect: 1, Values: []string{"deploying", "deployed", "failed", "removing"}},
			&core.SelectField{Name: "updatePolicy", MaxSelect: 1, Values: []string{"ask", "patch", "off"}},
			&core.TextField{Name: "icon", Max: 500},
			&core.NumberField{Name: "webPort"},
			&core.BoolField{Name: "pinned"},
			// The compose project name `-p` gets. It is the slug for apps Yard created and the original name for adopted ones.
			&core.TextField{Name: "project", Required: true, Max: 100},
			// The directory compose runs in when it is not /srv/yard/apps/<slug> itself (an adopted project linked in place).
			&core.TextField{Name: "dir", Max: 1000},
			// Sealed secret variables, name → sealed value. Never returned by the API.
			&core.JSONField{Name: "secrets", MaxSize: 100_000, Hidden: true},
			// The latest deploy job, for the UI to follow.
			&core.TextField{Name: "lastJob", Max: 50},
		)
		apps.AddIndex("idx_apps_slug", true, "slug", "")
		// No rules: only the server reads and writes it.
		return app.Save(apps)
	}, nil)
}
