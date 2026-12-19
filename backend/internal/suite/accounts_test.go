// @file accounts_test.go
// @description Tests of the suite accounts side: the managed variables at install and for installed apps, the sign-in endpoint (every validation branch, the token under the derived key, no access, member allowed, audit), the access matrix endpoints, and the push and reconcile against a fake app on 127.0.0.1 (push key, bodies, failed pushes shown as not sent and retried, an app that predates the contract, removal with keep or delete).
// Used by: go test.
package suite

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/jessevl/frameer/go/suitetoken"

	"yard/internal/auth"
)

// suiteFake is an app that serves the claim and the suite routes of the contract.
type suiteFake struct {
	*httptest.Server
	mu       sync.Mutex
	reqs     []suiteReq
	status   int // 0 = serve normally; else every suite route answers this status
	existing []map[string]any
	noConfig bool // the app predates PUT /api/suite/config
}

type suiteReq struct {
	Method, Path, Query, Auth string
	Body                      map[string]any
}

func newSuiteFake(t *testing.T) *suiteFake {
	f := &suiteFake{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/setup/claim" {
			okAnswer(0, w, r)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		f.reqs = append(f.reqs, suiteReq{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization"), body})
		st := f.status
		existing := f.existing
		noConfig := f.noConfig
		f.mu.Unlock()
		if r.URL.Path == "/api/suite/config" && noConfig {
			http.NotFound(w, r)
			return
		}
		if st != 0 {
			w.WriteHeader(st)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/suite/config" && r.Method == "PUT":
			_ = json.NewEncoder(w).Encode(body)
		case r.URL.Path == "/api/suite/roles":
			_, _ = w.Write([]byte(`{"roles":{"admin":"Household settings","member":"Own data"}}`))
		case r.URL.Path == "/api/suite/people" && r.Method == "GET":
			_ = json.NewEncoder(w).Encode(map[string]any{"people": existing})
		case strings.HasPrefix(r.URL.Path, "/api/suite/people/") && r.Method == "PUT":
			_ = json.NewEncoder(w).Encode(body)
		case r.Method == "DELETE":
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *suiteFake) setStatus(s int) { f.mu.Lock(); f.status = s; f.mu.Unlock() }

func (f *suiteFake) calls(method string) []suiteReq {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []suiteReq
	for _, r := range f.reqs {
		if r.Method == method && strings.HasPrefix(r.Path, "/api/suite/people") {
			out = append(out, r)
		}
	}
	return out
}

// configCalls are the PUT /api/suite/config requests, oldest first.
func (f *suiteFake) configCalls() []suiteReq {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []suiteReq
	for _, r := range f.reqs {
		if r.Path == "/api/suite/config" {
			out = append(out, r)
		}
	}
	return out
}

func (f *suiteFake) reset() { f.mu.Lock(); f.reqs = nil; f.mu.Unlock() }

func (f *suiteFake) port() int { return (&fakeApp{Server: f.Server}).port() }

// accountsHarness has Drift installed and managed, an owner, an admin and a member.
type accountsHarness struct {
	*harness
	app                                     *suiteFake
	secret                                  string
	owner, ownerTok, sam, samTok, jo, joTok string
}

func (h *harness) person(t *testing.T, name, role string, owner bool) (id, tok string) {
	t.Helper()
	col, err := h.srv.App.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	u := core.NewRecord(col)
	u.Set("linuxName", name)
	u.Set("name", strings.ToUpper(name[:1])+name[1:])
	u.Set("email", name+"@example.com")
	u.Set("role", role)
	u.Set("owner", owner)
	u.SetPassword("a long password for " + name)
	if err := h.srv.App.Save(u); err != nil {
		t.Fatal(err)
	}
	tok, err = u.NewAuthToken()
	if err != nil {
		t.Fatal(err)
	}
	return u.Id, tok
}

func newAccountsHarness(t *testing.T) *accountsHarness {
	t.Helper()
	f := newSuiteFake(t)
	h := newHarness(t, map[string]int{"drift": f.port(), "harbour": newFakeApp(t, okAnswer).port()})
	withYard(h, "https://orchard.local")
	a := &accountsHarness{harness: h, app: f}
	a.owner, a.ownerTok = h.person(t, "owen", auth.RoleAdmin, true)
	a.sam, a.samTok = h.person(t, "mia", auth.RoleMember, false)
	a.jo, a.joTok = h.person(t, "jo", auth.RoleAdmin, false)
	installAt(t, h, "drift", "")
	h.svc.Flush()
	m := regexp.MustCompile(`DRIFT_SUITE_SECRET=([0-9a-f]{64})`).FindStringSubmatch(h.envOf(t, "drift"))
	if m == nil {
		t.Fatalf("no suite secret in .env:\n%s", h.envOf(t, "drift"))
	}
	a.secret = m[1]
	f.reset()
	return a
}

func TestInstallWritesManagedVariables(t *testing.T) {
	a := newAccountsHarness(t)
	env := a.envOf(t, "drift")
	if !strings.Contains(env, "DRIFT_YARD_URL=https://orchard.local\n") {
		t.Errorf("env lacks the address:\n%s", env)
	}
	text := mustCompose(t, a.harness, "drift")
	for _, n := range []string{"DRIFT_YARD_URL", "DRIFT_SUITE_SECRET"} {
		if !strings.Contains(text, "      "+n+": ${"+n+"}\n") {
			t.Errorf("compose lacks %s", n)
		}
	}
	// The secret is sealed, never in the audit log or an API answer.
	if strings.Contains(a.everythingYardKeeps(t), a.secret) {
		t.Error("the suite secret leaked into a record or an answer")
	}
}

func TestInstallWithoutAddressStaysStandalone(t *testing.T) {
	h := newHarness(t, ports("harbour")(t))
	installAt(t, h, "harbour", "")
	if env := h.envOf(t, "harbour"); strings.Contains(env, "SUITE_SECRET") || strings.Contains(env, "YARD_URL") {
		t.Errorf("an app without a known Yard address is managed:\n%s", env)
	}
}

func TestInstalledAppWithoutManagedVariablesGetsThem(t *testing.T) {
	h := newHarness(t, ports("harbour")(t))
	installAt(t, h, "harbour", "")
	withYard(h, "https://orchard.local")
	h.svc.SyncAll("system")
	awaitSuiteApps(t, h, 1)
	env := h.envOf(t, "harbour")
	if !strings.Contains(env, "HARBOUR_YARD_URL=https://orchard.local\n") || !regexp.MustCompile(`HARBOUR_SUITE_SECRET=[0-9a-f]{64}\n`).MatchString(env) {
		t.Fatalf("env:\n%s", env)
	}
	secret := regexp.MustCompile(`HARBOUR_SUITE_SECRET=(\w+)`).FindStringSubmatch(env)[1]
	// A new address changes YARD_URL only; the secret stays.
	withYard(h, "https://box.local")
	h.svc.SyncAll("system")
	awaitSuiteApps(t, h, 2)
	env = h.envOf(t, "harbour")
	if !strings.Contains(env, "HARBOUR_YARD_URL=https://box.local\n") || !strings.Contains(env, "HARBOUR_SUITE_SECRET="+secret+"\n") {
		t.Fatalf("env after the address changed:\n%s", env)
	}
}

func (a *accountsHarness) authorize(tok string, mod func(q map[string]string)) *httptest.ResponseRecorder {
	q := map[string]string{"client_id": "drift", "redirect_uri": "https://drift.local/suite/callback", "response_type": "id_token",
		"response_mode": "fragment", "scope": "openid profile email", "state": "st4te", "nonce": "n0nce"}
	if mod != nil {
		mod(q)
	}
	return a.do("POST", "/api/yard/oidc/authorize", tok, q)
}

func (a *accountsHarness) grant(t *testing.T, person, role string) {
	t.Helper()
	res := a.do("PUT", "/api/yard/access/"+person, a.ownerTok, map[string]any{"apps": map[string]string{"drift": role}})
	if res.Code != http.StatusOK {
		t.Fatalf("grant = %d: %s", res.Code, res.Body)
	}
	a.svc.Flush()
}

func TestAuthorizeIssuesATokenUnderTheDerivedKey(t *testing.T) {
	a := newAccountsHarness(t)
	a.grant(t, a.sam, "member")
	res := a.authorize(a.samTok, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("authorize = %d: %s", res.Code, res.Body)
	}
	var out struct{ Redirect string }
	_ = json.Unmarshal(res.Body.Bytes(), &out)
	base, frag, ok := strings.Cut(out.Redirect, "#")
	if !ok || base != "https://drift.local/suite/callback" {
		t.Fatalf("redirect = %q", out.Redirect)
	}
	v, _ := url.ParseQuery(frag)
	if v.Get("state") != "st4te" {
		t.Errorf("state = %q", v.Get("state"))
	}
	// Drift's own check of it (suitetoken's verifier with DRIFT_YARD_URL and its client id) accepts it.
	keys, _ := suitetoken.Derive(a.secret)
	c, err := appVerify(t, keys.Signin, v.Get("id_token"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Iss != "https://orchard.local" || c.Aud != "drift" || c.Sub != a.sam || c.Nonce != "n0nce" || c.Role != "member" || c.Name != "Mia" || c.Email != "mia@example.com" || c.Jti == "" {
		t.Errorf("claims = %+v", c)
	}
	if c.Exp != c.Iat+120 || time.Since(time.Unix(c.Iat, 0)) > time.Minute {
		t.Errorf("times: iat %d exp %d", c.Iat, c.Exp)
	}
	// The token is exactly suitetoken.Sign of its claims, whose bytes the golden vector pins (token_test.go).
	if again, err := suitetoken.Sign(c, keys.Signin); err != nil || again != v.Get("id_token") {
		t.Errorf("the token is not Sign(claims): %v", err)
	}
	// Another app's key does not verify it.
	if _, err := appVerify(t, make([]byte, 32), v.Get("id_token")); err == nil {
		t.Error("a wrong key verified the token")
	}
	// Audited without the token.
	log := a.everythingYardKeeps(t)
	if !strings.Contains(log, "suite.signin") || strings.Contains(log, v.Get("id_token")) {
		t.Error("sign-in not audited, or the token is in the log")
	}
}

func TestAuthorizeTheOwnerAlwaysHasTheApp(t *testing.T) {
	a := newAccountsHarness(t)
	res := a.authorize(a.ownerTok, nil)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), "id_token") {
		t.Fatalf("owner = %d: %s", res.Code, res.Body)
	}
	keys, _ := suitetoken.Derive(a.secret)
	var out struct{ Redirect string }
	_ = json.Unmarshal(res.Body.Bytes(), &out)
	_, frag, _ := strings.Cut(out.Redirect, "#")
	v, _ := url.ParseQuery(frag)
	if c, _ := appVerify(t, keys.Signin, v.Get("id_token")); c.Role != "owner" {
		t.Errorf("role = %q", c.Role)
	}
}

func TestAuthorizeNoAccessAndSignedOut(t *testing.T) {
	a := newAccountsHarness(t)
	res := a.authorize(a.samTok, nil)
	if res.Code != http.StatusForbidden || !strings.Contains(res.Body.String(), `"kind":"no-access"`) || !strings.Contains(res.Body.String(), `"owner":"Owen"`) || strings.Contains(res.Body.String(), "id_token") {
		t.Errorf("no access = %d: %s", res.Code, res.Body)
	}
	if res := a.authorize("", nil); res.Code != http.StatusUnauthorized {
		t.Errorf("signed out = %d", res.Code)
	}
	// Taking access away again refuses a new token.
	a.grant(t, a.sam, "member")
	a.grant(t, a.sam, "none")
	if res := a.authorize(a.samTok, nil); res.Code != http.StatusForbidden {
		t.Errorf("after none = %d", res.Code)
	}
}

func TestAuthorizeValidation(t *testing.T) {
	a := newAccountsHarness(t)
	a.grant(t, a.jo, "admin")
	long := strings.Repeat("x", 129)
	cases := []struct {
		name string
		mod  func(map[string]string)
		kind string
	}{
		{"unknown client", func(q map[string]string) { q["client_id"] = "nope" }, "client"},
		{"client not installed", func(q map[string]string) { q["client_id"] = "reel" }, "client"},
		{"foreign redirect", func(q map[string]string) { q["redirect_uri"] = "https://evil.example/suite/callback" }, "redirect"},
		{"wrong path", func(q map[string]string) { q["redirect_uri"] = "https://drift.local/other" }, "redirect"},
		{"query in redirect", func(q map[string]string) { q["redirect_uri"] = "https://drift.local/suite/callback?x=1" }, "redirect"},
		{"userinfo in redirect", func(q map[string]string) { q["redirect_uri"] = "https://drift.local@evil.example/suite/callback" }, "redirect"},
		{"plain http without the switch", func(q map[string]string) { q["redirect_uri"] = "http://drift.local/suite/callback" }, "redirect"},
		{"response_type", func(q map[string]string) { q["response_type"] = "code" }, "request"},
		{"response_mode", func(q map[string]string) { q["response_mode"] = "query" }, "request"},
		{"scope", func(q map[string]string) { q["scope"] = "openid" }, "request"},
		{"no state", func(q map[string]string) { q["state"] = "" }, "request"},
		{"long state", func(q map[string]string) { q["state"] = long }, "request"},
		{"no nonce", func(q map[string]string) { q["nonce"] = "" }, "request"},
		{"long nonce", func(q map[string]string) { q["nonce"] = long }, "request"},
	}
	for _, c := range cases {
		res := a.authorize(a.joTok, c.mod)
		if res.Code != http.StatusBadRequest || !strings.Contains(res.Body.String(), `"kind":"`+c.kind+`"`) || strings.Contains(res.Body.String(), "id_token") {
			t.Errorf("%s: %d %s", c.name, res.Code, res.Body)
		}
	}
	// The public address and a route's names are fine; plain HTTP once the route allows it.
	if res := a.authorize(a.joTok, func(q map[string]string) { q["redirect_uri"] = "https://DRIFT.local/suite/callback" }); res.Code != http.StatusOK {
		t.Errorf("case-insensitive host = %d", res.Code)
	}
	col, _ := a.srv.App.FindCollectionByNameOrId("routes")
	rt := core.NewRecord(col)
	rt.Set("host", "notes.local")
	rt.Set("app", "drift")
	rt.Set("target", "drift:8090")
	rt.Set("home", true)
	rt.Set("homeHttp", true)
	if err := a.srv.App.Save(rt); err != nil {
		t.Fatal(err)
	}
	for _, u := range []string{"https://notes.local/suite/callback", "http://notes.local/suite/callback"} {
		if res := a.authorize(a.joTok, func(q map[string]string) { q["redirect_uri"] = u }); res.Code != http.StatusOK {
			t.Errorf("%s = %d: %s", u, res.Code, res.Body)
		}
	}
}

func TestAccessEndpointsNeedAnAdmin(t *testing.T) {
	a := newAccountsHarness(t)
	for _, tok := range []string{"", a.samTok} {
		want := http.StatusUnauthorized
		if tok != "" {
			want = http.StatusForbidden
		}
		if res := a.do("GET", "/api/yard/access", tok, nil); res.Code != want {
			t.Errorf("GET access = %d, want %d", res.Code, want)
		}
		if res := a.do("PUT", "/api/yard/access/"+a.sam, tok, map[string]any{"apps": map[string]string{"drift": "admin"}}); res.Code != want {
			t.Errorf("PUT access = %d, want %d", res.Code, want)
		}
	}
}

func TestAccessMatrixAndPush(t *testing.T) {
	a := newAccountsHarness(t)
	a.grant(t, a.sam, "member")
	puts := a.app.calls("PUT")
	if len(puts) != 1 || puts[0].Path != "/api/suite/people/"+a.sam {
		t.Fatalf("pushes: %+v", puts)
	}
	if puts[0].Auth != "Suite "+pushKey(a.secret) {
		t.Errorf("authorization = %q", puts[0].Auth)
	}
	want := map[string]any{"name": "Mia", "email": "mia@example.com", "role": "member", "enabled": true}
	for k, v := range want {
		if puts[0].Body[k] != v {
			t.Errorf("body %s = %v, want %v", k, puts[0].Body[k], v)
		}
	}
	res := a.do("GET", "/api/yard/access", a.ownerTok, nil)
	var m struct {
		Apps   []AccessApp
		People []AccessPerson
	}
	_ = json.Unmarshal(res.Body.Bytes(), &m)
	if len(m.Apps) != 1 || m.Apps[0].ID != "drift" {
		t.Fatalf("apps = %+v", m.Apps)
	}
	for _, p := range m.People {
		cell := p.Apps["drift"]
		switch p.ID {
		case a.owner:
			if cell.Role != "owner" {
				t.Errorf("owner cell = %+v", cell)
			}
		case a.sam:
			if cell.Role != "member" || cell.State != "ok" {
				t.Errorf("sam cell = %+v", cell)
			}
		case a.jo:
			if cell.Role != "" {
				t.Errorf("jo cell = %+v", cell)
			}
		}
	}
	// Changing back to none sends enabled:false; the same value again sends nothing.
	a.app.reset()
	a.grant(t, a.sam, "none")
	a.grant(t, a.sam, "none")
	puts = a.app.calls("PUT")
	if len(puts) != 1 || puts[0].Body["enabled"] != false {
		t.Errorf("pushes after none: %+v", puts)
	}
	// The owner's access is fixed; unknown apps and roles are refused.
	if res := a.do("PUT", "/api/yard/access/"+a.owner, a.ownerTok, map[string]any{"apps": map[string]string{"drift": "member"}}); res.Code != http.StatusConflict {
		t.Errorf("owner = %d", res.Code)
	}
	if res := a.do("PUT", "/api/yard/access/"+a.sam, a.ownerTok, map[string]any{"apps": map[string]string{"reel": "member"}}); res.Code != http.StatusBadRequest {
		t.Errorf("not installed = %d", res.Code)
	}
	if res := a.do("PUT", "/api/yard/access/"+a.sam, a.ownerTok, map[string]any{"apps": map[string]string{"drift": "owner"}}); res.Code != http.StatusBadRequest {
		t.Errorf("owner role = %d", res.Code)
	}
}

func TestFailedPushIsShownAndRetried(t *testing.T) {
	a := newAccountsHarness(t)
	a.app.setStatus(http.StatusBadGateway)
	a.grant(t, a.sam, "admin")
	cell := func() AccessCell {
		res := a.do("GET", "/api/yard/access", a.ownerTok, nil)
		var m struct{ People []AccessPerson }
		_ = json.Unmarshal(res.Body.Bytes(), &m)
		for _, p := range m.People {
			if p.ID == a.sam {
				return p.Apps["drift"]
			}
		}
		return AccessCell{}
	}
	if c := cell(); c.State != "pending" || c.Role != "admin" {
		t.Fatalf("after failure: %+v", c)
	}
	a.app.setStatus(0)
	a.app.reset()
	a.svc.RetryPending()
	a.svc.Flush()
	if c := cell(); c.State != "ok" {
		t.Errorf("after retry: %+v", c)
	}
	// The reconcile sent everyone with access: the owner and Sam.
	subs := map[string]bool{}
	for _, r := range a.app.calls("PUT") {
		subs[r.Path] = true
	}
	if !subs["/api/suite/people/"+a.sam] || !subs["/api/suite/people/"+a.owner] || len(subs) != 2 {
		t.Errorf("reconcile pushed %v", subs)
	}
}

func TestAppThatPredatesTheContractIsNotRetried(t *testing.T) {
	a := newAccountsHarness(t)
	a.app.setStatus(http.StatusNotFound)
	a.grant(t, a.sam, "member")
	res := a.do("GET", "/api/yard/access", a.ownerTok, nil)
	var m struct{ Apps []AccessApp }
	_ = json.Unmarshal(res.Body.Bytes(), &m)
	if !m.Apps[0].Unsupported {
		t.Fatal("not marked unsupported")
	}
	a.app.reset()
	a.svc.RetryPending()
	a.grant(t, a.sam, "admin")
	a.svc.Flush()
	if n := len(a.app.reqs); n != 0 {
		t.Errorf("%d calls to an app that answered 404", n)
	}
	// A new deploy asks again, and the app is now new enough.
	a.app.setStatus(0)
	a.svc.ReconcileApp(Apps[1])
	a.svc.Flush()
	res = a.do("GET", "/api/yard/access", a.ownerTok, nil)
	_ = json.Unmarshal(res.Body.Bytes(), &m)
	if m.Apps[0].Unsupported || m.Apps[0].Roles["admin"] != "Household settings" {
		t.Errorf("after update: %+v", m.Apps[0])
	}
}

func TestReconcileDisablesLinkedPeopleWithoutAccess(t *testing.T) {
	a := newAccountsHarness(t)
	a.app.mu.Lock()
	a.app.existing = []map[string]any{{"sub": a.jo, "enabled": true}, {"sub": nil, "enabled": true}}
	a.app.mu.Unlock()
	a.svc.ReconcileApp(Apps[1])
	a.svc.Flush()
	var off, onJo int
	for _, r := range a.app.calls("PUT") {
		if r.Path == "/api/suite/people/"+a.jo && r.Body["enabled"] == false {
			off++
		}
		if strings.HasSuffix(r.Path, "/null") {
			onJo++
		}
	}
	if off != 1 || onJo != 0 {
		t.Errorf("disable pushes %d, null pushes %d", off, onJo)
	}
}

func TestNameChangeAndRemovalArePushed(t *testing.T) {
	a := newAccountsHarness(t)
	a.grant(t, a.sam, "member")
	a.app.reset()
	rec, _ := a.srv.App.FindRecordById("users", a.sam)
	rec.Set("name", "Miette")
	if err := a.srv.App.Save(rec); err != nil {
		t.Fatal(err)
	}
	a.svc.PersonChanged(a.sam)
	a.svc.PersonRemoved(a.jo, nil) // jo has no access: removal still goes to the app (unknown sub answers 204)
	a.svc.Flush()
	puts := a.app.calls("PUT")
	if len(puts) != 1 || puts[0].Body["name"] != "Miette" {
		t.Errorf("name push: %+v", puts)
	}
	a.app.reset()
	a.svc.PersonRemoved(a.sam, map[string]string{"drift": "delete"})
	a.svc.Flush()
	dels := a.app.calls("DELETE")
	if len(dels) != 1 || dels[0].Path != "/api/suite/people/"+a.sam || dels[0].Query != "data=delete" {
		t.Errorf("delete: %+v", dels)
	}
}

// An app outside the suite with a route behind Yard's sign-in gets a matrix column ("Can open" or nothing, admins
// always), which goes with its last such route.
func TestMatrixColumnForAnAppOutsideTheSuite(t *testing.T) {
	a := newAccountsHarness(t)
	col, err := a.srv.App.FindCollectionByNameOrId("routes")
	if err != nil {
		t.Fatal(err)
	}
	route := core.NewRecord(col)
	route.Set("host", "wiki.local")
	route.Set("app", "wiki")
	route.Set("target", "host:8000")
	route.Set("forwardAuth", true)
	if err := a.srv.App.Save(route); err != nil {
		t.Fatal(err)
	}
	read := func() (apps []AccessApp, people map[string]AccessPerson) {
		var m struct {
			Apps   []AccessApp
			People []AccessPerson
		}
		res := a.do("GET", "/api/yard/access", a.ownerTok, nil)
		_ = json.Unmarshal(res.Body.Bytes(), &m)
		people = map[string]AccessPerson{}
		for _, p := range m.People {
			people[p.ID] = p
		}
		return m.Apps, people
	}
	apps, people := read()
	if len(apps) != 2 || apps[1].ID != "wiki" || !apps[1].Other || apps[1].Roles["member"] != "Can open" {
		t.Fatalf("apps = %+v", apps)
	}
	if people[a.owner].Apps["wiki"].Role != "owner" || people[a.jo].Apps["wiki"].Role != "admin" || people[a.sam].Apps["wiki"].Role != "" {
		t.Errorf("cells = %+v", people)
	}
	put := func(person, role string) int {
		return a.do("PUT", "/api/yard/access/"+person, a.ownerTok, map[string]any{"apps": map[string]string{"wiki": role}}).Code
	}
	if code := put(a.sam, "member"); code != http.StatusOK {
		t.Fatalf("tick: %d", code)
	}
	if code := put(a.sam, "admin"); code != http.StatusBadRequest {
		t.Errorf("admin role in an app Yard does not manage: %d", code)
	}
	if code := put(a.jo, "member"); code != http.StatusBadRequest {
		t.Errorf("tick for an admin: %d", code)
	}
	if _, people = read(); people[a.sam].Apps["wiki"].Role != "member" {
		t.Errorf("tick not stored: %+v", people[a.sam].Apps["wiki"])
	}
	if puts := a.app.calls("PUT"); len(puts) != 0 {
		t.Errorf("a tick for an app outside the suite was pushed: %+v", puts)
	}
	// The last route with Yard's sign-in goes away: the column goes (the network service prunes the ticks).
	if err := a.srv.App.Delete(route); err != nil {
		t.Fatal(err)
	}
	if apps, _ = read(); len(apps) != 1 {
		t.Errorf("column still there: %+v", apps)
	}
}

// appVerify checks a token Yard issued to Drift the way Drift does: the kit's verifier with DRIFT_YARD_URL and "drift".
func appVerify(t *testing.T, key []byte, token string) (suitetoken.Claims, error) {
	t.Helper()
	v, err := suitetoken.NewVerifier(key, "https://orchard.local", "drift")
	if err != nil {
		t.Fatal(err)
	}
	return v.Verify(token, "n0nce")
}

// pushKey is the push key of an app's suite secret.
func pushKey(secret string) string {
	k, _ := suitetoken.Derive(secret)
	return k.Push
}
