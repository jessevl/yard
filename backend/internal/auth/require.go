// @file require.go
// @description Authorization for Yard's own API: every /api/yard/... handler starts with RequireAdmin (AGENTS.md).
// Used by: every package that registers /api/yard routes.
package auth

import (
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/gate"
)

// Account roles; the users migration defines the same values.
const (
	RoleAdmin = "admin"
	// RoleMember signs in to Yard and sees only their own account, apps and shares.
	RoleMember = "member"
)

// RequireAdmin returns nil for a signed-in admin and the error to return as is otherwise: 401 without credentials,
// 403 for anyone else (a PocketBase superuser included: Yard's API is for people, not for the hidden superuser).
func RequireAdmin(e *core.RequestEvent) error {
	if e.Auth == nil {
		return e.UnauthorizedError("Sign in first.", nil)
	}
	if GateScoped(e) {
		return e.ForbiddenError("This sign-in is only for opening apps. Sign in to Yard at home for this.", nil)
	}
	if e.Auth.Collection().Name != "users" || e.Auth.GetString("role") != RoleAdmin {
		return e.ForbiddenError("Only admins can do this.", nil)
	}
	return nil
}

// RequireOwner returns nil for the signed-in owner (the person who set Yard up) and the error to return otherwise.
func RequireOwner(e *core.RequestEvent) error {
	if err := RequireAdmin(e); err != nil {
		return err
	}
	if !e.Auth.GetBool("owner") {
		return e.ForbiddenError("Only the owner can do this.", nil)
	}
	return nil
}

// RequireUser returns nil for any signed-in person (admin or member) and 401 otherwise. Only for answers that are not
// sensitive or that are about the person themselves (the suite app list, their own account and shares);
// everything else uses RequireAdmin.
func RequireUser(e *core.RequestEvent) error {
	if e.Auth == nil || e.Auth.Collection().Name != "users" {
		return e.UnauthorizedError("Sign in first.", nil)
	}
	// A gate-scoped session is only ever let through on the sign-in name's own paths (checkSession); this is the
	// second lock, so a handler added outside that list stays closed to it.
	if GateScoped(e) && !gate.PathAllowed(e.Request.Method, e.Request.URL.Path) {
		return e.ForbiddenError("This sign-in is only for opening apps. Sign in to Yard at home for this.", nil)
	}
	return nil
}

// CurrentSessionID is the id of the session the request's token is bound to, or "" without one. Callers that hand out
// something a browser must present later without headers (the terminal's ticket) keep it to re-check the session.
func CurrentSessionID(e *core.RequestEvent) string {
	if s := currentSession(e); s != nil {
		return s.Id
	}
	return ""
}

// SessionActive reports whether the session still exists and is not revoked, expired or idle.
func SessionActive(app core.App, id string, now time.Time) bool {
	session, err := app.FindRecordById("sessions", id)
	return err == nil && sessionEnded(session, now) == ""
}
