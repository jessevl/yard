// @file service_test.go
// @description Service and endpoint tests against a temporary PocketBase app, the fake Docker engine and a fake proxy: route rules, config pushes, name checks, access control, forward auth and the CA download.
package network

import (
	"bytes"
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
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"

	"yard/internal/auth"
	"yard/internal/fakehost"
	"yard/internal/hostexec"
	"yard/internal/testutil"
)

// fakeNames is a Names that remembers what was published and who "answers" which name.
type fakeNames struct {
	mu        sync.Mutex
	answered  map[string]string
	published []string
	checkErr  error
	ensured   []string // actors that asked for EnsureReady
	publishes int      // how many times Publish was called
}

func (f *fakeNames) EnsureReady(_ context.Context, actor string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ensured = append(f.ensured, actor)
	return nil
}

func (f *fakeNames) Check(_ context.Context, host string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.answered[host], f.checkErr
}

func (f *fakeNames) Publish(_ context.Context, _ string, hosts []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.published = append([]string(nil), hosts...)
	f.publishes++
	return nil
}

func (f *fakeNames) Published() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.published...)
}

// fakeVerifier accepts the tokens in its map.
type fakeVerifier map[string]string

func (v fakeVerifier) VerifyToken(token string) (string, bool) { n, ok := v[token]; return n, ok }

type harness struct {
	srv      *testutil.Server
	svc      *Service
	admin    *FakeAdmin
	names    *fakeNames
	verifier fakeVerifier
	adminTok string
	sharesTk string
	immich   string // an immich container's name
	immichIP string
	caFile   string
}

// newHarness builds the service; extra edits the options (e.g. a proxy manager) before New.
func newHarness(t *testing.T, extra ...func(*Options)) *harness {
	t.Helper()
	h := &harness{admin: NewFakeAdmin(), names: &fakeNames{answered: map[string]string{}}, verifier: fakeVerifier{}}
	box := fakehost.New(time.Now, hostexec.Options{})
	cs, err := box.Docker.Containers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cs {
		if strings.Contains(c.Name(), "immich-server") {
			h.immich = c.Name()
			for _, ep := range c.NetworkSettings.Networks {
				h.immichIP = ep.IPAddress
			}
		}
	}
	if h.immich == "" || h.immichIP == "" {
		t.Fatal("the example box has no immich-server container with an address")
	}
	h.caFile = t.TempDir() + "/root.crt"
	h.srv = testutil.NewServer(t, func(app *tests.TestApp) {
		opts := Options{
			Admin: h.admin, Docker: box.Docker, Names: h.names, YardUpstream: "127.0.0.1:7080",
			HostName: func(context.Context) (string, error) { return "Orchard", nil },
			Verifier: h.verifier, CARoot: h.caFile,
		}
		for _, e := range extra {
			e(&opts)
		}
		h.svc = New(app, opts)
		app.OnServe().BindFunc(func(se *core.ServeEvent) error {
			se.Router.BindFunc(RefusePublic)
			h.svc.Routes(se.Router)
			return se.Next()
		})
	})
	h.adminTok = newUser(t, h.srv.App, "jelle", auth.RoleAdmin)
	h.sharesTk = newUser(t, h.srv.App, "sam", auth.RoleMember)
	h.verifier[h.adminTok] = "jelle"
	return h
}

func newUser(t *testing.T, app core.App, name, role string) string {
	t.Helper()
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	u := core.NewRecord(users)
	u.Set("linuxName", name)
	u.Set("role", role)
	u.SetPassword("a long password for " + name)
	if err := app.Save(u); err != nil {
		t.Fatal(err)
	}
	token, err := u.NewAuthToken()
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func (h *harness) do(method, path, token string, body any) *httptest.ResponseRecorder {
	var rd *bytes.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		rd = bytes.NewReader(raw)
	} else {
		rd = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, rd)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", token)
	}
	return h.srv.Do(req)
}

func (h *harness) lastConfig(t *testing.T) string {
	t.Helper()
	loads := h.admin.Loads()
	if len(loads) == 0 {
		t.Fatal("nothing was pushed to the proxy")
	}
	return string(loads[len(loads)-1])
}

func (h *harness) immichRoute() RouteInput {
	return RouteInput{Host: "photos.local", App: "immich", Target: h.immich + ":2283", Home: true}
}

func TestCreateRoutePushesConfigAndPublishesName(t *testing.T) {
	h := newHarness(t)
	rec := h.do("POST", "/api/yard/routes", h.adminTok, h.immichRoute())
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	var res RouteResult
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || res.Route.ID == "" || res.Warning != "" || res.Route.Problem != "" {
		t.Fatalf("result %+v %v", res, err)
	}
	cfg := h.lastConfig(t)
	if !strings.Contains(cfg, `"dial": "`+h.immichIP+`:2283"`) || !strings.Contains(cfg, `"photos.local"`) || !strings.Contains(cfg, `"orchard.local"`) {
		t.Errorf("config lacks the route:\n%s", cfg)
	}
	if got := h.names.Published(); len(got) != 1 || got[0] != "photos.local" {
		t.Errorf("published %v", got)
	}
	// The change is in the audit log.
	recs, err := h.srv.App.FindRecordsByFilter("audit", "action = 'route.create'", "", 0, 0)
	if err != nil || len(recs) != 1 || recs[0].GetString("target") != "photos.local" {
		t.Errorf("audit %v %v", recs, err)
	}
}

