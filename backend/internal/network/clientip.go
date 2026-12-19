// @file clientip.go
// @description The client-address rules live in internal/clientip (auth and the gate need them too); these are the names this package has always exported.
// Used by: caddyconf.go (the ranges Caddy matches), forward auth, the public-address refusal and other packages.
package network

import (
	"net/http"

	"yard/internal/clientip"
)

// HomeRanges are the client addresses of the home network and the box itself.
var HomeRanges = clientip.HomeRanges

// Home is the current home list: HomeRanges plus the on-link IPv6 prefixes of the box's LAN (clientip.Home).
func Home() []string { return clientip.Home() }

// HomeAndTailnet is Home followed by the tailnet ranges.
func HomeAndTailnet() []string { return clientip.HomeAndTailnet() }

// TailnetRanges are the addresses Tailscale gives its devices.
var TailnetRanges = clientip.TailnetRanges

// IsPublic reports whether addr is reachable from the internet (clientip.IsPublic).
func IsPublic(addr string) bool { return clientip.IsPublic(addr) }

// ClientAddr is the address of the person behind r (clientip.ClientAddr).
func ClientAddr(r *http.Request) string { return clientip.ClientAddr(r) }
