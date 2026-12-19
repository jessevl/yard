// @file verify.go
// @description VerifyToken: checks a Yard sign-in token outside a request, for forward auth, where the proxy asks on behalf of a browser that holds a cookie instead of the Authorization header.
// Used by: internal/network (forward auth).
//
// It applies the same rules as the per-request session check in sessions.go: a token PocketBase accepts, bound to a
// session of the same user that is not revoked, expired or idle. VerifyToken answers for admins, as forward auth always
// has; VerifyPrincipal also answers for members and says whether the session is gate-scoped, because for a suite
// app behind the gate the Access matrix, not the role, decides.
package auth

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/security"

	"yard/internal/gate"
)

// Principal is who a live sign-in token belongs to.
type Principal struct {
	// ID is the person's record id (the Access matrix's key); Name is their Linux name.
	ID, Name string
	// Role is "admin" or "member".
	Role string
	// Gate is true for a session started on the sign-in name.
	Gate bool
}

// VerifyPrincipal checks token like the per-request session check does, for any person (admin or member). With the gate
// off a gate-scoped token is dead.
func (s *Service) VerifyPrincipal(token string) (Principal, bool) {
	if token == "" {
		return Principal{}, false
	}
	user, err := s.app.FindAuthRecordByToken(token, core.TokenTypeAuth)
	if err != nil || user.Collection().Name != "users" {
		return Principal{}, false
	}
	role := user.GetString("role")
	if role != RoleAdmin && role != RoleMember {
		return Principal{}, false
	}
	claims, err := security.ParseUnverifiedJWT(token)
	if err != nil {
		return Principal{}, false
	}
	id, _ := claims[sessionClaim].(string)
	if id == "" {
		return Principal{}, false
	}
	session, err := s.app.FindRecordById("sessions", id)
	if err != nil || session.GetString("user") != user.Id || sessionEnded(session, s.now()) != "" {
		return Principal{}, false
	}
	// A forward-auth check is use too: it keeps a gate session from going idle while its apps are open.
	if now := s.now(); now.Sub(session.GetDateTime("lastSeen").Time()) >= lastSeenEvery {
		session.Set("lastSeen", now)
		_ = s.app.Save(session) // a failed write doesn't make the session less valid
	}
	g, _ := claims[gateClaim].(bool)
	if g && !gate.Load(s.app).On {
		return Principal{}, false
	}
	return Principal{ID: user.Id, Name: user.GetString("linuxName"), Role: role, Gate: g}, true
}

// VerifyToken reports whether token is a live admin sign-in, and names the account (its Linux name).
func (s *Service) VerifyToken(token string) (string, bool) {
	p, ok := s.VerifyPrincipal(token)
	if !ok || p.Role != RoleAdmin || p.Gate {
		return "", false
	}
	return p.Name, true
}
