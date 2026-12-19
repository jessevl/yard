// @file homerecord.go
// @description The home domain's DNS work: finding the zone (SOA walk), writing and reading the wildcard address record through libdns, the `_yard-check` test, the domain picker, and the two resolution checks.
// Used by: homedomain.go (settings, maintenance, status), homedomain_api.go (test and domain list).
//
// Everything that talks to a provider takes the libdns provider as `any` and asks for the interfaces it needs, so a
// provider that cannot do something (list zones, set records) degrades to a typed domain or a manual record instead of
// failing to compile or panicking.
package network

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"sort"
	"strings"
	"time"

	"github.com/libdns/libdns"
	"github.com/miekg/dns"
)

// DNSResolver is the lookups the home domain needs, so tests do not touch the network.
type DNSResolver interface {
	// IsZoneApex reports whether name has an SOA record of its own: the top of a DNS zone.
	IsZoneApex(ctx context.Context, name string) (bool, error)
	// LookupA returns name's IPv4 addresses as a public resolver answers ("the internet") or as this box's own
	// resolver does ("the router": its DHCP-given one).
	LookupA(ctx context.Context, name string, public bool) ([]netip.Addr, error)
}

// ErrNoZone: no name from the domain upwards is a DNS zone.
var ErrNoZone = errors.New("no DNS zone found for this domain")

// FindZone walks from domain towards the root and returns the first name that is a zone apex, never going above the
// registrable two labels. "home.example.com" gives "example.com" when only example.com has an SOA record.
func FindZone(ctx context.Context, r DNSResolver, domain string) (string, error) {
	labels := strings.Split(domain, ".")
	for i := 0; i+2 <= len(labels); i++ {
		name := strings.Join(labels[i:], ".")
		ok, err := r.IsZoneApex(ctx, name)
		if err != nil {
			return "", fmt.Errorf("look up the zone of %s: %w", name, err)
		}
		if ok {
			return name, nil
		}
	}
	return "", ErrNoZone
}

// recordTTL is short on purpose: the address changes when the router hands the box a new one.
const recordTTL = 5 * time.Minute

// RecordTarget says where the wildcard record goes for a provider.
type RecordTarget struct {
	// Zone is the provider's zone ("example.com"), Name the record relative to it ("*.home", or "@" for DuckDNS).
	Zone, Name string
}

// Target finds the zone and the record's name.
func (s *Service) target(ctx context.Context, p DNSProvider, domain string) (RecordTarget, error) {
	if p.ZoneIsDomain {
		return RecordTarget{Zone: domain, Name: "@"}, nil
	}
	zone, err := FindZone(ctx, s.opts.Resolver, domain)
	if err != nil {
		return RecordTarget{}, err
	}
	return RecordTarget{Zone: zone, Name: libdns.RelativeName("*."+domain, zone+".")}, nil
}

// writeAddress makes ip the only A record of the name. A provider that cannot set records returns errManual.
//
// SetRecords promises to replace what the name had, but not every provider does: libdns/infomaniak v0.2.0 never finds
// the old record for a zone written with its trailing dot and adds a second address beside it, so clients were sent to
// the box's old address half the time. The old records are therefore removed here first. First, not after: a provider
// that deletes more than it was asked to cannot take the new address with it.
func writeAddress(ctx context.Context, prov any, t RecordTarget, ip netip.Addr) error {
	setter, ok := prov.(libdns.RecordSetter)
	if !ok {
		return errManual
	}
	old := addressRecords(ctx, prov, t)
	if len(old) == 1 && old[0].RR().Data == ip.String() {
		return nil
	}
	if del, ok := prov.(libdns.RecordDeleter); ok && len(old) > 0 {
		if _, err := del.DeleteRecords(ctx, t.Zone+".", old); err != nil {
			return fmt.Errorf("remove the old address: %w", err)
		}
	}
	_, err := setter.SetRecords(ctx, t.Zone+".", []libdns.Record{libdns.Address{Name: t.Name, TTL: recordTTL, IP: ip}})
	return err
}

