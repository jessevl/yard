// @file gate_test.go
// @description Service and endpoint tests of the gate: the setting and its rules, suite routes while it is off and on, keyed doors, forward auth for members by the Access matrix (rechecked every request), the grant, RefusePublic on the sign-in name, and the change hook.
package network

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/auth"
)

// people is a verifier that knows persons and gate scope, and a matrix that can change under a session.
type people struct {
	mu     sync.Mutex
	tokens map[string]auth.Principal
	has    map[string]map[string]bool // person -> app
}

func (p *people) VerifyToken(token string) (string, bool) {
	pr, ok := p.VerifyPrincipal(token)
	if !ok || pr.Role != auth.RoleAdmin || pr.Gate {
		return "", false
	}
	return pr.Name, true
}

func (p *people) VerifyPrincipal(token string) (auth.Principal, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	pr, ok := p.tokens[token]
	return pr, ok
}

func (p *people) HasApp(person, app string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.has[person][app]
}

func (p *people) set(person, app string, on bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.has[person] == nil {
		p.has[person] = map[string]bool{}
	}
	p.has[person][app] = on
}

var suiteSlugs = []string{"harbour", "drift", "lighthouse", "reel"}

type gateHarness struct {
	*harness
	people  *people
	memberT string // sam, a member
	adminID string
	samID   string
	changes chan struct{}
}

func newGateHarness(t *testing.T) *gateHarness {
	t.Helper()
	ppl := &people{tokens: map[string]auth.Principal{}, has: map[string]map[string]bool{}}
	changes := make(chan struct{}, 32)
	h := newHarness(t, func(o *Options) {
		o.Verifier = ppl
		o.SuiteApps = suiteSlugs
		o.KeyedPaths = map[string][]string{"harbour": {"/s/*", "/dav/*"}}
		o.AdminPathApps = suiteSlugs
		o.OnChange = func() { changes <- struct{}{} }
	})
	h.svc.SetAccess(ppl)
	gh := &gateHarness{harness: h, people: ppl, memberT: h.sharesTk, changes: changes}
	admin, _ := h.srv.App.FindFirstRecordByData("users", "linuxName", "jelle")
	sam, _ := h.srv.App.FindFirstRecordByData("users", "linuxName", "sam")
	gh.adminID, gh.samID = admin.Id, sam.Id
	// jelle set Yard up: the gate setting is the owner's.
	admin.Set("owner", true)
	if err := h.srv.App.Save(admin); err != nil {
		t.Fatal(err)
	}
	ppl.tokens[h.adminTok] = auth.Principal{ID: admin.Id, Name: "jelle", Role: auth.RoleAdmin}
	ppl.tokens[h.sharesTk] = auth.Principal{ID: sam.Id, Name: "sam", Role: auth.RoleMember}
	return gh
}

func (h *gateHarness) setGate(t *testing.T, on bool, host string) *httptest.ResponseRecorder {
	t.Helper()
	return h.do("PUT", "/api/yard/network/gate", h.adminTok, gateBody{Enabled: on, Host: host})
}

func (h *gateHarness) suiteRoute(host string, mod func(*RouteInput)) *httptest.ResponseRecorder {
	in := RouteInput{Host: host, App: "harbour", Target: h.immich + ":8070", Home: true}
	if mod != nil {
		mod(&in)
	}
	return h.do("POST", "/api/yard/routes", h.adminTok, in)
}

func decodeRoute(t *testing.T, rec *httptest.ResponseRecorder) View {
	t.Helper()
	var out RouteResult
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out.Route
}

