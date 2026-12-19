// @file audit.go
// @description Writes the audit log: every sign-in, setup step and change, with who, what, when and from where.
// Used by: internal/auth now; every package that changes the host or Yard's settings later.
package audit

import (
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

// Entry is one audit record.
type Entry struct {
	Actor  string
	Action string
	Target string
	IP     string
	Detail map[string]any
}

// Log saves e. An audit write that fails is returned, never swallowed: a change that can't be audited is reported.
func Log(app core.App, e Entry) error {
	col, err := app.FindCachedCollectionByNameOrId("audit")
	if err != nil {
		return fmt.Errorf("audit: %w", err)
	}
	r := core.NewRecord(col)
	r.Set("actor", e.Actor)
	r.Set("action", e.Action)
	r.Set("target", e.Target)
	r.Set("ip", e.IP)
	if e.Detail != nil {
		r.Set("detail", e.Detail)
	}
	if err := app.Save(r); err != nil {
		return fmt.Errorf("audit %s: %w", e.Action, err)
	}
	return nil
}

// UserActor names a signed-in account in the audit log.
func UserActor(r *core.Record) string {
	if r == nil {
		return "anonymous"
	}
	return "user:" + r.Id
}