// addressRecords reads the A records the name has now. It is empty when they cannot be read (one odd record elsewhere
// in the zone can fail the whole read), which leaves the replacing to SetRecords. DuckDNS (the name "@") holds one
// address per domain, so nothing can be left behind there.
func addressRecords(ctx context.Context, prov any, t RecordTarget) []libdns.Record {
	get, ok := prov.(libdns.RecordGetter)
	if !ok || t.Name == "@" {
		return nil
	}
	recs, err := get.GetRecords(ctx, t.Zone+".")
	if err != nil {
		return nil
	}
	var out []libdns.Record
	for _, r := range recs {
		rr := r.RR()
		if strings.EqualFold(rr.Type, "A") && strings.EqualFold(libdns.RelativeName(rr.Name, t.Zone+"."), t.Name) {
			out = append(out, r)
		}
	}
	return out
}

// errManual: the provider's API cannot write this record; the person types it.
var errManual = errors.New("this provider's API cannot write the address record")

// TestStep is one line of the test's result.
type TestStep struct {
	Step   string `json:"step"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// checkName is the TXT record the test writes and removes again.
const checkName = "_yard-check"

// testRecords runs the provider test: find the zone, write `_yard-check.<domain>` TXT, delete it. It stops at the
// first failure; the steps so far are the answer.
func (s *Service) testRecords(ctx context.Context, p DNSProvider, prov any, domain string) []TestStep {
	var steps []TestStep
	fail := func(step string, err error) []TestStep {
		return append(steps, TestStep{Step: step, Detail: err.Error()})
	}
	t, err := s.target(ctx, p, domain)
	if err != nil {
		return fail("zone", err)
	}
	steps = append(steps, TestStep{Step: "zone", OK: true, Detail: t.Zone})
	rel := checkName
	if !p.ZoneIsDomain {
		rel = libdns.RelativeName(checkName+"."+domain, t.Zone+".")
	}
	rec := libdns.TXT{Name: rel, TTL: recordTTL, Text: "yard"}
	setter, ok := prov.(libdns.RecordSetter)
	if !ok {
		return fail("write", errManual)
	}
	written, err := setter.SetRecords(ctx, t.Zone+".", []libdns.Record{rec})
	if err != nil {
		return fail("write", err)
	}
	steps = append(steps, TestStep{Step: "write", OK: true, Detail: checkName + "." + domain})
	del, ok := prov.(libdns.RecordDeleter)
	if !ok {
		return fail("delete", errors.New("this provider cannot delete records; remove the test record by hand"))
	}
	if len(written) == 0 {
		written = []libdns.Record{rec}
	}
	if _, err := del.DeleteRecords(ctx, t.Zone+".", written); err != nil {
		return fail("delete", err)
	}
	return append(steps, TestStep{Step: "delete", OK: true})
}

// listDomains asks the provider for the domains the credentials can manage. listed is false when the provider has no
// way to say, and the form falls back to a typed domain.
func (s *Service) listDomains(ctx context.Context, p DNSProvider, c Credentials, prov any) (domains []string, listed bool, err error) {
	if p.ID == "infomaniak" {
		out, err := s.infomaniakDomains(ctx, c["api_token"])
		return out, err == nil, err
	}
	zl, ok := prov.(libdns.ZoneLister)
	if !ok {
		return nil, false, nil
	}
	zones, err := zl.ListZones(ctx)
	if err != nil {
		return nil, false, err
	}
	for _, z := range zones {
		if n := strings.ToLower(strings.TrimSuffix(z.Name, ".")); n != "" {
			domains = append(domains, n)
		}
	}
	sort.Strings(domains)
	return domains, true, nil
}

// InfomaniakAPI is the base URL of Infomaniak's public API (tests point it elsewhere).
const InfomaniakAPI = "https://api.infomaniak.com"

// infomaniakDomains lists the account's domains with the token's domain:read scope. libdns/infomaniak has no
// ZoneLister, so this is the one direct call.
func (s *Service) infomaniakDomains(ctx context.Context, token string) ([]string, error) {
	base := s.opts.InfomaniakAPI
	if base == "" {
		base = InfomaniakAPI
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/2/domains/domains?per_page=200", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	client := s.opts.HTTP
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ask Infomaniak for your domains: %w", err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden {
		return nil, invalid("Infomaniak refused the token; it needs the scopes domain:read, dns:read and dns:write")
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Infomaniak answered %d", res.StatusCode)
	}
	var doc struct {
		Data []struct {
			Name         string `json:"name"`
			Domain       string `json:"domain"`
			CustomerName string `json:"customer_name"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("read Infomaniak's domain list: %w", err)
	}
	var out []string
	for _, d := range doc.Data {
		for _, n := range []string{d.Name, d.Domain, d.CustomerName} {
			if n = strings.ToLower(strings.TrimSpace(n)); n != "" {
				out = append(out, n)
				break
			}
		}
	}
	sort.Strings(out)
	return out, nil
}

