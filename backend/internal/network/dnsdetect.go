// @file dnsdetect.go
// @description Which DNS provider hosts a domain, from its NS records (GET /api/yard/network/home-domain/detect): a pure table lookup over the nameserver names, plus the lookup itself, injectable for tests.
// Used by: homedomain_api.go.
//
// The answer only pre-selects a provider in the setup form; the person still gives the token, and a wrong guess costs
// nothing. A domain whose nameservers disagree (two providers) or are unknown gets no provider.
package network

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/miekg/dns"
)

// nsSuffixes maps a nameserver's registrable suffix to a provider id of dnsproviders.go. A suffix matches the name itself
// or any name below it ("ns1.infomaniak.ch" matches "infomaniak.ch").
var nsSuffixes = []struct{ Suffix, Provider string }{
	{"infomaniak.ch", "infomaniak"}, {"infomaniak.com", "infomaniak"},
	{"ns.cloudflare.com", "cloudflare"},
	{"desec.io", "desec"}, {"desec.org", "desec"},
	{"hetzner.com", "hetzner"}, {"hetzner.de", "hetzner"}, {"first-ns.de", "hetzner"}, {"second-ns.de", "hetzner"}, {"second-ns.com", "hetzner"},
	{"ovh.net", "ovh"}, {"ovh.com", "ovh"}, {"ovh.ca", "ovh"},
	{"transip.net", "transip"}, {"transip.nl", "transip"}, {"transip.eu", "transip"},
	{"gandi.net", "gandi"},
	{"porkbun.com", "porkbun"},
	{"netcup.net", "netcup"}, {"netcup.de", "netcup"}, {"netcup.eu", "netcup"},
	{"ui-dns.com", "ionos"}, {"ui-dns.de", "ionos"}, {"ui-dns.org", "ionos"}, {"ui-dns.biz", "ionos"},
	{"duckdns.org", "duckdns"},
}

// ProviderForNameservers returns the provider id that hosts a zone with these nameservers, or "" when none is known or
// they point at different providers. Route 53 has no fixed suffix: its names look like ns-123.awsdns-45.com.
func ProviderForNameservers(ns []string) string {
	found := ""
	for _, raw := range ns {
		n := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(raw), "."))
		if n == "" {
			continue
		}
		id := ""
		if strings.Contains(n, ".awsdns-") || strings.HasPrefix(n, "awsdns-") {
			id = "route53"
		}
		for _, e := range nsSuffixes {
			if n == e.Suffix || strings.HasSuffix(n, "."+e.Suffix) {
				id = e.Provider
				break
			}
		}
		switch {
		case id == "":
			return "" // a nameserver of someone else: the zone is not (only) at a provider we know
		case found == "":
			found = id
		case found != id:
			return ""
		}
	}
	return found
}

// NSLookup returns the nameservers of the zone domain lives in (walking up from domain), lower case, sorted.
type NSLookup func(ctx context.Context, domain string) ([]string, error)

// DetectResult is GET /api/yard/network/home-domain/detect.
type DetectResult struct {
	// Provider is a provider id, or "" when the nameservers are unknown or mixed.
	Provider    string   `json:"provider"`
	Nameservers []string `json:"nameservers"`
}

// DetectProvider looks up domain's nameservers and maps them.
func (s *Service) DetectProvider(ctx context.Context, domain string) (DetectResult, error) {
	domain = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(domain), "."))
	if err := ValidHost(domain); err != nil || !strings.Contains(domain, ".") {
		return DetectResult{}, invalid("%q is not a domain name", domain)
	}
	lookup := s.opts.LookupNS
	if lookup == nil {
		lookup = lookupNS
	}
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	ns, err := lookup(cctx, domain)
	if err != nil {
		return DetectResult{}, err
	}
	if ns == nil {
		ns = []string{}
	}
	return DetectResult{Provider: ProviderForNameservers(ns), Nameservers: ns}, nil
}

// lookupNS asks public resolvers for the NS records, from the domain upwards to its last two labels, and returns the
// first answer: a subdomain such as home.example.com has none of its own.
func lookupNS(ctx context.Context, domain string) ([]string, error) {
	servers := []string{"1.1.1.1:53", "9.9.9.9:53"}
	labels := strings.Split(domain, ".")
	var lastErr error
	for i := 0; i+2 <= len(labels); i++ {
		name := strings.Join(labels[i:], ".")
		m := new(dns.Msg)
		m.SetQuestion(dns.Fqdn(name), dns.TypeNS)
		m.RecursionDesired = true
		var in *dns.Msg
		for _, srv := range servers {
			c := &dns.Client{Timeout: 4 * time.Second}
			r, _, err := c.ExchangeContext(ctx, m, srv)
			if err == nil {
				in, lastErr = r, nil
				break
			}
			lastErr = err
		}
		if in == nil {
			continue
		}
		var out []string
		for _, rr := range in.Answer {
			if ns, ok := rr.(*dns.NS); ok {
				out = append(out, strings.ToLower(strings.TrimSuffix(ns.Ns, ".")))
			}
		}
		if len(out) > 0 {
			sort.Strings(out)
			return out, nil
		}
	}
	if lastErr != nil {
		return nil, errors.New("could not look up the domain's nameservers: " + lastErr.Error())
	}
	return nil, nil
}
