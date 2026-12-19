// @file gate_test.go
// @description Tests for sign-in on the gate: the second factor is required for everyone on the sign-in name, a gate-scoped session works only on the sign-in name's own paths and is refused everywhere else, the gate turning off kills such sessions, and outside sign-ins are audited with the address.
package auth

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"
)

const gateHost = "signin.example.net"

func probes(r *router.Router[*core.RequestEvent]) {
	r.GET("/api/yard/probe-admin", func(e *core.RequestEvent) error {
		if err := RequireAdmin(e); err != nil {
			return err
		}
		return e.NoContent(http.StatusNoContent)
	})
	r.GET("/api/yard/probe-user", func(e *core.RequestEvent) error {
		if err := RequireUser(e); err != nil {
			return err
		}
		return e.NoContent(http.StatusNoContent)
	})
}

// openGate switches the gate on in the settings record.
func (h *harness) openGate(on bool) {
	h.t.Helper()
	rec, err := h.srv.App.FindFirstRecordByFilter("settings", "id != ''")
	if err != nil {
		h.t.Fatal(err)
	}
	rec.Set("gateEnabled", on)
	rec.Set("gateHost", gateHost)
	if err := h.srv.App.Save(rec); err != nil {
		h.t.Fatal(err)
	}
}

// member creates a member with a password and, when withTOTP, a sealed authenticator; it returns the plain secret.
func (h *harness) member(name string, withTOTP bool) (secret string) {
	h.t.Helper()
	users, _ := h.srv.App.FindCollectionByNameOrId("users")
	u := core.NewRecord(users)
	u.Set("linuxName", name)
	u.Set("name", name)
	u.Set("email", name+"@example.com")
	u.Set("role", RoleMember)
	u.SetPassword("a member password")
	if withTOTP {
		var err error
		secret, err = newTOTPSecret()
		if err != nil {
			h.t.Fatal(err)
		}
		sealed, err := h.svc.SealSecret(secret)
		if err != nil {
			h.t.Fatal(err)
		}
		u.Set("totpSecret", sealed)
	}
	if err := h.srv.App.Save(u); err != nil {
		h.t.Fatal(err)
	}
	return secret
}

// send makes a request as a client at addr (through the proxy) to host.
func (h *harness) send(method, host, addr, path, token string, body any) (*httptest.ResponseRecorder, map[string]any) {
	h.t.Helper()
	var rd *bytes.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		rd = bytes.NewReader(raw)
	} else {
		rd = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, "https://"+host+path, rd)
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "127.0.0.1:4000"
	req.Header.Set("X-Forwarded-For", addr)
	if token != "" {
		req.Header.Set("Authorization", token)
	}
	rec := h.srv.Do(req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out
}

func (h *harness) gateLogin(name, password, secret, addr string) (*httptest.ResponseRecorder, map[string]any) {
	h.t.Helper()
	h.clock.add(30 * time.Second)
	body := map[string]string{"name": name, "password": password}
	if secret != "" {
		body["code"] = h.code(secret)
	}
	return h.send(http.MethodPost, gateHost, addr, "/api/yard/auth/login", "", body)
}

