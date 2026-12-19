// @file homedomain_test.go
// @description Service and endpoint tests of the home domain against a temporary PocketBase app: a fake libdns provider, a fake resolver (SOA walk, rebinding), a fake Tailscale route and wildcard certificates written to the certificate directory.
package network

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"yard/internal/hostexec"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/libdns/libdns"

	"yard/internal/secrets"
)

// fakeZone is a libdns provider that keeps records in memory, for one zone.
type fakeZone struct {
	mu      sync.Mutex
	zone    string
	recs    []libdns.RR
	setErr  error
	deleted int
}

func (f *fakeZone) SetRecords(_ context.Context, zone string, recs []libdns.Record) ([]libdns.Record, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.setErr != nil {
		return nil, f.setErr
	}
	if zone != f.zone+"." {
		return nil, errors.New("unknown zone " + zone)
	}
	for _, r := range recs {
		rr := r.RR()
		kept := f.recs[:0]
		for _, o := range f.recs {
			if o.Name != rr.Name || o.Type != rr.Type {
				kept = append(kept, o)
			}
		}
		f.recs = append(kept, rr)
	}
	return recs, nil
}

func (f *fakeZone) DeleteRecords(_ context.Context, _ string, recs []libdns.Record) ([]libdns.Record, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range recs {
		rr := r.RR()
		kept := f.recs[:0]
		for _, o := range f.recs {
			if o.Name == rr.Name && o.Type == rr.Type {
				f.deleted++
				continue
			}
			kept = append(kept, o)
		}
		f.recs = kept
	}
	return recs, nil
}

func (f *fakeZone) GetRecords(_ context.Context, zone string) ([]libdns.Record, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if zone != f.zone+"." {
		return nil, errors.New("unknown zone " + zone)
	}
	out := make([]libdns.Record, 0, len(f.recs))
	for _, r := range f.recs {
		out = append(out, r)
	}
	return out, nil
}

func (f *fakeZone) ListZones(context.Context) ([]libdns.Zone, error) {
	return []libdns.Zone{{Name: "example.com."}, {Name: "another.org."}}, nil
}

func (f *fakeZone) find(name, typ string) (libdns.RR, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.recs {
		if r.Name == name && r.Type == typ {
			return r, true
		}
	}
	return libdns.RR{}, false
}

// noSetter hides SetRecords: a provider whose API cannot write records.
type noSetter struct{}

type fakeResolver struct {
	zones      map[string]bool
	queries    []string
	public     []netip.Addr
	router     []netip.Addr
	apexErr    error
	lookupHits int
	looked     []string
	// routerFor and publicFor give one name its own answer (a cached or a separate record); parentWild answers any
	// name outside the home domain, as a wildcard on the parent does.
	routerFor, publicFor map[string][]netip.Addr
	parentWild           []netip.Addr
}

func (r *fakeResolver) IsZoneApex(_ context.Context, name string) (bool, error) {
	r.queries = append(r.queries, name)
	return r.zones[name], r.apexErr
}

func (r *fakeResolver) LookupA(_ context.Context, name string, public bool) ([]netip.Addr, error) {
	r.lookupHits++
	r.looked = append(r.looked, name)
	if !strings.HasSuffix(name, ".home.example.com") {
		if public {
			return r.parentWild, nil
		}
		return nil, nil
	}
	if m := r.routerFor; !public && m != nil {
		if a, ok := m[name]; ok {
			return a, nil
		}
	}
	if m := r.publicFor; public && m != nil {
		if a, ok := m[name]; ok {
			return a, nil
		}
	}
	if public {
		return r.public, nil
	}
	return r.router, nil
}

type fakeRoutes struct {
	state     RouteState
	advertise []string
	withdrawn []string
	err       error
}

func (f *fakeRoutes) RouteState(context.Context, netip.Prefix) (RouteState, error) {
	return f.state, f.err
}

func (f *fakeRoutes) AdvertiseRoute(_ context.Context, _ string, c netip.Prefix) error {
	f.advertise = append(f.advertise, c.String())
	f.state.Advertised = true
	return nil
}

func (f *fakeRoutes) WithdrawRoute(_ context.Context, _ string, c netip.Prefix) error {
	f.withdrawn = append(f.withdrawn, c.String())
	return nil
}

type homeEnv struct {
	*harness
	zone     *fakeZone
	resolver *fakeResolver
	routes   *fakeRoutes
	certs    string
	ip       netip.Addr
	now      time.Time
}

func newHomeEnv(t *testing.T, extra ...func(*Options)) *homeEnv {
	t.Helper()
	e := &homeEnv{
		zone:     &fakeZone{zone: "example.com"},
		resolver: &fakeResolver{zones: map[string]bool{"example.com": true}},
		routes:   &fakeRoutes{state: RouteState{Running: true}},
		certs:    t.TempDir(),
		ip:       netip.MustParseAddr("192.168.1.5"),
		now:      time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC),
	}
	box, err := secrets.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	e.harness = newHarness(t, func(o *Options) {
		o.Secrets, o.Resolver, o.Routes, o.CertsDir = box, e.resolver, e.routes, e.certs
		o.LANIP = func() (netip.Addr, bool) { return e.ip, true }
		o.Now = func() time.Time { return e.now }
		o.Provider = func(DNSProvider, Credentials) (any, error) { return e.zone, nil }
		for _, f := range extra {
			f(o)
		}
	})
	// jelle set Yard up: the credentials endpoints are the owner's.
	admin, _ := e.srv.App.FindFirstRecordByData("users", "linuxName", "jelle")
	admin.Set("owner", true)
	if err := e.srv.App.Save(admin); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *homeEnv) save(t *testing.T, body HomeInputBody) *httptest.ResponseRecorder {
	t.Helper()
	return e.do("PUT", "/api/yard/network/home-domain", e.adminTok, body)
}

