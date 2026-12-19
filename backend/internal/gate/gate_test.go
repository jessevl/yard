// @file gate_test.go
// @description Tests for the sign-in name's allowlist and the host check.
package gate

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPathAllowed(t *testing.T) {
	yes := [][2]string{
		{"GET", "/"}, {"HEAD", "/"}, {"GET", "/forward-auth"}, {"GET", "/authorize"}, {"GET", "/assets/index-abc.js"},
		{"GET", "/icons/favicon.svg"}, {"GET", "/api/yard/setup"}, {"GET", "/api/yard/me"},
		{"POST", "/api/yard/auth/login"}, {"POST", "/api/yard/auth/logout"},
		{"POST", "/api/yard/auth/forward/grant"}, {"POST", "/api/yard/oidc/authorize"},
	}
	for _, c := range yes {
		if !PathAllowed(c[0], c[1]) {
			t.Errorf("%s %s should pass", c[0], c[1])
		}
	}
	no := [][2]string{
		{"POST", "/"}, {"GET", "/Authorize"}, {"GET", "/assets/"}, {"GET", "/assets/../api/yard/people"}, {"GET", "//api/yard/me"},
		{"POST", "/api/yard/setup/start"}, {"POST", "/api/yard/setup/finish"}, {"POST", "/api/yard/me/password"},
		{"GET", "/api/yard/account"}, {"POST", "/api/yard/account/two-step"}, {"GET", "/api/yard/people"},
		{"GET", "/api/yard/sessions"}, {"GET", "/api/yard/auth/verify"}, {"GET", "/api/yard/auth/forward/callback"},
		{"GET", "/api/collections/users/records"}, {"POST", "/api/collections/users/auth-with-password"},
		{"GET", "/_/"}, {"GET", "/api/health"}, {"GET", "/password"}, {"DELETE", "/api/yard/auth/login"}, {"GET", "/api/yard/auth/login"},
	}
	for _, c := range no {
		if PathAllowed(c[0], c[1]) {
			t.Errorf("%s %s must not pass", c[0], c[1])
		}
	}
}

func TestOnGate(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "https://signin.example.net:443/", nil)
	if !(Config{On: true, Host: "signin.example.net"}).OnGate(r) {
		t.Error("the sign-in name should match, port ignored")
	}
	if (Config{Host: "signin.example.net"}).OnGate(r) {
		t.Error("an off gate matches nothing")
	}
	if (Config{On: true, Host: "other.example.net"}).OnGate(r) {
		t.Error("another name must not match")
	}
}
