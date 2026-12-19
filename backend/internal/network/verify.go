// @file verify.go
// @description Forward auth: the endpoint Caddy asks whether a request may pass, and the hand-off that gives a browser a sign-in cookie on the app's own name.
// Used by: api.go (routes), Service.
//
// The flow, for a route with forwardAuth on:
//  1. Caddy sends every request on the route to GET /api/yard/auth/verify first (see forwardAuth in caddyconf.go).
//  2. Without a valid cookie, Yard answers a browser navigation with a redirect to its own sign-in page
//     (https://<yard host>/forward-auth?rd=<url>), anything else with 401. Caddy passes that answer to the client.
//  3. That page, once the person is signed in to Yard, calls POST /api/yard/auth/forward/grant and sends the browser to
//     the returned URL, which is the app's own name: https://<app>/.yard/auth/callback?code=...
//  4. Caddy hands that path to Yard (GET /api/yard/auth/forward/callback), which swaps the one-time code for a cookie
//     on the app's name and redirects to the page the person wanted.
//
// Login CSRF: step 2 also sets a random state cookie (__Host-yard_fa_state, SameSite=Lax) on the app's name and puts the same
// value in rd as _yard_state. The grant takes it out of rd and binds the code to it; the callback needs the cookie to
// match, so a code made by someone else and sent to a victim as a link does not sign the victim in as that person.
//
// The cookie holds an opaque random value, never the person's Yard token: the app behind the proxy receives cookies,
// and an app must not be able to read a Yard session. The value maps, on the server, to the person's Yard token, which
// is re-checked on every request, so signing out of Yard or revoking the session ends access at once.
//
// Who may pass. For a suite app's route the Access matrix decides, for every person at any role: the person must
// have that app ticked, and the tick is looked up on every request (nothing is cached), so removing it locks them out
// on their next request. For any other route admins pass, and so does a member the matrix ticks for that app; the
// rule is the same at home and from the internet. A gate-scoped session (one started on the public sign-in name) passes
// on suite routes and on a public route with Yard's sign-in while the gate is on, for whoever the rule lets in; the sign-in page for that route is then on the gate's name, not on <yard>.local.
//
// Authorization exception (AGENTS.md: every /api/yard handler starts with RequireAdmin). Three handlers here differ. Two need no session:
// verify and callback are called by a proxy and a browser that hold no Yard token. They are minimal on purpose. Verify
// answers allow or deny and nothing else (it returns no data), only to a loopback peer (the proxy), and slows down
// addresses that keep presenting bad cookies. Callback changes nothing without a one-time code that the person's own
// token created, bound to one host, valid for a minute. The grant
// starts with RequireUser and then asks the rule above (mayOpen).
package network

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/audit"
	"yard/internal/auth"
	"yard/internal/gate"
)

const (
	// CookieName is the forward-auth cookie on an app's name.
	CookieName = "yard_fa"
	grantTTL   = time.Minute
	// StateCookieName holds the random state of a sign-in that started in this browser on the app's name, and
	// stateParam carries the same value through the sign-in page inside rd, so the code a grant makes is only
	// redeemable by the browser that began the sign-in (login CSRF).
	StateCookieName = "__Host-yard_fa_state"
	stateParam      = "_yard_state"
	stateTTL        = 10 * time.Minute
	// cookieTTL is how long the browser keeps the cookie; the Yard session behind it may end sooner.
	cookieTTL = 7 * 24 * time.Hour
)

func newSecret() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic("network: no randomness: " + err.Error()) // the operating system's source failing is not recoverable
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// grant is a one-time code or a cookie value, with what it stands for.
type grant struct {
	host    string
	token   string // the admin's Yard token, kept on the server
	state   string // the sign-in state the code is bound to (codes only)
	expires time.Time
}

// grantStore holds one-time codes and cookie sessions in memory. A restart signs everyone out of forward auth, which
// is the safe direction.
type grantStore struct {
	mu      sync.Mutex
	now     func() time.Time
	codes   map[string]grant
	cookies map[string]grant
}

func newGrantStore(now func() time.Time) *grantStore {
	return &grantStore{now: now, codes: map[string]grant{}, cookies: map[string]grant{}}
}

func (g *grantStore) sweep(m map[string]grant) {
	if len(m) < 256 {
		return
	}
	for k, v := range m {
		if !g.now().Before(v.expires) {
			delete(m, k)
		}
	}
}

func (g *grantStore) newCode(host, token, state string) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.sweep(g.codes)
	code := newSecret()
	g.codes[code] = grant{host: host, token: token, state: state, expires: g.now().Add(grantTTL)}
	return code
}

