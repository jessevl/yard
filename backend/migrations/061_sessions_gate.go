// @file 061_sessions_gate.go
// @description Marks a session as started on the public sign-in name: sessions.gate. Such a session has a shorter life and idle time and shows "from the internet" in the Sessions list.
//
// Idempotent: the field is added only when missing.
package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		return addFields(app, "sessions", &core.BoolField{Name: "gate"})
	}, nil)
}
