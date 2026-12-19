// @file gate.go
// @description The Yard gate: the setting that lets people sign in to Yard from the internet, on one name of its own, only to open the suite apps they have. This file holds the setting, the one allowlist of paths that name serves, and the test for "is this request on the sign-in name".
// Used by: internal/network (the proxy config, route rules, forward auth, RefusePublic), internal/auth (gate-scoped sessions, sign-in rules), internal/suite (config push, OIDC redirect), internal/accounts (home-only actions).
//
// The allowlist is the single source: the proxy's sign-in site is generated from it (network/caddyconf.go) and Yard
// checks it again for requests that arrive on the sign-in name (network.RefusePublic) and for gate-scoped sessions
// (auth/sessions.go). Anything not listed answers 404 on the sign-in name.
package gate

import (
	"net"
	"net/http"
	"strings"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/clientip"
)

// Config is the gate setting. Host is only meaningful while On.
type Config struct {
	On   bool
	Host string
}

// Load reads the setting. A missing record or an invalid name is "off": the gate never opens by accident.
func Load(app core.App) Config {
	rec, err := app.FindFirstRecordByFilter("settings", "id != ''")
	if err != nil || !rec.GetBool("gateEnabled") {
		return Config{}
	}
	host := strings.ToLower(strings.TrimSpace(rec.GetString("gateHost")))
	if host == "" {
		return Config{}
	}
	return Config{On: true, Host: host}
}

// Rule is one allowed request shape on the sign-in name.
type Rule struct {
	// Methods the rule allows; a GET rule also allows HEAD.
	Methods []string
	// Paths are exact, or a prefix when they end in "/".
	Paths []string
}

// Allowlist is everything the sign-in name answers; every other request there is a 404.
//   - The pages the sign-in flow shows: the sign-in screen at "/", /forward-auth and /authorize (all are the same
//     single-page app), with its assets and icons.
//   - The calls those pages make: whether Yard is set up (the page asks first; on this name it always says yes),
//     who is signed in, sign-in with password and code, sign-out, the forward-auth grant and the OIDC authorize.
//
// Not listed on purpose: setup, password change and reset, two-step enrolment, sessions, every admin and member API,
// and PocketBase's own routes.
var Allowlist = []Rule{
	{Methods: []string{http.MethodGet}, Paths: []string{"/", "/forward-auth", "/authorize", "/assets/", "/icons/", "/api/yard/setup", "/api/yard/me"}},
	{Methods: []string{http.MethodPost}, Paths: []string{"/api/yard/auth/login", "/api/yard/auth/logout", "/api/yard/auth/forward/grant", "/api/yard/oidc/authorize"}},
}

// PathAllowed reports whether the sign-in name serves method and path. It is exact and case-sensitive.
func PathAllowed(method, path string) bool {
	if method == http.MethodHead {
		method = http.MethodGet
	}
	if strings.Contains(path, "..") || strings.Contains(path, "//") {
		return false
	}
	for _, r := range Allowlist {
		ok := false
		for _, m := range r.Methods {
			ok = ok || m == method
		}
		if !ok {
			continue
		}
		for _, p := range r.Paths {
			prefix := strings.HasSuffix(p, "/") && p != "/"
			if (!prefix && p == path) || (prefix && strings.HasPrefix(path, p) && len(path) > len(p)) {
				return true
			}
		}
	}
	return false
}

// HostOf is the lower-case host name the request was addressed to, without a port.
func HostOf(r *http.Request) string {
	h := r.Host
	if host, _, err := net.SplitHostPort(h); err == nil {
		h = host
	}
	return strings.ToLower(strings.TrimSuffix(h, "."))
}

// OnGate reports whether r is addressed to the sign-in name while the gate is on.
func (c Config) OnGate(r *http.Request) bool {
	return c.On && c.Host != "" && HostOf(r) == c.Host
}

// HomeOnly is the check for what must never happen from the internet or on the sign-in name: two-step enrolment,
// password changes and resets. It looks at the name and at the real client address, whichever the proxy says.
// It returns the error to send, or nil.
func HomeOnly(app core.App, e *core.RequestEvent) error {
	if Load(app).OnGate(e.Request) || clientip.IsPublic(clientip.ClientAddr(e.Request)) {
		return e.ForbiddenError("This only works in Yard at home, on your home network or your tailnet.", nil)
	}
	return nil
}
