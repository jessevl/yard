// @file homeconf_test.go
// @description Tests of the home domain's part of the Caddy config: the wildcard in automate, its automation policy with the DNS challenge, the per-name hosts in skip_certificates, yard.<domain>, and the rules that keep these names off the internet.
package network

import (
	"encoding/json"
	"strings"
	"testing"
)

func homeInput() *HomeInput {
	return &HomeInput{
		Domain: "home.example.com", Directory: StagingACMEDirectory,
		Provider: map[string]any{"name": "infomaniak", "api_token": "tok"},
	}
}

func buildHome(t *testing.T, in Input) map[string]any {
	t.Helper()
	in.YardHost, in.YardUpstream, in.Home = "orchard.local", "127.0.0.1:7080", homeInput()
	b, err := Build(in)
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err := json.Unmarshal(b, &cfg); err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestHomeDomainConfig(t *testing.T) {
	cfg := buildHome(t, Input{
		Sites: []Site{site("photos.local", "172.19.0.4:2283", nil), site("photos.home.example.com", "172.19.0.4:2283", func(r *Route) { r.Public = true; r.HomeHTTP = true })},
	})
	apps := cfg["apps"].(map[string]any)
	tlsApp := apps["tls"].(map[string]any)
	if got := tlsApp["certificates"].(map[string]any)["automate"]; !jsonEq(got, []string{"*.home.example.com"}) {
		t.Errorf("automate %v", got)
	}
	var wild map[string]any
	for _, p := range tlsApp["automation"].(map[string]any)["policies"].([]any) {
		pol := p.(map[string]any)
		if jsonEq(pol["subjects"], []string{"*.home.example.com"}) {
			wild = pol
		}
		for _, sub := range pol["subjects"].([]any) {
			if strings.HasSuffix(sub.(string), ".home.example.com") && sub != "*.home.example.com" {
				t.Errorf("per-name subject %v would get its own certificate", sub)
			}
		}
	}
	if wild == nil {
		t.Fatalf("no policy for the wildcard: %v", tlsApp["automation"])
	}
	issuer := wild["issuers"].([]any)[0].(map[string]any)
	prov := issuer["challenges"].(map[string]any)["dns"].(map[string]any)["provider"]
	if issuer["module"] != "acme" || issuer["ca"] != StagingACMEDirectory || !jsonEq(prov, map[string]any{"name": "infomaniak", "api_token": "tok"}) {
		t.Errorf("issuer %v", issuer)
	}
	skip := apps["http"].(map[string]any)["servers"].(map[string]any)["yard"].(map[string]any)["automatic_https"].(map[string]any)["skip_certificates"]
	if !jsonEq(skip, []string{"orchard.home.example.com", "photos.home.example.com"}) {
		t.Errorf("skip_certificates %v", skip)
	}
	raw, _ := json.Marshal(cfg)
	if !strings.Contains(string(raw), `"orchard.home.example.com"`) {
		t.Error("Yard has no name under the domain")
	}
}

func TestHomeNamesAreNeverPublicOrPlainHTTP(t *testing.T) {
	cfg := buildHome(t, Input{Sites: []Site{site("photos.home.example.com", "172.19.0.4:2283", func(r *Route) { r.Public = true; r.HomeHTTP = true })}})
	raw, _ := json.Marshal(cfg)
	// A public route has no remote_ip refusal; this one must have one, and port 80 must not proxy it.
	servers := cfg["apps"].(map[string]any)["http"].(map[string]any)["servers"].(map[string]any)
	plain, _ := json.Marshal(servers["yard-http"])
	if strings.Contains(string(plain), "photos.home.example.com") {
		t.Errorf("port 80 serves a home domain name: %s", plain)
	}
	if !strings.Contains(string(raw), `"remote_ip"`) {
		t.Error("no client range on the name")
	}
	if !strings.Contains(string(mustRoute(t, servers["yard"], "photos.home.example.com")), "remote_ip") {
		t.Error("the route for the domain name lacks its client ranges (it was public)")
	}
}

func mustRoute(t *testing.T, server any, host string) []byte {
	t.Helper()
	for _, r := range server.(map[string]any)["routes"].([]any) {
		b, _ := json.Marshal(r)
		if strings.Contains(string(b), `"host":["`+host+`"]`) {
			return b
		}
	}
	t.Fatalf("no route for %s", host)
	return nil
}

func TestHomeDomainRefusals(t *testing.T) {
	base := Input{YardHost: "orchard.local", YardUpstream: "127.0.0.1:7080", Home: homeInput()}
	in := base
	in.Gate = GateInput{On: true, Host: "signin.home.example.com"}
	if _, err := Build(in); err == nil {
		t.Error("a sign-in name under the home domain was built")
	}
	in = base
	in.Sites = []Site{site("orchard.home.example.com", "x:1", nil)}
	if _, err := Build(in); err == nil {
		t.Error("a route took Yard's name")
	}
	in = base
	in.Home = &HomeInput{Domain: "x.local", Directory: "d", Provider: map[string]any{"name": "a"}}
	if _, err := Build(in); err == nil {
		t.Error(".local accepted as home domain")
	}
	in = base
	in.Home = &HomeInput{Domain: "home.example.com"}
	if _, err := Build(in); err == nil {
		t.Error("no provider accepted")
	}
}

func TestIsUnder(t *testing.T) {
	for host, want := range map[string]bool{
		"photos.home.example.com": true, "home.example.com": false, "a.b.home.example.com": false, "photos.example.com": false,
	} {
		if IsUnder(host, "home.example.com") != want {
			t.Errorf("IsUnder(%s)=%v", host, !want)
		}
	}
}

func jsonEq(got, want any) bool {
	a, _ := json.Marshal(got)
	b, _ := json.Marshal(want)
	return string(a) == string(b)
}
