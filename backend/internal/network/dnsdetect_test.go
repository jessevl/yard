// @file dnsdetect_test.go
// @description Table tests of the nameserver-to-provider mapping, and the detect and check endpoints of the home domain.
package network

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestProviderForNameservers(t *testing.T) {
	cases := []struct {
		name string
		ns   []string
		want string
	}{
		{"infomaniak ch", []string{"ns1.infomaniak.ch.", "ns2.infomaniak.ch."}, "infomaniak"},
		{"infomaniak com", []string{"ns11.infomaniak.com"}, "infomaniak"},
		{"cloudflare", []string{"bob.ns.cloudflare.com", "amy.ns.cloudflare.com"}, "cloudflare"},
		{"desec", []string{"ns1.desec.io", "ns2.desec.org"}, "desec"},
		{"hetzner", []string{"hydrogen.ns.hetzner.com", "oxygen.ns.hetzner.com", "helium.ns.hetzner.de"}, "hetzner"},
		{"hetzner robot", []string{"ns1.first-ns.de", "robotns2.second-ns.de", "robotns3.second-ns.com"}, "hetzner"},
		{"ovh", []string{"dns10.ovh.net", "ns10.ovh.net"}, "ovh"},
		{"transip", []string{"ns0.transip.net", "ns1.transip.nl", "ns2.transip.eu"}, "transip"},
		{"route53", []string{"ns-123.awsdns-45.com", "ns-9.awsdns-01.co.uk"}, "route53"},
		{"upper case and spaces", []string{" NS1.INFOMANIAK.CH. "}, "infomaniak"},
		{"mixed providers", []string{"ns1.infomaniak.ch", "bob.ns.cloudflare.com"}, ""},
		{"one unknown among known", []string{"ns1.infomaniak.ch", "ns.example.org"}, ""},
		{"unknown", []string{"ns1.example.org"}, ""},
		{"look-alike suffix", []string{"ns1.notinfomaniak.ch"}, ""},
		{"none", nil, ""},
	}
	for _, c := range cases {
		if got := ProviderForNameservers(c.ns); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestEveryDetectedProviderExists(t *testing.T) {
	for _, e := range nsSuffixes {
		if _, ok := ProviderByID(e.Provider); !ok {
			t.Errorf("%s maps to unknown provider %q", e.Suffix, e.Provider)
		}
	}
}

func TestDetectEndpoint(t *testing.T) {
	var asked string
	e := newHomeEnv(t, func(o *Options) {
		o.LookupNS = func(_ context.Context, d string) ([]string, error) {
			asked = d
			if d == "down.example.com" {
				return nil, errors.New("no network")
			}
			return []string{"ns1.infomaniak.ch", "ns2.infomaniak.ch"}, nil
		}
	})
	rec := e.do("GET", "/api/yard/network/home-domain/detect?domain=Home.Example.com", e.adminTok, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"provider":"infomaniak"`) || !strings.Contains(rec.Body.String(), "ns2.infomaniak.ch") || asked != "home.example.com" {
		t.Errorf("detect: %d %s (asked %q)", rec.Code, rec.Body, asked)
	}
	if rec := e.do("GET", "/api/yard/network/home-domain/detect?domain=nodots", e.adminTok, nil); rec.Code != http.StatusBadRequest {
		t.Errorf("not a domain: %d", rec.Code)
	}
	rec = e.do("GET", "/api/yard/network/home-domain/detect?domain=down.example.com", e.adminTok, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"provider":""`) || !strings.Contains(rec.Body.String(), "no network") {
		t.Errorf("lookup failed: %d %s", rec.Code, rec.Body)
	}
	if rec := e.do("GET", "/api/yard/network/home-domain/detect?domain=a.example.com", e.sharesTk, nil); rec.Code != http.StatusForbidden {
		t.Errorf("a member: %d", rec.Code)
	}
	if rec := e.do("GET", "/api/yard/network/home-domain/detect?domain=a.example.com", "", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("anonymous: %d", rec.Code)
	}
}

func TestCheckRunsNowAndIsRateLimited(t *testing.T) {
	e := newHomeEnv(t)
	e.save(t, goodBody())
	// The record's value is out of date: only a forced pass rewrites it before its ten-minute retry.
	e.zone.mu.Lock()
	e.zone.recs = nil
	e.zone.mu.Unlock()
	e.resolver.lookupHits = 0
	rec := e.do("POST", "/api/yard/network/home-domain/check", e.adminTok, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"homeDomain"`) {
		t.Fatalf("check: %d %s", rec.Code, rec.Body)
	}
	if e.resolver.lookupHits == 0 {
		t.Error("the check did not look at DNS")
	}
	if rec := e.do("POST", "/api/yard/network/home-domain/check", e.adminTok, nil); rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Errorf("a second check at once: %d", rec.Code)
	}
	e.now = e.now.Add(11 * time.Second)
	if rec := e.do("POST", "/api/yard/network/home-domain/check", e.adminTok, nil); rec.Code != http.StatusOK {
		t.Errorf("after the pause: %d %s", rec.Code, rec.Body)
	}
	if rec := e.do("POST", "/api/yard/network/home-domain/check", e.sharesTk, nil); rec.Code != http.StatusForbidden {
		t.Errorf("a member: %d", rec.Code)
	}
}
