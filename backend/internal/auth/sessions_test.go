// @file sessions_test.go
// @description Tests of sessions and the audit log API on a temporary app: tokens bound to sessions, sign-out, revoking one or all other sessions, expiry, PocketBase's own tokens and auth-refresh, audit paging, and 401/403 on every endpoint.
package auth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/audit"
)

// do sends a request with an optional token and no body.
func (h *harness) do(method, path, token string) *httptest.ResponseRecorder {
	h.t.Helper()
	req := httptest.NewRequest(method, path, nil)
	if token != "" {
		req.Header.Set("Authorization", token)
	}
	return h.srv.Do(req)
}

// login signs jelle in again (in a fresh TOTP step) and returns the token.
func (h *harness) login(secret string) string {
	h.t.Helper()
	h.clock.add(30 * time.Second)
	rec, out := h.post("/api/yard/auth/login", map[string]string{"name": "jelle", "password": "a long password", "code": h.code(secret)}, "")
	if rec.Code != http.StatusOK {
		h.t.Fatalf("login: %d %s", rec.Code, rec.Body)
	}
	return out["token"].(string)
}

// sessionFor creates a session for user directly, as a sign-in would, and returns its id and bound token.
func (h *harness) sessionFor(user *core.Record) (id, token string) {
	h.t.Helper()
	col, err := h.srv.App.FindCollectionByNameOrId("sessions")
	if err != nil {
		h.t.Fatal(err)
	}
	r := core.NewRecord(col)
	r.Set("user", user.Id)
	r.Set("lastSeen", h.clock.now())
	r.Set("expires", h.clock.now().Add(sessionLifetime))
	if err := h.srv.App.Save(r); err != nil {
		h.t.Fatal(err)
	}
	token, err = sessionToken(user, r.Id, false)
	if err != nil {
		h.t.Fatal(err)
	}
	return r.Id, token
}

// newAdmin creates another admin account directly.
func (h *harness) newAdmin(name string) *core.Record {
	h.t.Helper()
	users, _ := h.srv.App.FindCollectionByNameOrId("users")
	u := core.NewRecord(users)
	u.Set("linuxName", name)
	u.Set("name", name)
	u.Set("role", RoleAdmin)
	u.SetPassword("another long password")
	if err := h.srv.App.Save(u); err != nil {
		h.t.Fatal(err)
	}
	return u
}

func (h *harness) sessions(token string) []map[string]any {
	h.t.Helper()
	rec := h.do(http.MethodGet, "/api/yard/sessions", token)
	if rec.Code != http.StatusOK {
		h.t.Fatalf("sessions: %d %s", rec.Code, rec.Body)
	}
	var out struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		h.t.Fatal(err)
	}
	return out.Items
}

func (h *harness) status(method, path, token string) int {
	h.t.Helper()
	return h.do(method, path, token).Code
}

func TestLogoutRevokesTheToken(t *testing.T) {
	h := newHarness(t)
	_, token := h.setUp("jelle", "a long password")
	if c := h.status(http.MethodGet, "/api/yard/me", token); c != http.StatusOK {
		t.Fatalf("me before logout: %d", c)
	}
	if c := h.status(http.MethodPost, "/api/yard/auth/logout", token); c != http.StatusNoContent {
		t.Fatalf("logout: %d", c)
	}
	if c := h.status(http.MethodGet, "/api/yard/me", token); c != http.StatusUnauthorized {
		t.Fatalf("me after logout: %d", c)
	}
	if c := h.status(http.MethodPost, "/api/yard/auth/logout", token); c != http.StatusUnauthorized {
		t.Fatalf("second logout: %d", c)
	}
	if !strings.Contains(strings.Join(h.auditActions(), ","), "auth.logout") {
		t.Fatalf("audit %v", h.auditActions())
	}
}