func TestGateSignInNeedsTwoStepForMembersToo(t *testing.T) {
	h := newHarness(t, probes)
	h.setUp("jelle", "a long password")
	h.openGate(true)
	h.member("mia", false)
	rec, out := h.gateLogin("mia", "a member password", "", "203.0.113.9")
	if rec.Code != http.StatusBadRequest || out["message"] != genericLoginError {
		t.Fatalf("a member without two-step on the gate gets the wrong-password answer: %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "token") {
		t.Fatal("no token for a refused sign-in")
	}
	// The same member signs in at home, on Yard's own name.
	if rec, _ := h.send(http.MethodPost, "orchard.local", "192.168.1.5", "/api/yard/auth/login", "", map[string]string{"name": "mia", "password": "a member password"}); rec.Code != http.StatusOK {
		t.Fatalf("member without two-step at home: %d %s", rec.Code, rec.Body)
	}
	// A wrong password gets the very same answer: nothing tells whether the password was right.
	rec2, out2 := h.gateLogin("mia", "nope nope nope", "", "203.0.113.9")
	if rec2.Code != rec.Code || out2["message"] != out["message"] || rec2.Body.String() != rec.Body.String() {
		t.Fatalf("wrong password differs: %d %s vs %d %s", rec2.Code, rec2.Body, rec.Code, rec.Body)
	}
}

func TestGateScopedSessionOnlyDoesTheSignInNamesJobs(t *testing.T) {
	h := newHarness(t, probes)
	adminSecret, _ := h.setUp("jelle", "a long password")
	memberSecret := h.member("mia", true)
	h.openGate(true)

	for name, c := range map[string]struct{ user, pass, secret string }{
		"admin":  {"jelle", "a long password", adminSecret},
		"member": {"mia", "a member password", memberSecret},
	} {
		rec, out := h.gateLogin(c.user, c.pass, c.secret, "203.0.113.9")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s gate sign-in: %d %s", name, rec.Code, rec.Body)
		}
		token, _ := out["token"].(string)
		if !isGateToken(token) {
			t.Fatalf("%s: the token is not gate-scoped", name)
		}
		// Allowed on the sign-in name.
		if rec, _ := h.send(http.MethodGet, gateHost, "203.0.113.9", "/api/yard/me", token, nil); rec.Code != http.StatusOK {
			t.Errorf("%s: me on the gate: %d", name, rec.Code)
		}
		// Refused everywhere else: admin and member surfaces, probes, PocketBase's own API, and the same paths at home.
		for _, p := range []string{"/api/yard/probe-admin", "/api/yard/probe-user", "/api/yard/sessions", "/api/yard/audit", "/api/collections/users/auth-refresh"} {
			for _, host := range []string{gateHost, "orchard.local"} {
				method := http.MethodGet
				if strings.HasSuffix(p, "auth-refresh") {
					method = http.MethodPost
				}
				rec, _ := h.send(method, host, "192.168.1.5", p, token, nil)
				if rec.Code != http.StatusUnauthorized && rec.Code != http.StatusForbidden {
					t.Errorf("%s: %s on %s answered %d, want a refusal", name, p, host, rec.Code)
				}
			}
		}
		// The central rule also covers a handler that forgot to be listed: RequireUser alone refuses on a path off the list.
		if rec, _ := h.send(http.MethodGet, "orchard.local", "192.168.1.5", "/api/yard/probe-user", token, nil); rec.Code == http.StatusNoContent {
			t.Errorf("%s: a member API accepted a gate-scoped session", name)
		}
		// Signing out is allowed, and ends it.
		if rec, _ := h.send(http.MethodPost, gateHost, "203.0.113.9", "/api/yard/auth/logout", token, nil); rec.Code != http.StatusNoContent {
			t.Errorf("%s: logout: %d", name, rec.Code)
		}
	}
}

func TestGateSessionsDieWithTheGate(t *testing.T) {
	h := newHarness(t, probes)
	secret, _ := h.setUp("jelle", "a long password")
	h.openGate(true)
	rec, out := h.gateLogin("jelle", "a long password", secret, "203.0.113.9")
	if rec.Code != http.StatusOK {
		t.Fatalf("sign-in: %d %s", rec.Code, rec.Body)
	}
	token := out["token"].(string)
	if p, ok := h.svc.VerifyPrincipal(token); !ok || !p.Gate || p.Role != RoleAdmin {
		t.Fatalf("principal: %+v %v", p, ok)
	}
	h.openGate(false)
	if _, ok := h.svc.VerifyPrincipal(token); ok {
		t.Error("a gate-scoped token must not verify with the gate off")
	}
	if rec, _ := h.send(http.MethodGet, gateHost, "203.0.113.9", "/api/yard/me", token, nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("me with the gate off: %d", rec.Code)
	}
	// With the gate off a sign-in on that name makes an ordinary session, not a gate one.
	h.clock.add(time.Minute)
	rec, out = h.send(http.MethodPost, gateHost, "192.168.1.5", "/api/yard/auth/login", "", map[string]string{"name": "jelle", "password": "a long password", "code": h.code(secret)})
	if rec.Code != http.StatusOK || isGateToken(out["token"].(string)) {
		t.Errorf("gate off: %d gate=%v", rec.Code, isGateToken(out["token"].(string)))
	}
}

