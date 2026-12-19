// @file sessions.go
// @description Sign-in sessions: every sign-in creates a session, the token is bound to it, and a session can be listed and signed out on its own.
// Used by: internal/auth (sign-in issues sessions; Routes registers the middleware and endpoints).
//
// Design. PocketBase auth tokens are stateless JWTs, valid until they expire or the account's tokenKey changes, which
// would sign out every browser at once. Yard binds each token to a row in the sessions collection instead:
//   - Sign-in creates the session and signs the token itself, with PocketBase's own claims and key (so PocketBase's
//     auth loader accepts it) plus a session claim. It is not refreshable and expires with the session.
//   - checkSession runs right after PocketBase has loaded e.Auth from the token. For a users token it requires the
//     session claim, a session of that same user, not revoked, not expired and not idle. Anything else clears e.Auth,
//     so the request is anonymous on every route, PocketBase's included. A token PocketBase minted itself carries no
//     session claim, so it is worth nothing.
//   - bindIssuedToken guards every users auth response PocketBase writes: sign-in swaps in the session-bound token;
//     any other response (auth-refresh) must already carry a session claim. Refresh returns the same token, because
//     Yard's tokens are not refreshable, so it can't mint one that outlives or escapes its session.
//
// Revoking a session sets its revoked date; the next request with its token is anonymous.
package auth

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/hook"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/security"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/types"

	"yard/internal/audit"
	"yard/internal/clientip"
	"yard/internal/gate"
)

const (
	// sessionLifetime is the longest a session lasts, counted from sign-in, however much it is used.
	sessionLifetime = 30 * 24 * time.Hour
	// sessionIdleTimeout signs a session out after this long unused. It equals the lifetime, so in practice the
	// lifetime ends a session first; it is a separate setting so a shorter idle timeout (say a day, for a shared
	// computer) only needs this value changed.
	sessionIdleTimeout = 30 * 24 * time.Hour
	// gateSessionLifetime caps a session started on the public sign-in name; it matches the forward-auth cookie.
	gateSessionLifetime = 7 * 24 * time.Hour
	// gateSessionIdleTimeout signs a gate session out after this long without a request to Yard or a forward-auth check.
	gateSessionIdleTimeout = 12 * time.Hour
	// lastSeenEvery throttles lastSeen writes: once a minute is precise enough for the sessions list.
	lastSeenEvery = time.Minute

	// sessionClaim is the JWT claim holding the session id.
	sessionClaim = "yardSession"
	// gateClaim marks a token that was issued on the sign-in name. It is signed with the rest of the token, so it
	// can't be added or removed by whoever holds it.
	gateClaim = "yardGate"
	// Request-store keys.
	storeGate        = "yard.gate"
	storeSession     = "yard.session"
	storeIssuedToken = "yard.issuedToken"
)

// errNoSession is why a token can't be used; it is logged at debug level only.
var errNoSession = errors.New("no live session")

// sessionMiddleware returns checkSession, ordered right after PocketBase's auth loader so no other middleware or
// handler sees an unchecked e.Auth.
func (s *Service) sessionMiddleware() *hook.Handler[*core.RequestEvent] {
	return &hook.Handler[*core.RequestEvent]{
		Id:       "yardSession",
		Priority: apis.DefaultLoadAuthTokenMiddlewarePriority + 1,
		Func:     s.checkSession,
	}
}

func (s *Service) checkSession(e *core.RequestEvent) error {
	if e.Auth == nil || e.Auth.Collection().Name != "users" {
		return e.Next()
	}
	session, err := s.liveSession(e)
	if err != nil {
		e.App.Logger().Debug("token without a live session", "error", err)
		e.Auth = nil
		return e.Next()
	}
	e.Set(storeSession, session)
	if isGateToken(requestToken(e)) {
		// A gate-scoped session may only do what the sign-in name does: sign out, ask who it is, grant forward auth
		// and authorize a suite app. Anywhere else, and whenever the gate is off, the request is anonymous, so no
		// handler of Yard's or of PocketBase's ever sees it as a person.
		if !gate.Load(s.app).On || !gate.PathAllowed(e.Request.Method, e.Request.URL.Path) {
			e.Auth = nil
			return e.Next()
		}
		e.Set(storeGate, true)
	}
	return e.Next()
}

