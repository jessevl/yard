// @file clientip.go
// @description Which client addresses count as "public": everything that is not loopback, private, link-local or a Tailscale address; and the address of the person behind the proxy.
// Used by: internal/network (the ranges Caddy matches, forward auth, the public-address refusal), internal/auth and internal/gate (sign-in on the gate), internal/accounts.
//
// The ranges are strings for Caddy's remote_ip matcher and are parsed here for Yard's own checks, so both sides use one list.
package clientip

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// HomeRanges are the static client addresses of the home network and the box itself.
var HomeRanges = []string{
	"127.0.0.0/8", "::1/128",
	"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16",
	"169.254.0.0/16", "fe80::/10", "fc00::/7",
}

// TailnetRanges are the addresses Tailscale gives its devices: the CGNAT block and Tailscale's IPv6 unique-local block.
var TailnetRanges = []string{"100.64.0.0/10", "fd7a:115c:a1e0::/48"}

var nonPublic = mustPrefixes(append(append([]string{}, HomeRanges...), TailnetRanges...))

func mustPrefixes(cidrs []string) []netip.Prefix {
	out := make([]netip.Prefix, 0, len(cidrs))
	for _, c := range cidrs {
		out = append(out, netip.MustParsePrefix(c))
	}
	return out
}

// IsPublic reports whether addr is reachable from the internet, i.e. in none of the home or tailnet ranges.
// An unparseable address counts as public: when in doubt, refuse.
func IsPublic(addr string) bool {
	a, err := netip.ParseAddr(strings.TrimSpace(addr))
	if err != nil {
		return true
	}
	a = a.Unmap().WithZone("")
	for _, p := range nonPublic {
		if p.Contains(a) {
			return false
		}
	}
	if l := local.Load(); l != nil {
		for _, p := range *l {
			if p.Contains(a) {
				return false
			}
		}
	}
	return true
}

// ClientAddr is the address of the person behind r. Behind yard-proxy (a loopback peer) it is the last
// X-Forwarded-For entry, the one Caddy added; from any other peer the header is ignored, so nobody can claim to be local.
func ClientAddr(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if ip, perr := netip.ParseAddr(host); perr == nil && ip.IsLoopback() {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			parts := strings.Split(xff, ",")
			return strings.TrimSpace(parts[len(parts)-1])
		}
	}
	return host
}