// A route whose app is on AdminPathApps gets the dashboard rule in the pushed config; any other route does not.
func TestSuiteRoutesGetTheDashboardRule(t *testing.T) {
	h := newHarness(t, func(o *Options) { o.AdminPathApps = []string{"harbour"} })
	for _, app := range []string{"harbour", "immich"} {
		in := RouteInput{Host: app + ".local", App: app, Target: h.immich + ":2283", Home: true}
		if rec := h.do("POST", "/api/yard/routes", h.adminTok, in); rec.Code != http.StatusCreated {
			t.Fatalf("create %s: %d %s", app, rec.Code, rec.Body)
		}
	}
	var cfg struct {
		Apps struct {
			HTTP struct {
				Servers map[string]struct {
					Routes []json.RawMessage `json:"routes"`
				} `json:"servers"`
			} `json:"http"`
		} `json:"apps"`
	}
	if err := json.Unmarshal([]byte(h.lastConfig(t)), &cfg); err != nil {
		t.Fatal(err)
	}
	for _, r := range cfg.Apps.HTTP.Servers["yard"].Routes {
		text := string(r)
		switch {
		case strings.Contains(text, `"harbour.local"`) && !strings.Contains(text, `"/_/*"`):
			t.Error("harbour has no dashboard rule")
		case strings.Contains(text, `"immich.local"`) && strings.Contains(text, `"/_/*"`):
			t.Error("immich has a dashboard rule")
		}
	}
}

func TestRouteRules(t *testing.T) {
	h := newHarness(t)
	cases := map[string]RouteInput{
		"bad host":              {Host: "Photos_", Target: "a:80", Home: true},
		"yard's own name":       {Host: "orchard.local", Target: "a:80", Home: true},
		"two-label local":       {Host: "a.b.local", Target: "a:80", Home: true},
		"tailnet name":          {Host: "x.tail1.ts.net", Target: "a:80", Home: true},
		"bad target":            {Host: "a.local", Target: "a", Home: true},
		"port out of range":     {Host: "a.local", Target: "a:70000", Home: true},
		"route to yard":         {Host: "a.local", Target: "yard:7080", Home: true},
		"route to yard-proxy":   {Host: "a.local", Target: "yard-proxy:2019", Home: true},
		"no way in":             {Host: "a.local", Target: "a:80"},
		"public local name":     {Host: "a.local", Target: "a:80", Public: true, Checklist: Checklist{AppLogin: true, AdminBlocked: true}},
		"public no checklist":   {Host: "vault.example.net", Target: "a:80", Public: true},
		"public no admin block": {Host: "vault.example.net", Target: "a:80", Public: true, Checklist: Checklist{AppLogin: true}},
		"public no login":       {Host: "vault.example.net", Target: "a:80", Public: true, Checklist: Checklist{AdminBlocked: true}},
	}
	for name, in := range cases {
		if rec := h.do("POST", "/api/yard/routes", h.adminTok, in); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if n, _ := h.srv.App.CountRecords("routes"); n != 0 {
		t.Errorf("%d routes saved from invalid input", n)
	}
	if len(h.admin.Loads()) != 0 {
		t.Error("invalid input reached the proxy")
	}
}

func TestPlainHTTPRouteRules(t *testing.T) {
	h := newHarness(t)
	for name, mod := range map[string]func(*RouteInput){
		"not at home":       func(r *RouteInput) { r.Home, r.Tailnet = false, true },
		"not a .local name": func(r *RouteInput) { r.Host = "photos.example.net" },
		"sign-in in front":  func(r *RouteInput) { r.ForwardAuth = true },
	} {
		in := h.immichRoute()
		in.HomeHTTP = true
		mod(&in)
		if rec := h.do("POST", "/api/yard/routes", h.adminTok, in); rec.Code != http.StatusUnprocessableEntity && rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	in := h.immichRoute()
	in.HomeHTTP = true
	rec := h.do("POST", "/api/yard/routes", h.adminTok, in)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	var res RouteResult
	json.Unmarshal(rec.Body.Bytes(), &res)
	if !res.Route.HomeHTTP {
		t.Error("homeHttp was not stored")
	}
	var cfg struct {
		Apps struct {
			HTTP struct {
				Servers map[string]json.RawMessage `json:"servers"`
			} `json:"http"`
		} `json:"apps"`
	}
	if err := json.Unmarshal([]byte(h.lastConfig(t)), &cfg); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(cfg.Apps.HTTP.Servers["yard-http"]), `"photos.local"`) {
		t.Error("the route is not on port 80 too")
	}
}

func TestPublicRouteNeedsTheChecklistOrForwardAuth(t *testing.T) {
	h := newHarness(t)
	ok := RouteInput{Host: "vault.example.net", App: "vaultwarden", Target: "host:8222", Public: true, Checklist: Checklist{AppLogin: true, AdminBlocked: true}}
	if rec := h.do("POST", "/api/yard/routes", h.adminTok, ok); rec.Code != http.StatusCreated {
		t.Fatalf("public with checklist: %d %s", rec.Code, rec.Body)
	}
	cfg := h.lastConfig(t)
	if !strings.Contains(cfg, `"module": "acme"`) || !strings.Contains(cfg, DefaultACMEDirectory) {
		t.Errorf("no ACME issuer for the custom domain:\n%s", cfg)
	}
	// Yard's sign-in can stand in for the app's own login on a public route that is not a suite app's only through the
	// gate: its sign-in page is then on the public sign-in name.
	fa := RouteInput{Host: "docs.example.net", Target: "host:8000", Public: true, ForwardAuth: true, Checklist: Checklist{AdminBlocked: true}}
	rec := h.do("POST", "/api/yard/routes", h.adminTok, fa)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "Turn on Sign in from the internet first, or let the app's own login guard it.") {
		t.Fatalf("public with forward auth (gate off): %d %s", rec.Code, rec.Body)
	}
	if _, err := h.svc.SetGate(context.Background(), "test", true, "signin.example.net"); err != nil {
		t.Fatal(err)
	}
	rec = h.do("POST", "/api/yard/routes", h.adminTok, fa)
	if rec.Code != http.StatusCreated {
		t.Fatalf("public with forward auth (gate on): %d %s", rec.Code, rec.Body)
	}
	var res RouteResult
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	// An update while the gate is off is refused the same way.
	if _, err := h.svc.SetGate(context.Background(), "test", false, ""); err != nil {
		t.Fatal(err)
	}
	upd := fa
	upd.Target = "host:8001"
	if rec := h.do("PATCH", "/api/yard/routes/"+res.Route.ID, h.adminTok, upd); rec.Code != http.StatusBadRequest {
		t.Fatalf("update with the gate off: %d %s", rec.Code, rec.Body)
	}
	// The person can still take Yard's sign-in off and rely on the app's own login.
	upd.ForwardAuth, upd.Checklist.AppLogin = false, true
	if rec := h.do("PATCH", "/api/yard/routes/"+res.Route.ID, h.adminTok, upd); rec.Code != http.StatusOK {
		t.Fatalf("update to the app's own login: %d %s", rec.Code, rec.Body)
	}
}