// isGateToken reports whether the token carries the gate claim.
func isGateToken(token string) bool {
	claims, err := security.ParseUnverifiedJWT(token)
	if err != nil {
		return false
	}
	g, _ := claims[gateClaim].(bool)
	return g
}

// GateScoped reports whether the request is a gate-scoped session.
func GateScoped(e *core.RequestEvent) bool {
	g, _ := e.Get(storeGate).(bool)
	return g
}

// liveSession returns the session the request's token is bound to, if it can still be used.
func (s *Service) liveSession(e *core.RequestEvent) (*core.Record, error) {
	// PocketBase's loader has already verified this token's signature and expiry; only the claims are read here.
	claims, err := security.ParseUnverifiedJWT(requestToken(e))
	if err != nil {
		return nil, fmt.Errorf("read token: %w", err)
	}
	id, _ := claims[sessionClaim].(string)
	if id == "" {
		return nil, fmt.Errorf("token has no session claim: %w", errNoSession)
	}
	session, err := s.app.FindRecordById("sessions", id)
	if err != nil {
		return nil, fmt.Errorf("session %s: %w", id, errNoSession)
	}
	if session.GetString("user") != e.Auth.Id {
		return nil, fmt.Errorf("session %s belongs to another user: %w", id, errNoSession)
	}
	now := s.now()
	if reason := sessionEnded(session, now); reason != "" {
		return nil, fmt.Errorf("session %s %s: %w", id, reason, errNoSession)
	}
	if now.Sub(session.GetDateTime("lastSeen").Time()) >= lastSeenEvery {
		session.Set("lastSeen", now)
		// A failed lastSeen write doesn't make the session less valid; the next request tries again.
		if err := s.app.Save(session); err != nil {
			e.App.Logger().Warn("update session lastSeen", "session", id, "error", err)
		}
	}
	return session, nil
}

// sessionEnded says why a session can no longer be used ("revoked", "expired", "idle"), or "" while it is live.
func sessionEnded(session *core.Record, now time.Time) string {
	idle := sessionIdleTimeout
	if session.GetBool("gate") {
		idle = gateSessionIdleTimeout
	}
	return endReason(session.GetDateTime("revoked").Time(), session.GetDateTime("expires").Time(),
		session.GetDateTime("lastSeen").Time(), now, idle)
}

// endReason is sessionEnded's rule as a pure function; zero times are unset dates.
func endReason(revoked, expires, lastSeen, now time.Time, idle time.Duration) string {
	switch {
	case !revoked.IsZero():
		return "revoked"
	case !now.Before(expires):
		return "expired"
	case now.Sub(lastSeen) >= idle:
		return "idle"
	}
	return ""
}

// requestToken reads the token the way PocketBase's loader does: the Authorization header, "Bearer " optional.
func requestToken(e *core.RequestEvent) string {
	token := e.Request.Header.Get("Authorization")
	if len(token) > 7 && strings.EqualFold(token[:7], "Bearer ") {
		return token[7:]
	}
	return token
}

// currentSession is the session checkSession found for this request, or nil.
func currentSession(e *core.RequestEvent) *core.Record {
	session, _ := e.Get(storeSession).(*core.Record)
	return session
}