func TestGateSettingNeedsTheOwnerAndAGoodName(t *testing.T) {
	h := newGateHarness(t)
	if rec := h.do("PUT", "/api/yard/network/gate", h.memberT, gateBody{Enabled: true, Host: "signin.example.net"}); rec.Code != http.StatusForbidden {
		t.Errorf("member: %d", rec.Code)
	}
	// An admin who is not the owner may not open Yard to the internet.
	admin, _ := h.srv.App.FindRecordById("users", h.adminID)
	admin.Set("owner", false)
	if err := h.srv.App.Save(admin); err != nil {
		t.Fatal(err)
	}
	if rec := h.setGate(t, true, "signin.example.net"); rec.Code != http.StatusForbidden {
		t.Errorf("admin, not owner: %d", rec.Code)
	}
	admin.Set("owner", true)
	if err := h.srv.App.Save(admin); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "signin", "signin.local", "x.tail1.ts.net", "orchard.local", "Sign In.example.net"} {
		if rec := h.setGate(t, true, bad); rec.Code != http.StatusBadRequest {
			t.Errorf("name %q: %d %s", bad, rec.Code, rec.Body)
		}
	}
	if g := h.svc.Gate(); g.Enabled {
		t.Fatal("a refused name switched the gate on")
	}
	// A name some route already has.
	h.do("POST", "/api/yard/routes", h.adminTok, RouteInput{Host: "taken.example.net", Target: "host:8000", Home: true})
	if rec := h.setGate(t, true, "taken.example.net"); rec.Code != http.StatusConflict {
		t.Errorf("taken name: %d", rec.Code)
	}
	if rec := h.setGate(t, true, "Signin.Example.net"); rec.Code != http.StatusOK {
		t.Fatalf("good name: %d %s", rec.Code, rec.Body)
	}
	if g := h.svc.Gate(); !g.Enabled || g.Host != "signin.example.net" || g.URL != "https://signin.example.net" {
		t.Fatalf("gate = %+v", g)
	}
	if !strings.Contains(h.lastConfig(t), "signin.example.net") {
		t.Error("the proxy config has no sign-in site")
	}
	// No route may take the sign-in name now.
	if rec := h.do("POST", "/api/yard/routes", h.adminTok, RouteInput{Host: "signin.example.net", Target: "host:8000", Home: true}); rec.Code != http.StatusBadRequest {
		t.Errorf("a route on the sign-in name: %d", rec.Code)
	}
	select {
	case <-h.changes:
	case <-time.After(time.Second):
		t.Error("the change hook was not called")
	}
	audit, _ := h.srv.App.FindRecordsByFilter("audit", "action = 'network.gate'", "created", 0, 0)
	if len(audit) != 1 {
		t.Errorf("audit records: %d", len(audit))
	}
}

func TestSuiteRouteCannotBePublicWhileTheGateIsOff(t *testing.T) {
	h := newGateHarness(t)
	mod := func(r *RouteInput) { r.Public = true; r.Host = "mail.example.net" }
	if rec := h.suiteRoute("mail.example.net", mod); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "Sign in from the internet") {
		t.Fatalf("public suite route with the gate off: %d %s", rec.Code, rec.Body)
	}
	// A route that is not a suite app's is unchanged.
	if rec := h.do("POST", "/api/yard/routes", h.adminTok, RouteInput{Host: "vault.example.net", Target: "host:8222", Public: true, Checklist: Checklist{AppLogin: true, AdminBlocked: true}}); rec.Code != http.StatusCreated {
		t.Errorf("non-suite public: %d %s", rec.Code, rec.Body)
	}
	// An existing suite route made public while the gate was off is refused by the config and the record follows.
	rec := h.suiteRoute("mail.local", nil)
	if rec.Code != http.StatusCreated {
		t.Fatal(rec.Body)
	}
	route, _ := h.srv.App.FindFirstRecordByData("routes", "host", "mail.local")
	route.Set("public", true)
	h.srv.App.Save(route)
	if err := h.svc.Reconcile(context.Background(), "test"); err != nil {
		t.Fatal(err)
	}
	route, _ = h.srv.App.FindRecordById("routes", route.Id)
	if route.GetBool("public") {
		t.Error("a suite route stayed public with the gate off")
	}
}