// miekgResolver is DNSResolver over real DNS.
type miekgResolver struct {
	publicServers []string
	systemServers func() []string
}

// NewResolver returns the production resolver: Cloudflare and Quad9 as "the internet", /etc/resolv.conf as "the router".
func NewResolver() DNSResolver {
	return miekgResolver{publicServers: []string{"1.1.1.1:53", "9.9.9.9:53"}, systemServers: func() []string {
		cfg, err := dns.ClientConfigFromFile("/etc/resolv.conf")
		if err != nil || len(cfg.Servers) == 0 {
			return nil
		}
		out := make([]string, 0, len(cfg.Servers))
		for _, s := range cfg.Servers {
			out = append(out, net.JoinHostPort(s, cfg.Port))
		}
		return out
	}}
}

func (r miekgResolver) ask(ctx context.Context, servers []string, name string, qtype uint16) (*dns.Msg, error) {
	return r.askRD(ctx, servers, name, qtype, true)
}

func (r miekgResolver) askRD(ctx context.Context, servers []string, name string, qtype uint16, recurse bool) (*dns.Msg, error) {
	if len(servers) == 0 {
		return nil, errors.New("no DNS server to ask")
	}
	m := new(dns.Msg)
	m.SetQuestion(dns.Fqdn(name), qtype)
	m.RecursionDesired = recurse
	var last error
	for _, srv := range servers {
		c := &dns.Client{Timeout: 4 * time.Second}
		in, _, err := c.ExchangeContext(ctx, m, srv)
		if err == nil {
			return in, nil
		}
		last = err
	}
	return nil, last
}

func (r miekgResolver) IsZoneApex(ctx context.Context, name string) (bool, error) {
	in, err := r.ask(ctx, append(r.systemServers(), r.publicServers...), name, dns.TypeSOA)
	if err != nil {
		return false, err
	}
	for _, rr := range in.Answer {
		if soa, ok := rr.(*dns.SOA); ok && strings.EqualFold(strings.TrimSuffix(soa.Hdr.Name, "."), name) {
			return true, nil
		}
	}
	return false, nil
}

// authoritative finds a nameserver of the zone name lives in: walk up the labels until an NS answer, resolve one host.
// The answer to "the internet" then comes from the zone itself, so no public resolver caches a pre-record answer.
func (r miekgResolver) authoritative(ctx context.Context, name string) (string, bool) {
	labels := strings.Split(strings.TrimSuffix(name, "."), ".")
	for i := 1; i < len(labels)-1; i++ {
		zone := strings.Join(labels[i:], ".")
		in, err := r.ask(ctx, r.publicServers, zone, dns.TypeNS)
		if err != nil {
			return "", false
		}
		for _, rr := range in.Answer {
			ns, ok := rr.(*dns.NS)
			if !ok {
				continue
			}
			host := strings.TrimSuffix(ns.Ns, ".")
			a, err := r.ask(ctx, r.publicServers, host, dns.TypeA)
			if err != nil {
				continue
			}
			for _, x := range a.Answer {
				if rec, ok := x.(*dns.A); ok {
					return net.JoinHostPort(rec.A.String(), "53"), true
				}
			}
		}
	}
	return "", false
}

func (r miekgResolver) LookupA(ctx context.Context, name string, public bool) ([]netip.Addr, error) {
	servers := r.systemServers()
	recurse := true
	if public {
		servers = r.publicServers
		if ns, ok := r.authoritative(ctx, name); ok {
			servers, recurse = []string{ns}, false
		}
	}
	in, err := r.askRD(ctx, servers, name, dns.TypeA, recurse)
	if err != nil {
		return nil, err
	}
	var out []netip.Addr
	for _, rr := range in.Answer {
		if a, ok := rr.(*dns.A); ok {
			if ip, ok := netip.AddrFromSlice(a.A.To4()); ok {
				out = append(out, ip)
			}
		}
	}
	return out, nil
}