func goodBody() HomeInputBody {
	return HomeInputBody{Provider: "infomaniak", Domain: "home.example.com", Credentials: Credentials{"api_token": "secret-token"}}
}

func (e *homeEnv) status(t *testing.T) HomeStatus {
	t.Helper()
	rec := e.do("GET", "/api/yard/network/home-domain", e.adminTok, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status: %d %s", rec.Code, rec.Body)
	}
	var out struct {
		HomeDomain HomeStatus `json:"homeDomain"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out.HomeDomain
}

// writeWildcard puts a wildcard certificate where Caddy keeps it, under the staging or production issuer folder.
func (e *homeEnv) writeWildcard(t *testing.T, domain string, staging bool, notAfter time.Time) {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "*." + domain},
		Issuer: pkix.Name{CommonName: "R11"}, NotBefore: notAfter.Add(-90 * 24 * time.Hour), NotAfter: notAfter}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	issuerDir := "acme-v02.api.letsencrypt.org-directory"
	if staging {
		issuerDir = "acme-staging-v02.api.letsencrypt.org-directory"
	}
	dir := filepath.Join(e.certs, issuerDir, "wildcard_."+domain)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	if err := os.WriteFile(filepath.Join(dir, "wildcard_."+domain+".crt"), pemBytes, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestFindZoneWalksUp(t *testing.T) {
	r := &fakeResolver{zones: map[string]bool{"example.co.uk": true}}
	zone, err := FindZone(context.Background(), r, "a.home.example.co.uk")
	if err != nil || zone != "example.co.uk" {
		t.Fatalf("%q %v", zone, err)
	}
	if strings.Join(r.queries, ",") != "a.home.example.co.uk,home.example.co.uk,example.co.uk" {
		t.Errorf("walk %v", r.queries)
	}
	r = &fakeResolver{zones: map[string]bool{}}
	if _, err := FindZone(context.Background(), r, "home.example.com"); !errors.Is(err, ErrNoZone) {
		t.Errorf("no zone: %v", err)
	}
	if got := strings.Join(r.queries, ","); got != "home.example.com,example.com" {
		t.Errorf("walk stops at two labels: %s", got)
	}
}

func TestSaveWritesRecordAndConfig(t *testing.T) {
	e := newHomeEnv(t)
	if rec := e.do("POST", "/api/yard/routes", e.adminTok, e.immichRoute()); rec.Code != http.StatusCreated {
		t.Fatalf("route: %d %s", rec.Code, rec.Body)
	}
	rec := e.save(t, goodBody())
	if rec.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "secret-token") {
		t.Fatal("the save answer returned the credentials")
	}
	r, ok := e.zone.find("*.home", "A")
	if !ok || r.Data != "192.168.1.5" {
		t.Fatalf("wildcard record %+v %v", r, ok)
	}
	st := e.status(t)
	if !st.Configured || st.Domain != "home.example.com" || st.ProviderLabel != "Infomaniak" || !st.CredentialsSet || !st.HideHomeHttp || !st.HideCATrust {
		t.Errorf("status %+v", st)
	}
	if st.Record.State != "ok" || st.Record.Value != "192.168.1.5" || st.Record.Manual != nil {
		t.Errorf("record %+v", st.Record)
	}
	var hosts []string
	for _, a := range st.Apps {
		hosts = append(hosts, a.Host)
	}
	if strings.Join(hosts, ",") != "orchard.home.example.com,photos.home.example.com" {
		t.Errorf("names %v", hosts)
	}
	cfg := e.lastConfig(t)
	for _, want := range []string{`"*.home.example.com"`, `"photos.home.example.com"`, `"orchard.home.example.com"`, StagingACMEDirectory, `"api_token": "secret-token"`} {
		if !strings.Contains(cfg, want) {
			t.Errorf("config lacks %s", want)
		}
	}
	// The setting never comes back, and the stored copy is sealed.
	settings, _ := e.srv.App.FindFirstRecordByFilter("settings", "id != ''")
	if strings.Contains(settings.GetString("homeCreds"), "secret-token") || settings.GetString("homeCreds") == "" {
		t.Error("credentials are not sealed")
	}
	if g := e.do("GET", "/api/yard/network/status", e.adminTok, nil); !strings.Contains(g.Body.String(), `"hideHomeHttp":true`) || !strings.Contains(g.Body.String(), `"homeDomain":"home.example.com"`) {
		t.Errorf("network status lacks the flags: %s", g.Body)
	}
}

func TestSaveKeepsMaskedSecretAndRejectsBadInput(t *testing.T) {
	e := newHomeEnv(t)
	if rec := e.save(t, goodBody()); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	again := goodBody()
	again.Credentials = Credentials{"api_token": Mask}
	if rec := e.save(t, again); rec.Code != http.StatusOK {
		t.Fatalf("masked resave: %d %s", rec.Code, rec.Body)
	}
	cfg, ok, _ := e.svc.homeConfig()
	if !ok || cfg.Creds["api_token"] != "secret-token" {
		t.Errorf("stored token changed: %v", cfg.Creds)
	}
	for name, b := range map[string]HomeInputBody{
		"unknown provider": {Provider: "nope", Domain: "home.example.com"},
		"no token":         {Provider: "cloudflare", Domain: "home.example.com"},
		"local domain":     {Provider: "infomaniak", Domain: "box.local", Credentials: Credentials{"api_token": "x"}},
		"single word":      {Provider: "infomaniak", Domain: "home", Credentials: Credentials{"api_token": "x"}},
	} {
		if rec := e.save(t, b); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if rec := e.do("PUT", "/api/yard/network/home-domain", e.sharesTk, goodBody()); rec.Code != http.StatusForbidden {
		t.Errorf("a member saved the home domain: %d", rec.Code)
	}
	if rec := e.do("GET", "/api/yard/network/home-domain", e.sharesTk, nil); rec.Code != http.StatusForbidden {
		t.Errorf("a member read the status: %d", rec.Code)
	}
}

func TestRecordFollowsTheLANAddress(t *testing.T) {
	e := newHomeEnv(t)
	e.save(t, goodBody())
	e.ip = netip.MustParseAddr("192.168.1.9")
	e.svc.Maintain(context.Background(), "system", false)
	// Not due yet after a success? A success needs no retry timer: the changed address is written at once.
	if r, _ := e.zone.find("*.home", "A"); r.Data != "192.168.1.9" {
		t.Errorf("record not rewritten: %+v", r)
	}
	if rec, _ := e.svc.app.FindFirstRecordByFilter("settings", "id != ''"); rec.GetString("homeIP") != "192.168.1.9" {
		t.Error("the new address is not remembered")
	}
}

func TestManualRecordWhenTheAPIFails(t *testing.T) {
	e := newHomeEnv(t)
	e.zone.setErr = errors.New("403 forbidden")
	rec := e.save(t, goodBody())
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	st := e.status(t)
	if st.Record.State != "error" || st.Record.Manual == nil || st.Record.Manual.Name != "*.home.example.com" || st.Record.Manual.Type != "A" || st.Record.Manual.Value != "192.168.1.5" {
		t.Errorf("record %+v", st.Record)
	}
	if !strings.Contains(st.Record.Error, "403") {
		t.Errorf("error %q", st.Record.Error)
	}
}

func TestProviderWithoutSetRecordsIsManual(t *testing.T) {
	e := newHomeEnv(t)
	e.svc.opts.Provider = func(DNSProvider, Credentials) (any, error) { return noSetter{}, nil }
	e.save(t, goodBody())
	if st := e.status(t); st.Record.State != "manual" || st.Record.Manual == nil {
		t.Errorf("record %+v", st.Record)
	}
}

func TestDuckDNSWritesTheApex(t *testing.T) {
	e := newHomeEnv(t)
	e.zone.zone = "me.duckdns.org"
	e.resolver.zones = map[string]bool{}
	rec := e.save(t, HomeInputBody{Provider: "duckdns", Domain: "me.duckdns.org", Credentials: Credentials{"api_token": "t"}})
	if rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	if r, ok := e.zone.find("@", "A"); !ok || r.Data != "192.168.1.5" {
		t.Errorf("apex record %+v %v", r, ok)
	}
	if len(e.resolver.queries) != 0 {
		t.Errorf("DuckDNS needs no zone lookup: %v", e.resolver.queries)
	}
}

func TestTestActionWritesAndDeletes(t *testing.T) {
	e := newHomeEnv(t)
	rec := e.do("POST", "/api/yard/network/home-domain/test", e.adminTok, goodBody())
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var res HomeTestResult
	_ = json.Unmarshal(rec.Body.Bytes(), &res)
	if !res.OK || len(res.Steps) != 3 || res.Steps[0].Detail != "example.com" {
		t.Fatalf("%+v", res)
	}
	if _, left := e.zone.find("_yard-check.home", "TXT"); left || e.zone.deleted != 1 {
		t.Errorf("the check record was left (deleted=%d)", e.zone.deleted)
	}
	e.zone.setErr = errors.New("nope")
	rec = e.do("POST", "/api/yard/network/home-domain/test", e.adminTok, goodBody())
	_ = json.Unmarshal(rec.Body.Bytes(), &res)
	if res.OK || res.Steps[len(res.Steps)-1].Step != "write" || res.Steps[len(res.Steps)-1].Detail != "nope" {
		t.Errorf("failing test %+v", res)
	}
	e.resolver.zones = map[string]bool{}
	e.zone.setErr = nil
	rec = e.do("POST", "/api/yard/network/home-domain/test", e.adminTok, goodBody())
	_ = json.Unmarshal(rec.Body.Bytes(), &res)
	if res.OK || res.Steps[0].Step != "zone" {
		t.Errorf("no zone %+v", res)
	}
}

func TestDomainPicker(t *testing.T) {
	e := newHomeEnv(t)
	rec := e.do("POST", "/api/yard/network/home-domain/domains", e.adminTok, HomeInputBody{Provider: "cloudflare", Credentials: Credentials{"api_token": "t"}})
	var out HomeDomains
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if rec.Code != 200 || !out.Listed || strings.Join(out.Domains, ",") != "another.org,example.com" {
		t.Errorf("%d %+v", rec.Code, out)
	}
	e.svc.opts.Provider = func(DNSProvider, Credentials) (any, error) { return noSetter{}, nil }
	rec = e.do("POST", "/api/yard/network/home-domain/domains", e.adminTok, HomeInputBody{Provider: "hetzner", Credentials: Credentials{"auth_api_token": "t"}})
	out = HomeDomains{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out.Listed || len(out.Domains) != 0 {
		t.Errorf("a provider that cannot list: %+v", out)
	}
}

func TestInfomaniakDomainList(t *testing.T) {
	var auth string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		if r.URL.Path != "/2/domains/domains" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"result":"success","data":[{"id":1,"name":"Zed.example"},{"id":2,"name":"example.com"}]}`))
	}))
	defer api.Close()
	e := newHomeEnv(t)
	e.svc.opts.InfomaniakAPI = api.URL
	rec := e.do("POST", "/api/yard/network/home-domain/domains", e.adminTok, HomeInputBody{Provider: "infomaniak", Credentials: Credentials{"api_token": "tok"}})
	var out HomeDomains
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if !out.Listed || strings.Join(out.Domains, ",") != "example.com,zed.example" || auth != "Bearer tok" {
		t.Errorf("%+v auth=%q", out, auth)
	}
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) }))
	defer bad.Close()
	e.svc.opts.InfomaniakAPI = bad.URL
	rec = e.do("POST", "/api/yard/network/home-domain/domains", e.adminTok, HomeInputBody{Provider: "infomaniak", Credentials: Credentials{"api_token": "tok"}})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "domain:read") {
		t.Errorf("refused token: %d %s", rec.Code, rec.Body)
	}
}

