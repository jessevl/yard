// @file 004_sessions.go
// @description Sign-in sessions: one record per sign-in, so each signed-in browser can be listed and signed out on its own. internal/auth writes and checks them; the auth token carries the session id.
//
// Idempotent: returns early when the collection exists.
package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		if _, err := app.FindCollectionByNameOrId("sessions"); err == nil {
			return nil
		}
		users, err := app.FindCollectionByNameOrId("users")
		if err != nil {
			return err
		}
		sessions := core.NewBaseCollection("sessions")
		sessions.Fields.Add(
			// Removing a person removes their sessions with them.
			&core.RelationField{Name: "user", Required: true, MaxSelect: 1, CollectionId: users.Id, CascadeDelete: true},
			&core.AutodateField{Name: "created", OnCreate: true},
			// Updated at most once a minute while the session is used, so reads don't each cost a write.
			&core.DateField{Name: "lastSeen"},
			// Where the sign-in came from, shown in the sessions list.
			&core.TextField{Name: "ip", Max: 64},
			&core.TextField{Name: "userAgent", Max: 500},
			// Set when the session is signed out; an empty value means it is still active.
			&core.DateField{Name: "revoked"},
			// The latest moment the session can be used, fixed at sign-in.
			&core.DateField{Name: "expires", Required: true},
		)
		sessions.AddIndex("idx_sessions_user", false, "user", "")
		// No rules: only the server reads and writes sessions, through Yard's own endpoints.
		return app.Save(sessions)
	}, nil)
}