func TestOrdinarySessionIsNotGateScoped(t *testing.T) {
	h := newHarness(t, probes)
	secret, _ := h.setUp("jelle", "a long password")
	h.openGate(true)
	h.clock.add(time.Minute)
	rec, out := h.send(http.MethodPost, "orchard.local", "192.168.1.5", "/api/yard/auth/login", "", map[string]string{"name": "jelle", "password": "a long password", "code": h.code(secret)})
	if rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	token := out["token"].(string)
	if isGateToken(token) {
		t.Fatal("a home sign-in must not be gate-scoped")
	}
	if rec, _ := h.send(http.MethodGet, "orchard.local", "192.168.1.5", "/api/yard/probe-admin", token, nil); rec.Code != http.StatusNoContent {
		t.Errorf("admin at home: %d", rec.Code)
	}
}

func TestLoginBackoffPerName(t *testing.T) {
	h := newHarness(t, probes)
	h.setUp("jelle", "a long password")
	h.member("mia", false)
	h.openGate(true)
	// Outside tries (public addresses, the sign-in name) wait; spread over addresses so the per-address limiter is not
	// what stops this. Name and e-mail share one counter.
	for i := 0; i < backoffFree+1; i++ {
		name := "mia"
		if i%2 == 1 {
			name = "mia@example.com"
		}
		rec, _ := h.send(http.MethodPost, "orchard.local", "203.0.113."+string(rune('1'+i)), "/api/yard/auth/login", "", map[string]string{"name": name, "password": "wrong wrong"})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("try %d: %d", i, rec.Code)
		}
	}
	for _, name := range []string{"mia", "mia@example.com"} {
		rec, out := h.send(http.MethodPost, "orchard.local", "203.0.113.99", "/api/yard/auth/login", "", map[string]string{"name": name, "password": "a member password"})
		if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" || out["message"] != waitLoginError {
			t.Fatalf("%s: a name that failed too often waits, e-mail and name alike: %d %s", name, rec.Code, rec.Body)
		}
	}
	// Outside failures never delay a sign-in at home or on the tailnet.
	for _, addr := range []string{"192.168.1.9", "100.64.0.7"} {
		if rec, _ := h.send(http.MethodPost, "orchard.local", addr, "/api/yard/auth/login", "", map[string]string{"name": "mia", "password": "a member password"}); rec.Code != http.StatusOK {
			t.Fatalf("home sign-in from %s delayed by outside failures: %d %s", addr, rec.Code, rec.Body)
		}
	}
	// Failures at home are not counted either.
	for i := 0; i < backoffFree+2; i++ {
		h.send(http.MethodPost, "orchard.local", "192.168.1."+string(rune('1'+i)), "/api/yard/auth/login", "", map[string]string{"name": "jelle", "password": "wrong wrong"})
	}
	if rec, _ := h.send(http.MethodPost, "orchard.local", "192.168.1.9", "/api/yard/auth/login", "", map[string]string{"name": "jelle", "password": "wrong wrong"}); rec.Code != http.StatusBadRequest {
		t.Fatalf("home failures must not make a name wait: %d", rec.Code)
	}
	// A name nobody has gets the same answer after the same outside tries.
	for i := 0; i < backoffFree+1; i++ {
		h.send(http.MethodPost, "orchard.local", "203.0.114."+string(rune('1'+i)), "/api/yard/auth/login", "", map[string]string{"name": "ghost", "password": "wrong wrong"})
	}
	rec, out := h.send(http.MethodPost, "orchard.local", "203.0.114.9", "/api/yard/auth/login", "", map[string]string{"name": "ghost", "password": "wrong wrong"})
	if rec.Code != http.StatusTooManyRequests || out["message"] != waitLoginError {
		t.Fatalf("unknown name: %d %s", rec.Code, rec.Body)
	}
	// No lockout: the wait ends by itself and the right password then signs in from outside too.
	h.clock.add(time.Minute + time.Second)
	if rec, _ := h.send(http.MethodPost, "orchard.local", "203.0.113.99", "/api/yard/auth/login", "", map[string]string{"name": "mia", "password": "a member password"}); rec.Code != http.StatusOK {
		t.Fatalf("after the wait: %d %s", rec.Code, rec.Body)
	}
}

