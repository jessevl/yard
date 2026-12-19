// @file publicdns_test.go
// @description Tests of public DNS records against a temporary PocketBase app and a fake provider: the A records of public names (written, moved, removed, only Yard's own), DNS-01 for them in the proxy config, the router steps, the public address (Tailscale, lookup, manual) and the reachability check.
package network

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/libdns/libdns"
)

const testPublicIP = "203.0.113.9"

// publicEnv is a home domain on a provider that can list zones (Cloudflare), with Tailscale answering the public address.
type publicEnv struct {
	*homeEnv
	tsIP  *netip.Addr
	tsOK  *bool
	lookB *string // body the lookup server returns
	hits  *int
}

func newPublicEnv(t *testing.T) *publicEnv {
	t.Helper()
	ip := netip.MustParseAddr(testPublicIP)
	ok := true
	body := "198.51.100.77\n"
	hits := 0
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)
	pe := &publicEnv{tsIP: &ip, tsOK: &ok, lookB: &body, hits: &hits}
	pe.homeEnv = newHomeEnv(t, func(o *Options) {
		o.TailscaleIPv4 = func(context.Context) (netip.Addr, bool) { return *pe.tsIP, *pe.tsOK }
		o.HTTP = srv.Client()
	})
	pe.resolver.zones["other.net"] = true
	rec, _ := pe.srv.App.FindFirstRecordByFilter("settings", "id != ''")
	rec.Set("publicIPURL", srv.URL+"/ip")
	if err := pe.srv.App.Save(rec); err != nil {
		t.Fatal(err)
	}
	if rec := pe.save(t, HomeInputBody{Provider: "cloudflare", Domain: "home.example.com", Credentials: Credentials{"api_token": "secret-token"}}); rec.Code != http.StatusOK {
		t.Fatalf("save home domain: %d %s", rec.Code, rec.Body)
	}
	return pe
}

func (pe *publicEnv) publicRoute(t *testing.T, host string) RouteResult {
	t.Helper()
	in := RouteInput{Host: host, App: "blog", Target: "host:8000", Public: true, Checklist: Checklist{AppLogin: true, AdminBlocked: true}}
	rec := pe.do("POST", "/api/yard/routes", pe.adminTok, in)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create %s: %d %s", host, rec.Code, rec.Body)
	}
	var res RouteResult
	json.Unmarshal(rec.Body.Bytes(), &res)
	return res
}

func (pe *publicEnv) aRecord(name string) (string, bool) {
	r, ok := pe.zone.find(name, "A")
	return r.Data, ok
}

// dnsPolicySubjects are the names the proxy config asks DNS-01 certificates for through a public-name policy (not the wildcard).
func dnsPolicySubjects(t *testing.T, cfg string) map[string]bool {
	t.Helper()
	var c struct {
		Apps struct {
			TLS struct {
				Automation struct {
					Policies []struct {
						Subjects []string `json:"subjects"`
						Issuers  []struct {
							Challenges map[string]any `json:"challenges"`
						} `json:"issuers"`
					} `json:"policies"`
				} `json:"automation"`
			} `json:"tls"`
		} `json:"apps"`
	}
	if err := json.Unmarshal([]byte(cfg), &c); err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for _, p := range c.Apps.TLS.Automation.Policies {
		for _, s := range p.Subjects {
			out[s] = len(p.Issuers) == 1 && p.Issuers[0].Challenges["dns"] != nil
		}
	}
	return out
}

func TestPublicNameGetsARecordAndDNS01(t *testing.T) {
	pe := newPublicEnv(t)
	res := pe.publicRoute(t, "blog.example.com")
	if got, ok := pe.aRecord("blog"); !ok || got != testPublicIP {
		t.Fatalf("A record %q %v, want %s", got, ok, testPublicIP)
	}
	if st := res.Route.PublicStatus; st == nil || st.Name.State != "ok" || st.Certificate.Method != "dns-01" || st.Certificate.State != "pending" || st.Router.State != "unknown" || st.Reachable.State != "unknown" {
		t.Errorf("stations %+v", st)
	}
	// The certificate is asked for over DNS-01 with the home provider, in a policy of its own.
	if dns, listed := dnsPolicySubjects(t, pe.lastConfig(t))["blog.example.com"]; !listed || !dns {
		t.Errorf("blog.example.com is not on DNS-01:\n%s", pe.lastConfig(t))
	}
	// Only the name Yard wrote is remembered.
	stored := pe.svc.loadPublicDNS()
	if len(stored) != 1 || stored["blog.example.com"].IP != testPublicIP || stored["blog.example.com"].Zone != "example.com" {
		t.Errorf("stored %+v", stored)
	}
	recs, _ := pe.srv.App.FindRecordsByFilter("audit", "action = 'network.publicDNS.write'", "", 0, 0)
	if len(recs) != 1 {
		t.Errorf("audit writes: %d", len(recs))
	}
}