// redeem consumes a code; it works once, for its own host.
func (g *grantStore) redeem(code, host string) (grant, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	gr, ok := g.codes[code]
	delete(g.codes, code)
	if !ok || !g.now().Before(gr.expires) || subtle.ConstantTimeCompare([]byte(gr.host), []byte(host)) != 1 {
		return grant{}, false
	}
	return gr, true
}

func (g *grantStore) newCookie(host, token string) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.sweep(g.cookies)
	v := newSecret()
	g.cookies[v] = grant{host: host, token: token, expires: g.now().Add(cookieTTL)}
	return v
}

func (g *grantStore) lookup(value, host string) (grant, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	gr, ok := g.cookies[value]
	if !ok || !g.now().Before(gr.expires) || gr.host != host {
		return grant{}, false
	}
	return gr, true
}

// forwardHost is the name the person asked for, as the proxy passes it on.
func forwardHost(r *http.Request) string {
	h := r.Header.Get("X-Forwarded-Host")
	if h == "" {
		h = r.Host
	}
	if host, _, err := net.SplitHostPort(h); err == nil {
		h = host
	}
	return strings.ToLower(h)
}

func fromLoopback(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.IsLoopback()
}

// routeFor is the route record of host, or nil.
func (s *Service) routeFor(host string) *core.Record {
	if rec, err := s.app.FindFirstRecordByFilter("routes", "host = {:h}", map[string]any{"h": host}); err == nil {
		return rec
	}
	return s.homeRouteFor(host)
}

// homeRouteFor finds the route behind a <prefix>.<domain> name the home domain adds: those names are not stored,
// so they are worked out the way the proxy config gets them (homeSites, aliasNames), and a name the config would not
// serve finds nothing. Without this a route with Yard's sign-in, opened by its domain name, could never be granted.
func (s *Service) homeRouteFor(host string) *core.Record {
	domain := s.HomeDomainName()
	if !IsUnder(host, domain) {
		return nil
	}
	from, ok := s.HomeAliases()[host]
	if !ok {
		return nil
	}
	if rec, err := s.app.FindFirstRecordByFilter("routes", "host = {:h}", map[string]any{"h": from}); err == nil {
		return rec
	}
	return nil
}

// forwardAuthRoute reports whether host is a route with forward auth on, which is every public suite route while the
// gate is on, whatever its record says.
func (s *Service) forwardAuthRoute(host string) bool {
	rec := s.routeFor(host)
	if rec == nil {
		return false
	}
	return rec.GetBool("forwardAuth") || (s.isSuite(rec.GetString("app")) && rec.GetBool("public") && gate.Load(s.app).On)
}

// PrincipalVerifier is a TokenVerifier that also knows members and gate-scoped sessions (auth.Service).
type PrincipalVerifier interface {
	VerifyPrincipal(token string) (auth.Principal, bool)
}

// principal resolves a stored token to the person it belongs to now. A verifier that only knows admins (tests) yields an
// admin without an id.
func (s *Service) principal(token string) (auth.Principal, bool) {
	switch v := s.opts.Verifier.(type) {
	case nil:
		return auth.Principal{}, false
	case PrincipalVerifier:
		return v.VerifyPrincipal(token)
	default:
		name, ok := v.VerifyToken(token)
		return auth.Principal{Name: name, Role: auth.RoleAdmin}, ok
	}
}

// mayOpen decides, on every request, whether p may use the route. A suite app's route opens for whoever has
// the app in the Access matrix. Any other route opens for admins, and for a member the matrix ticks for that app (the
// column of an app outside the suite, "Can open"); a route without an app slug has no column, so admins only. A
// gate-scoped session (two-step) opens a non-suite route only when it is public and the gate is on, whoever it is.
func (s *Service) mayOpen(p auth.Principal, route *core.Record) bool {
	if route == nil {
		return false
	}
	app := route.GetString("app")
	if s.isSuite(app) {
		return s.access != nil && p.ID != "" && s.access.HasApp(p.ID, app)
	}
	if p.Gate && !(route.GetBool("public") && gate.Load(s.app).On) {
		return false
	}
	if p.Role == auth.RoleAdmin {
		return true
	}
	return app != "" && s.access != nil && p.ID != "" && s.access.HasApp(p.ID, app)
}