// ordinaryLogin signs in at home and returns the token.
func (h *harness) ordinaryLogin(name, password, secret string) string {
	h.t.Helper()
	h.clock.add(30 * time.Second)
	body := map[string]string{"name": name, "password": password}
	if secret != "" {
		body["code"] = h.code(secret)
	}
	rec, out := h.send(http.MethodPost, "orchard.local", "192.168.1.5", "/api/yard/auth/login", "", body)
	if rec.Code != http.StatusOK {
		h.t.Fatalf("home sign-in: %d %s", rec.Code, rec.Body)
	}
	return out["token"].(string)
}

func sessionItems(t *testing.T, out map[string]any) []map[string]any {
	t.Helper()
	var items []map[string]any
	for _, it := range out["items"].([]any) {
		items = append(items, it.(map[string]any))
	}
	return items
}

func TestGateSessionLifetimeIdleAndMarker(t *testing.T) {
	h := newHarness(t, probes)
	secret, _ := h.setUp("jelle", "a long password")
	h.openGate(true)
	rec, out := h.gateLogin("jelle", "a long password", secret, "203.0.113.9")
	if rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	gateToken := out["token"].(string)
	home := h.ordinaryLogin("jelle", "a long password", secret)

	// The Sessions list marks the gate session and only it.
	rec, out = h.send(http.MethodGet, "orchard.local", "192.168.1.5", "/api/yard/sessions", home, nil)
	if rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	gates, ordinary := 0, 0
	var gateID string
	for _, it := range sessionItems(t, out) {
		if it["gate"] == true {
			gates++
			gateID = it["id"].(string)
			exp, _ := time.Parse(time.RFC3339Nano, it["expires"].(string))
			if d := exp.Sub(h.clock.now()); d > gateSessionLifetime+time.Minute || d < gateSessionLifetime-time.Minute {
				t.Errorf("gate session lifetime %v, want %v", d, gateSessionLifetime)
			}
		} else {
			ordinary++
		}
	}
	if gates != 1 || ordinary != 2 {
		t.Fatalf("gate=%d ordinary=%d", gates, ordinary)
	}

	// Idle: used within the idle time it lives on; unused for longer it ends. The ordinary session is unaffected.
	h.clock.add(gateSessionIdleTimeout - time.Hour)
	if rec, _ := h.send(http.MethodGet, gateHost, "203.0.113.9", "/api/yard/me", gateToken, nil); rec.Code != http.StatusOK {
		t.Fatalf("within idle: %d", rec.Code)
	}
	h.clock.add(gateSessionIdleTimeout - time.Hour)
	if rec, _ := h.send(http.MethodGet, gateHost, "203.0.113.9", "/api/yard/me", gateToken, nil); rec.Code != http.StatusOK {
		t.Fatalf("a used session must not idle out: %d", rec.Code)
	}
	h.clock.add(gateSessionIdleTimeout + time.Minute)
	if rec, _ := h.send(http.MethodGet, gateHost, "203.0.113.9", "/api/yard/me", gateToken, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("idle gate session: %d", rec.Code)
	}
	if _, ok := h.svc.VerifyPrincipal(gateToken); ok {
		t.Error("an idle gate session must not pass verify")
	}
	if rec, _ := h.send(http.MethodGet, "orchard.local", "192.168.1.5", "/api/yard/me", home, nil); rec.Code != http.StatusOK {
		t.Fatalf("the ordinary session has the long idle time: %d", rec.Code)
	}

	// The cap: used all the time, a gate session still ends after 7 days.
	h.clock.add(time.Minute)
	rec, out = h.gateLogin("jelle", "a long password", secret, "203.0.113.9")
	if rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	capped := out["token"].(string)
	for i := 0; i < 15; i++ {
		h.clock.add(11 * time.Hour)
		if _, ok := h.svc.VerifyPrincipal(capped); !ok {
			t.Fatalf("step %d: still within the cap", i)
		}
	}
	h.clock.add(11 * time.Hour)
	if _, ok := h.svc.VerifyPrincipal(capped); ok {
		t.Error("a gate session must end after 7 days however much it is used")
	}
	_ = gateID
}