func TestGateOnForcesForwardAuthAndOffTakesPublicBack(t *testing.T) {
	h := newGateHarness(t)
	h.setGate(t, true, "signin.example.net")
	// The record is stored with forward auth, even though the request did not ask for it, and the checklist is answered.
	rec := h.suiteRoute("mail.example.net", func(r *RouteInput) { r.Home = false; r.Public = true; r.ForwardAuth = false })
	if rec.Code != http.StatusCreated {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	v := decodeRoute(t, rec)
	if !v.ForwardAuth || !v.Public {
		t.Fatalf("route %+v", v)
	}
	cfg := h.lastConfig(t)
	if !strings.Contains(cfg, VerifyPath) {
		t.Error("no forward auth in the config")
	}
	// A stored record without forward auth is fixed by the next reconcile and enforced by the config meanwhile.
	route, _ := h.srv.App.FindRecordById("routes", v.ID)
	route.Set("forwardAuth", false)
	h.srv.App.Save(route)
	if err := h.svc.Reconcile(context.Background(), "test"); err != nil {
		t.Fatal(err)
	}
	if route, _ = h.srv.App.FindRecordById("routes", v.ID); !route.GetBool("forwardAuth") {
		t.Error("forward auth stayed off on a public suite route")
	}
	// Turning the gate off makes the route non-public again, in the record and in the config.
	if rec := h.setGate(t, false, ""); rec.Code != http.StatusOK {
		t.Fatalf("off: %d %s", rec.Code, rec.Body)
	}
	route, _ = h.srv.App.FindRecordById("routes", v.ID)
	if route.GetBool("public") || !route.GetBool("home") {
		t.Errorf("after the gate went off: public=%v home=%v", route.GetBool("public"), route.GetBool("home"))
	}
	if strings.Contains(h.lastConfig(t), "signin.example.net") {
		t.Error("the sign-in site is still in the config")
	}
	if g := h.svc.Gate(); g.Enabled || g.Host != "signin.example.net" {
		t.Errorf("gate = %+v (the name is kept for next time)", g)
	}
}

func TestKeyedDoorsOnlyForSuiteRoutesAndOnlyCataloguePaths(t *testing.T) {
	h := newGateHarness(t)
	h.setGate(t, true, "signin.example.net")
	if rec := h.do("POST", "/api/yard/routes", h.adminTok, RouteInput{Host: "vault.example.net", Target: "host:8222", Home: true, KeyedDoors: true}); rec.Code != http.StatusBadRequest {
		t.Errorf("keyed doors on a non-suite route: %d", rec.Code)
	}
	rec := h.suiteRoute("mail.example.net", func(r *RouteInput) { r.Public = true })
	if rec.Code != http.StatusCreated {
		t.Fatal(rec.Body)
	}
	if strings.Contains(h.lastConfig(t), `"/dav/*"`) {
		t.Error("keyed paths in the config with the switch off")
	}
	id := decodeRoute(t, rec).ID
	in := RouteInput{Host: "mail.example.net", App: "harbour", Target: h.immich + ":8070", Home: true, Public: true, KeyedDoors: true}
	if rec := h.do("PATCH", "/api/yard/routes/"+id, h.adminTok, in); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	cfg := h.lastConfig(t)
	if !strings.Contains(cfg, `"/dav/*"`) || !strings.Contains(cfg, `"/s/*"`) {
		t.Error("the catalogue's paths are not in the config with the switch on")
	}
	// Drift's list is empty in this harness: nothing skips forward auth for it, whatever the record says.
	rec = h.do("POST", "/api/yard/routes", h.adminTok, RouteInput{Host: "files.example.net", App: "drift", Target: h.immich + ":8090", Home: true, Public: true, KeyedDoors: true})
	if rec.Code != http.StatusCreated {
		t.Fatal(rec.Body)
	}
}

func (h *gateHarness) forwardAs(t *testing.T, token, host string) (cookie *http.Cookie, grantCode int) {
	t.Helper()
	g := h.do("POST", "/api/yard/auth/forward/grant", token, grantRequest{RD: withState("https://" + host + "/inbox")})
	if g.Code != http.StatusOK {
		return nil, g.Code
	}
	var gr grantResponse
	if err := json.Unmarshal(g.Body.Bytes(), &gr); err != nil {
		t.Fatal(err)
	}
	rec := h.forward("GET", callbackUpstreamPath+"?"+mustParse(t, gr.URL).RawQuery, func(r *http.Request) {
		r.Header.Set("X-Forwarded-Host", host)
		r.Header.Set("X-Forwarded-For", "203.0.113.9")
	})
	cs := faCookies(rec.Result().Cookies())
	if len(cs) != 1 {
		t.Fatalf("callback: %d", rec.Code)
	}
	return cs[0], g.Code
}

func (h *gateHarness) verifyWith(cookie *http.Cookie, host string) *httptest.ResponseRecorder {
	return h.forward("GET", VerifyPath, func(r *http.Request) {
		asBrowser(host, "/inbox")(r)
		r.Header.Set("X-Forwarded-For", "203.0.113.9")
		if cookie != nil {
			r.AddCookie(cookie)
		}
	})
}

func TestForwardAuthForMembersFollowsTheMatrixOnEveryRequest(t *testing.T) {
	h := newGateHarness(t)
	h.setGate(t, true, "signin.example.net")
	if rec := h.suiteRoute("mail.example.net", func(r *RouteInput) { r.Public = true }); rec.Code != http.StatusCreated {
		t.Fatal(rec.Body)
	}
	// Without the tick: the grant is refused.
	if _, code := h.forwardAs(t, h.memberT, "mail.example.net"); code != http.StatusForbidden {
		t.Fatalf("grant without the tick: %d", code)
	}
	// With the tick (any role): the whole flow works and verify names the person.
	h.people.set(h.samID, "harbour", true)
	cookie, code := h.forwardAs(t, h.memberT, "mail.example.net")
	if code != http.StatusOK {
		t.Fatalf("grant with the tick: %d", code)
	}
	rec := h.verifyWith(cookie, "mail.example.net")
	if rec.Code != http.StatusNoContent || rec.Header().Get("X-Yard-User") != "sam" {
		t.Fatalf("member with the tick: %d %q", rec.Code, rec.Header().Get("X-Yard-User"))
	}
	// The tick is removed mid-session: refused on the very next request, with the same cookie.
	h.people.set(h.samID, "harbour", false)
	rec = h.verifyWith(cookie, "mail.example.net")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("after the tick was removed: %d", rec.Code)
	}
	// And back again.
	h.people.set(h.samID, "harbour", true)
	if rec := h.verifyWith(cookie, "mail.example.net"); rec.Code != http.StatusNoContent {
		t.Fatalf("tick restored: %d", rec.Code)
	}
	// A tick for another app does not open this one.
	h.people.set(h.samID, "harbour", false)
	h.people.set(h.samID, "drift", true)
	if rec := h.verifyWith(cookie, "mail.example.net"); rec.Code != http.StatusForbidden {
		t.Fatalf("another app's tick: %d", rec.Code)
	}
	// Without a cookie a browser is sent to the public sign-in name, not to Yard's own name.
	rec = h.verifyWith(nil, "mail.example.net")
	if loc := rec.Header().Get("Location"); rec.Code != http.StatusFound || !strings.HasPrefix(loc, "https://signin.example.net/forward-auth?rd=") {
		t.Fatalf("anonymous on a public suite name: %d %q", rec.Code, loc)
	}
}

