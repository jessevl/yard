// @file caddyconf.go
// @description Caddy's JSON config as a pure function of the routes: one HTTPS server, a host matcher per route, access by client address per way in, forward auth, and certificates from three sources.
// Used by: Service (reconcile), tests with golden files.
//
// Why a pure function: the proxy is the only thing between the internet and the box, so the config it gets must be
// reviewable as data. Nothing here talks to Caddy or reads state; Build gets everything it needs in Input.
//
// Access. Every route lists the client ranges it serves: At home adds the home ranges, Tailnet adds
// Tailscale's, Public serves everyone. A request from outside that set gets 403 before it reaches the app, and a host
// that is no route at all gets 403 from public addresses and 404 from the home network. Yard's own route is added by
// Build itself, with home and tailnet only, so no input can make it public.
//
// The gate. With Input.Gate on, one more site answers the sign-in name for every client: the pages and calls of
// gate.Allowlist go to Yard and everything else is a 404. Suite apps get two more rules, whatever their record says: a
// public suite route always has forward auth in front, its superuser paths are a 404 for everyone, and with the gate off
// a suite route is never public. A suite route with "keyed doors" lets the app's own key-checked paths (share links,
// sync, Cast) past forward auth and nothing else.
//
// Plain HTTP. Port 80 serves Yard's CA root and redirects everything else to HTTPS, except a route with HomeHTTP:
// its .local name is proxied over HTTP to home-network clients only. Everyone else on that name still gets the redirect,
// and so still meets the HTTPS server's own access rules. Yard's own name is never served over HTTP.
//
// Certificates. Names ending in .local use Caddy's internal CA ("tls internal"); other names get ACME from the CA
// directory in Input over HTTP-01 or TLS-ALPN-01, which Caddy does without any DNS-provider module; names on
// the tailnet use the files `tailscale cert` wrote and are kept out of Caddy's own issuance.
//
// The home domain. With Input.Home set, every name one label below the domain shares one wildcard certificate
// obtained over DNS-01 through the provider's Caddy module: the wildcard is listed in tls.certificates.automate and in
// its own automation policy, and the per-name hosts are listed in skip_certificates so Caddy does not ask for them
// one by one (Caddy has no "prefer wildcard" switch). Names under the domain are never public, whatever the route says.
package network

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"

	"yard/internal/gate"
)

// Route is one name the proxy answers and where it goes.
type Route struct {
	// Host is the DNS name, lower case: "photos.local", "vault.example.net".
	Host string `json:"host"`
	// App is the app slug, or "" for a route that is not an app's.
	App string `json:"app"`
	// Target is what the person sees: "immich-server:2283", "host:8123".
	Target string `json:"target"`
	// Home, Tailnet and Public are the three ways in.
	Home    bool `json:"home"`
	Tailnet bool `json:"tailnet"`
	Public  bool `json:"public"`
	// ForwardAuth puts Yard's sign-in in front of the app.
	ForwardAuth bool `json:"forwardAuth"`
	// RateLimit asks for failed sign-ins to be slowed down. The proxy has no module for it, see ratelimit.go.
	RateLimit bool `json:"rateLimit"`
	// HomeHTTP also serves a .local name over plain HTTP to home clients; routes.go keeps it off Yard's sign-in.
	HomeHTTP bool `json:"homeHttp"`
	// AdminPaths are path patterns answered 403 to every client outside the home and tailnet ranges, on every route that
	// lists them, public ones too. The service fills them for a suite app's PocketBase dashboard ("/_", "/_/*");
	// not stored, so a route record cannot switch the rule off.
	AdminPaths []string `json:"-"`
	// Suite is true for a bundled suite app's route (the service fills it from the app list; not stored). The gate's rules
	// apply to these routes only.
	Suite bool `json:"-"`
	// KeyedDoors lets KeyedPaths past forward auth on a suite route: share links, sync and Cast, which the app checks
	// with its own key.
	KeyedDoors bool `json:"keyedDoors"`
	// KeyedPaths are the app's key-checked path patterns, from the suite catalogue, never from the record.
	KeyedPaths []string `json:"-"`
	// AdminRegexps are the same for the paths a glob cannot say (one path segment), as Caddy path_regexp patterns.
	AdminRegexps []string `json:"-"`
}