func TestNewRoutesDefaultToYardSignIn(t *testing.T) {
	h := newHarness(t)
	post := func(body string) RouteInput {
		req := httptest.NewRequest("POST", "/api/yard/routes", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", h.adminTok)
		rec := h.srv.Do(req)
		if rec.Code != http.StatusCreated {
			t.Fatalf("%s: %d %s", body, rec.Code, rec.Body)
		}
		var res RouteResult
		json.Unmarshal(rec.Body.Bytes(), &res)
		return res.Route.RouteInput
	}
	if r := post(`{"host":"a.local","target":"host:1","home":true}`); !r.ForwardAuth {
		t.Error("a new route without forwardAuth has no sign-in")
	}
	if r := post(`{"host":"b.local","target":"host:1","home":true,"forwardAuth":false}`); r.ForwardAuth {
		t.Error("an explicit false was overridden")
	}
	if r := post(`{"host":"c.local","target":"host:1","home":true,"homeHttp":true}`); r.ForwardAuth {
		t.Error("the default broke plain HTTP")
	}
	if r := post(`{"host":"d.example.net","target":"host:1","public":true,"checklist":{"appLogin":true,"adminBlocked":true}}`); r.ForwardAuth {
		t.Error("the default made a public route unsignable")
	}
}

func TestSwitchingPublicOffAndOnUsesTheSameRules(t *testing.T) {
	h := newHarness(t)
	in := RouteInput{Host: "vault.example.net", Target: "host:8222", Home: true}
	var res RouteResult
	json.Unmarshal(h.do("POST", "/api/yard/routes", h.adminTok, in).Body.Bytes(), &res)
	in.Public = true
	if rec := h.do("PATCH", "/api/yard/routes/"+res.Route.ID, h.adminTok, in); rec.Code != http.StatusBadRequest {
		t.Fatalf("going public without the checklist: %d", rec.Code)
	}
	in.Checklist = Checklist{AppLogin: true, AdminBlocked: true}
	if rec := h.do("PATCH", "/api/yard/routes/"+res.Route.ID, h.adminTok, in); rec.Code != http.StatusOK {
		t.Fatalf("going public: %d %s", rec.Code, rec.Body)
	}
	if rec := h.do("PATCH", "/api/yard/routes/nope", h.adminTok, in); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown route: %d", rec.Code)
	}
}

func TestDuplicateAndTakenNames(t *testing.T) {
	h := newHarness(t)
	if rec := h.do("POST", "/api/yard/routes", h.adminTok, h.immichRoute()); rec.Code != http.StatusCreated {
		t.Fatal(rec.Body)
	}
	if rec := h.do("POST", "/api/yard/routes", h.adminTok, h.immichRoute()); rec.Code != http.StatusConflict {
		t.Errorf("duplicate: %d", rec.Code)
	}
	// Something else on the network already answers tv.local: refused with the reason, nothing saved or pushed.
	h.names.answered["tv.local"] = "192.168.1.50"
	before := len(h.admin.Loads())
	rec := h.do("POST", "/api/yard/routes", h.adminTok, RouteInput{Host: "tv.local", Target: "host:8096", Home: true})
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "192.168.1.50") {
		t.Errorf("taken name: %d %s", rec.Code, rec.Body)
	}
	if _, err := h.srv.App.FindFirstRecordByData("routes", "host", "tv.local"); err == nil {
		t.Error("route saved for a taken name")
	}
	if len(h.admin.Loads()) != before {
		t.Error("a refused route reached the proxy")
	}
	// A failing lookup refuses too: never claim a name unchecked.
	h.names.checkErr = errors.New("avahi not running")
	if rec := h.do("POST", "/api/yard/routes", h.adminTok, RouteInput{Host: "ha.local", Target: "host:8123", Home: true}); rec.Code == http.StatusCreated {
		t.Errorf("created with an unchecked name: %d", rec.Code)
	}
}