// verify answers the proxy: 204 to let the request pass, a redirect or 401 otherwise.
func (s *Service) verify(e *core.RequestEvent) error {
	r := e.Request
	if !fromLoopback(r) {
		return e.ForbiddenError("", nil) // only the proxy asks
	}
	host := forwardHost(r)
	client := ClientAddr(r)
	if s.limit.Blocked(client) {
		e.Response.Header().Set("Retry-After", "300")
		return e.TooManyRequestsError("Too many failed attempts. Try again in a few minutes.", nil)
	}
	route := s.routeFor(host)
	if c, err := r.Cookie(CookieName); err == nil && c.Value != "" {
		if gr, ok := s.grants.lookup(c.Value, host); ok {
			if p, ok := s.principal(gr.token); ok {
				if s.mayOpen(p, route) {
					e.Response.Header().Set("X-Yard-User", p.Name)
					return e.NoContent(http.StatusNoContent)
				}
				// Signed in, but this app is not theirs (or no longer): a page that says so, not another sign-in.
				return e.ForbiddenError("Your Yard account does not have this app. Ask the person who runs Yard.", nil)
			}
		}
		// An unknown cookie is not counted as a failure: cookies are 256-bit random values (guessing is no threat), and
		// every open tab of an app sends a stale one after a Yard restart, which would lock the client out.
	}
	return s.deny(e, host, route)
}

// signInHost is the name that shows the sign-in page for route: the public sign-in name for a public route (a suite
// app's, or any other with Yard's sign-in) while the gate is on, Yard's own name otherwise. With the gate off a
// public non-suite route sends visitors to a name the internet cannot reach: nobody from outside gets in (fail closed).
//
// Otherwise Yard's own name in the visitor's family of names: a visitor on a <prefix>.<domain> name signs in on Yard's
// name under the home domain, so nobody is sent from a real domain to a .local name (which needs Yard's own CA and may
// not resolve on that device); a visitor on a .local name keeps Yard's .local name, which works without the internet.
func (s *Service) signInHost(ctx context.Context, host string, route *core.Record) (string, error) {
	if cfg := gate.Load(s.app); cfg.On && route != nil && route.GetBool("public") {
		return cfg.Host, nil
	}
	yard, err := s.yardHost(ctx)
	if err != nil {
		return "", err
	}
	if domain := s.HomeDomainName(); domain != "" && IsUnder(host, domain) {
		return HomeYardHost(domain, yard), nil
	}
	return yard, nil
}

func (s *Service) deny(e *core.RequestEvent, host string, route *core.Record) error {
	r := e.Request
	navigating := r.Header.Get("X-Forwarded-Method") == http.MethodGet && strings.Contains(r.Header.Get("Accept"), "text/html")
	if navigating {
		if signin, err := s.signInHost(r.Context(), host, route); err == nil {
			state := ""
			if c, err := r.Cookie(StateCookieName); err == nil && validState(c.Value) {
				state = c.Value // a second tab started meanwhile keeps the first one's sign-in valid
			} else {
				state = newSecret()
			}
			http.SetCookie(e.Response, &http.Cookie{
				Name: StateCookieName, Value: state, Path: "/", MaxAge: int(stateTTL / time.Second),
				HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode,
			})
			uri, _ := splitState(r.Header.Get("X-Forwarded-Uri"))
			if strings.Contains(uri, "?") {
				uri += "&"
			} else {
				uri += "?"
			}
			rd := "https://" + host + uri + stateParam + "=" + state
			return e.Redirect(http.StatusFound, "https://"+signin+"/forward-auth?rd="+url.QueryEscape(rd))
		}
	}
	return e.UnauthorizedError("Sign in to Yard first.", nil)
}

