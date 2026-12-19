// @file caddyconf_test.go
// @description Golden-file tests for the Caddy config and checks of the rules that keep the box safe, plain HTTP at home included.
package network

import (
	"bytes"
	"encoding/json"
	"flag"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"yard/internal/clientip"
)

var update = flag.Bool("update", false, "rewrite golden files")

func golden(t *testing.T, name string, got []byte) {
	t.Helper()
	got = append(bytes.TrimRight(got, "\n"), '\n')
	path := filepath.Join("testdata", name+".golden.json")
	if *update {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(bytes.ReplaceAll(want, []byte("\r\n"), []byte("\n")), got) {
		t.Errorf("%s differs from its golden file (run with -update to see the diff)\n got: %s", name, got)
	}
}

func site(host, dial string, mod func(*Route)) Site {
	r := Route{Host: host, Target: dial, Home: true}
	if mod != nil {
		mod(&r)
	}
	return Site{Route: r, Dial: dial}
}

func TestBuildGolden(t *testing.T) {
	t.Run("home only with a dynamic IPv6 prefix", func(t *testing.T) {
		clientip.SetLocalPrefixes([]netip.Prefix{netip.MustParsePrefix("2a02:1:1234:5600::/64")})
		t.Cleanup(func() { clientip.SetLocalPrefixes(nil) })
		b, err := Build(Input{
			YardHost: "orchard.local", YardUpstream: "127.0.0.1:7080",
			Sites: []Site{site("photos.local", "172.19.0.4:2283", func(r *Route) { r.HomeHTTP = true })},
		})
		if err != nil {
			t.Fatal(err)
		}
		golden(t, "home-dynamic-ipv6", b)
	})
	t.Run("home only", func(t *testing.T) {
		b, err := Build(Input{
			YardHost: "orchard.local", YardUpstream: "127.0.0.1:7080",
			Sites: []Site{site("photos.local", "172.19.0.4:2283", nil), site("drift.local", "172.18.0.2:3000", nil)},
		})
		if err != nil {
			t.Fatal(err)
		}
		golden(t, "home-only", b)
	})
	t.Run("plain http at home", func(t *testing.T) {
		b, err := Build(Input{
			YardHost: "orchard.local", YardUpstream: "127.0.0.1:7080",
			Sites: []Site{
				site("drift.local", "172.18.0.2:8090", func(r *Route) { r.HomeHTTP = true }),
				site("photos.local", "172.19.0.4:2283", nil),
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		golden(t, "home-http", b)
	})
	t.Run("public tailnet and forward auth", func(t *testing.T) {
		b, err := Build(Input{
			YardHost: "orchard.local", YardUpstream: "127.0.0.1:7080",
			YardTailnetHost: "orchard.tail1234.ts.net",
			TailnetCerts:    []Cert{{Host: "orchard.tail1234.ts.net", CertFile: "/data/ts/orchard.tail1234.ts.net.crt", KeyFile: "/data/ts/orchard.tail1234.ts.net.key"}},
			ACMEDirectory:   "https://acme.example.test/directory", ACMEEmail: "admin@example.net",
			Sites: []Site{
				site("vault.example.net", "172.20.0.2:80", func(r *Route) { r.Public = true }),
				site("docs.local", "172.21.0.3:8000", func(r *Route) { r.ForwardAuth = true; r.Tailnet = true }),
				site("tv.local", "172.22.0.5:8096", func(r *Route) { r.Home = false; r.Tailnet = true }),
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		golden(t, "public-tailnet-forwardauth", b)
	})
	t.Run("public suite app keeps its dashboard private", func(t *testing.T) {
		b, err := Build(Input{
			YardHost: "orchard.local", YardUpstream: "127.0.0.1:7080",
			ACMEDirectory: "https://acme.example.test/directory",
			Sites: []Site{
				site("mail.example.net", "172.20.0.2:8070", func(r *Route) {
					r.App = "harbour"
					r.Public = true
					r.AdminPaths, r.AdminRegexps = DashboardPaths, DashboardRegexps
				}),
				site("photos.local", "172.19.0.4:2283", func(r *Route) { r.App = "immich" }),
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		golden(t, "public-suite-dashboard", b)
	})
}

// The dashboard rule is on the routes that ask for it and nowhere else.
func TestOnlyRoutesWithAdminPathsGetTheDashboardRule(t *testing.T) {
	b, err := Build(Input{YardHost: "orchard.local", YardUpstream: "127.0.0.1:7080", Sites: []Site{
		site("mail.example.net", "172.20.0.2:8070", func(r *Route) { r.Public = true; r.AdminPaths, r.AdminRegexps = DashboardPaths, DashboardRegexps }),
		site("vault.example.net", "172.20.0.3:80", func(r *Route) { r.Public = true }),
	}})
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	routes := m["apps"].(map[string]any)["http"].(map[string]any)["servers"].(map[string]any)["yard"].(map[string]any)["routes"].([]any)
	has := map[string]bool{}
	for _, r := range routes[:len(routes)-1] {
		rm := r.(map[string]any)
		host := rm["match"].([]any)[0].(map[string]any)["host"].([]any)[0].(string)
		has[host] = strings.Contains(mustJSON(t, rm), `"/_/*"`)
	}
	if !has["mail.example.net"] || has["vault.example.net"] || has["orchard.local"] {
		t.Errorf("dashboard rule on %v", has)
	}
}

// blockedByDashboardRule mirrors how Caddy reads the patterns: a trailing /* is a prefix, anything else is exact.
func blockedByDashboardRule(path string) bool {
	for _, p := range DashboardPaths {
		if prefix, ok := strings.CutSuffix(p, "*"); ok && strings.HasPrefix(path, prefix) || p == path {
			return true
		}
	}
	for _, re := range DashboardRegexps {
		if regexp.MustCompile(re).MatchString(path) {
			return true
		}
	}
	return false
}

// The rule closes the dashboard and PocketBase's superuser-only API and leaves everything an app's browser calls.
func TestDashboardRuleBlocksSuperuserSurfacesAndNothingTheAppsUse(t *testing.T) {
	for _, p := range []string{
		"/_", "/_/", "/_/index.html", "/api/collections", "/api/collections/_superusers/auth-with-password",
		"/api/collections/_superusers/auth-refresh", "/api/collections/_superusers/records", "/api/collections/users",
		"/api/collections/users/truncate", "/api/collections/users/impersonate/abc", "/api/collections/import",
		"/api/collections/meta/scaffolds", "/api/settings", "/api/settings/test/s3", "/api/logs", "/api/logs/stats",
		"/api/backups", "/api/backups/x.zip", "/api/backups/upload", "/api/crons", "/api/crons/job", "/api/admins", "/api/admins/auth-with-password",
	} {
		if !blockedByDashboardRule(p) {
			t.Errorf("%s is not blocked", p)
		}
	}
	for _, p := range []string{
		"/", "/assets/app.js", "/api/collections/users/auth-with-password", "/api/collections/users/auth-refresh",
		"/api/collections/users/auth-methods", "/api/collections/users/records", "/api/collections/users/records/abc",
		"/api/collections/items/records", "/api/collections/workspace_members/records", "/api/realtime",
		"/api/files/items/abc/photo.jpg", "/api/health", "/api/batch", "/api/collections-x",
	} {
		if blockedByDashboardRule(p) {
			t.Errorf("%s is blocked", p)
		}
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestYardIsNeverPublic(t *testing.T) {
	// Yard's host is taken by Build itself, so an input route cannot redefine it as public.
	_, err := Build(Input{
		YardHost: "orchard.local", YardUpstream: "127.0.0.1:7080",
		Sites: []Site{site("orchard.local", "127.0.0.1:1", func(r *Route) { r.Public = true })},
	})
	if err == nil || !strings.Contains(err.Error(), "twice") {
		t.Fatalf("err = %v", err)
	}
}

// siteGates maps each host to whether its route starts with a client-address gate.
func siteGates(t *testing.T, in Input) map[string]bool {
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
	gated := map[string]bool{}
	for _, r := range routes[:len(routes)-1] {
		rm := r.(map[string]any)
		host := rm["match"].([]any)[0].(map[string]any)["host"].([]any)[0].(string)
		first := rm["handle"].([]any)[0].(map[string]any)["routes"].([]any)[1].(map[string]any)
		_, gated[host] = first["match"]
	}
	return gated
}

func TestOnlyPublicRoutesAreOpenToPublicClients(t *testing.T) {
	gated := siteGates(t, Input{YardHost: "orchard.local", YardUpstream: "127.0.0.1:7080", Sites: []Site{
		site("vault.example.net", "172.20.0.2:80", func(r *Route) { r.Public = true }),
		site("photos.local", "172.19.0.4:2283", nil),
	}})
	if gated["vault.example.net"] || !gated["photos.local"] || !gated["orchard.local"] {
		t.Errorf("gates = %v", gated)
	}
}

func TestBuildRefusesBadInput(t *testing.T) {
	up := "127.0.0.1:7080"
	bad := []Input{
		{YardHost: "Orchard.local", YardUpstream: up},
		{YardHost: "orchard.local"},
		{YardHost: "orchard.local", YardUpstream: up, Sites: []Site{site("*.local", "1.2.3.4:5", nil)}},
		{YardHost: "orchard.local", YardUpstream: up, Sites: []Site{site("a.local", "", nil)}},
		{YardHost: "orchard.local", YardUpstream: up, Sites: []Site{site("a.local", "1.2.3.4:5", nil), site("a.local", "1.2.3.4:6", nil)}},
	}
	for i, in := range bad {
		if _, err := Build(in); err == nil {
			t.Errorf("case %d: expected an error", i)
		}
	}
}

func TestBuildIsDeterministic(t *testing.T) {
	in := Input{YardHost: "orchard.local", YardUpstream: "127.0.0.1:7080", Sites: []Site{
		site("b.local", "1.1.1.1:1", nil), site("a.local", "1.1.1.1:2", nil), site("c.example.net", "1.1.1.1:3", nil),
	}}
	first, _ := Build(in)
	for i := 0; i < 20; i++ {
		if again, _ := Build(in); !bytes.Equal(first, again) {
			t.Fatal("output changed between runs")
		}
	}
}

func TestValidHost(t *testing.T) {
	for _, ok := range []string{"photos.local", "a", "vault.example.net", "x-1.y"} {
		if ValidHost(ok) != nil {
			t.Errorf("%q should be valid", ok)
		}
	}
	for _, bad := range []string{"", "Photos.local", "a..b", "-a.local", "a_b.local", "a.local:80", "*.local", "a b.local"} {
		if ValidHost(bad) == nil {
			t.Errorf("%q should be invalid", bad)
		}
	}
}

func TestPlainHTTPServesOnlyTheCARootAndRedirectsTheRest(t *testing.T) {
	b, err := Build(Input{YardHost: "orchard.local", YardUpstream: "127.0.0.1:7080"})
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Apps struct {
			HTTP struct {
				Servers map[string]struct {
					Listen []string `json:"listen"`
					Routes []any    `json:"routes"`
				} `json:"servers"`
			} `json:"http"`
		} `json:"apps"`
	}
	if err := json.Unmarshal(b, &cfg); err != nil {
		t.Fatal(err)
	}
	plain := cfg.Apps.HTTP.Servers["yard-http"]
	if len(plain.Listen) != 1 || plain.Listen[0] != ":80" || len(plain.Routes) != 2 {
		t.Fatalf("plain server: %+v", plain)
	}
	raw, _ := json.Marshal(plain.Routes)
	s := string(raw)
	for _, want := range []string{`"/ca"`, `"orchard.local"`, caRootUpstreamPath, `"status_code":308`, `https://{http.request.host}{http.request.uri}`, "192.168.0.0/16", "100.64.0.0/10"} {
		if !strings.Contains(s, want) {
			t.Errorf("plain server lacks %s", want)
		}
	}
}

// Port 80 proxies a name only for a route that may have plain HTTP: home clients, a .local name, no sign-in in front,
// never Yard's own name. Anything else on port 80 is the redirect to HTTPS.
func TestPlainHTTPOnlyForAllowedRoutes(t *testing.T) {
	on := func(r *Route) { r.HomeHTTP = true }
	sites := []Site{
		site("drift.local", "172.18.0.2:8090", on),
		site("photos.local", "172.19.0.4:2283", nil),
		site("vault.local", "172.19.0.5:80", func(r *Route) { r.HomeHTTP, r.ForwardAuth = true, true }),
		site("away.local", "172.19.0.6:80", func(r *Route) { r.HomeHTTP, r.Home, r.Tailnet = true, false, true }),
		site("vault.example.net", "172.19.0.7:80", on),
		site("orchard.local", "172.19.0.8:80", on),
	}
	srv := plainServer("orchard.local", "127.0.0.1:7080", sites)
	b, _ := json.Marshal(srv)
	text := string(b)
	if !strings.Contains(text, `"dial":"172.18.0.2:8090"`) {
		t.Error("drift.local is not served over HTTP")
	}
	for _, dial := range []string{"172.19.0.4:2283", "172.19.0.5:80", "172.19.0.6:80", "172.19.0.7:80", "172.19.0.8:80"} {
		if strings.Contains(text, dial) {
			t.Errorf("%s is served over HTTP", dial)
		}
	}
	routes := srv["routes"].([]any)
	served := routes[1].(map[string]any)["match"].([]any)[0].(map[string]any)
	if r := served["remote_ip"].(map[string]any)["ranges"].([]string); strings.Join(r, ",") != strings.Join(HomeRanges, ",") {
		t.Errorf("plain HTTP serves %v, want the home ranges only", r)
	}
	last := routes[len(routes)-1].(map[string]any)["handle"].([]any)[0].(map[string]any)
	if last["status_code"] != 308 {
		t.Errorf("the last route on port 80 is not the redirect: %v", last)
	}
}
