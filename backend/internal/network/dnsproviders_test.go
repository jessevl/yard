// @file dnsproviders_test.go
// @description Tests of the DNS provider registry: all twelve providers exist, every field maps to a real libdns struct field and to the JSON key the libdns provider (and so the caddy-dns module) uses, and credentials are checked and filled.
package network

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestRegistryHasTheTwelveProviders(t *testing.T) {
	want := []string{"infomaniak", "cloudflare", "desec", "hetzner", "ovh", "transip", "gandi", "porkbun", "netcup", "ionos", "duckdns", "route53"}
	if len(Providers) != len(want) {
		t.Fatalf("%d providers, want %d", len(Providers), len(want))
	}
	for _, id := range want {
		p, ok := ProviderByID(id)
		if !ok || p.Label == "" || p.CaddyModule != id || len(p.Fields) == 0 {
			t.Errorf("provider %s: %+v", id, p)
		}
	}
	if p, _ := ProviderByID("transip"); len(p.Steps) == 0 {
		t.Error("TransIP carries its steps")
	}
	for i, p := range Providers {
		if p.Guided != (i < 6) {
			t.Errorf("%s: guided=%v; the first six, and only those, are guided", p.ID, p.Guided)
		}
	}
	if p, _ := ProviderByID("infomaniak"); !strings.Contains(p.Scopes, "domain:read") || !strings.Contains(p.Scopes, "dns:write") {
		t.Errorf("Infomaniak scopes: %q", p.Scopes)
	}
}

// Every field must reach the libdns struct through its Go name and come out under the key the caddy-dns module reads.
// The module embeds the libdns struct, so its JSON key is the struct's own json tag, except where Field.Caddy says the
// module renamed it (IONOS).
func TestEveryFieldMapsToLibdnsAndCaddy(t *testing.T) {
	for _, p := range Providers {
		creds := Credentials{}
		for _, f := range p.Fields {
			creds[f.Name] = "v-" + f.Name
		}
		prov, err := p.LibdnsProvider(creds)
		if err != nil {
			t.Errorf("%s: %v", p.ID, err)
			continue
		}
		raw, _ := json.Marshal(prov)
		var got map[string]any
		_ = json.Unmarshal(raw, &got)
		caddy := p.CaddyProvider(creds)
		if caddy["name"] != p.CaddyModule {
			t.Errorf("%s: caddy name %v", p.ID, caddy["name"])
		}
		rt := reflect.TypeOf(prov).Elem()
		for _, f := range p.Fields {
			sf, ok := rt.FieldByName(f.Libdns)
			if !ok {
				t.Errorf("%s.%s: libdns has no field %s", p.ID, f.Name, f.Libdns)
				continue
			}
			tag := strings.Split(sf.Tag.Get("json"), ",")[0]
			if got[tag] != "v-"+f.Name {
				t.Errorf("%s.%s: libdns JSON %q is %v", p.ID, f.Name, tag, got[tag])
			}
			if caddy[f.caddyKey()] != "v-"+f.Name {
				t.Errorf("%s.%s: caddy JSON lacks %q", p.ID, f.Name, f.caddyKey())
			}
			if f.Caddy == "" && tag != f.Name {
				t.Errorf("%s.%s: the module's key would be %q (libdns tag); set Field.Caddy or rename", p.ID, f.Name, tag)
			}
		}
	}
}

func TestNormalizeCredentials(t *testing.T) {
	p, _ := ProviderByID("ovh")
	got, err := p.Normalize(Credentials{"application_key": " k ", "application_secret": "s", "consumer_key": "c"})
	if err != nil || got["endpoint"] != "ovh-eu" || got["application_key"] != "k" {
		t.Fatalf("%v %v", got, err)
	}
	if _, err := p.Normalize(Credentials{"application_key": "k"}); err == nil {
		t.Error("missing secret accepted")
	}
	if _, err := p.Normalize(Credentials{"application_key": "k", "application_secret": "s", "consumer_key": "c", "bogus": "x"}); err == nil {
		t.Error("unknown field accepted")
	}
	base := Credentials{"application_key": "k", "application_secret": "s", "consumer_key": "c"}
	for _, ep := range []string{"ovh-eu", "ovh-ca", "ovh-us"} {
		base["endpoint"] = ep
		if _, err := p.Normalize(base); err != nil {
			t.Errorf("%s refused: %v", ep, err)
		}
	}
	for _, ep := range []string{"https://evil.example/1.0", "kimsufi-eu", "evil.example"} {
		base["endpoint"] = ep
		if _, err := p.Normalize(base); err == nil {
			t.Errorf("endpoint %q accepted", ep)
		}
	}
	inf, _ := ProviderByID("infomaniak")
	if _, err := inf.Normalize(Credentials{"api_token": "a\nb"}); err == nil {
		t.Error("newline in a token accepted")
	}
	tip, _ := ProviderByID("transip")
	if _, err := tip.Normalize(Credentials{"login": "me", "private_key": "-----BEGIN-----\nabc\n-----END-----"}); err != nil {
		t.Errorf("multi-line key refused: %v", err)
	}
	if got := inf.SecretNames(); len(got) != 1 || got[0] != "api_token" {
		t.Errorf("secrets %v", got)
	}
}
