// @file 012_app_updates_policy.go
// @description Makes apps.updatePolicy the one place an app's update policy lives: copies any policy the app_updates table kept (011 stored it there because the apps collection did not exist on that branch) into the app's record, then drops app_updates.policy.
//
// 009 and 011 stay as they were, since they may have run on a development database. Idempotent: does nothing once the
// field is gone. A policy of an app without a record is dropped with the field: it never left the default (ask) in
// practice, as nothing but a deployed or adopted app could be given one.
package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(movePolicyToApps, nil)
}

func movePolicyToApps(app core.App) error {
	col, err := app.FindCollectionByNameOrId("app_updates")
	if err != nil || col.Fields.GetByName("policy") == nil {
		return nil
	}
	recs, err := app.FindAllRecords("app_updates")
	if err != nil {
		return err
	}
	for _, r := range recs {
		policy := r.GetString("policy")
		if policy == "" || policy == "ask" {
			continue
		}
		rec, err := app.FindFirstRecordByData("apps", "slug", r.GetString("slug"))
		if err != nil || rec.GetString("updatePolicy") != "" && rec.GetString("updatePolicy") != "ask" {
			continue
		}
		rec.Set("updatePolicy", policy)
		if err := app.Save(rec); err != nil {
			return err
		}
	}
	col.Fields.RemoveByName("policy")
	return app.Save(col)
}