func TestCertificateMovesFromStagingToProduction(t *testing.T) {
	e := newHomeEnv(t)
	e.save(t, goodBody())
	if st := e.status(t); st.Cert.State != "pending" || !st.Cert.Staging {
		t.Fatalf("before issuing: %+v", st.Cert)
	}
	e.writeWildcard(t, "home.example.com", true, e.now.Add(80*24*time.Hour))
	if st := e.status(t); st.Cert.State != "staging" || !st.Cert.Staging {
		t.Fatalf("staging cert: %+v", st.Cert)
	}
	e.svc.Maintain(context.Background(), "system", false)
	if cfg := e.lastConfig(t); strings.Contains(cfg, StagingACMEDirectory) || !strings.Contains(cfg, DefaultACMEDirectory) {
		t.Errorf("the wildcard is still asked from staging:\n%s", cfg)
	}
	e.writeWildcard(t, "home.example.com", false, e.now.Add(85*24*time.Hour))
	st := e.status(t)
	if st.Cert.State != "production" || st.Cert.ValidUntil != e.now.Add(85*24*time.Hour).Format(time.RFC3339) {
		t.Errorf("production cert: %+v", st.Cert)
	}
}

// The proxy keeps the staging certificate in memory across config loads, so the move to production restarts it once.
func TestProductionSwitchRestartsTheProxy(t *testing.T) {
	fake := hostexec.NewFake(hostexec.Options{Allow: dockerAllow()})
	proxy := NewProxy(fake, t.TempDir())
	fake.On(hostexec.Answer{}, "docker", "compose", "-p", "yard-proxy", "-f", proxy.ComposePath(), "up", "-d")
	fake.On(hostexec.Answer{}, "docker", "compose", "-p", "yard-proxy", "-f", proxy.ComposePath(), "restart")
	e := newHomeEnv(t, func(o *Options) { o.Proxy = proxy })
	e.save(t, goodBody())
	restarts := func() int {
		n := 0
		for _, c := range fake.Calls() {
			if len(c.Args) > 0 && c.Args[len(c.Args)-1] == "restart" {
				n++
			}
		}
		return n
	}
	if n := restarts(); n != 0 {
		t.Fatalf("restarted before a staging certificate existed: %d", n)
	}
	e.writeWildcard(t, "home.example.com", true, e.now.Add(80*24*time.Hour))
	e.svc.Maintain(context.Background(), "system", false)
	if n := restarts(); n != 1 {
		t.Fatalf("restarts after the move to production = %d, want 1", n)
	}
	e.now = e.now.Add(10 * time.Minute)
	e.svc.Maintain(context.Background(), "system", false)
	if n := restarts(); n != 1 {
		t.Errorf("restarted again on a later pass: %d", n)
	}
}

