// @file service_test.go
// @description End-to-end tests of sign-in on a temporary app: the setup code, first admin with TOTP, login, replay, rate limits, shares-only accounts, the hidden PocketBase sign-in routes, and audit records.
package auth

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"

	"yard/internal/secrets"
	"yard/internal/testutil"
)

// clock is a settable time source shared by the service and the test.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

type harness struct {
	t     *testing.T
	srv   *testutil.Server
	svc   *Service
	clock *clock
}

func newHarness(t *testing.T, extra ...func(r *router.Router[*core.RequestEvent])) *harness {
	t.Helper()
	box, err := secrets.LoadOrCreate(filepath.Join(t.TempDir(), "secret.key"))
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{t: t, clock: &clock{t: time.Unix(1_800_000_000, 0)}}
	h.srv = testutil.NewServer(t, func(app *tests.TestApp) {
		h.svc = New(app, box, h.clock.now)
		app.OnServe().BindFunc(func(se *core.ServeEvent) error {
			if err := h.svc.Prepare(); err != nil {
				return err
			}
			h.svc.Routes(se.Router)
			for _, f := range extra {
				f(se.Router)
			}
			return se.Next()
		})
	})
	return h
}

func (h *harness) post(path string, body any, token string) (*httptest.ResponseRecorder, map[string]any) {
	h.t.Helper()
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", token)
	}
	rec := h.srv.Do(req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out
}

func (h *harness) code(secret string) string {
	h.t.Helper()
	c, err := totpCode(secret, totpStep(h.clock.now()))
	if err != nil {
		h.t.Fatal(err)
	}
	return c
}

// setUp runs the whole first-admin setup and returns the TOTP secret and the token it signed in with.
func (h *harness) setUp(name, password string) (secret, token string) {
	h.t.Helper()
	rec, start := h.post("/api/yard/setup/start", map[string]string{"code": h.svc.SetupCode()}, "")
	if rec.Code != http.StatusOK {
		h.t.Fatalf("setup/start: %d %s", rec.Code, rec.Body)
	}
	secret, _ = start["totpSecret"].(string)
	rec, fin := h.post("/api/yard/setup/finish", map[string]string{
		"setupToken": start["setupToken"].(string), "name": name, "email": name + "@example.com", "password": password, "totpCode": h.code(secret),
	}, "")
	if rec.Code != http.StatusOK {
		h.t.Fatalf("setup/finish: %d %s", rec.Code, rec.Body)
	}
	token, _ = fin["token"].(string)
	return secret, token
}

func (h *harness) auditActions() []string {
	h.t.Helper()
	recs, err := h.srv.App.FindRecordsByFilter("audit", "", "created", 0, 0)
	if err != nil {
		h.t.Fatal(err)
	}
	var out []string
	for _, r := range recs {
		out = append(out, r.GetString("action"))
	}
	return out
}