func TestAdminsKeepTodaysBehaviourOnNonSuiteRoutes(t *testing.T) {
	h := newGateHarness(t)
	h.forwardAuthRoute(t) // docs.local, not a suite app
	cookie, code := h.forwardAs(t, h.adminTok, "docs.local")
	if code != http.StatusOK {
		t.Fatalf("admin grant: %d", code)
	}
	if rec := h.verifyWith(cookie, "docs.local"); rec.Code != http.StatusNoContent || rec.Header().Get("X-Yard-User") != "jelle" {
		t.Fatalf("admin on a non-suite route: %d", rec.Code)
	}
	// The matrix plays no part there: ticking every app for a member opens nothing outside the suite.
	h.people.set(h.samID, "harbour", true)
	if _, code := h.forwardAs(t, h.memberT, "docs.local"); code != http.StatusForbidden {
		t.Errorf("member grant on a non-suite route: %d", code)
	}
	// Anonymous: Yard's own name still hosts the sign-in for non-suite routes.
	rec := h.verifyWith(nil, "docs.local")
	if loc := rec.Header().Get("Location"); !strings.HasPrefix(loc, "https://orchard.local/forward-auth?rd=") {
		t.Errorf("anonymous: %q", loc)
	}
}

func TestGateScopedSessionsPassSuiteRoutesAndAdminsPublicRoutes(t *testing.T) {
	h := newGateHarness(t)
	h.setGate(t, true, "signin.example.net")
	h.suiteRoute("mail.example.net", func(r *RouteInput) { r.Public = true })
	h.forwardAuthRoute(t)
	// An admin whose session is gate-scoped.
	h.people.tokens[h.adminTok] = auth.Principal{ID: h.adminID, Name: "jelle", Role: auth.RoleAdmin, Gate: true}
	h.people.set(h.adminID, "harbour", true)
	// A route at home only stays closed to a gate session.
	if _, code := h.forwardAs(t, h.adminTok, "docs.local"); code != http.StatusForbidden {
		t.Errorf("gate-scoped admin grant on a non-suite route at home: %d", code)
	}
	cookie, code := h.forwardAs(t, h.adminTok, "mail.example.net")
	if code != http.StatusOK {
		t.Fatalf("gate-scoped admin on a suite route: %d", code)
	}
	if rec := h.verifyWith(cookie, "mail.example.net"); rec.Code != http.StatusNoContent {
		t.Errorf("verify: %d", rec.Code)
	}
	// A cookie obtained as a gate session does not open a non-suite route at home even if the host were forged: verify
	// judges the route, not the cookie.
	if rec := h.verifyWith(cookie, "docs.local"); rec.Code == http.StatusNoContent {
		t.Error("a gate cookie opened a non-suite route")
	}
}