// startSession creates a session for user and readies a token bound to it, which the caller's
// apis.RecordAuthResponse then sends (bindIssuedToken swaps it in). It returns the session id for the audit entry.
func (s *Service) startSession(e *core.RequestEvent, user *core.Record) (string, error) {
	col, err := s.app.FindCachedCollectionByNameOrId("sessions")
	if err != nil {
		return "", fmt.Errorf("sessions collection: %w", err)
	}
	if err := s.pruneSessions(user.Id); err != nil {
		return "", err
	}
	now := s.now()
	session := core.NewRecord(col)
	session.Set("user", user.Id)
	session.Set("lastSeen", now)
	onGate := gate.Load(s.app).OnGate(e.Request)
	life := sessionLifetime
	if onGate {
		life = gateSessionLifetime
		session.Set("gate", true)
	}
	session.Set("expires", now.Add(life))
	session.Set("ip", clientip.ClientAddr(e.Request))
	session.Set("userAgent", truncate(e.Request.UserAgent(), 500))
	if err := s.app.Save(session); err != nil {
		return "", fmt.Errorf("save session: %w", err)
	}
	token, err := sessionToken(user, session.Id, onGate)
	if err != nil {
		return "", err
	}
	e.Set(storeIssuedToken, token)
	return session.Id, nil
}

// sessionToken signs a users auth token bound to a session: PocketBase's claims and key, so its loader accepts it,
// plus the session claim. Not refreshable, and it expires with the session at the latest.
func sessionToken(user *core.Record, sessionID string, gateScoped bool) (string, error) {
	key := user.TokenKey() + user.Collection().AuthToken.Secret
	claims := map[string]any{
		core.TokenClaimType:         core.TokenTypeAuth,
		core.TokenClaimId:           user.Id,
		core.TokenClaimCollectionId: user.Collection().Id,
		core.TokenClaimRefreshable:  false,
		sessionClaim:                sessionID,
	}
	if gateScoped {
		claims[gateClaim] = true
	}
	life := sessionLifetime
	if gateScoped {
		life = gateSessionLifetime
	}
	token, err := security.NewJWT(claims, key, life)
	if err != nil {
		return "", fmt.Errorf("sign session token: %w", err)
	}
	return token, nil
}

// pruneSessions deletes the user's sessions that can no longer be used. The audit log keeps the history.
func (s *Service) pruneSessions(userID string) error {
	var ended []*core.Record
	err := s.app.RecordQuery("sessions").
		AndWhere(dbx.HashExp{"user": userID}).
		AndWhere(dbx.Or(dbx.Not(dbx.HashExp{"revoked": ""}), dbx.NewExp("[[expires]] <= {:now}", dbx.Params{"now": dateString(s.now())}))).
		All(&ended)
	if err != nil {
		return fmt.Errorf("find ended sessions: %w", err)
	}
	for _, r := range ended {
		if err := s.app.Delete(r); err != nil {
			return fmt.Errorf("delete session %s: %w", r.Id, err)
		}
	}
	return nil
}

// bindIssuedToken runs on every users auth response PocketBase writes (see the file header).
func (s *Service) bindIssuedToken(e *core.RecordAuthRequestEvent) error {
	if token, _ := e.Get(storeIssuedToken).(string); token != "" {
		e.Token = token
		return e.Next()
	}
	claims, _ := security.ParseUnverifiedJWT(e.Token)
	if id, _ := claims[sessionClaim].(string); id == "" {
		return e.ForbiddenError("Sign in through Yard.", nil)
	}
	return e.Next()
}

// activeSessions lists the user's live sessions, most recently used first.
func (s *Service) activeSessions(userID string) ([]*core.Record, error) {
	var all []*core.Record
	err := s.app.RecordQuery("sessions").
		AndWhere(dbx.HashExp{"user": userID, "revoked": ""}).
		AndWhere(dbx.NewExp("[[expires]] > {:now}", dbx.Params{"now": dateString(s.now())})).
		OrderBy("lastSeen DESC", "id DESC").
		All(&all)
	if err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}
	now := s.now()
	live := all[:0]
	for _, r := range all {
		if sessionEnded(r, now) == "" {
			live = append(live, r)
		}
	}
	return live, nil
}

// revoke signs one session out.
func (s *Service) revoke(session *core.Record) error {
	session.Set("revoked", s.now())
	if err := s.app.Save(session); err != nil {
		return fmt.Errorf("revoke session %s: %w", session.Id, err)
	}
	return nil
}

