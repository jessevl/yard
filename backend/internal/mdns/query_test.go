// @file query_test.go
// @description Tests of the direct mDNS question: a responder on loopback that answers one name, a name nobody answers, and answers that are not for the name asked.
package mdns

import (
	"context"
	"net"
	"net/netip"
	"testing"

	"github.com/miekg/dns"
)

// responder answers questions for name with addr, as an mDNS responder answers a question from an ordinary port.
func responder(t *testing.T, name, addr string) *net.UDPAddr {
	t.Helper()
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	go func() {
		buf := make([]byte, 1500)
		for {
			n, from, err := conn.ReadFromUDP(buf)
			if err != nil {
				return
			}
			q := new(dns.Msg)
			if q.Unpack(buf[:n]) != nil || len(q.Question) != 1 || q.Question[0].Name != dns.Fqdn(name) {
				continue
			}
			r := new(dns.Msg)
			r.SetReply(q)
			r.Answer = []dns.RR{&dns.A{Hdr: dns.RR_Header{Name: dns.Fqdn(name), Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 120}, A: net.ParseIP(addr)}}
			out, _ := r.Pack()
			_, _ = conn.WriteToUDP(out, from)
		}
	}()
	return conn.LocalAddr().(*net.UDPAddr)
}

func TestQueryFindsWhoAnswersAName(t *testing.T) {
	to := responder(t, "drift.local", "192.168.1.9")
	from := netip.MustParseAddr("127.0.0.1")
	if got := queryFrom(context.Background(), "drift.local", from, to); got != "192.168.1.9" {
		t.Errorf("drift.local is answered by %q", got)
	}
	if got := queryFrom(context.Background(), "harbour.local", from, to); got != "" {
		t.Errorf("harbour.local is answered by %q, want nobody", got)
	}
}

func TestQueryStopsWhenTheRequestIsOver(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := queryFrom(ctx, "drift.local", netip.MustParseAddr("127.0.0.1"), responder(t, "drift.local", "192.168.1.9")); got != "" {
		t.Errorf("got %q", got)
	}
}

func TestAnswerForIgnoresOtherPackets(t *testing.T) {
	q := new(dns.Msg)
	q.SetQuestion("drift.local.", dns.TypeA)
	question, _ := q.Pack()
	other := new(dns.Msg)
	other.SetReply(q)
	other.Answer = []dns.RR{&dns.A{Hdr: dns.RR_Header{Name: "tv.local.", Rrtype: dns.TypeA, Class: dns.ClassINET}, A: net.ParseIP("192.168.1.50")}}
	tv, _ := other.Pack()
	for name, p := range map[string][]byte{"a question": question, "another name": tv, "noise": []byte("x")} {
		if got := answerFor(p, "drift.local"); got != "" {
			t.Errorf("%s: %q", name, got)
		}
	}
}