func (h *gateHarness) publicAppRoute(t *testing.T) {
	t.Helper()
	rec := h.do("POST", "/api/yard/routes", h.adminTok, RouteInput{Host: "docs.example.net", App: "wiki", Target: "host:8000", Public: true, ForwardAuth: true, Checklist: Checklist{AdminBlocked: true}})
	if rec.Code != http.StatusCreated {
		t.Fatalf("public app route: %d %s", rec.Code, rec.Body)
	}
}

// Yard's sign-in in front of a public app that is not the suite's, through the gate, for admins only.
func TestPublicNonSuiteRouteBehindTheGate(t *testing.T) {
	h := newGateHarness(t)
	h.setGate(t, true, "signin.example.net")
	h.publicAppRoute(t)
	h.forwardAuthRoute(t) // docs.local, at home

	// The redirect goes to the gate's sign-in name for the public route, to Yard's own name for the route at home.
	rec := h.verifyWith(nil, "docs.example.net")
	if loc := rec.Header().Get("Location"); rec.Code != http.StatusFound || !strings.HasPrefix(loc, "https://signin.example.net/forward-auth?rd="+url.QueryEscape("https://docs.example.net/inbox")) {
		t.Fatalf("anonymous on a public app: %d %q", rec.Code, loc)
	}
	rec = h.verifyWith(nil, "docs.local")
	if loc := rec.Header().Get("Location"); !strings.HasPrefix(loc, "https://orchard.local/forward-auth?rd=") {
		t.Errorf("anonymous on a route at home: %q", loc)
	}

	// An admin with a gate-scoped session gets in, and verify names them.
	h.people.tokens[h.adminTok] = auth.Principal{ID: h.adminID, Name: "jelle", Role: auth.RoleAdmin, Gate: true}
	cookie, code := h.forwardAs(t, h.adminTok, "docs.example.net")
	if code != http.StatusOK {
		t.Fatalf("gate-scoped admin grant: %d", code)
	}
	if rec := h.verifyWith(cookie, "docs.example.net"); rec.Code != http.StatusNoContent || rec.Header().Get("X-Yard-User") != "jelle" {
		t.Fatalf("gate-scoped admin on a public app: %d", rec.Code)
	}
	// A member only when the matrix ticks the app, from the internet through a gate session as at home.
	h.people.tokens[h.memberT] = auth.Principal{ID: h.samID, Name: "sam", Role: auth.RoleMember, Gate: true}
	h.people.set(h.samID, "harbour", true) // a suite tick opens nothing outside the suite
	if _, code := h.forwardAs(t, h.memberT, "docs.example.net"); code != http.StatusForbidden {
		t.Errorf("gate-scoped member without the tick: %d", code)
	}
	h.people.set(h.samID, "wiki", true)
	mcookie, code := h.forwardAs(t, h.memberT, "docs.example.net")
	if code != http.StatusOK {
		t.Fatalf("gate-scoped member with the tick: %d", code)
	}
	if rec := h.verifyWith(mcookie, "docs.example.net"); rec.Code != http.StatusNoContent || rec.Header().Get("X-Yard-User") != "sam" {
		t.Fatalf("ticked member on a public app: %d", rec.Code)
	}
	// A gate session never opens a route at home, ticked or not.
	if rec := h.do("PATCH", "/api/yard/routes/"+routeID(t, h, "docs.local"), h.adminTok, RouteInput{Host: "docs.local", App: "wiki", Target: "host:8000", Home: true, ForwardAuth: true}); rec.Code != http.StatusOK {
		t.Fatalf("give docs.local the app: %d %s", rec.Code, rec.Body)
	}
	if _, code := h.forwardAs(t, h.memberT, "docs.local"); code != http.StatusForbidden {
		t.Errorf("gate-scoped member on a route at home: %d", code)
	}
	// The tick is taken away: the very next request is refused.
	h.people.set(h.samID, "wiki", false)
	if rec := h.verifyWith(mcookie, "docs.example.net"); rec.Code != http.StatusForbidden {
		t.Errorf("after the tick was removed: %d", rec.Code)
	}
	// The gate goes off: the admin's cookie stops working at once (fail closed), and the sign-in goes to a name the
	// internet cannot reach.
	if rec := h.setGate(t, false, ""); rec.Code != http.StatusOK {
		t.Fatalf("gate off: %d %s", rec.Code, rec.Body)
	}
	if rec := h.verifyWith(cookie, "docs.example.net"); rec.Code == http.StatusNoContent {
		t.Error("a gate session cookie opened a public app after the gate went off")
	}
	rec = h.verifyWith(nil, "docs.example.net")
	if loc := rec.Header().Get("Location"); !strings.HasPrefix(loc, "https://orchard.local/forward-auth?rd=") {
		t.Errorf("anonymous after the gate went off: %q", loc)
	}
	// The route is kept, public, with Yard's sign-in still in front.
	rec = h.do("GET", "/api/yard/routes", h.adminTok, nil)
	if !strings.Contains(rec.Body.String(), `"host":"docs.example.net"`) || !strings.Contains(rec.Body.String(), `"public":true`) {
		t.Errorf("route lost: %s", rec.Body)
	}
}

