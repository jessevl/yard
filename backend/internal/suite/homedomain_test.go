// @file homedomain_test.go
// @description Tests of the home domain in the suite (homedomain.go): the address source with a domain set and unset, both names accepted for sign-in and no others, the pending diff, and the apply job with the fake docker (one recreate per app, the new values in .env, no automatic recreate).
package suite

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/network"
)

func setDomain(h *harness, d string) { h.svc.SetHomeDomain(func() string { return d }) }

func addRoute(t *testing.T, h *harness, host, app string) {
	t.Helper()
	col, _ := h.srv.App.FindCollectionByNameOrId("routes")
	rt := core.NewRecord(col)
	rt.Set("host", host)
	rt.Set("app", app)
	rt.Set("target", app+":8090")
	rt.Set("home", true)
	if err := h.srv.App.Save(rt); err != nil {
		t.Fatal(err)
	}
}

func TestAppAddressFollowsTheHomeDomain(t *testing.T) {
	h := newHarness(t, ports("harbour", "drift")(t))
	installAt(t, h, "harbour", "")
	installAt(t, h, "drift", "https://files.example.net")
	harbour, _ := Find("harbour")
	drift, _ := Find("drift")
	if got := h.svc.AppAddress(harbour); got != "https://harbour.local" {
		t.Errorf("unset: %s", got)
	}
	if got := h.svc.AppAddress(drift); got != "https://files.example.net" {
		t.Errorf("custom address changed: %s", got)
	}
	setDomain(h, "home.example.com")
	if got := h.svc.AppAddress(harbour); got != "https://harbour.home.example.com" {
		t.Errorf("set: %s", got)
	}
	if got := h.svc.yardAddress(); got != "https://yard.home.example.com" {
		t.Errorf("yard: %s", got)
	}
	if got := h.svc.suiteAppsValue(drift); got != "Yard=https://yard.home.example.com,Harbour=https://harbour.home.example.com" {
		t.Errorf("suite apps: %s", got)
	}
}

