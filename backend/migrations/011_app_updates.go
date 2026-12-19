// @file 011_app_updates.go
// @description App updates: app_updates holds the latest registry check and the update policy per app; app_versions holds one record per update or rollback run, which is the History tab.
//
// Both are keyed by the app's slug (its directory name under /srv/yard/apps) instead of a relation, so they do not depend on the apps collection and survive an app being re-adopted. Idempotent: each collection is created only when missing.
package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		if _, err := app.FindCollectionByNameOrId("app_updates"); err != nil {
			updates := core.NewBaseCollection("app_updates")
			updates.Fields.Add(
				&core.AutodateField{Name: "created", OnCreate: true},
				&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
				&core.TextField{Name: "slug", Required: true, Max: 100},
				// ask (default), patch (apply patch-level updates unattended in the nightly window), off (no checks).
				&core.SelectField{Name: "policy", Required: true, MaxSelect: 1, Values: []string{"ask", "patch", "off"}},
				&core.DateField{Name: "checkedAt"},
				// True when any image has a newer digest for its tag.
				&core.BoolField{Name: "available"},
				// One entry per service: image, current and latest digest, newer tags, release notes link, error.
				&core.JSONField{Name: "images", MaxSize: 1 << 20},
				// Why the whole check failed (registry unreachable, Docker down); empty when it ran.
				&core.TextField{Name: "error", Max: 1000},
			)
			updates.AddIndex("idx_app_updates_slug", true, "slug", "")
			// No rules: only the server writes and reads it.
			if err := app.Save(updates); err != nil {
				return err
			}
		}
		if _, err := app.FindCollectionByNameOrId("app_versions"); err != nil {
			versions := core.NewBaseCollection("app_versions")
			versions.Fields.Add(
				&core.AutodateField{Name: "created", OnCreate: true},
				&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
				&core.TextField{Name: "slug", Required: true, Max: 100},
				// What the run was: an update, or a rollback (manual, or automatic after a failed update).
				&core.SelectField{Name: "kind", Required: true, MaxSelect: 1, Values: []string{"update", "rollback"}},
				// updated: new images healthy. rolled_back: the update failed and the old images are back.
				// rollback_failed: the update failed and so did going back. restored: a manual rollback worked.
				// failed: a manual rollback failed and the previous images are back.
				&core.SelectField{Name: "result", Required: true, MaxSelect: 1, Values: []string{"updated", "rolled_back", "rollback_failed", "restored", "failed"}},
				// The images before and after, per service: [{service, image, imageId, digest}].
				&core.JSONField{Name: "from", MaxSize: 1 << 20},
				&core.JSONField{Name: "to", MaxSize: 1 << 20},
				// Set by the pre-update backup; empty until then.
				&core.TextField{Name: "restorePoint", Max: 200},
				// Whether every container was healthy when the run ended.
				&core.BoolField{Name: "healthy"},
				&core.TextField{Name: "createdBy", Max: 100},
				&core.TextField{Name: "jobId", Max: 50},
				&core.TextField{Name: "error", Max: 2000},
				&core.DateField{Name: "started"},
				&core.DateField{Name: "finished"},
			)
			versions.AddIndex("idx_app_versions_slug_created", false, "slug, created", "")
			// No rules: only the server writes and reads it.
			if err := app.Save(versions); err != nil {
				return err
			}
		}
		return nil
	}, nil)
}