func TestCustomCAIsUsedWithoutStaging(t *testing.T) {
	e := newHomeEnv(t)
	if rec := e.do("PATCH", "/api/yard/network/acme", e.adminTok, map[string]string{"directory": "https://ca.example.org/dir"}); rec.Code != 200 {
		t.Fatal(rec.Body)
	}
	e.save(t, goodBody())
	cfg := e.lastConfig(t)
	if strings.Contains(cfg, StagingACMEDirectory) || !strings.Contains(cfg, "https://ca.example.org/dir") {
		t.Errorf("custom CA not used for the wildcard")
	}
}

func TestRebindingHint(t *testing.T) {
	e := newHomeEnv(t)
	e.resolver.public = []netip.Addr{e.ip}
	e.save(t, goodBody())
	st := e.status(t)
	if !st.Record.PublicResolves || st.Record.RouterResolves || !strings.Contains(st.Record.RebindingHint, "rebinding") {
		t.Errorf("record %+v", st.Record)
	}
	e.resolver.router = []netip.Addr{e.ip}
	e.now = e.now.Add(10 * time.Minute)
	e.svc.Maintain(context.Background(), "system", false)
	if st := e.status(t); !st.Record.RouterResolves || st.Record.RebindingHint != "" {
		t.Errorf("record %+v", st.Record)
	}
}