func TestOIDCRedirectAcceptsBothNamesAndNoOthers(t *testing.T) {
	h := newHarness(t, ports("harbour")(t))
	installAt(t, h, "harbour", "")
	a, _ := Find("harbour")
	cb := "/suite/callback"
	for _, ok := range []string{"https://harbour.local", "https://HARBOUR.local"} {
		if !h.svc.redirectAllowed(a, ok+cb) {
			t.Errorf("refused %s", ok)
		}
	}
	if h.svc.redirectAllowed(a, "https://harbour.home.example.com"+cb) {
		t.Error("a domain name without a domain was accepted")
	}
	setDomain(h, "home.example.com")
	addRoute(t, h, "harbour.local", "harbour")
	// Another app's route that would compete for a label does not give harbour that name.
	addRoute(t, h, "other.example.net", "drift")
	for _, ok := range []string{"https://harbour.local", "https://harbour.home.example.com"} {
		if !h.svc.redirectAllowed(a, ok+cb) {
			t.Errorf("refused %s", ok)
		}
	}
	for _, bad := range []string{"https://drift.home.example.com", "https://harbour.other.com", "https://other.home.example.com", "https://evil.home.example.com", "http://harbour.home.example.com", "https://harbour.home.example.com.evil.com"} {
		if h.svc.redirectAllowed(a, bad+cb) {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestHomeAppsPendingAndApply(t *testing.T) {
	h := newHarness(t, ports("harbour", "drift")(t))
	installAt(t, h, "harbour", "")
	installAt(t, h, "drift", "")
	awaitSuiteApps(t, h, len(suiteAppsJobs(t, h)))
	if p := h.svc.HomeAppsPending(); len(p) != 0 {
		t.Fatalf("pending with no domain: %v", p)
	}
	setDomain(h, "home.example.com")
	p := h.svc.HomeAppsPending()
	if len(p) != 2 || p[0].App != "harbour" || p[1].App != "drift" || p[1].Name != "Drift" {
		t.Fatalf("pending: %v", p)
	}
	// Nothing recreates by itself: the automatic sync leaves the apps alone.
	before := len(suiteAppsJobs(t, h))
	ups := len(h.upsBy["drift"]) + len(h.upsBy["harbour"])
	h.svc.SyncAll("system")
	h.svc.Sync("system", "drift")
	awaitSuiteApps(t, h, before)
	if n := len(h.upsBy["drift"]) + len(h.upsBy["harbour"]); n != ups {
		t.Fatalf("recreated behind the back: %d -> %d", ups, n)
	}

	id, err := h.svc.ApplyHomeApps("owner")
	if err != nil {
		t.Fatal(err)
	}
	if job := h.await(t, id); job.GetString("status") != "succeeded" {
		t.Fatalf("job: %s %s", job.GetString("status"), job.GetString("error"))
	}
	if n := len(h.upsBy["drift"]) + len(h.upsBy["harbour"]); n != ups+2 {
		t.Errorf("recreates: %d, want %d", n, ups+2)
	}
	env := h.envOf(t, "drift")
	for _, w := range []string{"DRIFT_PUBLIC_URL=https://drift.home.example.com\n", "DRIFT_YARD_URL=https://yard.home.example.com\n", "DRIFT_SUITE_APPS=Yard=https://yard.home.example.com,Harbour=https://harbour.home.example.com\n"} {
		if !strings.Contains(env, w) {
			t.Errorf("drift .env lacks %q:\n%s", w, env)
		}
	}
	if p := h.svc.HomeAppsPending(); len(p) != 0 {
		t.Errorf("still pending: %v", p)
	}
	// Removing the domain brings the .local names back, again only on apply.
	setDomain(h, "")
	if p := h.svc.HomeAppsPending(); len(p) != 2 {
		t.Fatalf("pending after removal: %v", p)
	}
	id, _ = h.svc.ApplyHomeApps("owner")
	if job := h.await(t, id); job.GetString("status") != "succeeded" {
		t.Fatalf("job: %s", job.GetString("error"))
	}
	if env := h.envOf(t, "harbour"); !strings.Contains(env, "HARBOUR_PUBLIC_URL=https://harbour.local\n") {
		t.Errorf("harbour .env:\n%s", env)
	}
	// Nothing to do: the job succeeds and recreates nothing.
	n := len(h.upsBy["drift"])
	id, _ = h.svc.ApplyHomeApps("owner")
	h.await(t, id)
	if len(h.upsBy["drift"]) != n {
		t.Error("recreated with nothing pending")
	}
}

// One prefix, two names: renaming the app's .local route renames its domain name, the .env values, the sign-in origins
// and the pending list with it.
func TestRouteRenameMovesBothNames(t *testing.T) {
	h := newHarness(t, ports("harbour")(t))
	installAt(t, h, "harbour", "")
	setDomain(h, "home.example.com")
	harbour, _ := Find("harbour")
	col, _ := h.srv.App.FindCollectionByNameOrId("routes")
	rt := core.NewRecord(col)
	rt.Set("host", "mail.local")
	rt.Set("app", "harbour")
	rt.Set("target", "harbour:8090")
	rt.Set("home", true)
	if err := h.srv.App.Save(rt); err != nil {
		t.Fatal(err)
	}
	if got := h.svc.AppAddress(harbour); got != "https://mail.home.example.com" {
		t.Errorf("address: %s", got)
	}
	if !h.svc.redirectAllowed(harbour, "https://mail.home.example.com/suite/callback") || !h.svc.redirectAllowed(harbour, "https://mail.local/suite/callback") {
		t.Error("origins do not follow the route name")
	}
	if h.svc.redirectAllowed(harbour, "https://harbour.home.example.com/suite/callback") {
		t.Error("the old name is still accepted")
	}
	if p := h.svc.HomeAppsPending(); len(p) != 1 || p[0].App != "harbour" {
		t.Fatalf("pending: %v", p)
	}
	id, _ := h.svc.ApplyHomeApps("owner")
	h.await(t, id)
	rt.Set("host", "post.local")
	if err := h.srv.App.Save(rt); err != nil {
		t.Fatal(err)
	}
	if p := h.svc.HomeAppsPending(); len(p) != 1 {
		t.Errorf("a rename did not make the app pending: %v", p)
	}
}

func TestSwitcherAppsGiveTheDomainNameFirst(t *testing.T) {
	h := newHarness(t, ports("harbour")(t))
	installAt(t, h, "harbour", "")
	got := h.svc.SwitcherApps()
	if len(got) != 1 || got[0].URL != "https://harbour.local" || got[0].LocalURL != "" {
		t.Fatalf("unset: %+v", got)
	}
	setDomain(h, "home.example.com")
	got = h.svc.SwitcherApps()
	if len(got) != 1 || got[0].URL != "https://harbour.home.example.com" || got[0].LocalURL != "https://harbour.local" {
		t.Errorf("set: %+v", got)
	}
}

// A name only counts when the alias computation gives it to a route of this app: a name that belongs to another app's
// route is not an origin for this one, even when it has the same label.
func TestOriginsOnlyForNamesOfTheApp(t *testing.T) {
	h := newHarness(t, ports("harbour", "drift")(t))
	installAt(t, h, "harbour", "")
	setDomain(h, "home.example.com")
	harbour, _ := Find("harbour")
	// "drift" owns drift.home.example.com; harbour has no route at all.
	addRoute(t, h, "drift.local", "drift")
	for _, o := range h.svc.originsOf(harbour) {
		if strings.Contains(o, "home.example.com") {
			t.Errorf("harbour was given %s", o)
		}
	}
	addRoute(t, h, "harbour.local", "harbour")
	got := strings.Join(h.svc.originsOf(harbour), " ")
	if !strings.Contains(got, "https://harbour.home.example.com") || !strings.Contains(got, "https://harbour.local") || strings.Contains(got, "drift.home") {
		t.Errorf("origins %s", got)
	}
}

// Another server on the network already answers drift.local: the app is told the name Yard picked, and its route follows.
func TestInstallTakesANameNobodyElseAnswers(t *testing.T) {
	h := newHarness(t, ports("harbour", "drift")(t))
	h.svc.opts.FreeHost = func(_ context.Context, app string) (string, error) { return app + "-orchard.local", nil }
	installAt(t, h, "drift", "")
	if env := h.envOf(t, "drift"); !strings.Contains(env, "DRIFT_PUBLIC_URL=https://drift-orchard.local\n") {
		t.Errorf("env:\n%s", env)
	}
	if got := h.svc.RouteHost("drift"); got != "drift-orchard.local" {
		t.Errorf("route host %q", got)
	}
	setDomain(h, "home.example.com")
	installAt(t, h, "harbour", "")
	if env := h.envOf(t, "harbour"); !strings.Contains(env, "HARBOUR_PUBLIC_URL=https://harbour-orchard.home.example.com\n") {
		t.Errorf("env:\n%s", env)
	}
	if got := h.svc.RouteHost("harbour"); got != "harbour-orchard.local" {
		t.Errorf("route host under a domain %q", got)
	}
}

func TestRouteHostLeavesOtherAddressesToTheNetwork(t *testing.T) {
	h := newHarness(t, ports("drift")(t))
	if got := h.svc.RouteHost("drift"); got != "" {
		t.Errorf("not installed: %q", got)
	}
	installAt(t, h, "drift", "https://files.example.net")
	for _, slug := range []string{"drift", "immich"} {
		if got := h.svc.RouteHost(slug); got != "" {
			t.Errorf("%s: %q", slug, got)
		}
	}
}

func TestInstallSaysWhenNoNameIsFree(t *testing.T) {
	h := newHarness(t, ports("drift")(t))
	h.svc.opts.FreeHost = func(context.Context, string) (string, error) {
		return "", fmt.Errorf("%w: drift.local is already answered", network.ErrConflict)
	}
	res := h.do("POST", "/api/yard/suite/drift/install", h.admin, installBody())
	if res.Code != http.StatusUnprocessableEntity || !strings.Contains(res.Body.String(), "already uses the names Yard would give Drift") {
		t.Errorf("%d %s", res.Code, res.Body)
	}
	if _, installed := h.dep.State("drift"); installed {
		t.Error("the app was installed without a name")
	}
}