// validState reports whether v looks like a state newSecret made.
func validState(v string) bool {
	if len(v) != 43 {
		return false
	}
	for _, c := range v {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

// splitState takes the state parameter out of a request URI (path and query) and returns the rest untouched.
func splitState(uri string) (string, string) {
	i := strings.IndexByte(uri, '?')
	if i < 0 {
		return uri, ""
	}
	var keep []string
	state := ""
	for _, kv := range strings.Split(uri[i+1:], "&") {
		if v, ok := strings.CutPrefix(kv, stateParam+"="); ok {
			state = v
			continue
		}
		keep = append(keep, kv)
	}
	rest := uri[:i]
	if q := strings.Join(keep, "&"); q != "" {
		rest += "?" + q
	}
	return rest, state
}

// grantRequest is the body of POST /api/yard/auth/forward/grant.
type grantRequest struct {
	// RD is the page the person wanted, a full https URL on a route with forward auth.
	RD string `json:"rd"`
}

// grantResponse is where to send the browser next.
type grantResponse struct {
	URL string `json:"url"`
}

// grantHandler turns an admin's request into a one-time URL on the app's name.
func (s *Service) grantHandler(e *core.RequestEvent) error {
	if err := auth.RequireUser(e); err != nil {
		return err
	}
	var req grantRequest
	if err := e.BindBody(&req); err != nil {
		return e.BadRequestError("Send {\"rd\": \"https://...\"}.", nil)
	}
	u, err := url.Parse(req.RD)
	if err != nil || u.Scheme != "https" || u.Host == "" || (u.Path != "" && !strings.HasPrefix(u.Path, "/")) {
		return e.BadRequestError("rd must be an https URL.", nil)
	}
	host := strings.ToLower(u.Hostname())
	if !s.forwardAuthRoute(host) {
		return e.BadRequestError("That address does not use Yard sign-in.", nil)
	}
	// The same decision verify makes on every request (mayOpen): the Access matrix for a suite app, admins and the ticked
	// people for any other app, a gate-scoped session only behind the gate.
	p, ok := s.principal(bearer(e.Request))
	if !ok || !s.mayOpen(p, s.routeFor(host)) {
		return e.ForbiddenError("Your Yard account does not have this app. Ask the person who runs Yard.", nil)
	}
	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}
	if u.RawQuery != "" {
		path += "?" + u.RawQuery
	}
	path, state := splitState(path)
	if !validState(state) {
		return e.BadRequestError("Open the app again to sign in.", nil)
	}
	code := s.grants.newCode(host, bearer(e.Request), state)
	q := url.Values{"code": {code}, "rd": {path}}
	return e.JSON(http.StatusOK, grantResponse{URL: "https://" + host + CallbackPath + "?" + q.Encode()})
}

// bearer is the Yard token of the request.
func bearer(r *http.Request) string {
	token := r.Header.Get("Authorization")
	if len(token) > 7 && strings.EqualFold(token[:7], "Bearer ") {
		token = token[7:]
	}
	return token
}

// safeRedirect keeps rd only when it is a plain path on this site. Browsers drop tabs and newlines inside a URL, so
// "/\t/evil.com" would become "//evil.com": control characters are refused anywhere, a backslash in the first two
// characters, and anything url.Parse reads with a scheme or a host.
func safeRedirect(rd string) string {
	if len(rd) == 0 || rd[0] != '/' || strings.HasPrefix(rd, "//") {
		return "/"
	}
	for i := 0; i < len(rd); i++ {
		if rd[i] < 0x20 || rd[i] == 0x7f || (i < 2 && rd[i] == '\\') {
			return "/"
		}
	}
	if u, err := url.Parse(rd); err != nil || u.Scheme != "" || u.Host != "" || u.Opaque != "" {
		return "/"
	}
	return rd
}

// callback swaps a one-time code for the cookie and sends the person to the page they wanted.
func (s *Service) callback(e *core.RequestEvent) error {
	r := e.Request
	host := forwardHost(r)
	gr, ok := s.grants.redeem(r.URL.Query().Get("code"), host)
	if !ok {
		s.limit.Fail(ClientAddr(r))
		return e.ForbiddenError("This sign-in link has expired. Open the app again.", nil)
	}
	// The code must be redeemed by the browser that began the sign-in: its state cookie equals the grant's. The code is
	// consumed either way, so a planted link burns the code instead of leaving it for another try.
	c, err := r.Cookie(StateCookieName)
	if err != nil || !validState(gr.state) || subtle.ConstantTimeCompare([]byte(c.Value), []byte(gr.state)) != 1 {
		s.limit.Fail(ClientAddr(r))
		return e.ForbiddenError("This sign-in link has expired. Open the app again.", nil)
	}
	http.SetCookie(e.Response, &http.Cookie{Name: StateCookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
	p, ok := s.principal(gr.token)
	name := p.Name
	if !ok {
		return e.ForbiddenError("This sign-in link has expired. Open the app again.", nil)
	}
	rd := safeRedirect(r.URL.Query().Get("rd"))
	http.SetCookie(e.Response, &http.Cookie{
		Name: CookieName, Value: s.grants.newCookie(host, gr.token), Path: "/", MaxAge: int(cookieTTL / time.Second),
		HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode,
	})
	if err := audit.Log(s.app, audit.Entry{Actor: name, Action: "route.signin", Target: host, IP: ClientAddr(r)}); err != nil {
		s.app.Logger().Error("audit write failed", "action", "route.signin", "error", err)
	}
	return e.Redirect(http.StatusFound, rd)
}
