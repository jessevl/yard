// @file query.go
// @description Asks the network directly who answers a .local name, for the time before avahi runs on this box: a fresh server has no avahi until the first name is published, and by then the first app already has its name.
// Used by: Publisher.Check.
package mdns

import (
	"context"
	"net"
	"net/netip"
	"time"

	"github.com/miekg/dns"
)

// queryGroup is where every mDNS responder listens (RFC 6762).
var queryGroup = &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: 5353}

// Two questions, because a multicast packet may get lost; a responder answers within a few milliseconds.
const (
	queryTries = 2
	queryWait  = 700 * time.Millisecond
)

// queryLAN asks on every LAN address of the box and returns the first address answered, "" when nobody does. The
// question goes out from an ordinary port, which responders answer with a direct reply (RFC 6762, section 6.7). A
// network that cannot be asked counts as no answer: the name is checked again when it is published.
func queryLAN(ctx context.Context, host string, from []netip.Addr) string {
	answers := make(chan string, len(from))
	asked := 0
	for _, a := range from {
		if !a.Is4() {
			continue
		}
		asked++
		go func() { answers <- queryFrom(ctx, host, a, queryGroup) }()
	}
	for ; asked > 0; asked-- {
		if got := <-answers; got != "" {
			return got
		}
	}
	return ""
}

// queryFrom asks from one address of the box.
func queryFrom(ctx context.Context, host string, from netip.Addr, to *net.UDPAddr) string {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: from.AsSlice()})
	if err != nil {
		return ""
	}
	defer func() { _ = conn.Close() }()
	q := new(dns.Msg)
	q.SetQuestion(dns.Fqdn(host), dns.TypeA)
	packet, err := q.Pack()
	if err != nil {
		return ""
	}
	buf := make([]byte, 9000)
	for range queryTries {
		if ctx.Err() != nil {
			return ""
		}
		if _, err := conn.WriteToUDP(packet, to); err != nil {
			return ""
		}
		_ = conn.SetReadDeadline(time.Now().Add(queryWait))
		for {
			n, _, err := conn.ReadFromUDP(buf)
			if err != nil {
				break
			}
			if addr := answerFor(buf[:n], host); addr != "" {
				return addr
			}
		}
	}
	return ""
}

// answerFor is the IPv4 address a response gives for host, "" when it holds none.
func answerFor(packet []byte, host string) string {
	m := new(dns.Msg)
	if m.Unpack(packet) != nil || !m.Response {
		return ""
	}
	want := dns.CanonicalName(host)
	for _, rr := range m.Answer {
		if a, ok := rr.(*dns.A); ok && dns.CanonicalName(a.Hdr.Name) == want {
			return a.A.String()
		}
	}
	return ""
}