func TestStaleRouterAnswerIsNotRebinding(t *testing.T) {
	e := newHomeEnv(t)
	stale := netip.MustParseAddr("203.0.113.84")
	e.resolver.public = []netip.Addr{e.ip}
	e.resolver.router = []netip.Addr{e.ip}
	e.resolver.routerFor = map[string][]netip.Addr{"orchard.home.example.com": {stale}}
	e.resolver.parentWild = []netip.Addr{stale}
	e.save(t, goodBody())
	r := e.status(t).Record
	if !r.RouterResolves || r.RebindingHint != "" {
		t.Errorf("a stale name must not look like rebinding: %+v", r)
	}
	if len(r.NameProblems) != 1 || r.NameProblems[0] != (HomeNameProblem{Name: "orchard.home.example.com", RouterAnswer: "203.0.113.84", PublicAnswer: e.ip.String()}) {
		t.Fatalf("problems %+v", r.NameProblems)
	}
	if !strings.Contains(r.NameHint, "still resolves to 203.0.113.84") || !strings.Contains(r.NameHint, "wildcard on example.com") {
		t.Errorf("hint %q", r.NameHint)
	}
	if r.ParentWildcard != "example.com" || !strings.Contains(r.CacheNote, "example.com") {
		t.Errorf("parent note %+v", r)
	}
	// A wrong public answer is a record at the provider.
	e.resolver.publicFor = map[string][]netip.Addr{"orchard.home.example.com": {stale}}
	e.now = e.now.Add(10 * time.Minute)
	e.svc.Maintain(context.Background(), "system", false)
	if h := e.status(t).Record.NameHint; !strings.Contains(h, "record of its own at your DNS provider") {
		t.Errorf("hint %q", h)
	}
	// Once the cache clears, nothing is reported.
	e.resolver.routerFor, e.resolver.publicFor, e.resolver.parentWild = nil, nil, nil
	e.now = e.now.Add(10 * time.Minute)
	e.svc.Maintain(context.Background(), "system", false)
	if r := e.status(t).Record; len(r.NameProblems) != 0 || r.NameHint != "" || r.CacheNote != "" {
		t.Errorf("record %+v", r)
	}
}

func TestTailscaleRouteIsAdvertisedAndReported(t *testing.T) {
	e := newHomeEnv(t)
	e.save(t, goodBody())
	if len(e.routes.advertise) != 1 || e.routes.advertise[0] != "192.168.1.5/32" {
		t.Fatalf("advertised %v", e.routes.advertise)
	}
	ts := e.status(t).Tailscale
	if !ts.Running || !ts.Advertised || ts.Approved || ts.Route != "192.168.1.5/32" || ts.AdminURL != "https://login.tailscale.com/admin/machines" {
		t.Errorf("tailscale %+v", ts)
	}
	e.routes.state.Approved = true
	e.now = e.now.Add(5 * time.Minute)
	e.svc.Maintain(context.Background(), "system", false)
	if ts := e.status(t).Tailscale; !ts.Approved {
		t.Errorf("approval not seen: %+v", ts)
	}
	// Not running: nothing is advertised.
	e2 := newHomeEnv(t)
	e2.routes.state = RouteState{}
	e2.save(t, goodBody())
	if len(e2.routes.advertise) != 0 {
		t.Errorf("advertised while Tailscale is off: %v", e2.routes.advertise)
	}
}

func TestRouteRulesUnderTheHomeDomain(t *testing.T) {
	e := newHomeEnv(t)
	e.save(t, goodBody())
	route := func(host string, mod func(*RouteInput)) int {
		in := RouteInput{Host: host, App: "x", Target: e.immich + ":2283", Home: true}
		if mod != nil {
			mod(&in)
		}
		return e.do("POST", "/api/yard/routes", e.adminTok, in).Code
	}
	if c := route("photos.home.example.com", nil); c != http.StatusCreated {
		t.Errorf("a name under the domain: %d", c)
	}
	if c := route("deep.photos.home.example.com", nil); c != http.StatusBadRequest {
		t.Errorf("two labels deep: %d", c)
	}
	if c := route("orchard.home.example.com", nil); c != http.StatusBadRequest {
		t.Errorf("Yard's name: %d", c)
	}
	for name, mod := range map[string]func(*RouteInput){
		"public": func(in *RouteInput) {
			in.Public, in.Checklist = true, Checklist{AppLogin: true, AdminBlocked: true}
		},
		"plain http": func(in *RouteInput) { in.HomeHTTP = true },
	} {
		if c := route("other.home.example.com", mod); c != http.StatusBadRequest {
			t.Errorf("%s under the domain: %d", name, c)
		}
	}
	if _, err := e.svc.SetGate(context.Background(), "test", true, "signin.home.example.com"); !errors.Is(err, ErrInvalid) {
		t.Errorf("sign-in name under the domain: %v", err)
	}
	// The same name works for plain HTTP on a box without a domain.
	e2 := newHomeEnv(t)
	if rec := e2.do("POST", "/api/yard/routes", e2.adminTok, RouteInput{Host: "photos.local", App: "x", Target: e2.immich + ":2283", Home: true, HomeHTTP: true}); rec.Code != http.StatusCreated {
		t.Errorf("plain HTTP on .local: %d %s", rec.Code, rec.Body)
	}
	if st := e2.status(t); st.Configured || st.HideHomeHttp || st.HideCATrust {
		t.Errorf("a box without a domain hides things: %+v", st)
	}
}

