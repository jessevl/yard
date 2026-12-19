// @file caddyconf_gate_test.go
// @description Tests of the gate's proxy config: the sign-in site with its allowlist and the 404 fallback, forward auth forced on every public suite route, suite routes refused while the gate is off, keyed doors on and off, and the superuser paths refused on public suite names. Goldens plus structural checks, so a change of the golden cannot hide a hole.
package network

import (
	"encoding/json"
	"strings"
	"testing"

	"yard/internal/gate"
)

func suiteSite(host, app string, mod func(*Route)) Site {
	return site(host, "172.20.0.2:8070", func(r *Route) {
		r.App, r.Suite, r.Home = app, true, false
		r.AdminPaths, r.AdminRegexps = DashboardPaths, DashboardRegexps
		if mod != nil {
			mod(r)
		}
	})
}

var harbourKeyed = []string{"/s/*", "/dav/*", "/.well-known/caldav", "/.well-known/carddav", "/api/feed/*"}

func gateInput(sites ...Site) Input {
	return Input{
		YardHost: "orchard.local", YardUpstream: "127.0.0.1:7080", ACMEDirectory: "https://acme.example.test/directory",
		Gate: GateInput{On: true, Host: "signin.example.net"}, Sites: sites,
	}
}

// serverRoutes returns the main server's routes, keyed by host ("" for the fallback).
func serverRoutes(t *testing.T, in Input) map[string]map[string]any {
	t.Helper()
	b, err := Build(in)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	routes := m["apps"].(map[string]any)["http"].(map[string]any)["servers"].(map[string]any)["yard"].(map[string]any)["routes"].([]any)
	out := map[string]map[string]any{}
	for _, r := range routes {
		rm := r.(map[string]any)
		host := ""
		if match, ok := rm["match"].([]any); ok {
			host = match[0].(map[string]any)["host"].([]any)[0].(string)
		}
		out[host] = rm
	}
	return out
}

func TestGateGolden(t *testing.T) {
	t.Run("sign-in site, forward auth forced, keyed doors off", func(t *testing.T) {
		b, err := Build(gateInput(
			// Public without forward auth in its record: the config forces it on.
			suiteSite("mail.example.net", "harbour", func(r *Route) { r.Public = true; r.KeyedPaths = harbourKeyed }),
			site("vault.example.net", "172.20.0.3:80", func(r *Route) { r.Public = true }),
			site("photos.local", "172.19.0.4:2283", nil),
		))
		if err != nil {
			t.Fatal(err)
		}
		golden(t, "gate-signin", b)
	})
	t.Run("keyed doors on", func(t *testing.T) {
		b, err := Build(gateInput(
			suiteSite("mail.example.net", "harbour", func(r *Route) { r.Public = true; r.KeyedDoors = true; r.KeyedPaths = harbourKeyed }),
		))
		if err != nil {
			t.Fatal(err)
		}
		golden(t, "gate-keyed-doors", b)
	})
	t.Run("gate off, a suite route that was public", func(t *testing.T) {
		in := gateInput(suiteSite("mail.example.net", "harbour", func(r *Route) { r.Public = true; r.ForwardAuth = true; r.Home = true }))
		in.Gate = GateInput{}
		b, err := Build(in)
		if err != nil {
			t.Fatal(err)
		}
		golden(t, "gate-off-suite-refused", b)
	})
}

// With the gate off a public route with Yard's sign-in keeps it in the proxy config (fail closed): the config
// never drops the check, so nobody from the internet reaches the app.
func TestPublicAppKeepsForwardAuthWhileTheGateIsOff(t *testing.T) {
	for _, gateOn := range []bool{true, false} {
		in := gateInput(site("docs.example.net", "172.20.0.3:80", func(r *Route) { r.Public = true; r.ForwardAuth = true }))
		if !gateOn {
			in.Gate = GateInput{}
		}
		b, err := Build(in)
		if err != nil {
			t.Fatal(err)
		}
		rt := serverRoutes(t, in)["docs.example.net"]
		sub, _ := json.Marshal(rt)
		if !strings.Contains(string(sub), VerifyPath) || !strings.Contains(string(sub), CallbackPath) {
			t.Errorf("gate on=%v: forward auth missing from the route:\n%s", gateOn, sub)
		}
		if gateOn == false && strings.Contains(string(b), "signin.example.net") {
			t.Error("a sign-in site with the gate off")
		}
	}
}