func TestPublicRecordFollowsTheAddressAndIsRemoved(t *testing.T) {
	pe := newPublicEnv(t)
	res := pe.publicRoute(t, "blog.example.com")
	// The home's address changes: the record follows once the learned address expires.
	*pe.tsIP = netip.MustParseAddr("203.0.113.10")
	pe.now = pe.now.Add(11 * time.Minute)
	pe.svc.Maintain(context.Background(), "system", false)
	if got, _ := pe.aRecord("blog"); got != "203.0.113.10" {
		t.Errorf("record not moved: %q", got)
	}
	// An unrelated record of the person's stays, whatever happens to ours.
	pe.zone.mu.Lock()
	pe.zone.recs = append(pe.zone.recs, libdns.RR{Name: "mail", Type: "A", Data: "198.51.100.5"}, libdns.RR{Name: "blog", Type: "TXT", Data: "keep"})
	pe.zone.mu.Unlock()
	// Not public any more: the record goes.
	in := RouteInput{Host: "blog.example.com", App: "blog", Target: "host:8000", Home: true}
	if rec := pe.do("PATCH", "/api/yard/routes/"+res.Route.ID, pe.adminTok, in); rec.Code != http.StatusOK {
		t.Fatalf("make private: %d %s", rec.Code, rec.Body)
	}
	if _, ok := pe.aRecord("blog"); ok {
		t.Error("the A record stayed after the route stopped being public")
	}
	if _, ok := pe.aRecord("mail"); !ok {
		t.Error("another record was removed")
	}
	if _, ok := pe.zone.find("blog", "TXT"); !ok {
		t.Error("a TXT record on the same name was removed")
	}
	if len(pe.svc.loadPublicDNS()) != 0 {
		t.Errorf("still remembered: %+v", pe.svc.loadPublicDNS())
	}
	// Public again, then deleted: removed as well, and also when the home domain goes.
	in.Public, in.Home, in.Checklist = true, false, Checklist{AppLogin: true, AdminBlocked: true}
	pe.do("PATCH", "/api/yard/routes/"+res.Route.ID, pe.adminTok, in)
	if _, ok := pe.aRecord("blog"); !ok {
		t.Fatal("no record when public again")
	}
	if rec := pe.do("DELETE", "/api/yard/routes/"+res.Route.ID, pe.adminTok, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d", rec.Code)
	}
	if _, ok := pe.aRecord("blog"); ok {
		t.Error("the A record stayed after the route was deleted")
	}
	pe.publicRoute(t, "shop.example.com")
	if rec := pe.do("DELETE", "/api/yard/network/home-domain", pe.adminTok, nil); rec.Code >= 300 {
		t.Fatalf("remove home domain: %d %s", rec.Code, rec.Body)
	}
	if _, ok := pe.aRecord("shop"); ok {
		t.Error("the A record stayed after the home domain was removed")
	}
}

func TestNameOutsideTheTokensZonesKeepsHTTP01(t *testing.T) {
	pe := newPublicEnv(t)
	res := pe.publicRoute(t, "blog.other.net")
	if _, ok := pe.aRecord("blog"); ok {
		t.Error("a record was written in a zone the token does not list")
	}
	st := res.Route.PublicStatus
	if st == nil || st.Name.State != "manual" || st.Certificate.Method != "http-01" || !strings.Contains(st.Name.Detail, testPublicIP) {
		t.Errorf("stations %+v", st)
	}
	if dns, listed := dnsPolicySubjects(t, pe.lastConfig(t))["blog.other.net"]; !listed || dns {
		t.Errorf("blog.other.net should keep HTTP-01 (listed %v, dns %v)", listed, dns)
	}
	// One name outside the zones: the router needs 80 and 443. Only names the token covers: 443 alone.
	help := func() PublicHelp {
		rec := pe.do("GET", "/api/yard/network/public", pe.adminTok, nil)
		var h PublicHelp
		json.Unmarshal(rec.Body.Bytes(), &h)
		return h
	}
	if h := help(); h.DNS01 || len(h.Ports) != 2 || !strings.Contains(strings.Join(h.Steps, " "), "port 80") {
		t.Errorf("mixed names: %+v", h)
	}
	if rec := pe.do("DELETE", "/api/yard/routes/"+res.Route.ID, pe.adminTok, nil); rec.Code != http.StatusNoContent {
		t.Fatal(rec.Code)
	}
	pe.publicRoute(t, "blog.example.com")
	if h := help(); !h.DNS01 || len(h.Ports) != 1 || h.Ports[0] != 443 || strings.Contains(strings.Join(h.Steps, " "), "port 80 and") {
		t.Errorf("DNS-01 names only: %+v", h)
	}
}

