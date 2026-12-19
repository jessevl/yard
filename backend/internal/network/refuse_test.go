// @file refuse_test.go
// @description Tests for the public-address refusal middleware and, on the sign-in name, its allowlist.
package network

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRefusePublicMiddleware(t *testing.T) {
	h := newHarness(t)
	cases := []struct {
		name, remote, xff, path string
		want                    int
	}{
		{"public client via the proxy", "127.0.0.1:1", "203.0.113.9", "/api/yard/routes", 403},
		{"home client via the proxy", "127.0.0.1:1", "192.168.1.9", "/api/yard/routes", 401},
		{"tailnet client via the proxy", "127.0.0.1:1", "100.101.102.103", "/api/yard/routes", 401},
		{"no header (direct, e.g. :7443)", "192.168.1.9:1", "", "/api/yard/routes", 401},
		{"forged header from a LAN peer", "192.168.1.9:1", "203.0.113.9", "/api/yard/routes", 401},
		{"direct public peer (:7443)", "203.0.113.9:1", "", "/api/yard/routes", 403},
		{"direct public peer, sign-in", "203.0.113.9:1", "", "/api/collections/users/auth-with-password", 403},
		{"direct public IPv6 peer", "[2001:db8::1]:1", "", "/api/yard/routes", 403},
		{"direct public peer, verify", "203.0.113.9:1", "", VerifyPath, 403},
		{"direct public peer, forged loopback header", "203.0.113.9:1", "127.0.0.1", "/api/yard/routes", 403},
		{"direct tailnet peer", "100.101.102.103:1", "", "/api/yard/routes", 401},
		{"superuser dashboard, public via the proxy", "127.0.0.1:1", "203.0.113.9", "/_/", 403},
		{"superuser auth, public direct", "203.0.113.9:1", "", "/api/collections/_superusers/auth-with-password", 403},
		{"verify is exempt", "127.0.0.1:1", "203.0.113.9", VerifyPath, 401},
	}
	// The proxied callback is exempt: the handler answers (not the public-address refusal).
	cb := httptest.NewRequest("GET", callbackUpstreamPath, nil)
	cb.RemoteAddr, cb.Header = "127.0.0.1:1", http.Header{"X-Forwarded-For": {"203.0.113.9"}}
	if rec := h.srv.Do(cb); strings.Contains(rec.Body.String(), "not available from the internet") {
		t.Errorf("proxied callback was refused as public")
	}
	for _, c := range cases {
		req := httptest.NewRequest("GET", c.path, nil)
		req.RemoteAddr = c.remote
		if c.xff != "" {
			req.Header.Set("X-Forwarded-For", c.xff)
		}
		if got := h.srv.Do(req).Code; got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
}