func TestSignInSiteHasTheAllowlistAnd404Fallback(t *testing.T) {
	routes := serverRoutes(t, gateInput())
	site := routes["signin.example.net"]
	if site == nil {
		t.Fatal("no sign-in site")
	}
	sub := site["handle"].([]any)[0].(map[string]any)["routes"].([]any)
	if len(sub) != 2 {
		t.Fatalf("want the allowlist route and the 404, got %d routes", len(sub))
	}
	// The last route has no matcher and answers 404.
	last := sub[1].(map[string]any)
	if _, has := last["match"]; has {
		t.Error("the fallback must match everything")
	}
	if h := last["handle"].([]any)[0].(map[string]any); h["handler"] != "static_response" || h["status_code"].(float64) != 404 {
		t.Errorf("fallback: %v", h)
	}
	// The first goes to Yard, and its matchers are exactly gate.Allowlist: nothing more.
	first := sub[0].(map[string]any)
	if h := first["handle"].([]any)[0].(map[string]any); h["handler"] != "reverse_proxy" {
		t.Errorf("allowlist route: %v", h)
	}
	got := map[string]bool{}
	for _, m := range first["match"].([]any) {
		mm := m.(map[string]any)
		methods := mm["method"].([]any)
		for _, p := range mm["path"].([]any) {
			for _, me := range methods {
				got[me.(string)+" "+strings.TrimSuffix(p.(string), "*")] = true
			}
		}
		if len(mm) != 2 {
			t.Errorf("a matcher with something besides method and path: %v", mm)
		}
	}
	want := map[string]bool{}
	for _, r := range gate.Allowlist {
		for _, p := range r.Paths {
			for _, me := range r.Methods {
				want[me+" "+p] = true
				if me == "GET" {
					want["HEAD "+p] = true
				}
			}
		}
	}
	if len(got) != len(want) {
		t.Errorf("proxy allowlist %v differs from gate.Allowlist %v", got, want)
	}
	for k := range want {
		if !got[k] {
			t.Errorf("%s is on gate.Allowlist but not in the proxy config", k)
		}
	}
	// Every client gets it: no remote_ip matcher anywhere on this site.
	if strings.Contains(mustJSON(t, site), "remote_ip") {
		t.Error("the sign-in name must not depend on the client address")
	}
	// Without the gate there is no such site at all.
	in := gateInput()
	in.Gate = GateInput{}
	if serverRoutes(t, in)["signin.example.net"] != nil {
		t.Error("a sign-in site with the gate off")
	}
}

func TestSignInNameMustBeARealName(t *testing.T) {
	for _, bad := range []string{"", "signin", "signin.local", "x.tail1.ts.net", "Sign In.example.net", "orchard.local"} {
		in := gateInput()
		in.Gate.Host = bad
		if _, err := Build(in); err == nil {
			t.Errorf("sign-in name %q accepted", bad)
		}
	}
	in := gateInput(site("signin.example.net", "172.20.0.3:80", nil))
	if _, err := Build(in); err == nil {
		t.Error("a route on the sign-in name accepted")
	}
}

func TestEveryPublicSuiteRouteHasForwardAuth(t *testing.T) {
	for _, app := range []string{"harbour", "drift", "lighthouse", "reel"} {
		routes := serverRoutes(t, gateInput(suiteSite("a.example.net", app, func(r *Route) { r.Public = true; r.ForwardAuth = false })))
		if !strings.Contains(mustJSON(t, routes["a.example.net"]), VerifyPath) {
			t.Errorf("%s: a public suite route without forward auth", app)
		}
	}
	// A route that is not a suite app's does not need the gate: public without forward auth stays so.
	routes := serverRoutes(t, gateInput(site("vault.example.net", "172.20.0.3:80", func(r *Route) { r.Public = true })))
	if strings.Contains(mustJSON(t, routes["vault.example.net"]), VerifyPath) {
		t.Error("a non-suite route got forward auth")
	}
}