func TestNoPublicNamesKeepsTodaysRouterSteps(t *testing.T) {
	e := newHomeEnv(t)
	rec := e.do("GET", "/api/yard/network/public", e.adminTok, nil)
	var h PublicHelp
	json.Unmarshal(rec.Body.Bytes(), &h)
	if h.DNS01 || len(h.Ports) != 2 {
		t.Errorf("%+v", h)
	}
}

func TestPublicAddressSources(t *testing.T) {
	pe := newPublicEnv(t)
	get := func(q string) PublicIPInfo {
		rec := pe.do("GET", "/api/yard/network/public-ip"+q, pe.adminTok, nil)
		var out struct {
			PublicIP PublicIPInfo `json:"publicIp"`
		}
		if rec.Code != http.StatusOK {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		json.Unmarshal(rec.Body.Bytes(), &out)
		return out.PublicIP
	}
	// Reading learns nothing.
	if info := get(""); info.Address != "" || info.DefaultLookupURL != DefaultIPLookupURL || *pe.hits != 0 {
		t.Errorf("a read made a request or invented an address: %+v", info)
	}
	if info := get("?refresh=1"); info.Address != testPublicIP || info.Source != "tailscale" {
		t.Errorf("tailscale first: %+v", info)
	}
	// Tailscale gone: the lookup, which must answer with a public IPv4 address.
	*pe.tsOK = false
	if info := get("?refresh=1"); info.Address != "198.51.100.77" || info.Source != "lookup" || *pe.hits != 1 {
		t.Errorf("lookup: %+v (hits %d)", info, *pe.hits)
	}
	for _, bad := range []string{"192.168.1.1", "100.64.0.3", "<html>captive portal</html>", "2001:db8::1", ""} {
		*pe.lookB = bad
		info := get("?refresh=1")
		if info.Error == "" || info.Address != "198.51.100.77" {
			t.Errorf("answer %q: %+v (the last good address stays, with the error)", bad, info)
		}
	}
	// A fixed address wins over both and needs no request.
	hits := *pe.hits
	*pe.tsOK = true
	rec := pe.do("PUT", "/api/yard/network/public-ip", pe.adminTok, map[string]string{"manual": "198.51.100.200", "lookupUrl": ""})
	if rec.Code != http.StatusOK {
		t.Fatalf("set manual: %d %s", rec.Code, rec.Body)
	}
	if info := get(""); info.Address != "198.51.100.200" || info.Source != "manual" || info.LookupURL != DefaultIPLookupURL || *pe.hits != hits {
		t.Errorf("manual: %+v", info)
	}
	// Bad input.
	for name, body := range map[string]map[string]string{
		"private manual":  {"manual": "10.0.0.2"},
		"v6 manual":       {"manual": "2001:db8::1"},
		"http url":        {"lookupUrl": "http://ifconfig.co/ip"},
		"local url":       {"lookupUrl": "https://192.168.1.1/ip"},
		"url with a user": {"lookupUrl": "https://a:b@ifconfig.co/ip"},
	} {
		if rec := pe.do("PUT", "/api/yard/network/public-ip", pe.adminTok, body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
	if rec := pe.do("PUT", "/api/yard/network/public-ip", pe.sharesTk, map[string]string{}); rec.Code != http.StatusForbidden {
		t.Errorf("a member: %d", rec.Code)
	}
	// A fixed address is what the records follow.
	pe.publicRoute(t, "blog.example.com")
	if got, _ := pe.aRecord("blog"); got != "198.51.100.200" {
		t.Errorf("record %q", got)
	}
}

func TestIsPublicIPv4(t *testing.T) {
	for in, want := range map[string]bool{
		"203.0.113.9": true, "8.8.8.8": true, "10.1.2.3": false, "192.168.0.1": false, "172.16.5.5": false, "127.0.0.1": false,
		"169.254.1.1": false, "100.64.1.1": false, "0.0.0.0": false, "224.0.0.1": false, "2001:db8::1": false,
	} {
		if got := isPublicIPv4(netip.MustParseAddr(in)); got != want {
			t.Errorf("%s: %v, want %v", in, got, want)
		}
	}
}

func TestFailedWriteIsReportedAndRetried(t *testing.T) {
	pe := newPublicEnv(t)
	pe.zone.setErr = errors.New("provider says no")
	res := pe.publicRoute(t, "blog.example.com")
	if st := res.Route.PublicStatus; st == nil || st.Name.State != "error" || !strings.Contains(st.Name.Detail, "provider says no") {
		t.Errorf("stations %+v", st)
	}
	// Not retried within ten minutes, retried after.
	pe.zone.setErr = nil
	pe.svc.Maintain(context.Background(), "system", false)
	if _, ok := pe.aRecord("blog"); ok {
		t.Error("retried too early")
	}
	pe.now = pe.now.Add(11 * time.Minute)
	pe.svc.Maintain(context.Background(), "system", false)
	if _, ok := pe.aRecord("blog"); !ok {
		t.Error("never retried")
	}
}

// probeTo makes a client that opens every https:// name at the test server.
func probeTo(srv *httptest.Server) *http.Client {
	c := srv.Client()
	tr := c.Transport.(*http.Transport).Clone()
	addr := srv.Listener.Addr().String()
	tr.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}
	return &http.Client{Transport: tr, Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func TestReachabilityCheck(t *testing.T) {
	up := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	defer up.Close()
	var probe *http.Client
	pe := newPublicEnv(t)
	// The test certificate is valid for example.com: that name is the public route.
	pe.svc.opts.Probe = nil
	probe = probeTo(up)
	pe.svc.opts.Probe = probe
	pe.resolver.parentWild = []netip.Addr{netip.MustParseAddr(testPublicIP)}
	res := pe.publicRoute(t, "example.com")
	check := func(host string) (int, PublicCheck) {
		rec := pe.do("POST", "/api/yard/network/public/check", pe.adminTok, map[string]string{"host": host})
		var c PublicCheck
		json.Unmarshal(rec.Body.Bytes(), &c)
		return rec.Code, c
	}
	code, c := check("example.com")
	if code != http.StatusOK || c.DNS != "ok" || c.Cert != "ok" || c.Reachable != "yes" {
		t.Fatalf("up: %d %+v", code, c)
	}
	var list struct{ Routes []View }
	json.Unmarshal(pe.do("GET", "/api/yard/routes", pe.adminTok, nil).Body.Bytes(), &list)
	var st *PublicStatus
	for _, r := range list.Routes {
		if r.ID == res.Route.ID {
			st = r.PublicStatus
		}
	}
	if st == nil || st.Reachable.State != "yes" || st.Router.State != "ok" || st.CheckedAt == "" {
		t.Errorf("stations after the check: %+v", st)
	}
	// The name points somewhere else: nothing to conclude from the request.
	pe.resolver.parentWild = []netip.Addr{netip.MustParseAddr("198.51.100.1")}
	if _, c := check("example.com"); c.DNS != "wrong" || c.Reachable != "unknown" {
		t.Errorf("wrong: %+v", c)
	}
	pe.resolver.parentWild = nil
	if _, c := check("example.com"); c.DNS != "missing" || c.Reachable != "unknown" {
		t.Errorf("missing: %+v", c)
	}
	// Nothing listens: "no", and the detail names the hairpin caveat.
	up.Close()
	pe.resolver.parentWild = []netip.Addr{netip.MustParseAddr(testPublicIP)}
	if _, c := check("example.com"); c.Reachable != "no" || !strings.Contains(c.Detail, "not proof") {
		t.Errorf("down: %+v", c)
	}
	// Only the box's own public names can be tried.
	if code, _ := check("mail.example.com"); code != http.StatusBadRequest {
		t.Errorf("not a public name: %d", code)
	}
	if code, _ := check("127.0.0.1"); code != http.StatusBadRequest {
		t.Errorf("an address: %d", code)
	}
	if rec := pe.do("POST", "/api/yard/network/public/check", pe.sharesTk, map[string]string{"host": "example.com"}); rec.Code != http.StatusForbidden {
		t.Errorf("a member: %d", rec.Code)
	}
}

func TestClassifyProbe(t *testing.T) {
	if r, bad := classifyProbe(nil); !r || bad {
		t.Error("nil")
	}
	if r, bad := classifyProbe(errors.New("remote error: tls: internal error")); !r || bad {
		t.Errorf("alert: %v %v", r, bad)
	}
	if r, _ := classifyProbe(&net.OpError{Op: "dial", Err: errors.New("connection refused")}); r {
		t.Error("refused counts as reached")
	}
	if r, bad := classifyProbe(&tls.CertificateVerificationError{Err: errors.New("x509: certificate signed by unknown authority")}); !r || !bad {
		t.Errorf("bad certificate: %v %v", r, bad)
	}
}

func TestPublicNameNeverReplacesAnExistingAddress(t *testing.T) {
	pe := newPublicEnv(t)
	pe.zone.mu.Lock()
	pe.zone.recs = append(pe.zone.recs,
		libdns.RR{Name: "taken", Type: "A", Data: "198.51.100.5"},
		libdns.RR{Name: "alias", Type: "CNAME", Data: "elsewhere.net."},
		libdns.RR{Name: "mine", Type: "A", Data: testPublicIP})
	pe.zone.mu.Unlock()

	res := pe.publicRoute(t, "taken.example.com")
	if got, _ := pe.aRecord("taken"); got != "198.51.100.5" {
		t.Errorf("foreign A overwritten: %q", got)
	}
	if st := res.Route.PublicStatus; st == nil || st.Name.State != "error" || !strings.Contains(st.Name.Detail, "already has an address") {
		t.Errorf("foreign A status %+v", st)
	}
	pe.publicRoute(t, "alias.example.com")
	if _, ok := pe.zone.find("alias", "A"); ok {
		t.Error("a name with a CNAME was given an A record")
	}
	pe.publicRoute(t, "mine.example.com")
	if st := pe.svc.loadPublicDNS()["mine.example.com"]; st.IP != testPublicIP {
		t.Errorf("matching A not adopted: %+v", pe.svc.loadPublicDNS())
	}
	pe.publicRoute(t, "free.example.com")
	if got, _ := pe.aRecord("free"); got != testPublicIP {
		t.Errorf("free name not written: %q", got)
	}
	if _, ok := pe.svc.loadPublicDNS()["taken.example.com"]; ok {
		t.Error("a foreign name was remembered as Yard's")
	}
}

func TestClaimNameRefusesTheApex(t *testing.T) {
	pe := newPublicEnv(t)
	if _, err := claimName(context.Background(), pe.zone, "example.com", "example.com", netip.MustParseAddr(testPublicIP)); err == nil {
		t.Error("the zone apex was claimable")
	}
	if _, err := claimName(context.Background(), noSetter{}, "example.com", "x.example.com", netip.MustParseAddr(testPublicIP)); !errors.Is(err, errManual) {
		t.Errorf("provider without a getter: %v", err)
	}
}

func TestFailedZoneLookupKeepsAStoredName(t *testing.T) {
	pe := newPublicEnv(t)
	pe.publicRoute(t, "blog.example.com")
	// A restart forgets the zone answers; the lookup then fails.
	pe.svc.forgetZones()
	pe.resolver.apexErr = errors.New("resolver down")
	before := pe.zone.deleted
	pe.svc.Maintain(context.Background(), "system", true)
	if pe.zone.deleted != before {
		t.Error("a record was deleted because the zone lookup failed")
	}
	if _, ok := pe.aRecord("blog"); !ok {
		t.Error("the A record is gone")
	}
	if got := pe.svc.dnsHosts(context.Background(), mustHomeConfig(t, pe.svc)); len(got) != 1 || got[0] != "blog.example.com" {
		t.Errorf("dnsHosts %v", got)
	}
}

func mustHomeConfig(t *testing.T, s *Service) homeConfig {
	t.Helper()
	cfg, ok, err := s.homeConfig()
	if err != nil || !ok {
		t.Fatalf("home config: %v %v", ok, err)
	}
	return cfg
}

// The lookup's default client never connects to a private or loopback address, whatever the URL's name resolved to.
func TestLookupRefusesNonPublicAddresses(t *testing.T) {
	pe := newPublicEnv(t)
	pe.svc.opts.HTTP = nil
	hits := 0
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		fmt.Fprint(w, "203.0.113.9")
	}))
	defer srv.Close()
	if _, err := pe.svc.lookupIP(context.Background(), srv.URL); err == nil || hits != 0 {
		t.Errorf("loopback lookup: err %v, hits %d", err, hits)
	}
	for _, a := range []string{"127.0.0.1", "10.1.2.3", "192.168.0.9", "169.254.1.1", "100.64.0.5", "0.0.0.0", "::1", "fd00::1", "fe80::1", "::ffff:10.0.0.1"} {
		if dialable(netip.MustParseAddr(a)) {
			t.Errorf("%s is dialable", a)
		}
	}
	if !dialable(netip.MustParseAddr("203.0.113.9")) || !dialable(netip.MustParseAddr("2606:4700::1111")) {
		t.Error("a public address is refused")
	}
}