// DashboardPaths are PocketBase's dashboard ("/_" and everything under "/_/") and its superuser-only API: the
// superuser's own auth collection (its sign-in must not face the internet), collection admin (list, create, import, meta), settings, logs, backups and crons.
// Nothing here is called by a browser app: Harbour and Drift use /api/collections/<name>/records and the users
// collection's auth routes, /api/realtime, /api/files and their own /api/<app> routes, none of which match.
var DashboardPaths = []string{
	"/_", "/_/*", "/api/admins", "/api/admins/*",
	"/api/collections", "/api/collections/_superusers", "/api/collections/_superusers/*",
	"/api/collections/import", "/api/collections/meta/*",
	"/api/settings", "/api/settings/*",
	"/api/logs", "/api/logs/*",
	"/api/backups", "/api/backups/*",
	"/api/crons", "/api/crons/*",
}

// DashboardRegexps are the superuser-only routes with one free segment: viewing, changing, deleting or truncating one
// collection (/api/collections/<name>[/truncate]) and impersonating a record (/api/collections/<name>/impersonate/<id>).
// /api/collections/<name>/records and the auth routes do not match.
var DashboardRegexps = []string{
	`^/api/collections/[^/]+/?$`,
	`^/api/collections/[^/]+/truncate/?$`,
	`^/api/collections/[^/]+/impersonate/.*$`,
}

// Site is a route with the address the proxy dials, resolved by the caller from Target.
type Site struct {
	Route
	// Dial is "ip:port" as reachable from the host's network namespace.
	Dial string
}

// Cert is a certificate file pair for one name, as paths inside the yard-proxy container.
type Cert struct {
	Host     string
	CertFile string
	KeyFile  string
}

// GateInput is the gate setting as Build needs it.
type GateInput struct {
	On bool
	// Host is the sign-in name; it must be a name that can get a real certificate.
	Host string
}

// Input is everything Build needs.
type Input struct {
	Sites []Site
	// Gate is the sign-in name's setting; Gate.On adds the sign-in site and the suite rules above.
	Gate GateInput
	// YardHost is Yard's own name ("orchard.local"); it always gets a route.
	YardHost string
	// YardUpstream is where Yard listens for the proxy ("127.0.0.1:7080").
	YardUpstream string
	// YardTailnetHost is Yard's name on the tailnet ("orchard.tail1234.ts.net"), or "".
	YardTailnetHost string
	// TailnetCerts are certificates for names on the tailnet.
	TailnetCerts []Cert
	// ACMEDirectory is the ACME CA's directory URL for custom domains.
	ACMEDirectory string
	// ACMEEmail is the contact address given to the CA; optional.
	ACMEEmail string
	// DNSHosts are the public names that get their certificate over DNS-01 with the home domain's provider, so
	// they need no port 80. Ignored without Home. Every other public name keeps ACME HTTP-01.
	DNSHosts []string
	// Home is the home domain's certificate setup, or nil when none is set.
	Home *HomeInput
}

// HomeInput is what Build needs of the home domain.
type HomeInput struct {
	// Domain is the home domain, lower case: "home.example.com".
	Domain string
	// Provider is the caddy-dns module's JSON, including its "name" (DNSProvider.CaddyProvider).
	Provider map[string]any
	// Directory is the ACME directory the wildcard is requested from: Let's Encrypt staging until a staging
	// certificate exists, then the production directory.
	Directory string
}

// Paths on the proxy side of the Yard/proxy boundary.
const (
	// VerifyPath is where forward auth asks Yard whether a request may pass.
	VerifyPath = "/api/yard/auth/verify"
	// CallbackPath is served on the app's own name and handed to Yard, so the sign-in cookie lands on that name.
	// TrustPath is served over plain HTTP on Yard's own name so a device can fetch the CA root before it trusts it.
	TrustPath = "/ca"
	// caRootUpstreamPath is the Yard endpoint TrustPath is rewritten to.
	caRootUpstreamPath = "/api/yard/network/ca/root.crt"
	CallbackPath       = "/.yard/auth/callback"
	// callbackUpstreamPath is the Yard endpoint CallbackPath is rewritten to.
	callbackUpstreamPath = "/api/yard/auth/forward/callback"
	// AdminListen is Caddy's admin API address; the proxy uses the host network, so it is the host's loopback.
	AdminListen = "127.0.0.1:2019"
)