func TestProxyDownKeepsTheRouteAndSaysSo(t *testing.T) {
	h := newHarness(t)
	h.admin.SetDown(true)
	rec := h.do("POST", "/api/yard/routes", h.adminTok, h.immichRoute())
	var res RouteResult
	json.Unmarshal(rec.Body.Bytes(), &res)
	if rec.Code != http.StatusCreated || res.Route.ID == "" || res.Warning == "" {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	h.admin.SetDown(false)
	if rec := h.do("POST", "/api/yard/network/apply", h.adminTok, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("apply: %d %s", rec.Code, rec.Body)
	}
	if !strings.Contains(h.lastConfig(t), "photos.local") {
		t.Error("the saved route never reached the proxy")
	}
}

// "Set up local name" starts the names setup even with no routes; the reconcile loop never does.
func TestApplySetsUpNamesWithoutRoutes(t *testing.T) {
	h := newHarness(t)
	if err := h.svc.Reconcile(context.Background(), "system"); err != nil {
		t.Fatal(err)
	}
	if len(h.names.ensured) != 0 {
		t.Fatalf("the reconcile loop set names up: %v", h.names.ensured)
	}
	if rec := h.do("POST", "/api/yard/network/apply", h.adminTok, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("apply: %d %s", rec.Code, rec.Body)
	}
	if len(h.names.ensured) != 1 || !strings.HasPrefix(h.names.ensured[0], "user:") {
		t.Errorf("ensured = %v, want one call by the signed-in admin", h.names.ensured)
	}
}

func TestUnresolvableTargetIsReportedNotFatal(t *testing.T) {
	h := newHarness(t)
	h.do("POST", "/api/yard/routes", h.adminTok, h.immichRoute())
	rec := h.do("POST", "/api/yard/routes", h.adminTok, RouteInput{Host: "ghost.local", Target: "no-such-container:80", Home: true})
	var res RouteResult
	json.Unmarshal(rec.Body.Bytes(), &res)
	if rec.Code != http.StatusCreated || res.Route.Problem == "" {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	cfg := h.lastConfig(t)
	if strings.Contains(cfg, "ghost.local") || !strings.Contains(cfg, "photos.local") {
		t.Errorf("config should serve photos only:\n%s", cfg)
	}
	// Its name stays published: the app may only be restarting.
	if got := strings.Join(h.names.Published(), ","); !strings.Contains(got, "ghost.local") {
		t.Errorf("published %s", got)
	}
}

func TestEnsureAppRoute(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	spec := AppRouteSpec{App: "immich", Container: h.immich, Port: 2283}
	v, err := h.svc.EnsureAppRoute(ctx, "job:deploy", spec)
	if err != nil || v.Host != "immich.local" || v.Target != h.immich+":2283" || !v.Home || v.Public || v.Tailnet {
		t.Fatalf("%+v %v", v, err)
	}
	again, err := h.svc.EnsureAppRoute(ctx, "job:deploy", spec)
	if err != nil || again.ID != v.ID {
		t.Fatalf("second call made a new route: %+v %v", again, err)
	}
	// A name something else answers gives way to one with this server's name in it.
	h.names.answered["wiki.local"] = "192.168.1.9"
	if v, err := h.svc.EnsureAppRoute(ctx, "job:deploy", AppRouteSpec{App: "wiki", Container: h.immich, Port: 80}); err != nil || v.Host != "wiki-orchard.local" {
		t.Errorf("%+v %v", v, err)
	}
	if err := h.svc.RemoveAppRoutes(ctx, "user:x", "wiki"); err != nil {
		t.Fatal(err)
	}
	// Both names taken: ErrConflict and no route, so the deploy can go on.
	h.names.answered["paperless.local"], h.names.answered["paperless-orchard.local"] = "192.168.1.9", "192.168.1.9"
	if _, err := h.svc.EnsureAppRoute(ctx, "job:deploy", AppRouteSpec{App: "paperless", Container: "x", Port: 80}); !errors.Is(err, ErrConflict) {
		t.Errorf("err = %v", err)
	}
	if err := h.svc.RemoveAppRoutes(ctx, "user:x", "immich"); err != nil {
		t.Fatal(err)
	}
	if n, _ := h.srv.App.CountRecords("routes"); n != 0 {
		t.Errorf("%d routes left", n)
	}
	if got := h.names.Published(); len(got) != 0 {
		t.Errorf("published %v", got)
	}
}

// A container on the host network (Home Assistant on the example box) has no address of its own:
// the proxy, also on the host network, dials it on 127.0.0.1 at the route's port.
func TestHostNetworkAppIsDialedOnLoopback(t *testing.T) {
	h := newHarness(t)
	v, err := h.svc.EnsureAppRoute(context.Background(), "job:deploy", AppRouteSpec{App: "homeassistant", Container: "homeassistant-homeassistant-1", Port: 8123})
	if err != nil || v.Target != "homeassistant-homeassistant-1:8123" {
		t.Fatalf("%+v %v", v, err)
	}
	if cfg := h.lastConfig(t); !strings.Contains(cfg, `"127.0.0.1:8123"`) {
		t.Errorf("the proxy does not dial 127.0.0.1:8123:\n%s", cfg)
	}
}

func TestEveryEndpointNeedsAnAdmin(t *testing.T) {
	h := newHarness(t)
	for _, ep := range []struct{ method, path string }{
		{"GET", "/api/yard/routes"}, {"POST", "/api/yard/routes"}, {"PATCH", "/api/yard/routes/x"}, {"DELETE", "/api/yard/routes/x"},
		{"GET", "/api/yard/network/status"}, {"POST", "/api/yard/network/apply"}, {"PATCH", "/api/yard/network/acme"},
		{"GET", "/api/yard/network/public"}, {"GET", "/api/yard/network/certificates"}, {"GET", "/api/yard/network/ca"}, // root.crt is open to home peers by design (own test below)
		{"GET", "/api/yard/network/gate"}, {"PUT", "/api/yard/network/gate"},
	} {
		if rec := h.do(ep.method, ep.path, "", map[string]string{}); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without a token: %d", ep.method, ep.path, rec.Code)
		}
		if rec := h.do(ep.method, ep.path, h.sharesTk, map[string]string{}); rec.Code != http.StatusForbidden {
			t.Errorf("%s %s as shares: %d", ep.method, ep.path, rec.Code)
		}
	}
}

func TestACMESettingIsUsedAndValidated(t *testing.T) {
	h := newHarness(t)
	for _, bad := range []acmeBody{{Directory: "http://ca.example/dir"}, {Directory: "not a url"}, {Email: "nobody"}} {
		if rec := h.do("PATCH", "/api/yard/network/acme", h.adminTok, bad); rec.Code != http.StatusBadRequest {
			t.Errorf("%+v: %d", bad, rec.Code)
		}
	}
	h.do("POST", "/api/yard/routes", h.adminTok, RouteInput{Host: "vault.example.net", Target: "host:8222", Public: true, Checklist: Checklist{AppLogin: true, AdminBlocked: true}})
	rec := h.do("PATCH", "/api/yard/network/acme", h.adminTok, acmeBody{Directory: "https://acme.example.eu/directory", Email: "me@example.eu"})
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	cfg := h.lastConfig(t)
	if !strings.Contains(cfg, "https://acme.example.eu/directory") || !strings.Contains(cfg, "me@example.eu") || strings.Contains(cfg, "letsencrypt") {
		t.Errorf("config does not use the setting:\n%s", cfg)
	}
	var st Status
	json.Unmarshal(h.do("GET", "/api/yard/network/status", h.adminTok, nil).Body.Bytes(), &st)
	if st.ACME.Default || st.ACME.Directory != "https://acme.example.eu/directory" || !st.ProxyRunning || st.YardHost != "orchard.local" {
		t.Errorf("status %+v", st)
	}
	// Empty restores the default.
	h.do("PATCH", "/api/yard/network/acme", h.adminTok, acmeBody{})
	if !h.svc.ACME().Default {
		t.Error("default not restored")
	}
}

func TestPublicHelp(t *testing.T) {
	h := newHarness(t)
	var help PublicHelp
	rec := h.do("GET", "/api/yard/network/public", h.adminTok, nil)
	if err := json.Unmarshal(rec.Body.Bytes(), &help); err != nil || len(help.Ports) != 2 || help.Ports[0] != 80 || help.Ports[1] != 443 || len(help.Steps) == 0 {
		t.Fatalf("%s %v", rec.Body, err)
	}
}

func selfSignedCA(t *testing.T) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Yard local CA"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(10 * 365 * 24 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

func TestLocalCADownload(t *testing.T) {
	h := newHarness(t)
	// Before the CA exists: a clear 503, not a crash.
	if rec := h.do("GET", "/api/yard/network/ca", h.adminTok, nil); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("no CA yet: %d", rec.Code)
	}
	root := selfSignedCA(t)
	h.admin.Root = root // served by the admin API when the file is missing
	rec := h.do("GET", "/api/yard/network/ca", h.adminTok, nil)
	var out struct {
		Certificate CAInfo
		Platforms   []TrustPlatform
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if out.Certificate.Subject != "Yard local CA" || !strings.Contains(out.Certificate.SHA256, ":") || len(out.Platforms) < 4 {
		t.Errorf("%+v", out)
	}
	dl := h.do("GET", "/api/yard/network/ca/root.crt", h.adminTok, nil)
	if dl.Code != 200 || dl.Header().Get("Content-Type") != "application/x-x509-ca-cert" || !bytes.Equal(dl.Body.Bytes(), root) ||
		!strings.Contains(dl.Header().Get("Content-Disposition"), "yard-local-ca.crt") {
		t.Errorf("download: %d %v", dl.Code, dl.Header())
	}
}

func TestParseRootRefusesNonCA(t *testing.T) {
	if _, err := parseRoot([]byte("nope")); err == nil {
		t.Error("garbage accepted")
	}
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "leaf"}, NotAfter: time.Now().Add(time.Hour)}
	der, _ := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if _, err := parseRoot(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})); err == nil {
		t.Error("a leaf certificate was offered as the root")
	}
}