func routeID(t *testing.T, h *gateHarness, host string) string {
	t.Helper()
	rec, err := h.srv.App.FindFirstRecordByData("routes", "host", host)
	if err != nil {
		t.Fatal(err)
	}
	return rec.Id
}

// A member the matrix ticks for an app outside the suite opens its route at home with an ordinary session; admins
// always can; a member without the tick, or for a route with no app, cannot.
func TestMatrixTicksOpenAppsOutsideTheSuiteAtHome(t *testing.T) {
	h := newGateHarness(t)
	if rec := h.do("POST", "/api/yard/routes", h.adminTok, RouteInput{Host: "wiki.local", App: "wiki", Target: "host:8000", Home: true, ForwardAuth: true}); rec.Code != http.StatusCreated {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if _, code := h.forwardAs(t, h.memberT, "wiki.local"); code != http.StatusForbidden {
		t.Errorf("member without the tick: %d", code)
	}
	h.people.set(h.samID, "wiki", true)
	cookie, code := h.forwardAs(t, h.memberT, "wiki.local")
	if code != http.StatusOK {
		t.Fatalf("member with the tick: %d", code)
	}
	if rec := h.verifyWith(cookie, "wiki.local"); rec.Code != http.StatusNoContent {
		t.Errorf("verify, ticked member: %d", rec.Code)
	}
	h.people.set(h.samID, "wiki", false)
	if rec := h.verifyWith(cookie, "wiki.local"); rec.Code != http.StatusForbidden {
		t.Errorf("verify after the tick was removed: %d", rec.Code)
	}
	if _, code := h.forwardAs(t, h.adminTok, "wiki.local"); code != http.StatusOK {
		t.Errorf("admin without any tick: %d", code)
	}
}

func TestGateReadCountsThePublicRoutesThatNeedIt(t *testing.T) {
	h := newGateHarness(t)
	h.setGate(t, true, "signin.example.net")
	h.suiteRoute("mail.example.net", func(r *RouteInput) { r.Public = true })
	h.publicAppRoute(t)
	h.do("POST", "/api/yard/routes", h.adminTok, RouteInput{Host: "vault.example.net", Target: "host:8222", Public: true, Checklist: Checklist{AppLogin: true, AdminBlocked: true}})
	var res struct {
		Gate GateSettings `json:"gate"`
	}
	rec := h.do("GET", "/api/yard/network/gate", h.adminTok, nil)
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	g := res.Gate
	if len(g.PublicRoutes) != 2 || g.PublicRoutes[0] != "docs.example.net" || g.PublicRoutes[1] != "mail.example.net" {
		t.Errorf("publicRoutes = %v", g.PublicRoutes)
	}
}

func TestRefusePublicOnTheSignInName(t *testing.T) {
	h := newGateHarness(t)
	// refusedBy answers what RefusePublic said: 403 or 404 with its own words ("" when it let the request through).
	send := func(host, remote, xff, method, path string) int {
		req := httptest.NewRequest(method, "https://"+host+path, nil)
		req.RemoteAddr = remote
		if xff != "" {
			req.Header.Set("X-Forwarded-For", xff)
		}
		rec := h.srv.Do(req)
		if rec.Code == http.StatusNotFound && !strings.Contains(rec.Body.String(), `"Not found."`) {
			return 0 // the router's own 404: no handler in this test, the middleware let it through
		}
		return rec.Code
	}
	// Gate off: the name is nothing special, public clients are refused as ever.
	if got := send("signin.example.net", "127.0.0.1:1", "203.0.113.9", "GET", "/"); got != http.StatusForbidden {
		t.Errorf("gate off: %d", got)
	}
	h.setGate(t, true, "signin.example.net")
	for _, c := range []struct{ method, path string }{
		{"GET", "/"}, {"GET", "/forward-auth"}, {"GET", "/authorize"}, {"GET", "/assets/index-x.js"}, {"GET", "/icons/favicon.svg"},
		{"GET", "/api/yard/setup"}, {"GET", "/api/yard/me"}, {"POST", "/api/yard/auth/login"}, {"POST", "/api/yard/auth/logout"},
		{"POST", "/api/yard/auth/forward/grant"}, {"POST", "/api/yard/oidc/authorize"},
	} {
		for _, xff := range []string{"203.0.113.9", "192.168.1.9"} { // every client: the name is gated, not the address
			got := send("signin.example.net", "127.0.0.1:1", xff, c.method, c.path)
			if got == http.StatusNotFound || got == http.StatusForbidden && !strings.HasPrefix(c.path, "/api/yard/auth/forward/") {
				t.Errorf("%s %s from %s: %d, want it to pass the allowlist", c.method, c.path, xff, got)
			}
		}
	}
	for _, c := range []struct{ method, path string }{
		{"POST", "/"}, {"GET", "/password"}, {"POST", "/api/yard/me/password"}, {"GET", "/api/yard/account"}, {"POST", "/api/yard/account/two-step"},
		{"GET", "/api/yard/routes"}, {"POST", "/api/yard/setup/start"}, {"GET", "/api/yard/network/ca/root.crt"}, {"GET", "/_/"},
		{"POST", "/api/collections/users/auth-with-password"}, {"GET", "/api/yard/auth/verify"}, {"GET", "/api/yard/auth/forward/callback"},
		{"GET", "/api/yard/sessions"}, {"GET", "/ca"},
	} {
		for _, xff := range []string{"203.0.113.9", "192.168.1.9"} {
			if got := send("signin.example.net", "127.0.0.1:1", xff, c.method, c.path); got != http.StatusNotFound {
				t.Errorf("%s %s from %s: %d, want 404", c.method, c.path, xff, got)
			}
		}
	}
	// Only the proxy carries that name: a direct public peer is refused outright.
	if got := send("signin.example.net", "203.0.113.9:1", "", "GET", "/"); got != http.StatusForbidden {
		t.Errorf("direct public peer: %d", got)
	}
	// Another name from a public address is still refused, the gate or not.
	if got := send("orchard.local", "127.0.0.1:1", "203.0.113.9", "GET", "/api/yard/me"); got != http.StatusForbidden {
		t.Errorf("another name from outside: %d", got)
	}
}

// The ticks of an app outside the suite go with the app's last route that has Yard's sign-in (the next reconcile
// prunes them), so a later route that reuses the name does not open to people ticked long ago. A suite app's rows stay.
func TestAccessTicksGoWithTheLastForwardAuthRoute(t *testing.T) {
	h := newGateHarness(t)
	if rec := h.do("POST", "/api/yard/routes", h.adminTok, RouteInput{Host: "wiki.local", App: "wiki", Target: "host:8000", Home: true, ForwardAuth: true}); rec.Code != http.StatusCreated {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	col, _ := h.srv.App.FindCollectionByNameOrId("person_apps")
	for _, app := range []string{"wiki", "harbour"} {
		r := core.NewRecord(col)
		r.Set("person", h.samID)
		r.Set("app", app)
		r.Set("role", "member")
		if err := h.srv.App.Save(r); err != nil {
			t.Fatal(err)
		}
	}
	count := func(app string) int {
		rows, _ := h.srv.App.FindRecordsByFilter("person_apps", "app = {:a}", "", 0, 0, dbx.Params{"a": app})
		return len(rows)
	}
	if err := h.svc.Reconcile(context.Background(), "test"); err != nil {
		t.Fatal(err)
	}
	if count("wiki") != 1 {
		t.Fatalf("tick pruned while the route stands")
	}
	if rec := h.do("DELETE", "/api/yard/routes/"+routeID(t, h, "wiki.local"), h.adminTok, nil); rec.Code != http.StatusNoContent && rec.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	if count("wiki") != 0 || count("harbour") != 1 {
		t.Errorf("wiki ticks %d, harbour ticks %d", count("wiki"), count("harbour"))
	}
}