func TestSetupFlow(t *testing.T) {
	h := newHarness(t)
	code := h.svc.SetupCode()
	if len(code) != 14 || strings.Count(code, "-") != 2 {
		t.Fatalf("setup code %q", code)
	}
	if rec := h.srv.Get("/api/yard/setup"); !strings.Contains(rec.Body.String(), `"needed":true`) {
		t.Fatalf("setup status %s", rec.Body)
	}

	if rec, _ := h.post("/api/yard/setup/start", map[string]string{"code": "AAAA-BBBB-CCCC"}, ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("wrong code: %d", rec.Code)
	}
	// Case, spaces and dashes don't matter.
	loose := strings.ToLower(strings.ReplaceAll(code, "-", " "))
	rec, start := h.post("/api/yard/setup/start", map[string]string{"code": loose}, "")
	if rec.Code != http.StatusOK || !strings.HasPrefix(start["otpauthUrl"].(string), "otpauth://totp/Yard:admin") {
		t.Fatalf("start: %d %v", rec.Code, start)
	}
	secret := start["totpSecret"].(string)
	finish := func(name, password, totp string) *httptest.ResponseRecorder {
		r, _ := h.post("/api/yard/setup/finish", map[string]string{"setupToken": start["setupToken"].(string), "name": name, "email": name + "@example.com", "password": password, "totpCode": totp}, "")
		return r
	}
	for _, c := range []struct{ name, password, totp, why string }{
		{"root", "a long password", h.code(secret), "system name"},
		{"Jelle", "a long password", h.code(secret), "uppercase"},
		{"jelle", "short", h.code(secret), "short password"},
		{"jelle", "a long password", "000000", "wrong code"},
	} {
		if r := finish(c.name, c.password, c.totp); r.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", c.why, r.Code, r.Body)
		}
	}
	r := finish("jelle", "a long password", h.code(secret))
	if r.Code != http.StatusOK || !strings.Contains(r.Body.String(), `"token"`) {
		t.Fatalf("finish: %d %s", r.Code, r.Body)
	}

	// Set up once only; the code is gone.
	if h.svc.SetupCode() != "" {
		t.Fatal("setup code still set")
	}
	if r, _ := h.post("/api/yard/setup/start", map[string]string{"code": code}, ""); r.Code != http.StatusConflict {
		t.Fatalf("second setup: %d", r.Code)
	}
	admin, err := h.srv.App.FindFirstRecordByData("users", "linuxName", "jelle")
	if err != nil {
		t.Fatal(err)
	}
	if admin.GetString("role") != RoleAdmin || strings.Contains(admin.GetString("totpSecret"), secret) || admin.GetString("totpSecret") == "" {
		t.Fatalf("admin record: role %q, secret stored sealed? %q", admin.GetString("role"), admin.GetString("totpSecret"))
	}
	if !strings.Contains(strings.Join(h.auditActions(), ","), "setup.admin_created") {
		t.Fatalf("audit %v", h.auditActions())
	}
}

