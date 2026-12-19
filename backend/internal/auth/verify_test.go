// @file verify_test.go
// @description Tests for VerifyToken: a live admin session passes; a logged-out, expired, session-less or foreign token does not.
package auth

import (
	"net/http"
	"testing"
	"time"
)

func TestVerifyToken(t *testing.T) {
	h := newHarness(t)
	_, token := h.setUp("jelle", "a long password")
	if name, ok := h.svc.VerifyToken(token); !ok || name != "jelle" {
		t.Fatalf("live token: %q %v", name, ok)
	}
	for _, bad := range []string{"", "nonsense"} {
		if _, ok := h.svc.VerifyToken(bad); ok {
			t.Errorf("token %q accepted", bad)
		}
	}
	// PocketBase's own token has no session claim, so it is worth nothing.
	admin, err := h.srv.App.FindFirstRecordByData("users", "linuxName", "jelle")
	if err != nil {
		t.Fatal(err)
	}
	plain, err := admin.NewAuthToken()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := h.svc.VerifyToken(plain); ok {
		t.Error("a token without a session was accepted")
	}
	// Signing out ends it at once.
	if rec, _ := h.post("/api/yard/auth/logout", nil, token); rec.Code != http.StatusNoContent && rec.Code != http.StatusOK {
		t.Fatalf("logout: %d", rec.Code)
	}
	if _, ok := h.svc.VerifyToken(token); ok {
		t.Error("a signed-out token was accepted")
	}
}

func TestVerifyTokenExpires(t *testing.T) {
	h := newHarness(t)
	_, token := h.setUp("jelle", "a long password")
	h.clock.add(sessionLifetime + time.Hour)
	if _, ok := h.svc.VerifyToken(token); ok {
		t.Error("an expired session was accepted")
	}
}