func TestListAndRevokeSessions(t *testing.T) {
	h := newHarness(t)
	secret, first := h.setUp("jelle", "a long password")
	second := h.login(secret)

	items := h.sessions(first)
	if len(items) != 2 {
		t.Fatalf("sessions: %v", items)
	}
	var firstID, secondID string
	for _, it := range items {
		if it["current"] == true {
			firstID = it["id"].(string)
		} else {
			secondID = it["id"].(string)
		}
		if _, err := time.Parse(time.RFC3339, it["expires"].(string)); err != nil {
			t.Errorf("expires %v: %v", it["expires"], err)
		}
	}
	if firstID == "" || secondID == "" {
		t.Fatalf("current not marked once: %v", items)
	}

	if c := h.status(http.MethodDelete, "/api/yard/sessions/"+secondID, first); c != http.StatusNoContent {
		t.Fatalf("revoke: %d", c)
	}
	if c := h.status(http.MethodGet, "/api/yard/me", second); c != http.StatusUnauthorized {
		t.Fatalf("revoked token on /me: %d", c)
	}
	if c := h.status(http.MethodGet, "/api/yard/me", first); c != http.StatusOK {
		t.Fatalf("other token on /me: %d", c)
	}
	if items := h.sessions(first); len(items) != 1 || items[0]["id"] != firstID {
		t.Fatalf("sessions after revoke: %v", items)
	}
	// Revoking it again changes nothing; an unknown id is 404.
	if c := h.status(http.MethodDelete, "/api/yard/sessions/"+secondID, first); c != http.StatusNoContent {
		t.Fatalf("revoke again: %d", c)
	}
	if c := h.status(http.MethodDelete, "/api/yard/sessions/nosuchsession00", first); c != http.StatusNotFound {
		t.Fatalf("revoke unknown: %d", c)
	}
	if n := strings.Count(strings.Join(h.auditActions(), ","), "auth.session_revoked"); n != 1 {
		t.Fatalf("%d revoke entries: %v", n, h.auditActions())
	}
}

func TestCannotRevokeAnotherUsersSession(t *testing.T) {
	h := newHarness(t)
	_, token := h.setUp("jelle", "a long password")
	alexID, alexToken := h.sessionFor(h.newAdmin("alex"))
	if c := h.status(http.MethodDelete, "/api/yard/sessions/"+alexID, token); c != http.StatusNotFound {
		t.Fatalf("revoke someone else's session: %d", c)
	}
	if c := h.status(http.MethodGet, "/api/yard/me", alexToken); c != http.StatusOK {
		t.Fatalf("alex after the attempt: %d", c)
	}
	// Nor does it appear in jelle's list.
	for _, it := range h.sessions(token) {
		if it["id"] == alexID {
			t.Fatal("another user's session is listed")
		}
	}
	// A validly signed token for jelle that names alex's session is anonymous.
	jelle, _ := h.srv.App.FindFirstRecordByData("users", "linuxName", "jelle")
	crossed, err := sessionToken(jelle, alexID, false)
	if err != nil {
		t.Fatal(err)
	}
	if c := h.status(http.MethodGet, "/api/yard/me", crossed); c != http.StatusUnauthorized {
		t.Fatalf("token bound to another user's session: %d", c)
	}
}