func TestLogin(t *testing.T) {
	h := newHarness(t)
	secret, _ := h.setUp("jelle", "a long password")

	// The code used during setup can't be used again in the same step.
	rec, _ := h.post("/api/yard/auth/login", map[string]string{"name": "jelle", "password": "a long password", "code": h.code(secret)}, "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("replayed setup code: %d", rec.Code)
	}

	h.clock.add(30 * time.Second)
	good := map[string]string{"name": "jelle", "password": "a long password", "code": h.code(secret)}
	rec, out := h.post("/api/yard/auth/login", good, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("login: %d %s", rec.Code, rec.Body)
	}
	token := out["token"].(string)
	if rec, _ := h.post("/api/yard/auth/login", good, ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("same code twice: %d", rec.Code)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/yard/me", nil)
	req.Header.Set("Authorization", token)
	if me := h.srv.Do(req); me.Code != http.StatusOK || !strings.Contains(me.Body.String(), `"linuxName":"jelle"`) {
		t.Fatalf("me: %d %s", me.Code, me.Body)
	}
	if me := h.srv.Get("/api/yard/me"); me.Code != http.StatusUnauthorized {
		t.Fatalf("me without token: %d", me.Code)
	}

	// Wrong password, unknown name and wrong code all give the same answer.
	h.clock.add(30 * time.Second)
	var bodies []string
	for _, b := range []map[string]string{
		{"name": "jelle", "password": "wrong password!", "code": h.code(secret)},
		{"name": "nobody-here", "password": "a long password", "code": h.code(secret)},
		{"name": "jelle", "password": "a long password", "code": "123456"},
	} {
		r, _ := h.post("/api/yard/auth/login", b, "")
		if r.Code != http.StatusBadRequest {
			t.Fatalf("%v: %d", b, r.Code)
		}
		bodies = append(bodies, r.Body.String())
	}
	if bodies[0] != bodies[1] || bodies[1] != bodies[2] {
		t.Fatalf("failure answers differ: %q", bodies)
	}
	actions := strings.Join(h.auditActions(), ",")
	if strings.Count(actions, "auth.login_failed") < 4 || !strings.Contains(actions, "auth.login,") {
		t.Fatalf("audit %s", actions)
	}
}

func TestMemberSignsInWithAPasswordUntilTheySetUpTwoStep(t *testing.T) {
	h := newHarness(t)
	h.setUp("jelle", "a long password")
	users, _ := h.srv.App.FindCollectionByNameOrId("users")
	sam := core.NewRecord(users)
	sam.Set("linuxName", "sam")
	sam.Set("email", "sam@example.com")
	sam.Set("role", RoleMember)
	sam.SetPassword("sams long password")
	if err := h.srv.App.Save(sam); err != nil {
		t.Fatal(err)
	}
	h.clock.add(30 * time.Second)
	// By name or by e-mail, a member needs only the password until they set up an authenticator.
	for _, who := range []string{"sam", "Sam@Example.com"} {
		if rec, _ := h.post("/api/yard/auth/login", map[string]string{"name": who, "password": "sams long password"}, ""); rec.Code != http.StatusOK {
			t.Fatalf("member login as %q: %d %s", who, rec.Code, rec.Body)
		}
	}
	if rec, _ := h.post("/api/yard/auth/login", map[string]string{"name": "sam", "password": "wrong password here"}, ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("wrong password: %d", rec.Code)
	}
	// With an authenticator, the code is asked for, but only after the password was right.
	secret, _ := newTOTPSecret()
	sealed, _ := h.svc.SealSecret(secret)
	sam.Set("totpSecret", sealed)
	if err := h.srv.App.Save(sam); err != nil {
		t.Fatal(err)
	}
	rec, out := h.post("/api/yard/auth/login", map[string]string{"name": "sam", "password": "sams long password"}, "")
	if rec.Code != http.StatusUnauthorized || out["data"].(map[string]any)["needCode"] != true {
		t.Fatalf("member with two-step and no code: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := h.post("/api/yard/auth/login", map[string]string{"name": "sam", "password": "wrong password here"}, ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("wrong password must not reveal two-step: %d", rec.Code)
	}
	// A PocketBase token with no session is anonymous.
	token, _ := sam.NewAuthToken()
	if rec := h.do(http.MethodGet, "/api/yard/me", token); rec.Code != http.StatusUnauthorized {
		t.Fatalf("PocketBase token on /me: %d", rec.Code)
	}
	// A session token reaches /me, and RequireAdmin keeps it out of everything else.
	_, token = h.sessionFor(sam)
	if rec := h.do(http.MethodGet, "/api/yard/me", token); rec.Code != http.StatusOK {
		t.Fatalf("member session token on /me: %d", rec.Code)
	}
	if rec := h.do(http.MethodGet, "/api/yard/audit", token); rec.Code != http.StatusForbidden {
		t.Fatalf("member on the audit log: %d", rec.Code)
	}
}

func TestPocketBaseSignInRoutesAreOff(t *testing.T) {
	h := newHarness(t)
	h.setUp("jelle", "a long password")
	for _, path := range []string{
		"/api/collections/users/auth-with-password",
		"/api/collections/users/request-otp",
		"/api/collections/users/records",
	} {
		rec, _ := h.post(path, map[string]string{"identity": "jelle", "password": "a long password", "linuxName": "mallory", "role": "admin"}, "")
		if rec.Code < 400 {
			t.Errorf("%s: %d %s", path, rec.Code, rec.Body)
		}
	}
	if n, _ := h.srv.App.CountRecords("users", dbx.HashExp{"linuxName": "mallory"}); n != 0 {
		t.Fatal("an account was created through the record API")
	}
}

func TestLoginIsRateLimited(t *testing.T) {
	h := newHarness(t)
	h.setUp("jelle", "a long password")
	var last int
	for range 11 {
		rec, _ := h.post("/api/yard/auth/login", map[string]string{"name": "jelle", "password": "nope nope nope", "code": "000000"}, "")
		last = rec.Code
	}
	if last != http.StatusTooManyRequests {
		t.Fatalf("11th attempt: %d", last)
	}
	h.clock.add(61 * time.Second)
	if rec, _ := h.post("/api/yard/auth/login", map[string]string{"name": "jelle", "password": "nope nope nope", "code": "000000"}, ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("after the window: %d", rec.Code)
	}
}

func TestSetupCodeAlphabet(t *testing.T) {
	for range 50 {
		code, err := newSetupCode()
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range strings.ReplaceAll(code, "-", "") {
			if !strings.ContainsRune(setupAlphabet, c) {
				t.Fatalf("%q has %q", code, c)
			}
		}
	}
}
