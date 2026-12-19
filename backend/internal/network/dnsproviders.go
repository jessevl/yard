// @file dnsproviders.go
// @description The DNS providers a home domain can use: for each, the credential fields mapped to the Caddy module's JSON keys and to the libdns Provider struct, so one declaration drives the certificate (Caddy, DNS-01) and the address record (Yard, libdns).
// Used by: homedomain.go (settings and status), homerecord.go (record writes), caddyconf.go (the ACME issuer's DNS challenge), api (the provider list).
//
// Why one table: the same token must reach two places that name it differently (the caddy-dns module's JSON key and the
// libdns struct field). Keeping both names next to each other, and a test that checks them against the real structs,
// is what stops a provider from working for the record and failing for the certificate.
package network

import (
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strings"

	"github.com/libdns/cloudflare"
	"github.com/libdns/desec"
	"github.com/libdns/duckdns"
	"github.com/libdns/gandi"
	"github.com/libdns/hetzner"
	"github.com/libdns/infomaniak"
	"github.com/libdns/ionos"
	"github.com/libdns/netcup"
	"github.com/libdns/ovh"
	"github.com/libdns/porkbun"
	"github.com/libdns/route53"
	"github.com/libdns/transip"
)

// Field is one credential a provider needs.
type Field struct {
	// Name is the key in the API ("api_token") and, unless Caddy says otherwise, the JSON key of the caddy-dns module.
	Name  string `json:"name"`
	Label string `json:"label"`
	// Secret fields are write-only: sealed at rest and never returned.
	Secret   bool `json:"secret"`
	Optional bool `json:"optional"`
	// Multiline is for a PEM key (TransIP): the form shows a text area.
	Multiline bool `json:"multiline"`
	// Default fills the field when the person leaves it empty ("ovh-eu").
	Default string `json:"default,omitempty"`
	// Help is one line under the field.
	Help string `json:"help,omitempty"`
	// OneOf, when set, lists the only values the field accepts (OVH's endpoint: a free value would let a stored
	// credential be sent to any host).
	OneOf []string `json:"-"`
	// Caddy is the module's JSON key when it differs from Name.
	Caddy string `json:"-"`
	// Libdns is the field's name in the libdns Provider struct.
	Libdns string `json:"-"`
}

func (f Field) caddyKey() string {
	if f.Caddy != "" {
		return f.Caddy
	}
	return f.Name
}

// DNSProvider is one entry of the registry.
type DNSProvider struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	// Guided providers (the first six) get step-by-step token instructions in the form; TransIP also needs steps outside Yard first (a key pair, an address allowed), and the form
	// shows Steps before the fields.
	Guided bool     `json:"guided"`
	Steps  []string `json:"steps,omitempty"`
	Fields []Field  `json:"fields"`
	// Scopes says what the token must be allowed to do, in the provider's words ("domain:read, dns:read, dns:write").
	Scopes string `json:"scopes,omitempty"`
	// CaddyModule is the caddy-dns module's name: "dns.providers.<CaddyModule>" and the "name" of the provider JSON.
	CaddyModule string `json:"caddyModule"`
	// ZoneIsDomain: the provider's zone is the domain itself and one A record on it answers every name below it
	// (DuckDNS), so there is no zone to look up and the record is written at the apex.
	ZoneIsDomain bool `json:"zoneIsDomain"`
	// newProvider returns an empty libdns provider (a pointer to its struct).
	newProvider func() any
}

