// @file token_auth_test.go
// @description Authorization handling under PocketBase v0.42's rejectUnknownToken middleware: forward-auth verify ignores the protected app's own Authorization header, every other route answers 401 to an expired or foreign token.
package network

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/security"

	"yard/internal/auth"
)

func TestVerifyIgnoresTheAppsOwnAuthorizationHeader(t *testing.T) {
	h := newHarness(t)
	h.forwardAuthRoute(t)

	// Get a cookie through the normal grant and callback flow.
	g := h.do("POST", "/api/yard/auth/forward/grant", h.adminTok, grantRequest{RD: withState("https://docs.local/inbox")})
	if g.Code != http.StatusOK {
		t.Fatalf("grant: %d %s", g.Code, g.Body)
	}
	var gr grantResponse
	if err := json.Unmarshal(g.Body.Bytes(), &gr); err != nil {
		t.Fatal(err)
	}
	asApp := func(r *http.Request) {
		r.Header.Set("X-Forwarded-Host", "docs.local")
		r.Header.Set("X-Forwarded-For", "192.168.1.20")
	}
	cookie := faCookies(h.forward("GET", callbackUpstreamPath+"?"+mustParse(t, gr.URL).RawQuery, asApp).Result().Cookies())
	if len(cookie) != 1 {
		t.Fatalf("no cookie from the callback")
	}

	for _, authz := range []string{"Basic dTpw", "Bearer app-token", "not-a-token"} {
		// Valid cookie plus the app's credentials: allowed, the header is not Yard's business.
		rec := h.forward("GET", VerifyPath, func(r *http.Request) {
			asBrowser("docs.local", "/inbox")(r)
			r.AddCookie(cookie[0])
			r.Header.Set("Authorization", authz)
		})
		if rec.Code != http.StatusNoContent {
			t.Errorf("cookie + %q: %d, want 204", authz, rec.Code)
		}
		// No cookie: Yard's own deny answer (a redirect for a browser), not the middleware's bare 401.
		rec = h.forward("GET", VerifyPath, func(r *http.Request) {
			asBrowser("docs.local", "/inbox")(r)
			r.Header.Set("Authorization", authz)
		})
		if rec.Code != http.StatusFound {
			t.Errorf("no cookie + %q: %d, want 302", authz, rec.Code)
		}
	}
}

func TestExpiredAndForeignTokensAreRejected(t *testing.T) {
	h := newHarness(t)
	if r := h.do("GET", "/api/yard/routes", h.adminTok, nil); r.Code != http.StatusOK {
		t.Fatalf("valid token = %d", r.Code)
	}
	users, err := h.srv.App.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	u := core.NewRecord(users)
	u.Set("linuxName", "late")
	u.Set("role", auth.RoleAdmin)
	u.SetPassword("a long password for late")
	if err := h.srv.App.Save(u); err != nil {
		t.Fatal(err)
	}
	expired, err := security.NewJWT(map[string]any{"id": u.Id, "type": "auth", "collectionId": users.Id},
		u.TokenKey()+users.AuthToken.Secret, -time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	for name, token := range map[string]string{"expired": expired, "garbage": "not-a-token", "basic": "Basic dTpw"} {
		if r := h.do("GET", "/api/yard/routes", token, nil); r.Code != http.StatusUnauthorized {
			t.Errorf("%s token on GET /api/yard/routes = %d, want 401", name, r.Code)
		}
	}
}
