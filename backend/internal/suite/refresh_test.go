// @file refresh_test.go
// @description "Get a new setup link" against the fake app: a fresh link while the claim is open with the same body and the same sealed token, 409 once the app reports it spent (and no more calls after that), and no token or link in any log, job or audit record.
package suite

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

const spentAfter = 3

func linkN(n int) string { return fmt.Sprintf("https://harbour.local/claim/link-number-%d-secret", n) }

// refreshingApp answers a fresh link per call and 409 from call number spentAfter on.
func refreshingApp(t *testing.T) *fakeApp {
	return newFakeApp(t, func(n int, w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if n >= spentAfter {
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"status":409,"message":"already set up"}`))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"url": linkN(n), "expiresAt": time.Now().Add(time.Hour).UTC().Format(time.RFC3339)})
	})
}

func (h *harness) refresh(t *testing.T) (int, string) {
	t.Helper()
	res := h.do("POST", "/api/yard/suite/harbour/claim", h.admin, nil)
	if res.Code != http.StatusAccepted {
		return res.Code, ""
	}
	var out struct {
		Job struct{ ID string } `json:"job"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return res.Code, h.await(t, out.Job.ID).GetString("status")
}

func (h *harness) linkNow(t *testing.T) string {
	t.Helper()
	res := h.do("GET", "/api/yard/suite/harbour/claim", h.admin, nil)
	if res.Code != 200 {
		return ""
	}
	var cl Claim
	if err := json.Unmarshal(res.Body.Bytes(), &cl); err != nil {
		t.Fatal(err)
	}
	return cl.URL
}

func (h *harness) claimState(t *testing.T) string {
	t.Helper()
	var list struct {
		Apps []View `json:"apps"`
	}
	if err := json.Unmarshal(h.do("GET", "/api/yard/suite", h.admin, nil).Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	return list.Apps[0].Claim
}

func TestRefreshGivesAFreshLinkWithTheSameTokenAndBody(t *testing.T) {
	app := refreshingApp(t)
	h := newHarness(t, map[string]int{"harbour": app.port()})
	h.installApp(t, "harbour")
	if h.linkNow(t) != linkN(0) {
		t.Fatalf("first link %q", h.linkNow(t))
	}

	// The held link expires: the list says so, and a fresh one can be asked for.
	real := h.svc.opts.Now
	h.svc.opts.Now = func() time.Time { return real().Add(2 * time.Hour) }
	if got := h.claimState(t); got != "expired" {
		t.Fatalf("claim = %q after expiry, want expired", got)
	}
	h.svc.opts.Now = real

	if code, status := h.refresh(t); code != 202 || status != "succeeded" {
		t.Fatalf("refresh = %d %q", code, status)
	}
	if h.linkNow(t) != linkN(1) || h.claimState(t) != "ready" {
		t.Errorf("link after refresh %q, claim %q", h.linkNow(t), h.claimState(t))
	}
	hits := app.hits()
	if len(hits) != 2 || hits[1].Token != hits[0].Token || hits[1].Body != hits[0].Body {
		t.Errorf("a refresh must repeat the token and body: %+v", hits)
	}
	if !strings.Contains(h.envOf(t, "harbour"), "HARBOUR_SETUP_TOKEN="+hits[0].Token) {
		t.Error("the token must stay in .env")
	}

	// After a Yard restart (memory gone) the body comes back from the audit log and a refresh still works.
	h.svc.mu.Lock()
	h.svc.claims, h.svc.bodies = map[string]*claimState{}, map[string]claimRequest{}
	h.svc.mu.Unlock()
	if got := h.claimState(t); got != "expired" {
		t.Errorf("claim after a restart = %q, want expired", got)
	}
	if code, status := h.refresh(t); code != 202 || status != "succeeded" {
		t.Fatalf("refresh after restart = %d %q", code, status)
	}
	if hits := app.hits(); len(hits) != 3 || hits[2].Body != hits[0].Body {
		t.Errorf("after a restart the body changed: %+v", hits)
	}
}

func TestRefreshAfterTheClaimIsSpentIs409AndStopsCalling(t *testing.T) {
	app := refreshingApp(t)
	h := newHarness(t, map[string]int{"harbour": app.port()})
	h.installApp(t, "harbour")
	for i := 0; i < spentAfter-1; i++ {
		if code, status := h.refresh(t); code != 202 || status != "succeeded" {
			t.Fatalf("refresh %d = %d %q", i, code, status)
		}
	}
	// The app now says spent: the job fails with its message and Yard stops asking.
	if code, status := h.refresh(t); code != 202 || status != "failed" {
		t.Fatalf("refresh on a spent claim = %d %q", code, status)
	}
	if got := h.claimState(t); got != "spent" {
		t.Errorf("claim = %q, want spent", got)
	}
	calls := len(app.hits())
	if res := h.do("POST", "/api/yard/suite/harbour/claim", h.admin, nil); res.Code != 409 {
		t.Errorf("refresh after spent = %d, want 409", res.Code)
	}
	if n := len(app.hits()); n != calls {
		t.Errorf("Yard called the app %d more times after the claim was spent", n-calls)
	}
	if h.linkNow(t) != "" {
		t.Error("no link may be held once the claim is spent")
	}
}

func TestRefreshRules(t *testing.T) {
	app := refreshingApp(t)
	h := newHarness(t, map[string]int{"harbour": app.port()})
	for _, tok := range []string{"", h.other} {
		if res := h.do("POST", "/api/yard/suite/harbour/claim", tok, nil); res.Code != 401 && res.Code != 403 {
			t.Errorf("refresh with token %q = %d", tok, res.Code)
		}
	}
	if res := h.do("POST", "/api/yard/suite/harbour/claim", h.admin, nil); res.Code != 404 {
		t.Errorf("refresh before install = %d, want 404", res.Code)
	}
	if res := h.do("POST", "/api/yard/suite/nope/claim", h.admin, nil); res.Code != 404 {
		t.Errorf("refresh of an unknown app = %d, want 404", res.Code)
	}
}

func TestRefreshLeaksNothing(t *testing.T) {
	app := refreshingApp(t)
	h := newHarness(t, map[string]int{"harbour": app.port()})
	h.installApp(t, "harbour")
	for i := 0; i < spentAfter; i++ {
		h.refresh(t)
	}
	token := app.hits()[0].Token
	all := h.everythingYardKeeps(t)
	secrets := []string{token}
	for i := 0; i < spentAfter; i++ {
		secrets = append(secrets, linkN(i), fmt.Sprintf("link-number-%d-secret", i))
	}
	for _, s := range secrets {
		if strings.Contains(all, s) {
			t.Errorf("%q leaked into Yard's records, logs or answers", s)
		}
	}
	if !strings.Contains(all, "suite.refresh") {
		t.Error("a refresh must be audited")
	}
}