func TestSuiteRoutesAreNeverPublicWhileTheGateIsOff(t *testing.T) {
	in := gateInput(suiteSite("mail.example.net", "harbour", func(r *Route) { r.Public = true; r.Home = true }))
	in.Gate = GateInput{}
	if gates := siteGates(t, in); !gates["mail.example.net"] {
		t.Fatal("a suite route is public with the gate off")
	}
	// Even with no way in left, it serves loopback only, never everyone.
	in = gateInput(suiteSite("mail.example.net", "harbour", func(r *Route) { r.Public = true; r.Home = false }))
	in.Gate = GateInput{}
	if gates := siteGates(t, in); !gates["mail.example.net"] {
		t.Fatal("a suite route with only Public is public with the gate off")
	}
	// A non-suite route can still be public.
	in = gateInput(site("vault.example.net", "172.20.0.3:80", func(r *Route) { r.Public = true }))
	in.Gate = GateInput{}
	if gates := siteGates(t, in); gates["vault.example.net"] {
		t.Fatal("non-suite public route lost its public access")
	}
}

func TestKeyedDoorsLetOnlyTheCataloguePathsPastForwardAuth(t *testing.T) {
	keyedPaths := func(in Input) []string {
		sub := serverRoutes(t, in)["mail.example.net"]["handle"].([]any)[0].(map[string]any)["routes"].([]any)
		var out []string
		for _, r := range sub {
			rm := r.(map[string]any)
			h := rm["handle"].([]any)[0].(map[string]any)
			if h["handler"] == "reverse_proxy" && h["rewrite"] == nil && rm["match"] != nil {
				for _, p := range rm["match"].([]any)[0].(map[string]any)["path"].([]any) {
					out = append(out, p.(string))
				}
			}
		}
		return out
	}
	on := gateInput(suiteSite("mail.example.net", "harbour", func(r *Route) { r.Public = true; r.KeyedDoors = true; r.KeyedPaths = harbourKeyed }))
	if got := strings.Join(keyedPaths(on), " "); got != strings.Join(harbourKeyed, " ") {
		t.Errorf("keyed paths %q", got)
	}
	off := gateInput(suiteSite("mail.example.net", "harbour", func(r *Route) { r.Public = true; r.KeyedPaths = harbourKeyed }))
	if got := keyedPaths(off); len(got) != 0 {
		t.Errorf("keyed doors off but paths skip forward auth: %v", got)
	}
	// The record can't name other paths: only what the catalogue put in KeyedPaths counts, and a non-suite route has none.
	plain := gateInput(site("mail.example.net", "172.20.0.2:80", func(r *Route) {
		r.Public = true
		r.ForwardAuth = true
		r.KeyedDoors = true
		r.KeyedPaths = []string{"/*"}
	}))
	if got := keyedPaths(plain); len(got) != 0 {
		t.Errorf("a non-suite route got keyed doors: %v", got)
	}
	// Keyed doors without forward auth in front have nothing to skip.
	home := gateInput(suiteSite("mail.example.net", "harbour", func(r *Route) { r.Home = true; r.KeyedDoors = true; r.KeyedPaths = harbourKeyed }))
	if got := keyedPaths(home); len(got) != 0 {
		t.Errorf("keyed doors on a route without forward auth: %v", got)
	}
}