func TestRevokingAndPasswordChangeEndAGateSession(t *testing.T) {
	h := newHarness(t, probes)
	secret, _ := h.setUp("jelle", "a long password")
	h.openGate(true)
	rec, out := h.gateLogin("jelle", "a long password", secret, "203.0.113.9")
	if rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	gateToken := out["token"].(string)
	home := h.ordinaryLogin("jelle", "a long password", secret)

	_, list := h.send(http.MethodGet, "orchard.local", "192.168.1.5", "/api/yard/sessions", home, nil)
	for _, it := range sessionItems(t, list) {
		if it["gate"] == true {
			if rec, _ := h.send(http.MethodDelete, "orchard.local", "192.168.1.5", "/api/yard/sessions/"+it["id"].(string), home, nil); rec.Code != http.StatusNoContent {
				t.Fatalf("revoke: %d %s", rec.Code, rec.Body)
			}
		}
	}
	if _, ok := h.svc.VerifyPrincipal(gateToken); ok {
		t.Error("a revoked gate session must not verify")
	}
	if rec, _ := h.send(http.MethodGet, gateHost, "203.0.113.9", "/api/yard/me", gateToken, nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("revoked gate session: %d", rec.Code)
	}

	// A password change resets the token key, which ends every token of that person, gate sessions included.
	rec, out = h.gateLogin("jelle", "a long password", secret, "203.0.113.9")
	if rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	second := out["token"].(string)
	if _, ok := h.svc.VerifyPrincipal(second); !ok {
		t.Fatal("fresh gate session must verify")
	}
	u, err := h.srv.App.FindFirstRecordByData("users", "linuxName", "jelle")
	if err != nil {
		t.Fatal(err)
	}
	u.SetPassword("another long password")
	if err := h.srv.App.Save(u); err != nil {
		t.Fatal(err)
	}
	if _, ok := h.svc.VerifyPrincipal(second); ok {
		t.Error("a password change must end the gate session")
	}
	if rec, _ := h.send(http.MethodGet, gateHost, "203.0.113.9", "/api/yard/me", second, nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("after a password change: %d", rec.Code)
	}
}

func TestOutsideSignInsAreAuditedWithTheAddress(t *testing.T) {
	h := newHarness(t, probes)
	secret, _ := h.setUp("jelle", "a long password")
	h.openGate(true)
	h.gateLogin("jelle", "wrong wrong", "", "203.0.113.77")
	if rec, _ := h.gateLogin("jelle", "a long password", secret, "203.0.113.77"); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	recs, err := h.srv.App.FindRecordsByFilter("audit", "action = 'auth.login' || action = 'auth.login_failed'", "created", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, r := range recs {
		if r.GetString("ip") != "203.0.113.77" {
			continue
		}
		var d map[string]any
		_ = r.UnmarshalJSONField("detail", &d)
		if d["outside"] != true || d["gate"] != true {
			t.Errorf("%s from outside lacks outside/gate in its detail: %v", r.GetString("action"), d)
		}
		seen++
	}
	if seen != 2 {
		t.Fatalf("expected 2 audited outside sign-ins with the address, saw %d", seen)
	}
	body := ""
	for _, r := range recs {
		body += r.GetString("detail")
	}
	if strings.Contains(body, "a long password") {
		t.Error("the audit log holds a password")
	}
}