func TestSavingRefusedWhilePublicRouteUnderDomain(t *testing.T) {
	e := newHomeEnv(t)
	rec := e.srv.App
	col, _ := rec.FindCollectionByNameOrId("routes")
	r := newRouteRecord(col, "photos.home.example.com")
	if err := rec.Save(r); err != nil {
		t.Fatal(err)
	}
	if got := e.save(t, goodBody()); got.Code != http.StatusBadRequest {
		t.Errorf("%d %s", got.Code, got.Body)
	}
}

func TestSecondAppAndSuiteAliases(t *testing.T) {
	sites := []Site{
		{Route: Route{Host: "notes.local", App: "notes", Home: true}, Dial: "a:80"},
		{Route: Route{Host: "drift.local", App: "drift", Home: true, Suite: true}, Dial: "b:8090"},
		{Route: Route{Host: "drift2.local", App: "drift", Home: true}, Dial: "c:1"},
		{Route: Route{Host: "x.local", Home: true}, Dial: "d:1"},
		{Route: Route{Host: "pub.example.net", App: "pub", Home: true, Public: true, HomeHTTP: true}, Dial: "e:1"},
	}
	var all []alias
	for _, s := range sites {
		all = append(all, alias{App: s.App, From: s.Host})
	}
	got := homeSites("home.example.com", "orchard.local", all, sites)
	byHost := map[string]Site{}
	for _, s := range got {
		byHost[s.Host] = s
	}
	if len(got) != 4 || byHost["notes.home.example.com"].Dial != "a:80" || byHost["drift.home.example.com"].Dial != "b:8090" {
		t.Fatalf("aliases %+v", got)
	}
	// Every name answers at home and on the tailnet, whatever the route's own switches say.
	for host, s := range byHost {
		if !s.Tailnet || !s.Home {
			t.Errorf("%s is not on the tailnet and at home: %+v", host, s.Route)
		}
	}
	if p := byHost["pub.home.example.com"]; p.Public || p.HomeHTTP {
		t.Errorf("public alias %+v", p)
	}
}

