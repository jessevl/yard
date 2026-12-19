// @file gate_test.go
// @description Tests of the gate on the suite side: the config push (PUT /api/suite/config) with the push key, its empty state when the gate is off, retry, an app that answers 404, the catalogue's key-checked paths, the matrix lookup forward auth uses, and the OIDC redirect for an app's own public name only.
package suite

import (
	"net/http"
	"net/netip"
	"strings"
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/clientip"
)

func (a *accountsHarness) setGate(t *testing.T, on bool) {
	t.Helper()
	rec, err := a.srv.App.FindFirstRecordByFilter("settings", "id != ''")
	if err != nil {
		t.Fatal(err)
	}
	rec.Set("gateEnabled", on)
	rec.Set("gateHost", "signin.example.net")
	if err := a.srv.App.Save(rec); err != nil {
		t.Fatal(err)
	}
}

func (a *accountsHarness) route(t *testing.T, host, app string, public bool) {
	t.Helper()
	col, _ := a.srv.App.FindCollectionByNameOrId("routes")
	rt := core.NewRecord(col)
	rt.Set("host", host)
	rt.Set("app", app)
	rt.Set("target", app+":8090")
	rt.Set("home", true)
	rt.Set("public", public)
	rt.Set("forwardAuth", public)
	if err := a.srv.App.Save(rt); err != nil {
		t.Fatal(err)
	}
}

func TestConfigPushCarriesPublicNamesAndTheSignInAddress(t *testing.T) {
	a := newAccountsHarness(t)
	a.setGate(t, true)
	a.route(t, "files.example.net", "drift", true)
	a.route(t, "notes.local", "drift", false) // home only: not a public name
	a.route(t, "mail.example.net", "harbour", true)
	a.svc.ConfigChanged()
	a.svc.Flush()
	calls := a.app.configCalls()
	if len(calls) != 1 {
		t.Fatalf("config pushes: %+v", calls)
	}
	if calls[0].Auth != "Suite "+pushKey(a.secret) {
		t.Errorf("authorization %q", calls[0].Auth)
	}
	origins, _ := calls[0].Body["publicOrigins"].([]any)
	if len(origins) != 1 || origins[0] != "https://files.example.net" || calls[0].Body["signinUrl"] != "https://signin.example.net" {
		t.Errorf("body = %v (only Drift's own public name, never another app's)", calls[0].Body)
	}
	if a.svc.ConfigState("drift") != "ok" {
		t.Errorf("state %s", a.svc.ConfigState("drift"))
	}
	// Nothing changed: nothing is sent again.
	a.app.reset()
	a.svc.ConfigChanged()
	a.svc.Flush()
	if got := a.app.configCalls(); len(got) != 0 {
		t.Errorf("an unchanged config was sent again: %+v", got)
	}
	// The gate goes off: the app is told to clear both.
	a.setGate(t, false)
	a.svc.ConfigChanged()
	a.svc.Flush()
	calls = a.app.configCalls()
	if len(calls) != 1 {
		t.Fatalf("pushes after off: %+v", calls)
	}
	if o, _ := calls[0].Body["publicOrigins"].([]any); len(o) != 0 || calls[0].Body["signinUrl"] != "" {
		t.Errorf("off state is %v, want empty values", calls[0].Body)
	}
	// Even if the record still says public (it is fixed at the next reconcile), the off gate sends nothing public.
}

func TestConfigPushIsRetriedAndFollowsTheReconcile(t *testing.T) {
	a := newAccountsHarness(t)
	a.setGate(t, true)
	a.route(t, "files.example.net", "drift", true)
	a.app.setStatus(http.StatusInternalServerError)
	a.svc.ConfigChanged()
	a.svc.Flush()
	if a.svc.ConfigState("drift") != "pending" {
		t.Fatalf("state after a failed push: %s", a.svc.ConfigState("drift"))
	}
	a.app.setStatus(0)
	a.app.reset()
	a.svc.RetryPending()
	a.svc.Flush()
	if got := a.app.configCalls(); len(got) != 1 || a.svc.ConfigState("drift") != "ok" {
		t.Fatalf("the retry: %+v state %s", got, a.svc.ConfigState("drift"))
	}
	// The full reconcile (start, after an install or update) sends it as well, so a restart can clear a stale one.
	a.app.reset()
	a.svc.ReconcileApp(Apps[1])
	a.svc.Flush()
	if got := a.app.configCalls(); len(got) != 1 {
		t.Errorf("reconcile pushes: %+v", got)
	}
}

func TestAppThatAnswers404ToConfigDoesNotSupportPublicSignIn(t *testing.T) {
	a := newAccountsHarness(t)
	a.app.mu.Lock()
	a.app.noConfig = true
	a.app.mu.Unlock()
	a.setGate(t, true)
	a.route(t, "files.example.net", "drift", true)
	a.svc.ConfigChanged()
	a.svc.Flush()
	if a.svc.ConfigState("drift") != "unsupported" {
		t.Fatalf("state = %s", a.svc.ConfigState("drift"))
	}
	// Not retried and not asked again by a change, until a full reconcile asks (the app may have been updated).
	a.app.reset()
	a.svc.RetryPending()
	a.svc.ConfigChanged()
	a.svc.Flush()
	if got := a.app.configCalls(); len(got) != 0 {
		t.Errorf("an unsupported app was pushed: %+v", got)
	}
	// People still work for it: the missing route is not a missing contract.
	a.grant(t, a.sam, "member")
	if puts := a.app.calls("PUT"); len(puts) != 1 {
		t.Errorf("people push: %+v", puts)
	}
}

