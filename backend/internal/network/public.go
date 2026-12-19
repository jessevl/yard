// @file public.go
// @description The checklist a route must pass before it goes public, and the router steps Yard shows with it.
// Used by: routes.go (validation), api.go (route views and the public help endpoint).
//
// Yard cannot look inside an app, so two items (the app has its own login, admin paths are blocked) are things the
// person confirms; the other items come from the route itself. Slowing down failed sign-ins needs a rate-limit module
// the proxy image does not have, so it is reported as unavailable and never blocks
// going public; see ratelimit.go for what Yard does cover.
package network

import (
	"context"
	"net"
	"net/netip"
	"sort"
)

// Checklist item states.
const (
	StateYes         = "yes"
	StateNo          = "no"
	StateOff         = "off"
	StateUnavailable = "unavailable"
)

// ChecklistItem is one line of the checklist.
type ChecklistItem struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	State  string `json:"state"`
	Detail string `json:"detail"`
	// Required items must be "yes" before the route can go public.
	Required bool `json:"required"`
}

// ChecklistView is the checklist for one route.
type ChecklistView struct {
	Items []ChecklistItem `json:"items"`
	// Ready: every required item is satisfied.
	Ready bool `json:"ready"`
}

func yesNo(b bool) string {
	if b {
		return StateYes
	}
	return StateNo
}

// Evaluate computes the checklist for r given what the person confirmed.
func Evaluate(r Route, c Checklist) ChecklistView {
	signIn := StateOff
	if r.ForwardAuth {
		signIn = StateYes
	}
	rate := StateOff
	rateDetail := "Not available with the stock proxy; Yard slows down failed Yard sign-ins only."
	if r.RateLimit {
		rate = StateUnavailable
	} else {
		rateDetail = "Off. " + rateDetail
	}
	items := []ChecklistItem{
		{ID: "https", Label: "HTTPS only", State: StateYes, Detail: "The proxy redirects port 80 to 443 and gets a real certificate for the name."},
		{ID: "appLogin", Label: "The app has its own login", State: yesNo(c.AppLogin || r.ForwardAuth),
			Detail: "Needed unless Yard's sign-in is in front. Use two-factor sign-in where the app offers it.", Required: !r.ForwardAuth},
		{ID: "adminBlocked", Label: "Admin pages are not reachable from outside", State: yesNo(c.AdminBlocked),
			Detail: "Confirm that the app's admin area is turned off or locked to your home network.", Required: true},
		{ID: "forwardAuth", Label: "Yard sign-in in front", State: signIn,
			Detail: "Optional. Leave it off for apps whose own clients would break behind a web sign-in."},
		{ID: "rateLimit", Label: "Slow down failed sign-ins", State: rate, Detail: rateDetail},
	}
	ready := true
	for _, it := range items {
		if it.Required && it.State != StateYes {
			ready = false
		}
	}
	return ChecklistView{Items: items, Ready: ready}
}

// PublicHelp is what the person needs to forward ports on the router.
type PublicHelp struct {
	// LANAddresses are the box's addresses on the home network, the router's forwarding target.
	LANAddresses []string `json:"lanAddresses"`
	// Ports to forward, TCP, to any LAN address above: [443] when every public name gets its certificate over DNS-01
	// (and there is at least one), else [80, 443].
	Ports []int `json:"ports"`
	// DNS01 is true when every public name uses DNS-01, so port 80 is not needed.
	DNS01 bool `json:"dns01"`
	// Steps in words, in order.
	Steps []string `json:"steps"`
}

// publicSteps are the router steps, for HTTP-01 (ports 80 and 443, the person's own DNS record). They
// are generic because routers differ.
func publicSteps(dns01 bool) []string {
	forward := "Forward TCP port 80 and TCP port 443 to this box's address. Use the same port numbers outside and inside."
	dnsStep := "At your domain's DNS provider, point the route's name at your home's public IP address. If it changes now and then, use a dynamic DNS name."
	last := "Back here, switch Public on for the route. Yard asks the certificate authority for a certificate over port 80 or 443, which needs the forwarding to work."
	if dns01 {
		forward = "Forward TCP port 443 to this box's address. Use the same port number outside and inside. Port 80 is not needed: the certificates are proven over DNS."
		dnsStep = "Nothing to do at your DNS provider: Yard writes the name's record and keeps it at your home's current public address."
		last = "Back here, switch Public on for the route. Yard writes the record and gets the certificate over DNS; the Router light turns on when a check from outside gets through."
	}
	return []string{
		"Give this box a fixed address on your router (a DHCP reservation), so the forwarding keeps working after a restart.",
		"In your router's settings, open port forwarding (sometimes called virtual servers or NAT).",
		forward,
		dnsStep,
		"Do not forward any other port, and never forward 7080 or 7443: those are Yard itself.",
		"Forward the ports on the router straight to this box. Do not use a tunnel or funnel (Tailscale Funnel, Cloudflare Tunnel, ngrok) or a reverse proxy on another machine: they make internet traffic arrive from a local address, and Yard would treat it as home.",
		last,
	}
}

// NewPublicHelp builds the help for the given LAN addresses. dns01 says every public name gets its certificate over DNS-01.
func NewPublicHelp(addrs []netip.Addr, dns01 bool) PublicHelp {
	out := PublicHelp{Ports: []int{80, 443}, DNS01: dns01, Steps: publicSteps(dns01), LANAddresses: []string{}}
	if dns01 {
		out.Ports = []int{443}
	}
	for _, a := range addrs {
		out.LANAddresses = append(out.LANAddresses, a.String())
	}
	return out
}

// allDNS01 reports whether there is at least one public name and every one of them gets its certificate over DNS-01.
func (s *Service) allDNS01(ctx context.Context) bool {
	names := s.publicNames()
	cfg, ok, _ := s.homeConfig()
	if len(names) == 0 || !ok {
		return false
	}
	return len(s.managedHosts(ctx, cfg, names)) == len(names)
}

// LANAddresses lists the box's private IPv4 addresses on its real network interfaces, loopback and container bridges
// excluded. Yard shares the host's network namespace, so these are the host's own.
func LANAddresses() []netip.Addr {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []netip.Addr
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 || isVirtualInterface(ifc.Name) {
			continue
		}
		addrs, err := ifc.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			pfx, err := netip.ParsePrefix(a.String())
			if err != nil {
				continue
			}
			ip := pfx.Addr().Unmap()
			if ip.Is4() && ip.IsPrivate() {
				out = append(out, ip)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Less(out[j]) })
	return out
}

// isVirtualInterface skips Docker's bridges, veth pairs and Tailscale: none is an address a LAN device can reach.
func isVirtualInterface(name string) bool {
	for _, p := range []string{"docker", "br-", "veth", "tailscale", "virbr", "lo"} {
		if len(name) >= len(p) && name[:len(p)] == p {
			return true
		}
	}
	return false
}
