// @file middleware.go
// @description Refuses requests that the proxy forwards from a public client address to Yard itself.
// Used by: internal/server.
//
// Caddy already answers 403 for public clients on every name that is not a public route, and Yard's own route is never
// public. This is the second lock: if a config bug ever let a public request through to Yard, Yard still says no. It
// trusts X-Forwarded-For only from a loopback peer, i.e. from yard-proxy (ClientAddr). A direct peer (:7443 is open on
// all interfaces) is judged by its own address, so a public client cannot reach Yard's sign-in without the proxy either.
//
// On the sign-in name (gate.Allowlist) the rule is the opposite for every client: the allowlisted paths pass and the rest
// is a 404.
//
// Two paths are exempt because the proxy calls them on behalf of routes that may be public: the forward-auth check and
// its sign-in callback. They only answer allow or deny and set a cookie (verify.go).
package network

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/gate"
)

// RefusePublic is a router middleware: 403 for requests whose client address is public. That covers a request the
// proxy forwarded and a connection straight to :7443 from a public peer (public IPv6, a forwarded port, a VPS). The
// two exempt paths are only exempt when the loopback proxy calls them; a direct public peer is refused there too.
func RefusePublic(e *core.RequestEvent) error {
	p := e.Request.URL.Path
	proxied := fromLoopback(e.Request)
	// The sign-in name is the one name that is open to every client, and only for its allowlist: the second lock
	// behind the proxy's own. Only the proxy may carry it (a direct peer is judged by the rules below), and everything
	// else on that name is a 404, exactly as the proxy answers it.
	if gate.Load(e.App).OnGate(e.Request) {
		if !proxied {
			return e.ForbiddenError("Yard is not available from the internet.", nil)
		}
		if !gate.PathAllowed(e.Request.Method, p) {
			return e.NotFoundError("Not found.", nil)
		}
		return e.Next()
	}
	if proxied && (p == VerifyPath || p == callbackUpstreamPath) {
		return e.Next()
	}
	if IsPublic(ClientAddr(e.Request)) {
		return e.ForbiddenError("Yard is not available from the internet.", nil)
	}
	return e.Next()
}