// DefaultACMEDirectory is the CA custom domains use until the setting says otherwise. It is a US CA (Let's Encrypt),
// kept as the default only until a person picks another.
const DefaultACMEDirectory = "https://acme-v02.api.letsencrypt.org/directory"

var hostPattern = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*$`)

// ValidHost reports whether host is a name Yard will route: lower-case DNS labels, no wildcard, no port.
func ValidHost(host string) error {
	if len(host) > 253 || !hostPattern.MatchString(host) {
		return fmt.Errorf("%q is not a valid host name", host)
	}
	return nil
}

// IsLocalName reports whether host is on the local network's mDNS domain.
func IsLocalName(host string) bool { return strings.HasSuffix(host, ".local") }

// IsUnder reports whether host is exactly one label below domain ("photos.home.example.com" under "home.example.com"),
// the only names `*.domain` covers.
func IsUnder(host, domain string) bool {
	if domain == "" || !strings.HasSuffix(host, "."+domain) {
		return false
	}
	return !strings.Contains(strings.TrimSuffix(host, "."+domain), ".")
}

// IsTailnetName reports whether host is a Tailscale name.
func IsTailnetName(host string) bool { return strings.HasSuffix(host, ".ts.net") }

// Build returns Caddy's config as JSON. The output is stable: same input, same bytes.
func Build(in Input) ([]byte, error) {
	if err := ValidHost(in.YardHost); err != nil {
		return nil, fmt.Errorf("yard host: %w", err)
	}
	if in.YardUpstream == "" {
		return nil, fmt.Errorf("yard upstream: empty")
	}
	sites := make([]Site, 0, len(in.Sites)+2)
	seen := map[string]bool{}
	add := func(s Site) error {
		if err := ValidHost(s.Host); err != nil {
			return err
		}
		if seen[s.Host] {
			return fmt.Errorf("host %s appears twice", s.Host)
		}
		seen[s.Host] = true
		sites = append(sites, s)
		return nil
	}
	// Yard's own routes first and fixed: home and tailnet, never public, no forward auth (Yard has its own sign-in).
	yard := func(host string) Site {
		return Site{Route: Route{Host: host, Target: "yard", Home: true, Tailnet: true}, Dial: in.YardUpstream}
	}
	if err := add(yard(in.YardHost)); err != nil {
		return nil, err
	}
	if in.YardTailnetHost != "" {
		if err := add(yard(in.YardTailnetHost)); err != nil {
			return nil, err
		}
	}
	if in.Home != nil {
		if err := ValidHomeDomain(in.Home.Domain); err != nil {
			return nil, fmt.Errorf("home domain: %w", err)
		}
		if in.Home.Directory == "" || in.Home.Provider["name"] == nil {
			return nil, fmt.Errorf("home domain: no certificate authority or DNS provider")
		}
		if err := add(yard(HomeYardHost(in.Home.Domain, in.YardHost))); err != nil {
			return nil, err
		}
	}
	if in.Gate.On {
		if err := ValidGateHost(in.Gate.Host); err != nil {
			return nil, fmt.Errorf("sign-in name: %w", err)
		}
		if in.Gate.Host == in.YardHost || in.Gate.Host == in.YardTailnetHost {
			return nil, fmt.Errorf("sign-in name %s is Yard's own name", in.Gate.Host)
		}
		if in.Home != nil && (in.Gate.Host == in.Home.Domain || strings.HasSuffix(in.Gate.Host, "."+in.Home.Domain)) {
			return nil, fmt.Errorf("sign-in name %s is under the home domain, which never faces the internet", in.Gate.Host)
		}
	}
	rest := append([]Site(nil), in.Sites...)
	sort.Slice(rest, func(i, j int) bool { return rest[i].Host < rest[j].Host })
	var served []Site // the sites as they are served, after the suite rules
	for _, s := range rest {
		if s.Dial == "" {
			return nil, fmt.Errorf("route %s: no address to dial", s.Host)
		}
		s.Route = suiteRules(s.Route, in.Gate.On)
		if in.Home != nil && (s.Host == in.Home.Domain || strings.HasSuffix(s.Host, "."+in.Home.Domain)) {
			// Whatever the record says: the home domain's names point at a private address and are never public.
			s.Public, s.HomeHTTP = false, false
			if !s.Home && !s.Tailnet {
				s.Home = true
			}
		}
		if err := add(s); err != nil {
			return nil, err
		}
		served = append(served, s)
	}
	gateHost := ""
	if in.Gate.On {
		gateHost = in.Gate.Host
		if seen[gateHost] {
			return nil, fmt.Errorf("sign-in name %s is also a route", gateHost)
		}
		seen[gateHost] = true
	}

	routes := make([]any, 0, len(sites)+1)
	var internal, acme, skip, viaDNS []string
	dnsHost := map[string]bool{}
	if in.Home != nil {
		for _, h := range in.DNSHosts {
			dnsHost[h] = true
		}
	}
	for _, s := range sites {
		routes = append(routes, siteRoute(s, in.YardUpstream))
		switch {
		case IsLocalName(s.Host):
			internal = append(internal, s.Host)
		case IsTailnetName(s.Host), in.Home != nil && IsUnder(s.Host, in.Home.Domain):
			skip = append(skip, s.Host)
		case s.Public && dnsHost[s.Host]:
			viaDNS = append(viaDNS, s.Host)
		default:
			acme = append(acme, s.Host)
		}
	}
	if gateHost != "" {
		routes = append(routes, gateSiteRoute(gateHost, in.YardUpstream))
		if dnsHost[gateHost] {
			viaDNS = append(viaDNS, gateHost)
		} else {
			acme = append(acme, gateHost)
		}
	}
	routes = append(routes, fallbackRoute())

	server := map[string]any{
		"listen": []string{":443"},
		"routes": routes,
	}
	// Redirects from :80 are written out in plainServer, so Caddy's own are off and the /ca page can stay plain HTTP.
	auto := map[string]any{"disable_redirects": true}
	if len(skip) > 0 {
		auto["skip_certificates"] = skip
	}
	server["automatic_https"] = auto
	tlsApp := map[string]any{}
	var policies []any
	if len(internal) > 0 {
		policies = append(policies, map[string]any{
			"subjects": internal,
			"issuers":  []any{map[string]any{"module": "internal", "ca": "local"}},
		})
	}
	if len(viaDNS) > 0 {
		// Before the HTTP-01 policy: the first policy whose subjects match a name is the one used.
		dir := in.ACMEDirectory
		if dir == "" {
			dir = DefaultACMEDirectory
		}
		issuer := map[string]any{"module": "acme", "ca": dir,
			"challenges": map[string]any{"dns": map[string]any{"provider": in.Home.Provider}}}
		if in.ACMEEmail != "" {
			issuer["email"] = in.ACMEEmail
		}
		policies = append(policies, map[string]any{"subjects": viaDNS, "issuers": []any{issuer}})
	}
	if len(acme) > 0 {
		dir := in.ACMEDirectory
		if dir == "" {
			dir = DefaultACMEDirectory
		}
		issuer := map[string]any{"module": "acme", "ca": dir}
		if in.ACMEEmail != "" {
			issuer["email"] = in.ACMEEmail
		}
		policies = append(policies, map[string]any{"subjects": acme, "issuers": []any{issuer}})
	}
	var automate []string
	if h := in.Home; h != nil {
		wildcard := "*." + h.Domain
		automate = append(automate, wildcard)
		issuer := map[string]any{"module": "acme", "ca": h.Directory,
			"challenges": map[string]any{"dns": map[string]any{"provider": h.Provider}}}
		if in.ACMEEmail != "" {
			issuer["email"] = in.ACMEEmail
		}
		policies = append(policies, map[string]any{"subjects": []string{wildcard}, "issuers": []any{issuer}})
	}
	if len(policies) > 0 {
		tlsApp["automation"] = map[string]any{"policies": policies}
	}
	if len(in.TailnetCerts) > 0 {
		certs := append([]Cert(nil), in.TailnetCerts...)
		sort.Slice(certs, func(i, j int) bool { return certs[i].Host < certs[j].Host })
		files := make([]any, 0, len(certs))
		for _, c := range certs {
			files = append(files, map[string]any{"certificate": c.CertFile, "key": c.KeyFile, "tags": []string{"tailnet"}})
		}
		tlsApp["certificates"] = map[string]any{"load_files": files}
	}
	if len(automate) > 0 {
		certs, _ := tlsApp["certificates"].(map[string]any)
		if certs == nil {
			certs = map[string]any{}
			tlsApp["certificates"] = certs
		}
		certs["automate"] = automate
	}

	apps := map[string]any{
		"http": map[string]any{"servers": map[string]any{"yard": server, "yard-http": plainServer(in.YardHost, in.YardUpstream, served)}},
		"pki": map[string]any{"certificate_authorities": map[string]any{
			"local": map[string]any{"name": "Yard local CA", "root_common_name": "Yard local CA", "intermediate_common_name": "Yard local CA intermediate"},
		}},
	}
	if len(tlsApp) > 0 {
		apps["tls"] = tlsApp
	}
	return json.MarshalIndent(map[string]any{
		"admin": map[string]any{"listen": AdminListen},
		"apps":  apps,
	}, "", "  ")
}

// ValidGateHost reports whether name can be the public sign-in name: a real DNS name with a certificate of its own, so not
// .local, not a tailnet name and not a single word.
func ValidGateHost(host string) error {
	if err := ValidHost(host); err != nil {
		return err
	}
	if IsLocalName(host) || IsTailnetName(host) || !strings.Contains(host, ".") {
		return fmt.Errorf("%q must be a name on your own domain, like signin.example.net", host)
	}
	return nil
}

// suiteRules applies the gate's rules to a suite app's route, whatever the stored route says: with the gate off it
// is never public; with it on, a public one always has forward auth. Other routes are returned unchanged.
func suiteRules(r Route, gateOn bool) Route {
	if !r.Suite {
		r.KeyedDoors, r.KeyedPaths = false, nil
		return r
	}
	if !gateOn {
		r.Public = false
	} else if r.Public {
		r.ForwardAuth = true
	}
	if !r.KeyedDoors || !r.ForwardAuth {
		r.KeyedDoors, r.KeyedPaths = false, nil
	}
	return r
}

// gateSiteRoute is the sign-in site: the allowlisted pages and calls go to Yard, every other request is a 404, for every
// client address (the name is gated, not the address).
func gateSiteRoute(host, yardUpstream string) map[string]any {
	var matches []any
	for _, rule := range gate.Allowlist {
		methods := append([]string(nil), rule.Methods...)
		if slices.Contains(methods, "GET") {
			methods = append(methods, "HEAD")
		}
		paths := make([]string, 0, len(rule.Paths))
		for _, p := range rule.Paths {
			if strings.HasSuffix(p, "/") && p != "/" {
				p += "*"
			}
			paths = append(paths, p)
		}
		matches = append(matches, map[string]any{"method": methods, "path": paths})
	}
	return map[string]any{
		"match": []any{map[string]any{"host": []string{host}}},
		"handle": []any{map[string]any{"handler": "subroute", "routes": []any{
			map[string]any{"match": matches, "handle": []any{map[string]any{
				"handler":   "reverse_proxy",
				"upstreams": []any{map[string]any{"dial": yardUpstream}},
			}}},
			map[string]any{"handle": []any{notFound()}},
		}}},
		"terminal": true,
	}
}

func notFound() map[string]any {
	return map[string]any{"handler": "static_response", "status_code": 404, "body": "Not found\n"}
}

func remoteIP(ranges []string) map[string]any {
	return map[string]any{"remote_ip": map[string]any{"ranges": ranges}}
}

func forbidden() map[string]any {
	return map[string]any{"handler": "static_response", "status_code": 403, "body": "Forbidden\n"}
}

// allowedRanges is the set of client ranges a route serves, or nil for everyone.
func allowedRanges(r Route) []string {
	if r.Public {
		return nil
	}
	var out []string
	if r.Home {
		out = append(out, Home()...)
	}
	if r.Tailnet {
		out = append(out, TailnetRanges...)
	}
	if len(out) == 0 {
		// No way in switched on: loopback only, so the route exists but serves nobody else.
		out = []string{"127.0.0.0/8", "::1/128"}
	}
	return out
}

// SuitePushPaths are the suite contract's push routes (Yard to app, checked by the push key, docs/api/suite-accounts.md).
// On a public suite name the proxy answers them 404: they are not for the internet, and the apps see Yard's push from
// the Docker gateway, not from loopback. /api/suite/info, /api/suite/signin and the app list stay reachable.
var SuitePushPaths = []string{"/api/suite/people*", "/api/suite/roles", "/api/suite/dbadmin", "/api/suite/config", "/api/suite/restore/*"}

// yardUserHeader is what forward auth copies in for the upstream.
const yardUserHeader = "X-Yard-User"

func siteRoute(s Site, yardUpstream string) map[string]any {
	// First of all, on every route: a client-sent X-Yard-User never reaches Yard's verify call or the upstream. Forward
	// auth's own copy (below) sets it again where it applies.
	inner := []any{map[string]any{"handle": []any{map[string]any{
		"handler": "headers",
		"request": map[string]any{"delete": []string{yardUserHeader}},
	}}}}
	if ranges := allowedRanges(s.Route); ranges != nil {
		inner = append(inner, map[string]any{
			"match":  []any{map[string]any{"not": []any{remoteIP(ranges)}}},
			"handle": []any{forbidden()},
		})
	}
	if len(s.AdminPaths) > 0 || len(s.AdminRegexps) > 0 {
		// Before forward auth and the proxy, whatever the route's own access says: a public route stays closed here.
		// On a public suite name nobody gets a different answer (a 404, for every client: the superuser pages are not
		// there); elsewhere the home and tailnet ranges still reach them.
		everyone := s.Public && s.Suite
		outside := []any{remoteIP(HomeAndTailnet())}
		with := func(m map[string]any) map[string]any {
			if !everyone {
				m["not"] = outside
			}
			return m
		}
		var matches []any
		if len(s.AdminPaths) > 0 {
			matches = append(matches, with(map[string]any{"path": s.AdminPaths}))
		}
		// One matcher set each: a request matching any set is refused.
		for _, re := range s.AdminRegexps {
			matches = append(matches, with(map[string]any{"path_regexp": map[string]any{"pattern": re}}))
		}
		refuse := forbidden()
		if everyone {
			refuse = notFound()
		}
		inner = append(inner, map[string]any{"match": matches, "handle": []any{refuse}})
	}
	if s.Public && s.Suite {
		inner = append(inner, map[string]any{
			"match":  []any{map[string]any{"path": SuitePushPaths}},
			"handle": []any{notFound()},
		})
	}
	if s.ForwardAuth {
		inner = append(inner, map[string]any{
			"match": []any{map[string]any{"path": []string{CallbackPath}}},
			"handle": []any{map[string]any{
				"handler":   "reverse_proxy",
				"upstreams": []any{map[string]any{"dial": yardUpstream}},
				"rewrite":   map[string]any{"uri": callbackUpstreamPath + "?{http.request.uri.query}"},
			}},
		})
		if s.KeyedDoors && len(s.KeyedPaths) > 0 {
			// The app checks its own key on these paths; nothing else skips Yard's sign-in.
			inner = append(inner, map[string]any{
				"match": []any{map[string]any{"path": s.KeyedPaths}},
				"handle": []any{map[string]any{
					"handler":   "reverse_proxy",
					"upstreams": []any{map[string]any{"dial": s.Dial}},
				}},
			})
		}
		inner = append(inner, map[string]any{"handle": []any{forwardAuth(yardUpstream)}})
	}
	inner = append(inner, map[string]any{"handle": []any{map[string]any{
		"handler":   "reverse_proxy",
		"upstreams": []any{map[string]any{"dial": s.Dial}},
	}}})
	return map[string]any{
		"match":    []any{map[string]any{"host": []string{s.Host}}},
		"handle":   []any{map[string]any{"handler": "subroute", "routes": inner}},
		"terminal": true,
	}
}

// forwardAuth is Caddy's forward_auth directive in JSON: a GET to Yard's verify endpoint with the original method and
// URI in headers; a 2xx lets the request continue, anything else is Yard's answer to the client.
func forwardAuth(yardUpstream string) map[string]any {
	return map[string]any{
		"handler":   "reverse_proxy",
		"upstreams": []any{map[string]any{"dial": yardUpstream}},
		"rewrite":   map[string]any{"method": "GET", "uri": VerifyPath},
		"headers": map[string]any{"request": map[string]any{"set": map[string]any{
			"X-Forwarded-Method": []string{"{http.request.method}"},
			"X-Forwarded-Uri":    []string{"{http.request.uri}"},
		}}},
		"handle_response": []any{map[string]any{
			"match": map[string]any{"status_code": []int{2}},
			"routes": []any{map[string]any{"handle": []any{map[string]any{
				"handler": "headers",
				"request": map[string]any{"set": map[string]any{"X-Yard-User": []string{"{http.reverse_proxy.header.X-Yard-User}"}}},
			}}}},
		}},
	}
}

// fallbackRoute answers hosts that are no route: 403 for public clients so nothing about the box leaks, 404 at home.
func fallbackRoute() map[string]any {
	return map[string]any{
		"handle": []any{map[string]any{"handler": "subroute", "routes": []any{
			map[string]any{
				"match":  []any{map[string]any{"not": []any{remoteIP(HomeAndTailnet())}}},
				"handle": []any{forbidden()},
			},
			map[string]any{"handle": []any{map[string]any{"handler": "static_response", "status_code": 404, "body": "No route for this name.\n"}}},
		}}},
	}
}

// plainServer is the port-80 server: Yard's CA root at http://<host>/ca for home and tailnet clients (a
// certificate is public by nature and a phone cannot trust the HTTPS name before it has the root), the .local names of
// routes with HomeHTTP for home clients, and a redirect to HTTPS for everything else. Yard checks the client
// address again before it answers.
func plainServer(yardHost, yardUpstream string, sites []Site) map[string]any {
	home := HomeAndTailnet()
	trust := map[string]any{
		"match": []any{map[string]any{"host": []string{yardHost}, "path": []string{TrustPath}}},
		"handle": []any{map[string]any{"handler": "subroute", "routes": []any{
			map[string]any{
				"match":  []any{map[string]any{"not": []any{remoteIP(home)}}},
				"handle": []any{forbidden()},
			},
			map[string]any{"handle": []any{map[string]any{
				"handler":   "reverse_proxy",
				"upstreams": []any{map[string]any{"dial": yardUpstream}},
				"rewrite":   map[string]any{"uri": caRootUpstreamPath},
			}}},
		}}},
		"terminal": true,
	}
	redirect := map[string]any{"handle": []any{map[string]any{
		"handler": "static_response", "status_code": 308,
		"headers": map[string]any{"Location": []string{"https://{http.request.host}{http.request.uri}"}},
	}}}
	routes := []any{trust}
	for _, s := range sites {
		// The same rules as validate, again here: this function alone decides what port 80 serves.
		if !s.HomeHTTP || !s.Home || s.ForwardAuth || !IsLocalName(s.Host) || s.Host == yardHost {
			continue
		}
		routes = append(routes, map[string]any{
			"match": []any{map[string]any{"host": []string{s.Host}, "remote_ip": map[string]any{"ranges": Home()}}},
			"handle": []any{map[string]any{
				"handler":   "reverse_proxy",
				"upstreams": []any{map[string]any{"dial": s.Dial}},
			}},
			"terminal": true,
		})
	}
	routes = append(routes, redirect)
	return map[string]any{
		"listen":          []string{":80"},
		"routes":          routes,
		"automatic_https": map[string]any{"disable_redirects": true},
	}
}