func TestRevokeOtherSessions(t *testing.T) {
	h := newHarness(t)
	secret, first := h.setUp("jelle", "a long password")
	second := h.login(secret)
	third := h.login(secret)
	_, alexToken := h.sessionFor(h.newAdmin("alex"))

	rec := h.do(http.MethodPost, "/api/yard/sessions/revoke-others", second)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"revoked":2`) {
		t.Fatalf("revoke-others: %d %s", rec.Code, rec.Body)
	}
	for name, c := range map[string]struct {
		token string
		want  int
	}{"first": {first, 401}, "second": {second, 200}, "third": {third, 401}, "alex": {alexToken, 200}} {
		if got := h.status(http.MethodGet, "/api/yard/me", c.token); got != c.want {
			t.Errorf("%s: %d, want %d", name, got, c.want)
		}
	}
	if !strings.Contains(strings.Join(h.auditActions(), ","), "auth.sessions_revoked") {
		t.Fatalf("audit %v", h.auditActions())
	}
}

func TestSessionsExpire(t *testing.T) {
	h := newHarness(t)
	_, token := h.setUp("jelle", "a long password")
	user, _ := h.srv.App.FindFirstRecordByData("users", "linuxName", "jelle")
	sessions, _ := h.srv.App.FindRecordsByFilter("sessions", "user = {:u}", "", 0, 0, map[string]any{"u": user.Id})
	if len(sessions) != 1 {
		t.Fatalf("%d sessions after setup", len(sessions))
	}
	lastSeen := func() time.Time {
		r, err := h.srv.App.FindRecordById("sessions", sessions[0].Id)
		if err != nil {
			t.Fatal(err)
		}
		return r.GetDateTime("lastSeen").Time()
	}
	start := lastSeen()

	// lastSeen moves at most once a minute.
	h.clock.add(30 * time.Second)
	h.status(http.MethodGet, "/api/yard/me", token)
	if !lastSeen().Equal(start) {
		t.Fatal("lastSeen written within the minute")
	}
	h.clock.add(31 * time.Second)
	h.status(http.MethodGet, "/api/yard/me", token)
	if got := lastSeen(); !got.Equal(h.clock.now().UTC()) {
		t.Fatalf("lastSeen %v, want %v", got, h.clock.now())
	}

	// However much it is used, the session ends 30 days after sign-in.
	for range 30 {
		h.clock.add(24 * time.Hour)
		h.status(http.MethodGet, "/api/yard/me", token)
	}
	if c := h.status(http.MethodGet, "/api/yard/me", token); c != http.StatusUnauthorized {
		t.Fatalf("after 30 days: %d", c)
	}
}

func TestEndReason(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	var zero time.Time
	for _, c := range []struct {
		revoked, expires, lastSeen time.Time
		want                       string
	}{
		{zero, now.Add(time.Hour), now.Add(-time.Minute), ""},
		{now.Add(-time.Second), now.Add(time.Hour), now, "revoked"},
		{zero, now, now, "expired"},
		{zero, now.Add(time.Hour), now.Add(-2 * time.Hour), "idle"},
	} {
		if got := endReason(c.revoked, c.expires, c.lastSeen, now, time.Hour); got != c.want {
			t.Errorf("%+v: %q, want %q", c, got, c.want)
		}
	}
}

func TestTokensWithoutASessionAreAnonymous(t *testing.T) {
	h := newHarness(t)
	h.setUp("jelle", "a long password")
	user, _ := h.srv.App.FindFirstRecordByData("users", "linuxName", "jelle")
	refreshable, _ := user.NewAuthToken()
	static, _ := user.NewStaticAuthToken(time.Hour)
	for name, token := range map[string]string{"refreshable": refreshable, "static": static} {
		if c := h.status(http.MethodGet, "/api/yard/me", token); c != http.StatusUnauthorized {
			t.Errorf("%s PocketBase token on /me: %d", name, c)
		}
		if c := h.status(http.MethodPost, "/api/collections/users/auth-refresh", token); c != http.StatusUnauthorized {
			t.Errorf("%s PocketBase token on auth-refresh: %d", name, c)
		}
		if c := h.status(http.MethodGet, "/api/collections/users/records/"+user.Id, token); c != http.StatusUnauthorized {
			t.Errorf("%s PocketBase token on the record API: %d", name, c)
		}
	}
}

func TestAuthRefreshStaysBoundToTheSession(t *testing.T) {
	h := newHarness(t)
	_, token := h.setUp("jelle", "a long password")
	// Yard's tokens are not refreshable, so PocketBase hands back the same token rather than minting a free one.
	rec, out := h.post("/api/collections/users/auth-refresh", nil, token)
	if rec.Code != http.StatusOK {
		t.Fatalf("auth-refresh: %d %s", rec.Code, rec.Body)
	}
	if refreshed, _ := out["token"].(string); refreshed != token {
		t.Fatalf("auth-refresh minted a new token")
	}
	if c := h.status(http.MethodPost, "/api/yard/auth/logout", token); c != http.StatusNoContent {
		t.Fatalf("logout: %d", c)
	}
	if c := h.status(http.MethodPost, "/api/collections/users/auth-refresh", token); c != http.StatusUnauthorized {
		t.Fatalf("auth-refresh with a revoked token: %d", c)
	}
}

func TestAuditPaging(t *testing.T) {
	h := newHarness(t)
	_, token := h.setUp("jelle", "a long password")
	for i := range 7 {
		if err := audit.Log(h.srv.App, audit.Entry{Actor: "system", Action: "test.entry", Target: string(rune('a' + i))}); err != nil {
			t.Fatal(err)
		}
	}
	total, _ := h.srv.App.CountRecords("audit")

	type page struct {
		Items []struct {
			ID        string          `json:"id"`
			Created   time.Time       `json:"created"`
			Actor     string          `json:"actor"`
			ActorName *string         `json:"actorName"`
			Action    string          `json:"action"`
			Detail    json.RawMessage `json:"detail"`
		} `json:"items"`
		Next *string `json:"next"`
	}
	get := func(query string) page {
		t.Helper()
		rec := h.do(http.MethodGet, "/api/yard/audit"+query, token)
		if rec.Code != http.StatusOK {
			t.Fatalf("audit%s: %d %s", query, rec.Code, rec.Body)
		}
		var p page
		if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
			t.Fatal(err)
		}
		return p
	}

	seen := map[string]bool{}
	var last time.Time
	cursor := ""
	pages := 0
	for {
		q := "?limit=3"
		if cursor != "" {
			q += "&before=" + cursor
		}
		p := get(q)
		pages++
		for _, it := range p.Items {
			if seen[it.ID] {
				t.Fatalf("%s twice", it.ID)
			}
			seen[it.ID] = true
			if !last.IsZero() && it.Created.After(last) {
				t.Fatalf("not newest first: %v after %v", it.Created, last)
			}
			last = it.Created
		}
		if p.Next == nil {
			break
		}
		cursor = *p.Next
	}
	if int64(len(seen)) != total || pages != int(total+2)/3 {
		t.Fatalf("saw %d of %d entries in %d pages", len(seen), total, pages)
	}

	// Filters, and the user actor's display name.
	logins := get("?action=auth.login")
	if len(logins.Items) != 1 || logins.Items[0].ActorName == nil || *logins.Items[0].ActorName != "jelle" {
		t.Fatalf("auth.login entries: %+v", logins.Items)
	}
	if !strings.Contains(string(logins.Items[0].Detail), `"session"`) {
		t.Fatalf("login detail %s", logins.Items[0].Detail)
	}
	system := get("?actor=system&limit=200")
	if len(system.Items) != 7 || system.Items[0].ActorName != nil || system.Next != nil {
		t.Fatalf("system entries: %d, next %v", len(system.Items), system.Next)
	}

	for _, q := range []string{"?limit=0", "?limit=201", "?limit=x", "?before=nosuchentry0000"} {
		if c := h.status(http.MethodGet, "/api/yard/audit"+q, token); c != http.StatusBadRequest {
			t.Errorf("audit%s: %d", q, c)
		}
	}
}

func TestNewEndpointsNeedAnAdmin(t *testing.T) {
	h := newHarness(t)
	h.setUp("jelle", "a long password")
	users, _ := h.srv.App.FindCollectionByNameOrId("users")
	sam := core.NewRecord(users)
	sam.Set("linuxName", "sam")
	sam.Set("role", RoleMember)
	sam.SetPassword("sams long password")
	if err := h.srv.App.Save(sam); err != nil {
		t.Fatal(err)
	}
	samSession, samToken := h.sessionFor(sam)
	for _, ep := range []struct{ method, path string }{
		{http.MethodGet, "/api/yard/sessions"},
		{http.MethodDelete, "/api/yard/sessions/" + samSession},
		{http.MethodPost, "/api/yard/sessions/revoke-others"},
		{http.MethodGet, "/api/yard/audit"},
	} {
		if c := h.status(ep.method, ep.path, ""); c != http.StatusUnauthorized {
			t.Errorf("%s %s without a token: %d", ep.method, ep.path, c)
		}
		if c := h.status(ep.method, ep.path, samToken); c != http.StatusForbidden {
			t.Errorf("%s %s as a member: %d", ep.method, ep.path, c)
		}
	}
	// Signing out is for every signed-in person.
	if c := h.status(http.MethodPost, "/api/yard/auth/logout", ""); c != http.StatusUnauthorized {
		t.Errorf("logout without a token: %d", c)
	}
	if c := h.status(http.MethodPost, "/api/yard/auth/logout", samToken); c != http.StatusNoContent {
		t.Errorf("logout as a member: %d", c)
	}
}

func TestAuditFiltersByAreaAndTarget(t *testing.T) {
	h := newHarness(t)
	_, token := h.setUp("jelle", "a long password")
	for _, e := range []audit.Entry{
		{Actor: "system", Action: "disks.setup", Target: "Data_1"},
		{Actor: "system", Action: "disks.erase", Target: "sdb"},
		{Actor: "system", Action: "diskshare.x", Target: "Data_1"},
		{Actor: "system", Action: "apps.start", Target: "paperless"},
	} {
		if err := audit.Log(h.srv.App, e); err != nil {
			t.Fatal(err)
		}
	}
	count := func(query string) int {
		t.Helper()
		rec := h.do(http.MethodGet, "/api/yard/audit"+query, token)
		if rec.Code != http.StatusOK {
			t.Fatalf("audit%s: %d %s", query, rec.Code, rec.Body)
		}
		var p struct {
			Items []json.RawMessage `json:"items"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
			t.Fatal(err)
		}
		return len(p.Items)
	}
	// "disks" matches disks.* only, not diskshare.*; the underscore in a target is a literal, not a wildcard.
	for query, want := range map[string]int{
		"?area=disks":                       2,
		"?area=apps":                        1,
		"?target=data_1":                    2,
		"?target=data-1":                    0,
		"?target=data":                      2,
		"?area=disks&target=data":           1,
		"?area=disks&action=disks.erase":    1,
		"?area=nothing":                     0,
		"?target=%25":                       0,
		"?area=disks&actor=system&limit=10": 2,
	} {
		if got := count(query); got != want {
			t.Errorf("audit%s: %d entries, want %d", query, got, want)
		}
	}
}

// A browser that still holds a dead token (the session ended, or a password change ended it) sends it with the
// sign-in request itself; PocketBase v0.42's rejectUnknownToken must not turn that into a 401.
func TestSigningInWithADeadTokenStillWorks(t *testing.T) {
	h := newHarness(t)
	h.setUp("jelle", "a long password")
	user, _ := h.srv.App.FindFirstRecordByData("users", "linuxName", "jelle")
	dead, _ := user.NewStaticAuthToken(-time.Hour)
	if dead == "" {
		t.Fatal("no dead token")
	}
	for _, token := range []string{dead, "not-a-token"} {
		if c := h.status(http.MethodGet, "/api/yard/setup", token); c != http.StatusOK {
			t.Errorf("setup status with %.8q: %d", token, c)
		}
		rec, _ := h.post("/api/yard/auth/login", map[string]string{"name": "jelle", "password": "wrong password"}, token)
		if rec.Code != http.StatusBadRequest { // the endpoint's own generic answer, not the middleware's 401
			t.Errorf("login with %.8q and a wrong password: %d, want 400", token, rec.Code)
		}
	}
}