func TestKeyedPathsAreTheCataloguesAndOnlyThose(t *testing.T) {
	want := map[string][]string{
		"harbour": {"/s/*", "/dav/*", "/.well-known/caldav", "/.well-known/carddav", "/api/feed/*"},
		"reel":    {"/stream/*"},
	}
	got := KeyedDoorPaths()
	for app, paths := range want {
		if strings.Join(got[app], " ") != strings.Join(paths, " ") {
			t.Errorf("%s keyed paths %v, want %v", app, got[app], paths)
		}
	}
	if _, ok := got["lighthouse"]; ok {
		t.Error("lighthouse has no keyed doors")
	}
	if len(got["drift"]) == 0 {
		t.Error("drift has none")
	}
	for app, paths := range got {
		for _, p := range paths {
			if p == "/*" || p == "/" || strings.HasPrefix(p, "/_") || strings.HasPrefix(p, "/api/collections") || p == "/api/*" {
				t.Errorf("%s: %s is far too wide for a key-checked path", app, p)
			}
		}
	}
	if len(IDs()) != len(Apps) {
		t.Error("IDs")
	}
}

func TestHasAppReadsTheMatrixEveryTime(t *testing.T) {
	a := newAccountsHarness(t)
	if a.svc.HasApp(a.sam, "drift") {
		t.Fatal("a person without a tick has the app")
	}
	a.grant(t, a.sam, "member")
	if !a.svc.HasApp(a.sam, "drift") || a.svc.HasApp(a.sam, "harbour") {
		t.Fatal("member tick")
	}
	a.grant(t, a.jo, "admin")
	if !a.svc.HasApp(a.jo, "drift") {
		t.Fatal("admin tick")
	}
	a.grant(t, a.sam, "none")
	if a.svc.HasApp(a.sam, "drift") {
		t.Fatal("the tick was removed and the answer did not change")
	}
	if !a.svc.HasApp(a.owner, "drift") {
		t.Error("the owner has every installed app")
	}
	if a.svc.HasApp("", "drift") || a.svc.HasApp("nobody", "drift") {
		t.Error("an unknown person has an app")
	}
}

func TestAuthorizeAcceptsAnAppsOwnPublicNameOnly(t *testing.T) {
	a := newAccountsHarness(t)
	a.grant(t, a.jo, "admin")
	a.setGate(t, true)
	a.route(t, "files.example.net", "drift", true)
	a.route(t, "mail.example.net", "harbour", true)
	redirect := func(u string) func(map[string]string) {
		return func(q map[string]string) { q["redirect_uri"] = u }
	}
	if res := a.authorize(a.joTok, redirect("https://files.example.net/suite/callback")); res.Code != http.StatusOK {
		t.Errorf("drift's own public name: %d %s", res.Code, res.Body)
	}
	// Another app's public name, a look-alike and plain http are refused for Drift.
	for _, u := range []string{
		"https://mail.example.net/suite/callback", "https://files.example.net.evil.example/suite/callback",
		"https://evil.example/suite/callback", "http://files.example.net/suite/callback", "https://files.example.net:8443/suite/callback",
		"https://signin.example.net/suite/callback",
	} {
		if res := a.authorize(a.joTok, redirect(u)); res.Code != http.StatusBadRequest || !strings.Contains(res.Body.String(), `"kind":"redirect"`) {
			t.Errorf("%s: %d %s", u, res.Code, res.Body)
		}
	}
}

func TestConfigPushCarriesHomeNetsAndFollowsAPrefixChange(t *testing.T) {
	t.Cleanup(func() { clientip.SetLocalPrefixes(nil) })
	a := newAccountsHarness(t)
	// Gate off, no prefix: the field is still there, as an empty list.
	a.app.reset()
	a.svc.ReconcileApp(Apps[1])
	a.svc.Flush()
	calls := a.app.configCalls()
	if len(calls) != 1 {
		t.Fatalf("pushes: %+v", calls)
	}
	if n, ok := calls[0].Body["homeNets"].([]any); !ok || len(n) != 0 {
		t.Errorf("homeNets = %#v, want an empty list", calls[0].Body["homeNets"])
	}
	// A prefix appears: every app is pushed again with it.
	clientip.SetLocalPrefixes([]netip.Prefix{netip.MustParsePrefix("2a02:1:1234:5600::/64")})
	a.app.reset()
	a.svc.ConfigChanged()
	a.svc.Flush()
	calls = a.app.configCalls()
	if len(calls) != 1 {
		t.Fatalf("pushes after a prefix change: %+v", calls)
	}
	if n, _ := calls[0].Body["homeNets"].([]any); len(n) != 1 || n[0] != "2a02:1:1234:5600::/64" {
		t.Errorf("homeNets = %v", calls[0].Body["homeNets"])
	}
}

func TestAnAppThatRefusesHomeNetsStaysPending(t *testing.T) {
	t.Cleanup(func() { clientip.SetLocalPrefixes(nil) })
	a := newAccountsHarness(t)
	clientip.SetLocalPrefixes([]netip.Prefix{netip.MustParsePrefix("2a02:1::/64")})
	a.app.setStatus(http.StatusBadRequest) // an app released before the field rejects it
	a.svc.ConfigChanged()
	a.svc.Flush()
	if a.svc.ConfigState("drift") != "pending" {
		t.Errorf("state after a 400: %s", a.svc.ConfigState("drift"))
	}
}