// --- forward auth ---

func (h *harness) forward(method, path string, mod func(*http.Request)) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	req.RemoteAddr = "127.0.0.1:40000"
	if strings.HasPrefix(path, callbackUpstreamPath) {
		// The browser that began the sign-in holds the state cookie; a test that wants otherwise changes it in mod.
		req.AddCookie(&http.Cookie{Name: StateCookieName, Value: testState})
	}
	if mod != nil {
		mod(req)
	}
	return h.srv.Do(req)
}

func (h *harness) forwardAuthRoute(t *testing.T) {
	t.Helper()
	rec := h.do("POST", "/api/yard/routes", h.adminTok, RouteInput{Host: "docs.local", Target: "host:8000", Home: true, ForwardAuth: true})
	if rec.Code != http.StatusCreated {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

func asBrowser(host, uri string) func(*http.Request) {
	return func(r *http.Request) {
		r.Header.Set("X-Forwarded-Host", host)
		r.Header.Set("X-Forwarded-Method", "GET")
		r.Header.Set("X-Forwarded-Uri", uri)
		r.Header.Set("X-Forwarded-For", "192.168.1.20")
		r.Header.Set("Accept", "text/html,application/xhtml+xml")
	}
}

func TestForwardAuthFullFlow(t *testing.T) {
	h := newHarness(t)
	h.forwardAuthRoute(t)

	// 1. Anonymous browser: redirected to Yard's sign-in page with the page it wanted.
	rec := h.forward("GET", VerifyPath, asBrowser("docs.local", "/inbox?x=1"))
	loc := rec.Header().Get("Location")
	if rec.Code != http.StatusFound || !strings.HasPrefix(loc, "https://orchard.local/forward-auth?rd=") {
		t.Fatalf("anonymous: %d %q", rec.Code, loc)
	}
	rd := mustQuery(t, loc, "rd")
	rd, _ = splitState(rd)
	if rd != "https://docs.local/inbox?x=1" {
		t.Errorf("rd = %q", rd)
	}
	// Not a navigation (an API client): plain 401.
	rec = h.forward("GET", VerifyPath, func(r *http.Request) { asBrowser("docs.local", "/api")(r); r.Header.Set("Accept", "application/json") })
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("api client: %d", rec.Code)
	}

	// 2. The signed-in admin asks for a grant for that page.
	g := h.do("POST", "/api/yard/auth/forward/grant", h.adminTok, grantRequest{RD: withState(rd)})
	if g.Code != http.StatusOK {
		t.Fatalf("grant: %d %s", g.Code, g.Body)
	}
	var gr grantResponse
	json.Unmarshal(g.Body.Bytes(), &gr)
	if !strings.HasPrefix(gr.URL, "https://docs.local"+CallbackPath+"?code=") {
		t.Fatalf("grant url %q", gr.URL)
	}
	// Only a route with forward auth, and only https.
	for _, bad := range []string{"https://photos.local/", "http://docs.local/", "https://evil.example/", "/x"} {
		if g := h.do("POST", "/api/yard/auth/forward/grant", h.adminTok, grantRequest{RD: withState(bad)}); g.Code != http.StatusBadRequest {
			t.Errorf("grant for %q: %d", bad, g.Code)
		}
	}

	// 3. The browser follows it; the callback (called through the proxy on the app's name) sets the cookie.
	cb := mustParse(t, gr.URL)
	asApp := func(r *http.Request) {
		r.Header.Set("X-Forwarded-Host", "docs.local")
		r.Header.Set("X-Forwarded-For", "192.168.1.20")
	}
	rec = h.forward("GET", callbackUpstreamPath+"?"+cb.RawQuery, asApp)
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/inbox?x=1" {
		t.Fatalf("callback: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if st := rec.Result().Cookies(); len(st) != 2 || st[0].Name != StateCookieName || st[0].MaxAge >= 0 {
		t.Errorf("the state cookie is not cleared after use: %+v", st)
	}
	cookie := faCookies(rec.Result().Cookies())
	if len(cookie) != 1 || cookie[0].Name != CookieName || !cookie[0].HttpOnly || !cookie[0].Secure || cookie[0].Value == "tok-admin" {
		t.Fatalf("cookie %+v", cookie)
	}
	// The code works once.
	if rec := h.forward("GET", callbackUpstreamPath+"?"+cb.RawQuery, asApp); rec.Code != http.StatusForbidden {
		t.Errorf("code reused: %d", rec.Code)
	}

	// 4. With the cookie, verify lets the request through and names the account.
	withCookie := func(host string) func(*http.Request) {
		return func(r *http.Request) { asBrowser(host, "/inbox")(r); r.AddCookie(cookie[0]) }
	}
	rec = h.forward("GET", VerifyPath, withCookie("docs.local"))
	if rec.Code != http.StatusNoContent || rec.Header().Get("X-Yard-User") != "jelle" {
		t.Fatalf("verify with cookie: %d %v", rec.Code, rec.Header())
	}
	// The cookie is worth nothing on another name.
	if rec := h.forward("GET", VerifyPath, withCookie("photos.local")); rec.Code == http.StatusNoContent {
		t.Error("cookie accepted on another host")
	}
	// Signing out of Yard ends access at once.
	delete(h.verifier, h.adminTok)
	if rec := h.forward("GET", VerifyPath, withCookie("docs.local")); rec.Code == http.StatusNoContent {
		t.Error("access survived signing out of Yard")
	}
}

func mustParse(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func mustQuery(t *testing.T, raw, key string) string { return mustParse(t, raw).Query().Get(key) }

func TestVerifyOnlyAnswersTheProxy(t *testing.T) {
	h := newHarness(t)
	h.forwardAuthRoute(t)
	rec := h.forward("GET", VerifyPath, func(r *http.Request) { r.RemoteAddr = "203.0.113.5:4000" })
	if rec.Code != http.StatusForbidden {
		t.Errorf("verify from a non-proxy peer: %d", rec.Code)
	}
}

// Stale cookies (every open tab after a Yard restart) are not guesses and never lock a client out; bad grant codes
// still count against the limit.
func TestVerifyStaleCookiesDoNotBlock(t *testing.T) {
	h := newHarness(t)
	h.forwardAuthRoute(t)
	stale := func(r *http.Request) {
		asBrowser("docs.local", "/")(r)
		r.AddCookie(&http.Cookie{Name: CookieName, Value: "stale"})
	}
	for i := 0; i < 2*failLimit; i++ {
		if rec := h.forward("GET", VerifyPath, stale); rec.Code != http.StatusFound {
			t.Fatalf("request %d with an unknown cookie: %d", i, rec.Code)
		}
	}
	for i := 0; i < failLimit+2; i++ {
		h.forward("GET", callbackUpstreamPath+"?code=nope&rd=/", func(r *http.Request) {
			r.Header.Set("X-Forwarded-Host", "docs.local")
			r.Header.Set("X-Forwarded-For", "192.168.1.20")
		})
	}
	if rec := h.forward("GET", VerifyPath, stale); rec.Code != http.StatusTooManyRequests {
		t.Errorf("after bad grant codes: %d", rec.Code)
	}
	// Another address is not affected.
	other := h.forward("GET", VerifyPath, func(r *http.Request) {
		asBrowser("docs.local", "/")(r)
		r.Header.Set("X-Forwarded-For", "192.168.1.44")
	})
	if other.Code == http.StatusTooManyRequests {
		t.Error("the limit leaked to another address")
	}
}

func TestSafeRedirect(t *testing.T) {
	cases := []struct{ in, want string }{
		{"/\t/evil.com", "/"}, {"/\n/evil.com", "/"}, {"/\x09/evil.com", "/"}, {"//x", "/"}, {"/\\x", "/"},
		{"https://evil.com", "/"}, {"", "/"}, {"/inbox?a=1", "/inbox?a=1"}, {"/a/b", "/a/b"},
	}
	for _, c := range cases {
		if got := safeRedirect(c.in); got != c.want {
			t.Errorf("safeRedirect(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestCallbackRefusesOpenRedirectsAndWrongHost(t *testing.T) {
	h := newHarness(t)
	h.forwardAuthRoute(t)
	grantFor := func(rd string) string {
		var gr grantResponse
		json.Unmarshal(h.do("POST", "/api/yard/auth/forward/grant", h.adminTok, grantRequest{RD: withState(rd)}).Body.Bytes(), &gr)
		return mustParse(t, gr.URL).Query().Get("code")
	}
	asApp := func(host string) func(*http.Request) {
		return func(r *http.Request) { r.Header.Set("X-Forwarded-Host", host) }
	}
	// A code made for docs.local does not work on another name.
	code := grantFor("https://docs.local/")
	if rec := h.forward("GET", callbackUpstreamPath+"?code="+code+"&rd=/", asApp("photos.local")); rec.Code != http.StatusForbidden {
		t.Errorf("wrong host: %d", rec.Code)
	}
	// rd is a path on the same name, never another site.
	for _, rd := range []string{"//evil.example", "https://evil.example", "/\\evil.example"} {
		code := grantFor("https://docs.local/")
		rec := h.forward("GET", callbackUpstreamPath+"?code="+code+"&rd="+url.QueryEscape(rd), asApp("docs.local"))
		if loc := rec.Header().Get("Location"); rec.Code != http.StatusFound || loc != "/" {
			t.Errorf("rd %q -> %d %q", rd, rec.Code, loc)
		}
	}
}

func TestGrantCodesExpire(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	g := newGrantStore(func() time.Time { return now })
	code := g.newCode("docs.local", "tok", testState)
	now = now.Add(grantTTL + time.Second)
	if _, ok := g.redeem(code, "docs.local"); ok {
		t.Error("expired code redeemed")
	}
	cookie := g.newCookie("docs.local", "tok")
	if _, ok := g.lookup(cookie, "docs.local"); !ok {
		t.Error("fresh cookie rejected")
	}
	now = now.Add(cookieTTL + time.Second)
	if _, ok := g.lookup(cookie, "docs.local"); ok {
		t.Error("expired cookie accepted")
	}
}

func TestFailLimiterWindow(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	l := newFailLimiter(func() time.Time { return now })
	for i := 0; i < failLimit; i++ {
		l.Fail("a")
	}
	if !l.Blocked("a") || l.Blocked("b") {
		t.Fatal("blocking wrong")
	}
	now = now.Add(failWindow + time.Second)
	if l.Blocked("a") {
		t.Error("still blocked after the window")
	}
}

// doFrom serves a request with a chosen peer address and optional X-Forwarded-For, without a session.
func (h *harness) doFrom(path, peer, xff string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("GET", path, nil)
	req.RemoteAddr = peer
	if xff != "" {
		req.Header.Set("X-Forwarded-For", xff)
	}
	return h.srv.Do(req)
}

func TestCARootDownloadWithoutSignInOnlyFromPrivateAndTailnetAddresses(t *testing.T) {
	h := newHarness(t)
	root := selfSignedCA(t)
	h.admin.Root = root
	const path = "/api/yard/network/ca/root.crt"
	for _, c := range []struct {
		name, peer, xff string
		want            int
	}{
		{"direct loopback", "127.0.0.1:1", "", 200},
		{"direct rfc1918 10", "10.1.2.3:1", "", 200},
		{"direct rfc1918 172", "172.20.0.4:1", "", 200},
		{"direct rfc1918 192", "192.168.1.9:1", "", 200},
		{"direct link-local", "169.254.3.3:1", "", 200},
		{"direct ULA", "[fd12:3456::1]:1", "", 200},
		{"direct tailnet v4", "100.101.102.103:1", "", 200},
		{"direct tailnet v6", "[fd7a:115c:a1e0::5]:1", "", 200},
		{"direct public", "203.0.113.9:1", "", 403},
		{"direct public v6", "[2001:db8::1]:1", "", 403},
		{"direct public claiming to be local", "203.0.113.9:1", "192.168.1.9", 403},
		{"proxy forwarding a home client", "127.0.0.1:1", "192.168.1.9", 200},
		{"proxy forwarding a tailnet client", "127.0.0.1:1", "100.64.0.7", 200},
		{"proxy forwarding a public client", "127.0.0.1:1", "203.0.113.9", 403},
		{"proxy forwarding a client that spoofed a local first hop", "127.0.0.1:1", "192.168.1.9, 203.0.113.9", 403},
	} {
		rec := h.doFrom(path, c.peer, c.xff)
		if rec.Code != c.want {
			t.Errorf("%s: %d, want %d", c.name, rec.Code, c.want)
		}
		if c.want == 200 && !bytes.Equal(rec.Body.Bytes(), root) {
			t.Errorf("%s: body is not the root certificate", c.name)
		}
		if c.want != 200 && bytes.Contains(rec.Body.Bytes(), []byte("BEGIN CERTIFICATE")) {
			t.Errorf("%s: leaked the certificate", c.name)
		}
	}
	// The info endpoint with the trust steps stays admin-only.
	if rec := h.doFrom("/api/yard/network/ca", "192.168.1.9:1", ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("CA info without a session: %d", rec.Code)
	}
}

// A proxy from an older build (another Caddy pin in its compose file) is recreated once on the next apply, even
// though its admin API answers; a current one is left alone.
func TestStaleProxyIsRecreatedOnce(t *testing.T) {
	fake := hostexec.NewFake(hostexec.Options{Allow: dockerAllow()})
	p := NewProxy(fake, t.TempDir())
	if err := os.MkdirAll(p.DataDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	old := strings.Replace(composeFile(p.DataDir()), CaddyImage, "ghcr.io/jessevl/yard-proxy:2.11.7-0", 1)
	if err := os.WriteFile(p.ComposePath(), []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	fake.On(hostexec.Answer{}, "docker", "compose", "-p", "yard-proxy", "-f", p.ComposePath(), "up", "-d")
	h := newHarness(t, func(o *Options) { o.Proxy = p })
	for i := 0; i < 2; i++ {
		if rec := h.do("POST", "/api/yard/network/apply", h.adminTok, nil); rec.Code != http.StatusNoContent {
			t.Fatalf("apply %d: %d %s", i, rec.Code, rec.Body)
		}
	}
	if n := len(fake.Calls()); n != 1 {
		t.Errorf("compose up ran %d times, want once", n)
	}
	if b, _ := os.ReadFile(p.ComposePath()); !strings.Contains(string(b), "image: "+CaddyImage) {
		t.Errorf("compose file not rewritten:\n%s", b)
	}
}

const testState = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQ"

// withState adds the sign-in state to rd, as the redirect that starts a sign-in does.
func withState(rd string) string {
	sep := "?"
	if strings.Contains(rd, "?") {
		sep = "&"
	}
	return rd + sep + stateParam + "=" + testState
}

// faCookies keeps the forward-auth session cookies of a response.
func faCookies(cs []*http.Cookie) []*http.Cookie {
	var out []*http.Cookie
	for _, c := range cs {
		if c.Name == CookieName {
			out = append(out, c)
		}
	}
	return out
}

func TestCallbackNeedsTheStateOfTheBrowserThatBeganTheSignIn(t *testing.T) {
	h := newHarness(t)
	h.forwardAuthRoute(t)

	// The redirect that starts a sign-in sets the state cookie and carries the same value in rd.
	rec := h.forward("GET", VerifyPath, asBrowser("docs.local", "/inbox"))
	var st *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == StateCookieName {
			st = c
		}
	}
	if st == nil || !st.HttpOnly || !st.Secure || st.SameSite != http.SameSiteLaxMode || !validState(st.Value) {
		t.Fatalf("state cookie %+v", st)
	}
	rd := mustQuery(t, rec.Header().Get("Location"), "rd")
	if !strings.HasSuffix(rd, "?"+stateParam+"="+st.Value) {
		t.Fatalf("rd %q", rd)
	}
	// A second navigation keeps the same state (two tabs).
	rec2 := h.forward("GET", VerifyPath, func(r *http.Request) { asBrowser("docs.local", "/other")(r); r.AddCookie(st) })
	if !strings.HasSuffix(mustQuery(t, rec2.Header().Get("Location"), "rd"), "="+st.Value) {
		t.Error("a second tab got another state")
	}
	// A grant without a state is refused.
	if g := h.do("POST", "/api/yard/auth/forward/grant", h.adminTok, grantRequest{RD: "https://docs.local/inbox"}); g.Code != http.StatusBadRequest {
		t.Errorf("grant without state: %d", g.Code)
	}
	grant := func(rd string) string {
		var gr grantResponse
		g := h.do("POST", "/api/yard/auth/forward/grant", h.adminTok, grantRequest{RD: rd})
		if g.Code != http.StatusOK {
			t.Fatalf("grant: %d %s", g.Code, g.Body)
		}
		json.Unmarshal(g.Body.Bytes(), &gr)
		return mustParse(t, gr.URL).RawQuery
	}
	call := func(q string, cookie *http.Cookie) *httptest.ResponseRecorder {
		return h.srv.Do(func() *http.Request {
			req := httptest.NewRequest("GET", callbackUpstreamPath+"?"+q, nil)
			req.RemoteAddr = "127.0.0.1:40000"
			req.Header.Set("X-Forwarded-Host", "docs.local")
			if cookie != nil {
				req.AddCookie(cookie)
			}
			return req
		}())
	}
	// Matching state: signed in, and the state cookie is cleared.
	q := grant(rd)
	if rec := call(q, st); rec.Code != http.StatusFound || rec.Header().Get("Location") != "/inbox" {
		t.Fatalf("matching state: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	// A code made by someone else, sent to a victim: no cookie, or another browser's state. Refused, and the code is
	// consumed either way, so it cannot be tried again with a guess.
	attacker := "https://docs.local/inbox?" + stateParam + "=ZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZ"
	for name, c := range map[string]*http.Cookie{"none": nil, "other": st} {
		q := grant(attacker)
		rec := call(q, c)
		if rec.Code != http.StatusForbidden || len(faCookies(rec.Result().Cookies())) != 0 {
			t.Errorf("%s: %d, cookies %v", name, rec.Code, rec.Result().Cookies())
		}
		if rec := call(q, &http.Cookie{Name: StateCookieName, Value: "ZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZ"}); rec.Code != http.StatusForbidden {
			t.Errorf("%s: the code was still usable: %d", name, rec.Code)
		}
	}
}