// Providers is the registry, in the order the form lists them.
var Providers = []DNSProvider{
	{ID: "infomaniak", Label: "Infomaniak", Guided: true, CaddyModule: "infomaniak", Scopes: "domain:read, dns:read, dns:write",
		newProvider: func() any { return &infomaniak.Provider{} },
		Fields:      []Field{{Name: "api_token", Label: "API token", Secret: true, Libdns: "APIToken", Help: "Create it in the Infomaniak Manager under API tokens, with the scopes domain:read, dns:read and dns:write."}}},
	{ID: "cloudflare", Label: "Cloudflare", Guided: true, CaddyModule: "cloudflare", Scopes: "Zone.Zone:Read, Zone.DNS:Edit",
		newProvider: func() any { return &cloudflare.Provider{} },
		Fields: []Field{
			{Name: "api_token", Label: "API token", Secret: true, Libdns: "APIToken", Help: "A token with Zone.DNS:Edit for your domain."},
			{Name: "zone_token", Label: "Zone read token", Secret: true, Optional: true, Libdns: "ZoneToken", Help: "Only when the API token is limited to one zone and cannot look the zone up."},
		}},
	{ID: "desec", Label: "deSEC", Guided: true, CaddyModule: "desec",
		newProvider: func() any { return &desec.Provider{} },
		Fields:      []Field{{Name: "token", Label: "API token", Secret: true, Libdns: "Token"}}},
	{ID: "hetzner", Label: "Hetzner", Guided: true, CaddyModule: "hetzner",
		newProvider: func() any { return &hetzner.Provider{} },
		Fields:      []Field{{Name: "auth_api_token", Label: "DNS API token", Secret: true, Libdns: "AuthAPIToken", Help: "From the Hetzner DNS console, under API tokens."}}},
	{ID: "ovh", Label: "OVH", Guided: true, CaddyModule: "ovh",
		newProvider: func() any { return &ovh.Provider{} },
		Fields: []Field{
			{Name: "endpoint", Label: "Endpoint", Default: "ovh-eu", OneOf: []string{"ovh-eu", "ovh-ca", "ovh-us"}, Libdns: "Endpoint", Help: "ovh-eu, ovh-ca or ovh-us."},
			{Name: "application_key", Label: "Application key", Libdns: "ApplicationKey"},
			{Name: "application_secret", Label: "Application secret", Secret: true, Libdns: "ApplicationSecret"},
			{Name: "consumer_key", Label: "Consumer key", Secret: true, Libdns: "ConsumerKey"},
		}},
	{ID: "transip", Label: "TransIP", Guided: true, CaddyModule: "transip",
		Steps: []string{
			"In the TransIP control panel, open My Account, then API.",
			"Switch the API on and generate a new key pair. Leave \"Whitelisted IP addresses only\" off, or add this box's public address.",
			"Paste your TransIP login and the private key below.",
		},
		newProvider: func() any { return &transip.Provider{} },
		Fields: []Field{
			{Name: "login", Label: "TransIP login", Libdns: "AuthLogin"},
			{Name: "private_key", Label: "Private key", Secret: true, Multiline: true, Libdns: "PrivateKey", Help: "The whole key, from -----BEGIN PRIVATE KEY----- to the end."},
		}},
	{ID: "gandi", Label: "Gandi", CaddyModule: "gandi",
		newProvider: func() any { return &gandi.Provider{} },
		Fields: []Field{
			{Name: "bearer_token", Label: "Personal access token", Secret: true, Libdns: "BearerToken"},
			{Name: "sharing_id", Label: "Organisation ID", Optional: true, Libdns: "SharingId", Help: "Only for domains that belong to an organisation."},
		}},
	{ID: "porkbun", Label: "Porkbun", CaddyModule: "porkbun",
		newProvider: func() any { return &porkbun.Provider{} },
		Fields: []Field{
			{Name: "api_key", Label: "API key", Secret: true, Libdns: "APIKey", Help: "Switch API access on for the domain in Porkbun first."},
			{Name: "api_secret_key", Label: "Secret key", Secret: true, Libdns: "APISecretKey"},
		}},
	{ID: "netcup", Label: "netcup", CaddyModule: "netcup",
		newProvider: func() any { return &netcup.Provider{} },
		Fields: []Field{
			{Name: "customer_number", Label: "Customer number", Libdns: "CustomerNumber"},
			{Name: "api_key", Label: "API key", Secret: true, Libdns: "APIKey"},
			{Name: "api_password", Label: "API password", Secret: true, Libdns: "APIPassword"},
		}},
	{ID: "ionos", Label: "IONOS", CaddyModule: "ionos",
		newProvider: func() any { return &ionos.Provider{} },
		// The caddy-dns module calls the key api_token and moves it into the libdns field at start-up.
		Fields: []Field{{Name: "api_token", Label: "API key", Secret: true, Caddy: "api_token", Libdns: "AuthAPIToken", Help: "From the IONOS developer portal: public prefix and secret joined by a dot."}}},
	{ID: "duckdns", Label: "DuckDNS", CaddyModule: "duckdns", ZoneIsDomain: true,
		newProvider: func() any { return &duckdns.Provider{} },
		Fields:      []Field{{Name: "api_token", Label: "Token", Secret: true, Libdns: "APIToken", Help: "The token shown at the top of your DuckDNS page."}}},
	{ID: "route53", Label: "Amazon Route 53", CaddyModule: "route53", Scopes: "route53:ListHostedZonesByName, route53:GetChange, route53:ListResourceRecordSets, route53:ChangeResourceRecordSets",
		newProvider: func() any { return &route53.Provider{} },
		Fields: []Field{
			{Name: "access_key_id", Label: "Access key ID", Libdns: "AccessKeyId"},
			{Name: "secret_access_key", Label: "Secret access key", Secret: true, Libdns: "SecretAccessKey"},
			{Name: "region", Label: "Region", Optional: true, Default: "us-east-1", Libdns: "Region"},
		}},
}