func TestRemoveClearsEverything(t *testing.T) {
	e := newHomeEnv(t)
	e.save(t, goodBody())
	if rec := e.do("DELETE", "/api/yard/network/home-domain", e.adminTok, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if _, left := e.zone.find("*.home", "A"); left {
		t.Error("the address record was left at the provider")
	}
	st := e.status(t)
	if st.Configured || st.HideHomeHttp {
		t.Errorf("%+v", st)
	}
	if cfg := e.lastConfig(t); strings.Contains(cfg, "home.example.com") {
		t.Error("the proxy still has the domain")
	}
	settings, _ := e.srv.App.FindFirstRecordByFilter("settings", "id != ''")
	if settings.GetString("homeCreds") != "" {
		t.Error("credentials kept")
	}
}

func TestProvidersEndpointListsFieldsWithoutSecrets(t *testing.T) {
	e := newHomeEnv(t)
	rec := e.do("GET", "/api/yard/network/home-domain/providers", e.adminTok, nil)
	var out struct {
		Providers []DNSProvider `json:"providers"`
	}
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil || len(out.Providers) != 12 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if out.Providers[0].ID != "infomaniak" || !out.Providers[0].Fields[0].Secret {
		t.Errorf("%+v", out.Providers[0])
	}
}

func newRouteRecord(col *core.Collection, host string) *core.Record {
	r := core.NewRecord(col)
	r.Set("host", host)
	r.Set("target", "x:1")
	r.Set("home", true)
	r.Set("public", true)
	return r
}

func TestRemoveReportsARecordDeleteThatCannotHappen(t *testing.T) {
	e := newHomeEnv(t)
	e.save(t, goodBody())
	e.resolver.zones = map[string]bool{}
	rec := e.do("DELETE", "/api/yard/network/home-domain", e.adminTok, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "warning") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if e.status(t).Configured {
		t.Error("the setting was kept")
	}
}

func TestCredentialEndpointsAreOwnerOnly(t *testing.T) {
	e := newHomeEnv(t)
	admin, _ := e.srv.App.FindFirstRecordByData("users", "linuxName", "jelle")
	admin.Set("owner", false)
	if err := e.srv.App.Save(admin); err != nil {
		t.Fatal(err)
	}
	for _, c := range [][2]string{{"PUT", ""}, {"DELETE", ""}, {"POST", "/domains"}, {"POST", "/test"}, {"POST", "/apply-apps"}} {
		if rec := e.do(c[0], "/api/yard/network/home-domain"+c[1], e.adminTok, goodBody()); rec.Code != http.StatusForbidden {
			t.Errorf("%s %s: %d", c[0], c[1], rec.Code)
		}
	}
	for _, p := range []string{"", "/providers"} {
		if rec := e.do("GET", "/api/yard/network/home-domain"+p, e.adminTok, nil); rec.Code != http.StatusOK {
			t.Errorf("GET %s: %d", p, rec.Code)
		}
	}
}

type fakeHomeApps struct {
	pending []HomeAppPending
	applied []string
}

func (f *fakeHomeApps) HomeAppsPending() []HomeAppPending { return f.pending }
func (f *fakeHomeApps) ApplyHomeApps(actor string) (string, error) {
	f.applied = append(f.applied, actor)
	return "job1", nil
}

func TestStatusListsAppsPendingAndApplyStartsTheJob(t *testing.T) {
	e := newHomeEnv(t)
	if got := e.status(t).AppsPending; got == nil || len(got) != 0 {
		t.Fatalf("without the suite: %v", got)
	}
	fake := &fakeHomeApps{pending: []HomeAppPending{{App: "drift", Name: "Drift"}}}
	e.svc.SetHomeApps(fake)
	// Also listed with no domain set: the apps may still hold the names of a removed one.
	if got := e.status(t).AppsPending; len(got) != 1 || got[0].App != "drift" {
		t.Fatalf("no domain: %v", got)
	}
	if rec := e.save(t, goodBody()); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	if got := e.status(t).AppsPending; len(got) != 1 || got[0].Name != "Drift" {
		t.Fatalf("pending: %v", got)
	}
	rec := e.do("POST", "/api/yard/network/home-domain/apply-apps", e.adminTok, nil)
	if rec.Code != http.StatusAccepted || !strings.Contains(rec.Body.String(), `"job":{"id":"job1"}`) || len(fake.applied) != 1 {
		t.Errorf("apply: %d %s %v", rec.Code, rec.Body, fake.applied)
	}
}

func TestChangedAddressWithdrawsTheOldRoute(t *testing.T) {
	e := newHomeEnv(t)
	e.save(t, goodBody())
	if len(e.routes.withdrawn) != 0 {
		t.Fatalf("withdrawn too early: %v", e.routes.withdrawn)
	}
	e.ip = netip.MustParseAddr("192.168.1.9")
	e.routes.state.Advertised = false
	e.now = e.now.Add(5 * time.Minute)
	e.svc.Maintain(context.Background(), "system", false)
	if len(e.routes.withdrawn) != 1 || e.routes.withdrawn[0] != "192.168.1.5/32" {
		t.Errorf("withdrawn %v", e.routes.withdrawn)
	}
	if n := len(e.routes.advertise); n != 2 || e.routes.advertise[1] != "192.168.1.9/32" {
		t.Errorf("advertised %v", e.routes.advertise)
	}
	if rec := e.do("DELETE", "/api/yard/network/home-domain", e.adminTok, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if n := len(e.routes.withdrawn); n != 2 || e.routes.withdrawn[1] != "192.168.1.9/32" {
		t.Errorf("removal withdrew %v", e.routes.withdrawn)
	}
}

func TestNoRealNameIsLookedUpBeforeTheProbeSucceeds(t *testing.T) {
	e := newHomeEnv(t)
	e.resolver.public = nil // the record is not live yet
	e.save(t, goodBody())
	e.now = e.now.Add(10 * time.Minute)
	e.svc.Maintain(context.Background(), "system", true)
	for _, n := range e.resolver.looked {
		if strings.HasSuffix(n, ".home.example.com") && !strings.HasPrefix(n, "yard-probe-") {
			t.Errorf("real name %s was looked up before the record was live", n)
		}
	}
}

// One prefix, two names: a rename moves the domain name, a label taken under the domain is refused, and Yard's own
// name under the domain follows its local name.
func TestRouteLabelGivesBothNames(t *testing.T) {
	e := newHomeEnv(t)
	e.save(t, goodBody())
	post := func(host string) int {
		return e.do("POST", "/api/yard/routes", e.adminTok, RouteInput{Host: host, App: "x", Target: e.immich + ":2283", Home: true}).Code
	}
	if c := post("taken.home.example.com"); c != http.StatusCreated {
		t.Fatalf("explicit route: %d", c)
	}
	if c := post("taken.local"); c != http.StatusBadRequest {
		t.Errorf("a label taken under the domain: %d", c)
	}
	if c := post("orchard.local"); c != http.StatusBadRequest {
		t.Errorf("Yard's label: %d", c)
	}
	if c := post("films.local"); c != http.StatusCreated {
		t.Fatalf("free label: %d", c)
	}
	has := func(host string) bool {
		for _, a := range e.status(t).Apps {
			if a.Host == host {
				return true
			}
		}
		return false
	}
	if !has("films.home.example.com") || !has("orchard.home.example.com") {
		t.Errorf("names %+v", e.status(t).Apps)
	}
	recs, _ := e.svc.app.FindRecordsByFilter("routes", "host = 'films.local'", "", 1, 0)
	in := RouteInput{Host: "cinema.local", App: "x", Target: e.immich + ":2283", Home: true}
	if rec := e.do("PATCH", "/api/yard/routes/"+recs[0].Id, e.adminTok, in); rec.Code != http.StatusOK {
		t.Fatalf("rename: %d %s", rec.Code, rec.Body)
	}
	if has("films.home.example.com") || !has("cinema.home.example.com") {
		t.Errorf("rename: %+v", e.status(t).Apps)
	}
	if !strings.Contains(e.lastConfig(t), `"cinema.home.example.com"`) {
		t.Error("the proxy config does not follow the rename")
	}
}

func TestRouteListCarriesTheDomainName(t *testing.T) {
	e := newHomeEnv(t)
	if rec := e.do("POST", "/api/yard/routes", e.adminTok, RouteInput{Host: "photos.local", App: "x", Target: e.immich + ":2283", Home: true}); rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	list := func() string { return e.do("GET", "/api/yard/routes", e.adminTok, nil).Body.String() }
	if body := list(); strings.Contains(body, "domainHost") {
		t.Errorf("unset: %s", body)
	}
	if rec := e.save(t, goodBody()); rec.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	if body := list(); !strings.Contains(body, `"domainHost":"photos.home.example.com"`) || !strings.Contains(body, `"host":"photos.local"`) {
		t.Errorf("set: %s", body)
	}
}

// A route with Yard's sign-in opened by its home-domain name (owner's bug, 2026-12-03: "That address does not use Yard
// sign-in." on drift-office.dev.verbeek.example): the grant and verify find the route behind the unstored name.
func TestForwardAuthOnTheHomeDomainName(t *testing.T) {
	e := newHomeEnv(t)
	if rec := e.do("POST", "/api/yard/routes", e.adminTok, RouteInput{Host: "wiki.local", App: "wiki", Target: "host:8000", Home: true, ForwardAuth: true}); rec.Code != http.StatusCreated {
		t.Fatalf("route: %d %s", rec.Code, rec.Body)
	}
	if rec := e.save(t, goodBody()); rec.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	if !e.svc.forwardAuthRoute("wiki.home.example.com") {
		t.Fatal("the domain name is not known as a route with Yard sign-in")
	}
	for _, none := range []string{"nothing.home.example.com", "wiki.elsewhere.example.com", "orchard.home.example.com"} {
		if e.svc.routeFor(none) != nil {
			t.Errorf("%s finds a route", none)
		}
	}
	g := e.do("POST", "/api/yard/auth/forward/grant", e.adminTok, grantRequest{RD: withState("https://wiki.home.example.com/inbox")})
	if g.Code != http.StatusOK {
		t.Fatalf("grant: %d %s", g.Code, g.Body)
	}
	var gr grantResponse
	json.Unmarshal(g.Body.Bytes(), &gr)
	if !strings.HasPrefix(gr.URL, "https://wiki.home.example.com"+CallbackPath+"?code=") {
		t.Fatalf("grant url %q", gr.URL)
	}

	// The sign-in page is on Yard's name in the visitor's family: the domain name for a domain visitor, .local otherwise.
	for host, want := range map[string]string{"wiki.home.example.com": "https://orchard.home.example.com/forward-auth?rd=", "wiki.local": "https://orchard.local/forward-auth?rd="} {
		rec := e.forward("GET", VerifyPath, asBrowser(host, "/inbox"))
		if loc := rec.Header().Get("Location"); rec.Code != http.StatusFound || !strings.HasPrefix(loc, want) {
			t.Errorf("%s: %d %q, want %s…", host, rec.Code, loc, want)
		}
	}
}

// A route whose container is down keeps its <prefix>.<domain> name: the proxy and sign-in agree on who owns it.
func TestAliasNameStaysWithARouteThatDidNotDial(t *testing.T) {
	all := []alias{{App: "blog", From: "a.example.net"}, {App: "blog", From: "b.example.net"}}
	// Only b dialed.
	sites := []Site{{Route: Route{Host: "b.example.net", App: "blog"}, Dial: "b:80"}}
	if got := homeSites("home.example.com", "orchard.local", all, sites); len(got) != 0 {
		t.Errorf("the name went to the second route: %+v", got)
	}
	both := append(sites, Site{Route: Route{Host: "a.example.net", App: "blog"}, Dial: "a:80"})
	got := homeSites("home.example.com", "orchard.local", all, both)
	if len(got) != 1 || got[0].Dial != "a:80" || got[0].Host != "blog.home.example.com" {
		t.Errorf("with both up %+v", got)
	}

	e := newHomeEnv(t)
	e.save(t, goodBody())
	for _, h := range []string{"a.example.net", "b.example.net"} {
		in := RouteInput{Host: h, App: "blog", Target: "host:8000", Home: true}
		if rec := e.do("POST", "/api/yard/routes", e.adminTok, in); rec.Code != http.StatusCreated {
			t.Fatalf("create %s: %d %s", h, rec.Code, rec.Body)
		}
	}
	if from := e.svc.HomeAliases()["blog.home.example.com"]; from != "a.example.net" {
		t.Errorf("sign-in assigns blog.home.example.com to %q", from)
	}
	if rec := e.svc.homeRouteFor("blog.home.example.com"); rec == nil || rec.GetString("host") != "a.example.net" {
		t.Errorf("homeRouteFor %v", rec)
	}
}
