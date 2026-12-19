// @file gate_test.go
// @description Tests that two-step enrolment and password changes are refused on the sign-in name and from public addresses, and still work at home.
package accounts

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// doOn sends a request to host from remote, with an optional X-Forwarded-For (the proxy's view of the client).
func (e *env) doOn(host, remote, xff, method, path string, body any, token string) *httptest.ResponseRecorder {
	e.t.Helper()
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest(method, "https://"+host+path, bytes.NewReader(raw))
	req.RemoteAddr = remote
	req.Header.Set("Content-Type", "application/json")
	if xff != "" {
		req.Header.Set("X-Forwarded-For", xff)
	}
	if token != "" {
		req.Header.Set("Authorization", token)
	}
	return e.srv.Do(req)
}

func TestTwoStepAndPasswordChangesAreHomeOnly(t *testing.T) {
	e := newEnv(t, true)
	e.signInFirstAdmin("jelle")
	samID, token := e.addMember("sam", nil)
	rec, err := e.srv.App.FindFirstRecordByFilter("settings", "id != ''")
	if err != nil {
		t.Fatal(err)
	}
	rec.Set("gateEnabled", true)
	rec.Set("gateHost", "signin.example.net")
	if err := e.srv.App.Save(rec); err != nil {
		t.Fatal(err)
	}
	pw := map[string]string{"currentPassword": goodPassword, "newPassword": "another long password"}
	calls := []struct {
		method, path string
		body         any
	}{
		{http.MethodPost, "/api/yard/account/two-step", nil},
		{http.MethodPost, "/api/yard/account/two-step/confirm", map[string]string{"code": "000000"}},
		{http.MethodDelete, "/api/yard/account/two-step", map[string]string{"password": goodPassword, "code": "000000"}},
		{http.MethodPatch, "/api/yard/account", pw},
		{http.MethodPost, "/api/yard/me/password", map[string]string{"name": "sam", "currentPassword": goodPassword, "newPassword": "another long password"}},
		{http.MethodPost, "/api/yard/people/" + samID + "/password", map[string]string{"password": "another long password"}},
		{http.MethodPost, "/api/yard/people/" + samID + "/totp", nil},
	}
	cases := []struct{ name, host, remote, xff string }{
		{"the sign-in name, even from a home address", "signin.example.net", "127.0.0.1:1", "192.168.1.20"},
		{"a public address through the proxy", "orchard.local", "127.0.0.1:1", "203.0.113.9"},
		{"a public address, direct", "orchard.local", "203.0.113.9:1", ""},
	}
	for _, c := range cases {
		for _, call := range calls {
			if got := e.doOn(c.host, c.remote, c.xff, call.method, call.path, call.body, token).Code; got != http.StatusForbidden && got != http.StatusUnauthorized {
				t.Errorf("%s: %s %s answered %d, want a refusal", c.name, call.method, call.path, got)
			}
		}
	}
	// An admin's own home token, used from a public address or on the sign-in name, can't reset a password or authenticator.
	for _, c := range cases {
		for _, p := range []string{"/password", "/totp"} {
			if got := e.doOn(c.host, c.remote, c.xff, http.MethodPost, "/api/yard/people/"+samID+p, map[string]string{"password": "another long password"}, e.token).Code; got != http.StatusForbidden {
				t.Errorf("admin on %s: reset %s answered %d", c.name, p, got)
			}
		}
	}
	// The two-step start for the member and an admin's reset are still refused by name on the HomeOnly rule itself, not
	// only by the role: check the member's own start and password change at home do work.
	if got := e.doOn("orchard.local", "192.168.1.20:1", "", http.MethodPost, "/api/yard/account/two-step", nil, token).Code; got != http.StatusOK {
		t.Errorf("two-step start at home: %d", got)
	}
	if got := e.doOn("orchard.local", "192.168.1.20:1", "", http.MethodPatch, "/api/yard/account", pw, token).Code; got != http.StatusOK {
		t.Errorf("password change at home: %d", got)
	}
}