type sessionJSON struct {
	ID        string    `json:"id"`
	Created   time.Time `json:"created"`
	LastSeen  time.Time `json:"lastSeen"`
	Expires   time.Time `json:"expires"`
	IP        string    `json:"ip"`
	UserAgent string    `json:"userAgent"`
	Current   bool      `json:"current"`
	// Gate is true for a session started on the public sign-in name ("from the internet").
	Gate bool `json:"gate"`
}

func (s *Service) listSessions(e *core.RequestEvent) error {
	if err := RequireAdmin(e); err != nil {
		return err
	}
	sessions, err := s.activeSessions(e.Auth.Id)
	if err != nil {
		return e.InternalServerError("", err)
	}
	current := currentSession(e)
	items := make([]sessionJSON, 0, len(sessions))
	for _, r := range sessions {
		items = append(items, sessionJSON{
			ID:        r.Id,
			Created:   r.GetDateTime("created").Time(),
			LastSeen:  r.GetDateTime("lastSeen").Time(),
			Expires:   r.GetDateTime("expires").Time(),
			IP:        r.GetString("ip"),
			UserAgent: r.GetString("userAgent"),
			Current:   current != nil && r.Id == current.Id,
			Gate:      r.GetBool("gate"),
		})
	}
	return e.JSON(http.StatusOK, map[string]any{"items": items})
}

func (s *Service) revokeSession(e *core.RequestEvent) error {
	if err := RequireAdmin(e); err != nil {
		return err
	}
	session, err := s.app.FindRecordById("sessions", e.Request.PathValue("id"))
	// Someone else's session answers the same as a missing one: ids are not to be probed.
	if err != nil || session.GetString("user") != e.Auth.Id {
		return e.NotFoundError("No such session.", nil)
	}
	if !session.GetDateTime("revoked").IsZero() {
		return e.NoContent(http.StatusNoContent)
	}
	if err := s.revoke(session); err != nil {
		return e.InternalServerError("", err)
	}
	if err := audit.Log(s.app, audit.Entry{Actor: audit.UserActor(e.Auth), Action: "auth.session_revoked", Target: "session:" + session.Id, IP: e.RealIP()}); err != nil {
		return e.InternalServerError("", err)
	}
	return e.NoContent(http.StatusNoContent)
}

func (s *Service) revokeOtherSessions(e *core.RequestEvent) error {
	if err := RequireAdmin(e); err != nil {
		return err
	}
	current := currentSession(e)
	if current == nil {
		return e.UnauthorizedError("Sign in first.", nil)
	}
	sessions, err := s.activeSessions(e.Auth.Id)
	if err != nil {
		return e.InternalServerError("", err)
	}
	revoked := 0
	for _, r := range sessions {
		if r.Id == current.Id {
			continue
		}
		if err := s.revoke(r); err != nil {
			return e.InternalServerError("", err)
		}
		revoked++
	}
	if err := audit.Log(s.app, audit.Entry{Actor: audit.UserActor(e.Auth), Action: "auth.sessions_revoked", Target: "session:" + current.Id, IP: e.RealIP(), Detail: map[string]any{"kept": current.Id, "count": revoked}}); err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusOK, map[string]int{"revoked": revoked})
}

func (s *Service) logout(e *core.RequestEvent) error {
	if err := RequireUser(e); err != nil {
		return err
	}
	current := currentSession(e)
	if current == nil {
		return e.UnauthorizedError("Sign in first.", nil)
	}
	if err := s.revoke(current); err != nil {
		return e.InternalServerError("", err)
	}
	if err := audit.Log(s.app, audit.Entry{Actor: audit.UserActor(e.Auth), Action: "auth.logout", Target: "session:" + current.Id, IP: e.RealIP()}); err != nil {
		return e.InternalServerError("", err)
	}
	return e.NoContent(http.StatusNoContent)
}

// dateString formats t the way PocketBase stores dates, for comparisons in SQL.
func dateString(t time.Time) string {
	d, _ := types.ParseDateTime(t)
	return d.String()
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "")
}