func TestSuperuserPathsAre404ForEveryoneOnAPublicSuiteName(t *testing.T) {
	routes := serverRoutes(t, gateInput(suiteSite("mail.example.net", "harbour", func(r *Route) { r.Public = true })))
	sub := routes["mail.example.net"]["handle"].([]any)[0].(map[string]any)["routes"].([]any)
	var refusal map[string]any
	for _, r := range sub {
		rm := r.(map[string]any)
		if h := rm["handle"].([]any)[0].(map[string]any); h["handler"] == "static_response" && rm["match"] != nil {
			refusal = rm
		}
	}
	if refusal == nil {
		t.Fatal("no refusal route")
	}
	if h := refusal["handle"].([]any)[0].(map[string]any); h["status_code"].(float64) != 404 {
		t.Errorf("superuser paths answer %v", h["status_code"])
	}
	body := mustJSON(t, refusal["match"])
	if strings.Contains(body, "remote_ip") {
		t.Error("the refusal depends on the client address: home clients would reach the superuser pages by the public name")
	}
	for _, p := range []string{"/_/", "/_", "/api/collections/_superusers/auth-with-password", "/api/admins", "/api/admins/auth-with-password"} {
		if !blockedByDashboardRule(p) {
			t.Errorf("%s is not on the refused list", p)
		}
	}
	// It comes before forward auth and the proxy, so it holds for the keyed doors too.
	first := mustJSON(t, sub[1])
	if !strings.Contains(first, `"/_/*"`) {
		t.Errorf("the refusal is not the first rule: %s", first)
	}
}

// innerRoutes returns the subroute routes of one site.
func innerRoutes(t *testing.T, in Input, host string) []map[string]any {
	t.Helper()
	site := serverRoutes(t, in)[host]
	if site == nil {
		t.Fatalf("no site %s", host)
	}
	var out []map[string]any
	for _, r := range site["handle"].([]any)[0].(map[string]any)["routes"].([]any) {
		out = append(out, r.(map[string]any))
	}
	return out
}

func TestEveryRouteDeletesAClientSentYardUserFirst(t *testing.T) {
	in := gateInput(
		suiteSite("mail.example.net", "harbour", func(r *Route) { r.Public = true; r.KeyedDoors = true; r.KeyedPaths = harbourKeyed }),
		site("vault.example.net", "172.20.0.3:80", func(r *Route) { r.Public = true }),
		site("photos.local", "172.19.0.4:2283", nil),
		site("plain.local", "172.19.0.5:80", func(r *Route) { r.ForwardAuth = true }),
	)
	for _, host := range []string{"mail.example.net", "vault.example.net", "photos.local", "plain.local"} {
		first := innerRoutes(t, in, host)[0]
		if _, has := first["match"]; has {
			t.Errorf("%s: the first route must match everything", host)
		}
		h := first["handle"].([]any)[0].(map[string]any)
		del, _ := h["request"].(map[string]any)["delete"].([]any)
		if h["handler"] != "headers" || len(del) != 1 || del[0] != "X-Yard-User" {
			t.Errorf("%s: first handler %v does not delete X-Yard-User", host, h)
		}
	}
}

func TestPublicSuiteNamesRefusePushRoutes(t *testing.T) {
	in := gateInput(
		suiteSite("mail.example.net", "harbour", func(r *Route) { r.Public = true; r.KeyedDoors = true; r.KeyedPaths = harbourKeyed }),
		suiteSite("mail.local", "harbour", nil),
	)
	has := func(host string) (paths []string, status float64) {
		for _, r := range innerRoutes(t, in, host) {
			ms, _ := r["match"].([]any)
			if len(ms) != 1 {
				continue
			}
			ps, _ := ms[0].(map[string]any)["path"].([]any)
			for _, p := range ps {
				if p == "/api/suite/roles" {
					for _, q := range ps {
						paths = append(paths, q.(string))
					}
					status = r["handle"].([]any)[0].(map[string]any)["status_code"].(float64)
				}
			}
		}
		return
	}
	paths, status := has("mail.example.net")
	if status != 404 {
		t.Fatalf("push routes on a public suite name: status %v", status)
	}
	want := map[string]bool{"/api/suite/people*": true, "/api/suite/roles": true, "/api/suite/dbadmin": true, "/api/suite/config": true, "/api/suite/restore/*": true}
	for _, p := range paths {
		delete(want, p)
		if p == "/api/suite/info" || p == "/api/suite/signin" {
			t.Errorf("%s must stay reachable", p)
		}
	}
	if len(want) != 0 {
		t.Errorf("not refused: %v", want)
	}
	if paths, _ := has("mail.local"); paths != nil {
		t.Error("a home-only suite name keeps its push routes (Yard's push goes to the published port)")
	}
}