// ProviderByID returns the registry entry.
func ProviderByID(id string) (DNSProvider, bool) {
	for _, p := range Providers {
		if p.ID == id {
			return p, true
		}
	}
	return DNSProvider{}, false
}

// Credentials are a provider's field values by field name.
type Credentials map[string]string

// Normalize trims the values, fills defaults and checks that every required field is there and nothing unknown is.
// It returns a new map.
func (p DNSProvider) Normalize(c Credentials) (Credentials, error) {
	out := Credentials{}
	known := map[string]Field{}
	for _, f := range p.Fields {
		known[f.Name] = f
	}
	for k := range c {
		if _, ok := known[k]; !ok {
			return nil, invalid("%s has no field %q", p.Label, k)
		}
	}
	for _, f := range p.Fields {
		v := strings.TrimSpace(c[f.Name])
		if v == "" {
			v = f.Default
		}
		if v == "" && !f.Optional {
			return nil, invalid("%s: %s is required", p.Label, f.Label)
		}
		if len(v) > 4000 || (!f.Multiline && strings.ContainsAny(v, "\r\n")) {
			return nil, invalid("%s: %s is not valid", p.Label, f.Label)
		}
		if v != "" && len(f.OneOf) > 0 && !slices.Contains(f.OneOf, v) {
			return nil, invalid("%s: %s must be one of %s", p.Label, f.Label, strings.Join(f.OneOf, ", "))
		}
		if v != "" {
			out[f.Name] = v
		}
	}
	return out, nil
}

// LibdnsProvider returns the libdns provider (a pointer to its struct) filled from c, set through the Libdns field names.
func (p DNSProvider) LibdnsProvider(c Credentials) (any, error) {
	prov := p.newProvider()
	rv := reflect.ValueOf(prov).Elem()
	for _, f := range p.Fields {
		v, ok := c[f.Name]
		if !ok {
			continue
		}
		fv := rv.FieldByName(f.Libdns)
		if !fv.IsValid() || fv.Kind() != reflect.String || !fv.CanSet() {
			return nil, fmt.Errorf("provider %s: no string field %s", p.ID, f.Libdns)
		}
		fv.SetString(v)
	}
	return prov, nil
}

// CaddyProvider is the caddy-dns module's JSON for the ACME issuer's DNS challenge.
func (p DNSProvider) CaddyProvider(c Credentials) map[string]any {
	out := map[string]any{"name": p.CaddyModule}
	for _, f := range p.Fields {
		if v, ok := c[f.Name]; ok {
			out[f.caddyKey()] = v
		}
	}
	return out
}

// SecretNames lists the secret fields, sorted.
func (p DNSProvider) SecretNames() []string {
	var out []string
	for _, f := range p.Fields {
		if f.Secret {
			out = append(out, f.Name)
		}
	}
	sort.Strings(out)
	return out
}
