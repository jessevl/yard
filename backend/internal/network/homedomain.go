// @file homedomain.go
// @description The home domain: the setting (domain, DNS provider, sealed credentials), the names it adds to every app route, the wildcard certificate state, the address record's upkeep, and the status the Network page shows.
// Used by: service.go (reconcile builds Input.Home and the alias sites; Run calls Maintain), routes.go (name rules), homedomain_api.go.
//
// What the owner types is three things: a provider, its credentials and a domain. Yard does the rest: every app route
// also answers <prefix>.<domain> for its <prefix>.local name (one prefix, two names: Yard itself too), one wildcard certificate
// comes from Let's Encrypt over DNS-01 (staging first, production once staging worked), `*.<domain>` is pointed at the
// box's LAN address through the provider's API and rewritten when that address changes, and, with Tailscale running,
// the box offers that address to the tailnet so the names also work away from home.
//
// Names under the home domain resolve to a private address, so they are never public: Build refuses the flag again
// and routes.go refuses it at the door. The credentials are write-only: sealed like registry tokens, never returned.
package network

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/libdns/libdns"

	"yard/internal/audit"
)

// StagingACMEDirectory is Let's Encrypt's staging CA: the wildcard is requested there first, so a wrong token or a
// missing record costs nothing against the production rate limits.
const StagingACMEDirectory = "https://acme-staging-v02.api.letsencrypt.org/directory"

// TailscaleAdminURL is where the person approves the subnet route.
const TailscaleAdminURL = "https://login.tailscale.com/admin/machines"

// Mask stands in for a stored secret; never stored itself.
const Mask = "********"

// ValidHomeDomain checks a home domain: a real DNS name of at least two labels that is neither .local nor a tailnet
// name nor a wildcard.
func ValidHomeDomain(d string) error {
	if err := ValidHost(d); err != nil {
		return invalid("%v", err)
	}
	if IsLocalName(d) || IsTailnetName(d) || !strings.Contains(d, ".") {
		return invalid("%q must be a domain you own, like home.example.com", d)
	}
	return nil
}

// HomeLabel is the prefix of a .local name ("photos" of photos.local): the one name a person chooses, which gives
// both <prefix>.local and <prefix>.<domain>. A name that is not .local gives "".
func HomeLabel(host string) string {
	if !IsLocalName(host) {
		return ""
	}
	return strings.TrimSuffix(host, ".local")
}

// HomeHostOf is the name under the domain that a .local name gives ("photos.local" -> "photos.home.example.com"), or
// "" when host is not a .local name.
func HomeHostOf(host, domain string) string {
	l := HomeLabel(host)
	if l == "" || domain == "" {
		return ""
	}
	return l + "." + domain
}

// HomeYardHost is Yard's own name under the domain: the prefix of its local name (orchard.local -> orchard.<domain>).
func HomeYardHost(domain, yardHost string) string {
	if h := HomeHostOf(yardHost, domain); h != "" {
		return h
	}
	return "yard." + domain
}

// alias is one name the home domain adds to a route.
type alias struct{ App, Host, From string }

// aliasNames lists the <prefix>.<domain> names for the given routes (app, stored host): one per route
// by host wins, names already taken (Yard's, explicit routes) are skipped.
func aliasNames(domain string, routes []alias, taken map[string]bool) []alias {
	var out []alias
	sort.SliceStable(routes, func(i, j int) bool { return routes[i].From < routes[j].From })
	for _, r := range routes {
		if r.App == "" || r.From == "" || IsUnder(r.From, domain) {
			continue
		}
		host := HomeHostOf(r.From, domain)
		if host == "" {
			host = r.App + "." + domain
		}
		if taken[host] || ValidHost(host) != nil {
			continue
		}
		taken[host] = true
		out = append(out, alias{App: r.App, Host: host, From: r.From})
	}
	return out
}

// homeConfig is the stored setting with the credentials opened.
type homeConfig struct {
	Domain, Provider string
	Creds            Credentials
	Prod             bool
	IP               string
}

func (c homeConfig) provider() (DNSProvider, bool) { return ProviderByID(c.Provider) }

// HomeDomainName returns the home domain, or "" when none is set (the suite asks it which name to hand out).
func (s *Service) HomeDomainName() string { return HomeDomainSetting(s.app) }

// HomeDomainSetting is the saved home domain, lower case, or "" when none is set. For code outside the network service
// (the notification links) that needs the same answer.
func HomeDomainSetting(app core.App) string {
	rec, err := app.FindFirstRecordByFilter("settings", "id != ''")
	if err != nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(rec.GetString("homeDomain")))
}

// homeConfig reads the setting. ok is false when no domain is set or the credentials cannot be opened (the status then
// says so through Error).
func (s *Service) homeConfig() (cfg homeConfig, ok bool, err error) {
	rec, rerr := s.app.FindFirstRecordByFilter("settings", "id != ''")
	if rerr != nil {
		return cfg, false, nil
	}
	cfg.Domain = strings.ToLower(strings.TrimSpace(rec.GetString("homeDomain")))
	if cfg.Domain == "" {
		return cfg, false, nil
	}
	cfg.Provider, cfg.Prod, cfg.IP = rec.GetString("homeProvider"), rec.GetBool("homeCertProd"), rec.GetString("homeIP")
	if s.opts.Secrets == nil {
		return cfg, false, errors.New("the home domain's credentials cannot be opened: no secret key")
	}
	raw, oerr := s.opts.Secrets.Open(rec.GetString("homeCreds"))
	if oerr != nil {
		return cfg, false, fmt.Errorf("open the home domain's credentials: %w", oerr)
	}
	if err := json.Unmarshal([]byte(raw), &cfg.Creds); err != nil {
		return cfg, false, fmt.Errorf("read the home domain's credentials: %w", err)
	}
	if _, found := cfg.provider(); !found {
		return cfg, false, fmt.Errorf("unknown DNS provider %q", cfg.Provider)
	}
	return cfg, true, nil
}

// homeInput is the home domain as Build needs it, with the ACME directory chosen: a custom CA is used as it is; with
// Let's Encrypt it is staging until a staging certificate exists, then production.
func (s *Service) homeInput(cfg homeConfig) *HomeInput {
	p, _ := cfg.provider()
	acme := s.ACME()
	dir := acme.Directory
	if acme.Default && !cfg.Prod {
		dir = StagingACMEDirectory
	}
	return &HomeInput{Domain: cfg.Domain, Provider: p.CaddyProvider(cfg.Creds), Directory: dir}
}

// homeAliases is the one computation of which route each <prefix>.<domain> name belongs to, for the proxy, sign-in and the
// suite's sign-in origins. It takes ALL routes (app, host) and Yard's name, not only the ones that dialed: a route whose
// container is down keeps its name reserved, so a name never changes hands while an app restarts. yardHost may be "".
func homeAliases(domain, yardHost string, all []alias) []alias {
	taken := map[string]bool{}
	if yardHost != "" {
		taken[HomeYardHost(domain, yardHost)] = true
	}
	routes := make([]alias, 0, len(all))
	for _, r := range all {
		taken[r.From] = true
		routes = append(routes, alias{App: r.App, From: r.From})
	}
	return aliasNames(domain, routes, taken)
}

// aliasesOf is the alias input for route records.
func aliasesOf(recs []*core.Record) []alias {
	out := make([]alias, 0, len(recs))
	for _, r := range recs {
		out = append(out, alias{App: r.GetString("app"), From: r.GetString("host")})
	}
	return out
}

// HomeAliasesOf maps each <prefix>.<domain> name the home domain gives out to the host of the route it belongs to,
// from the stored routes. yardHost (Yard's <host name>.local) may be "" when unknown. The suite uses it to decide which
// names may sign in to an app.
func HomeAliasesOf(app core.App, domain, yardHost string) map[string]string {
	out := map[string]string{}
	if domain == "" {
		return out
	}
	recs, err := app.FindAllRecords("routes")
	if err != nil {
		return out
	}
	for _, a := range homeAliases(domain, yardHost, aliasesOf(recs)) {
		out[a.Host] = a.From
	}
	return out
}

// HomeAliases is HomeAliasesOf for the configured home domain and this box's name.
func (s *Service) HomeAliases() map[string]string {
	yard := ""
	if y, err := s.yardHost(context.Background()); err == nil {
		yard = y
	}
	return HomeAliasesOf(s.app, s.HomeDomainName(), yard)
}

// homeSites adds the <app>.<domain> sites for the routes already resolved into sites; all is every route, dialed or not.
func homeSites(domain, yardHost string, all []alias, sites []Site) []Site {
	bySource := map[string]Site{}
	for _, s := range sites {
		bySource[s.Host] = s
	}
	var out []Site
	for _, a := range homeAliases(domain, yardHost, all) {
		s, ok := bySource[a.From]
		if !ok {
			continue // the route did not dial: its name stays reserved but is not served
		}
		s.Host = a.Host
		// Never public and never plain HTTP. The names point at a home address, so every one answers at home and, through
		// the box's subnet route, on the tailnet: the route's own At home and Tailnet switches no longer matter here.
		s.Public, s.HomeHTTP = false, false
		s.Home, s.Tailnet = true, true
		out = append(out, s)
	}
	return out
}

// homeState is what the maintenance loop learned; not persisted, rebuilt after a restart.
type homeState struct {
	mu sync.Mutex
	// record
	recordState string // "", "ok", "manual", "error"
	recordErr   string
	recordIP    string
	recordAt    time.Time
	nextTry     time.Time
	// resolution checks
	publicOK, routerOK bool
	resolvedAt         time.Time
	nameProblems       []HomeNameProblem
	parentWildcard     string // the parent domain when it has a wildcard on public DNS, else ""
	// forcedAt is the last forced check (POST …/check), for its rate limit.
	forcedAt time.Time
	// tailscale
	ts      RouteState
	tsErr   string
	tsTried time.Time
}

// RouteState is a subnet route as the tailnet sees it.
type RouteState struct {
	// Running: Tailscale is connected.
	Running bool
	// Advertised: this node offers the route. Approved: the tailnet's admin accepted it.
	Advertised, Approved bool
}

// RouteAdvertiser offers the box's address to the tailnet (internal/remote implements it).
type RouteAdvertiser interface {
	RouteState(ctx context.Context, cidr netip.Prefix) (RouteState, error)
	AdvertiseRoute(ctx context.Context, actor string, cidr netip.Prefix) error
	// WithdrawRoute stops advertising cidr and keeps every other advertised route.
	WithdrawRoute(ctx context.Context, actor string, cidr netip.Prefix) error
}

func firstLANIPv4() (netip.Addr, bool) {
	for _, a := range LANAddresses() {
		if a.Is4() {
			return a, true
		}
	}
	return netip.Addr{}, false
}

// ManualRecord is the record to type at the provider by hand.
type ManualRecord struct {
	Name  string `json:"name"`
	Type  string `json:"type"`
	Value string `json:"value"`
}

// HomeApp is one name the home domain gives out.
type HomeApp struct {
	App  string `json:"app"`
	Host string `json:"host"`
}

// HomeCert is the wildcard certificate's state.
type HomeCert struct {
	// State: "none" (no domain), "pending" (asked for, not issued yet), "staging" (issued by the staging CA, production
	// follows), "production" (issued and valid), "error".
	State      string `json:"state"`
	Staging    bool   `json:"staging"`
	Issuer     string `json:"issuer"`
	ValidUntil string `json:"validUntil"`
	Error      string `json:"error"`
}

// HomeRecord is the wildcard address record's state.
type HomeRecord struct {
	// State: "pending" (not written yet), "ok", "manual" (the provider's API cannot write it; type Manual by hand) or
	// "error".
	State string `json:"state"`
	Error string `json:"error"`
	// Value is the LAN address the record holds (or should hold).
	Value     string `json:"value"`
	CheckedAt string `json:"checkedAt"`
	// PublicResolves: a public resolver returns the address for yard.<domain>. RouterResolves: this box's own
	// resolver (the router's) does.
	PublicResolves bool `json:"publicResolves"`
	RouterResolves bool `json:"routerResolves"`
	// RebindingHint is set when the internet resolves the name but the router does not: it drops answers that point at
	// a private address (DNS rebinding protection).
	RebindingHint string `json:"rebindingHint"`
	// NameProblems: names Yard hands out that resolve to another address through the router or the internet.
	// NameHint explains the first one. ParentWildcard is the parent domain when it has a wildcard record of its own;
	// CacheNote then warns that names looked up before the home domain existed may stay cached.
	NameProblems   []HomeNameProblem `json:"nameProblems"`
	NameHint       string            `json:"nameHint"`
	ParentWildcard string            `json:"parentWildcard"`
	CacheNote      string            `json:"cacheNote"`
	Manual         *ManualRecord     `json:"manual,omitempty"`
}

// HomeNameProblem is a real name that does not give the box's address. An answer is the first address returned, or ""
// when there was none.
type HomeNameProblem struct {
	Name         string `json:"name"`
	RouterAnswer string `json:"routerAnswer"`
	PublicAnswer string `json:"publicAnswer"`
}

// HomeTailscale is the subnet route's state.
type HomeTailscale struct {
	Running    bool   `json:"running"`
	Route      string `json:"route"`
	Advertised bool   `json:"advertised"`
	Approved   bool   `json:"approved"`
	AdminURL   string `json:"adminUrl"`
	Error      string `json:"error"`
}

// HomeStatus is GET /api/yard/network/home-domain.
type HomeStatus struct {
	Configured    bool   `json:"configured"`
	Domain        string `json:"domain"`
	Provider      string `json:"provider"`
	ProviderLabel string `json:"providerLabel"`
	// CredentialsSet is true while credentials are stored; their values are never returned.
	CredentialsSet bool          `json:"credentialsSet"`
	Apps           []HomeApp     `json:"apps"`
	Cert           HomeCert      `json:"cert"`
	Record         HomeRecord    `json:"record"`
	Tailscale      HomeTailscale `json:"tailscale"`
	// HideHomeHttp and HideCATrust are true while a domain is set: its names have real certificates, so the plain-HTTP
	// switch is not offered for them and the CA trust steps are not needed for them.
	HideHomeHttp bool `json:"hideHomeHttp"`
	HideCATrust  bool `json:"hideCATrust"`
	// Error is why the setting cannot be read or applied ("" when fine).
	Error string `json:"error"`
	// AppsPending are the suite apps whose environment differs from what they would get now (a domain set, changed or
	// removed); POST /api/yard/network/home-domain/apply-apps recreates them. It is also filled with no domain set,
	// for the apps still on the names of a domain that was removed.
	AppsPending []HomeAppPending `json:"appsPending"`
}

// HomeAppPending is one app that has not got the names yet.
type HomeAppPending struct {
	App  string `json:"app"`
	Name string `json:"name"`
}

// HomeStatus reports the home domain.
func (s *Service) HomeStatus(ctx context.Context) HomeStatus {
	cfg, ok, err := s.homeConfig()
	st := HomeStatus{Apps: []HomeApp{}, Cert: HomeCert{State: "none"}, Record: HomeRecord{State: "pending"}, AppsPending: []HomeAppPending{}}
	if s.homeApps_ != nil {
		st.AppsPending = s.homeApps_.HomeAppsPending()
	}
	if cfg.Domain == "" {
		return st
	}
	st.Configured, st.Domain, st.Provider, st.CredentialsSet = true, cfg.Domain, cfg.Provider, cfg.Creds != nil
	st.HideHomeHttp, st.HideCATrust = true, true
	if p, found := cfg.provider(); found {
		st.ProviderLabel = p.Label
	}
	if err != nil {
		st.Error = err.Error()
	}
	if !ok {
		return st
	}
	yh, _ := s.yardHost(ctx)
	st.Apps = s.homeApps(cfg.Domain, yh)
	st.Cert = s.homeCert(cfg)
	st.Record, st.Tailscale = s.homeRecordStatus(cfg), s.homeTailscaleStatus(ctx, cfg)
	return st
}

// homeApps lists the names the domain gives out: Yard first, then one per app route.
func (s *Service) homeApps(domain, yardHost string) []HomeApp {
	out := []HomeApp{{App: "yard", Host: HomeYardHost(domain, yardHost)}}
	recs, err := s.app.FindRecordsByFilter("routes", "id != ''", "host", 0, 0)
	if err != nil {
		return out
	}
	for _, a := range homeAliases(domain, yardHost, aliasesOf(recs)) {
		out = append(out, HomeApp{App: a.App, Host: a.Host})
	}
	return out
}

// wildcardLeaf reads the wildcard certificate under the staging or the production issuer folder.
func (s *Service) wildcardLeaf(domain string, staging bool) (Leaf, bool) {
	if s.opts.CertsDir == "" {
		return Leaf{}, false
	}
	files, _ := filepath.Glob(filepath.Join(s.opts.CertsDir, "*", "wildcard_."+domain, "wildcard_."+domain+".crt"))
	var best Leaf
	found := false
	for _, f := range files {
		isStaging := strings.Contains(filepath.Base(filepath.Dir(filepath.Dir(f))), "staging")
		if isStaging != staging {
			continue
		}
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		leaf, err := parseLeaf(data)
		if err != nil {
			continue
		}
		if !found || leaf.NotAfter.After(best.NotAfter) {
			best, found = leaf, true
		}
	}
	return best, found
}

func (s *Service) homeCert(cfg homeConfig) HomeCert {
	now := s.opts.Now()
	if leaf, ok := s.wildcardLeaf(cfg.Domain, false); ok && leaf.NotAfter.After(now) {
		return HomeCert{State: "production", Issuer: leaf.Issuer, ValidUntil: leaf.NotAfter.Format(time.RFC3339)}
	}
	if leaf, ok := s.wildcardLeaf(cfg.Domain, true); ok && leaf.NotAfter.After(now) && s.ACME().Default {
		return HomeCert{State: "staging", Staging: true, Issuer: leaf.Issuer, ValidUntil: leaf.NotAfter.Format(time.RFC3339)}
	}
	s.stateMu.RLock()
	last := s.lastErr
	s.stateMu.RUnlock()
	if last != "" {
		return HomeCert{State: "error", Error: last}
	}
	return HomeCert{State: "pending", Staging: s.ACME().Default && !cfg.Prod}
}

func (s *Service) homeRecordStatus(cfg homeConfig) HomeRecord {
	h := &s.home
	h.mu.Lock()
	defer h.mu.Unlock()
	rec := HomeRecord{State: h.recordState, Error: h.recordErr, Value: h.recordIP, PublicResolves: h.publicOK, RouterResolves: h.routerOK}
	if rec.State == "" {
		rec.State = "pending"
	}
	if !h.recordAt.IsZero() {
		rec.CheckedAt = h.recordAt.UTC().Format(time.RFC3339)
	}
	if ip, ok := s.opts.LANIP(); ok && rec.Value == "" {
		rec.Value = ip.String()
	}
	if rec.State == "manual" || rec.State == "error" {
		name := "*." + cfg.Domain
		rec.Manual = &ManualRecord{Name: name, Type: "A", Value: rec.Value}
	}
	if h.publicOK && !h.routerOK && !h.resolvedAt.IsZero() {
		rec.RebindingHint = "Your router does not hand out names that point to a home address (DNS rebinding protection). " +
			"Allow " + cfg.Domain + " in the router's DNS or rebinding settings, or point your devices' DNS at a resolver that does."
	}
	rec.NameProblems = append([]HomeNameProblem{}, h.nameProblems...)
	if len(rec.NameProblems) > 0 {
		p := rec.NameProblems[0]
		if p.PublicAnswer != "" && p.PublicAnswer != rec.Value {
			rec.NameHint = p.Name + " has a record of its own at your DNS provider that points to " + p.PublicAnswer +
				". Remove that record, so the wildcard *." + cfg.Domain + " answers."
		} else {
			ip, from := p.RouterAnswer, ""
			if h.parentWildcard != "" {
				from = " (for example from a wildcard on " + h.parentWildcard + ")"
			}
			rec.NameHint = p.Name + " still resolves to " + ip + ". That is usually an answer cached from before the home domain existed" +
				from + ", which clears within an hour, or a separate record for that name at your DNS provider."
		}
	}
	if h.parentWildcard != "" {
		rec.ParentWildcard = h.parentWildcard
		rec.CacheNote = "Your DNS has a wildcard on " + h.parentWildcard + ", so names looked up before the home domain was set " +
			"may stay cached for up to that record's TTL."
	}
	return rec
}

func (s *Service) homeTailscaleStatus(_ context.Context, cfg homeConfig) HomeTailscale {
	h := &s.home
	h.mu.Lock()
	defer h.mu.Unlock()
	out := HomeTailscale{AdminURL: TailscaleAdminURL, Running: h.ts.Running, Advertised: h.ts.Advertised, Approved: h.ts.Approved, Error: h.tsErr}
	if ip, err := netip.ParseAddr(h.recordIP); err == nil {
		out.Route = netip.PrefixFrom(ip, 32).String()
	} else if ip, ok := s.opts.LANIP(); ok {
		out.Route = netip.PrefixFrom(ip, 32).String()
	}
	return out
}

// HomeInputBody is the save request: secrets left empty or masked keep the stored value when the provider is unchanged.
type HomeInputBody struct {
	Provider    string      `json:"provider"`
	Domain      string      `json:"domain"`
	Credentials Credentials `json:"credentials"`
}

// resolveCredentials validates the body into a provider and credentials, filling kept secrets from the stored ones.
func (s *Service) resolveCredentials(b HomeInputBody) (DNSProvider, Credentials, error) {
	p, ok := ProviderByID(strings.TrimSpace(b.Provider))
	if !ok {
		return p, nil, invalid("%q is not a DNS provider Yard supports", b.Provider)
	}
	creds := Credentials{}
	for k, v := range b.Credentials {
		creds[k] = v
	}
	if cur, ok, _ := s.homeConfig(); ok && cur.Provider == p.ID {
		for _, f := range p.Fields {
			if v := strings.TrimSpace(creds[f.Name]); v == "" || v == Mask {
				if old, had := cur.Creds[f.Name]; had {
					creds[f.Name] = old
				} else if v == Mask {
					delete(creds, f.Name)
				}
			}
		}
	}
	for _, f := range p.Fields {
		if creds[f.Name] == Mask {
			delete(creds, f.Name)
		}
	}
	norm, err := p.Normalize(creds)
	return p, norm, err
}

// SetHome saves the home domain and applies it: the record is written, the proxy reconciled. Problems with either are
// reported in the status and returned as the error after the setting is stored.
func (s *Service) SetHome(ctx context.Context, actor string, b HomeInputBody) (HomeStatus, error) {
	if s.opts.Secrets == nil {
		return HomeStatus{}, errors.New("the secret key is not available")
	}
	domain := strings.ToLower(strings.TrimSpace(b.Domain))
	if err := ValidHomeDomain(domain); err != nil {
		return HomeStatus{}, err
	}
	p, creds, err := s.resolveCredentials(b)
	if err != nil {
		return HomeStatus{}, err
	}
	if g := s.Gate(); g.Host == domain || strings.HasSuffix(g.Host, "."+domain) {
		return HomeStatus{}, invalid("the sign-in name %s is under %s; names under the home domain never face the internet", g.Host, domain)
	}
	if public, err := s.app.FindFirstRecordByFilter("routes", "public = true && (host = {:d} || host ~ {:s})", map[string]any{"d": domain, "s": "." + domain}); err == nil && public != nil {
		return HomeStatus{}, invalid("%s is a public route; names under the home domain are never public", public.GetString("host"))
	}
	sealed, err := s.sealCreds(creds)
	if err != nil {
		return HomeStatus{}, err
	}
	rec, err := s.app.FindFirstRecordByFilter("settings", "id != ''")
	if err != nil {
		return HomeStatus{}, fmt.Errorf("settings: %w", err)
	}
	if rec.GetString("homeDomain") != domain || rec.GetString("homeProvider") != p.ID {
		rec.Set("homeCertProd", false)
		rec.Set("homeIP", "")
	}
	rec.Set("homeDomain", domain)
	rec.Set("homeProvider", p.ID)
	rec.Set("homeCreds", sealed)
	if err := s.app.Save(rec); err != nil {
		return HomeStatus{}, fmt.Errorf("save settings: %w", err)
	}
	if err := audit.Log(s.app, audit.Entry{Actor: actor, Action: "network.homeDomain", Target: domain, Detail: map[string]any{"provider": p.ID}}); err != nil {
		s.app.Logger().Error("audit write failed", "action", "network.homeDomain", "error", err)
	}
	s.homeReset()
	s.changed()
	s.Maintain(ctx, actor, true)
	if err := s.Reconcile(ctx, actor); err != nil {
		return s.HomeStatus(ctx), fmt.Errorf("saved, but the proxy was not updated: %w", err)
	}
	return s.HomeStatus(ctx), nil
}

func (s *Service) sealCreds(c Credentials) (string, error) {
	raw, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	sealed, err := s.opts.Secrets.Seal(string(raw))
	if err != nil {
		return "", fmt.Errorf("seal the credentials: %w", err)
	}
	return sealed, nil
}

func (s *Service) homeReset() {
	s.home.mu.Lock()
	defer s.home.mu.Unlock()
	s.home.recordState, s.home.recordErr, s.home.recordIP = "", "", ""
	s.home.recordAt, s.home.nextTry, s.home.resolvedAt = time.Time{}, time.Time{}, time.Time{}
	s.home.publicOK, s.home.routerOK = false, false
	s.home.nameProblems, s.home.parentWildcard = nil, ""
	s.home.ts, s.home.tsErr, s.home.tsTried = RouteState{}, "", time.Time{}
	s.forgetZones()
}

// RemoveHome clears the setting and tries to delete the `*.<domain>` A record Yard wrote. A failure there is
// returned as recordWarning (the setting is removed anyway).
func (s *Service) RemoveHome(ctx context.Context, actor string) (recordWarning string, err error) {
	rec, err := s.app.FindFirstRecordByFilter("settings", "id != ''")
	if err != nil {
		return "", fmt.Errorf("settings: %w", err)
	}
	if cfg, ok, _ := s.homeConfig(); ok {
		// The public names' records go first, while the token is still there; what cannot be removed stays in the log.
		s.dropPublicRecords(ctx, cfg)
		if derr := s.deleteRecord(ctx, cfg); derr != nil {
			recordWarning = "The address record " + "*." + cfg.Domain + " could not be removed at the provider; delete it there by hand: " + derr.Error()
		}
	}
	domain := rec.GetString("homeDomain")
	s.withdrawStored(ctx, actor, rec, netip.Prefix{})
	for _, f := range []string{"homeDomain", "homeProvider", "homeCreds", "homeIP", "homeRoute"} {
		rec.Set(f, "")
	}
	rec.Set("homeCertProd", false)
	// Without a home domain the apps are only reachable at their .local names, so they come back.
	rec.Set("localNamesOff", false)
	if err := s.app.Save(rec); err != nil {
		return recordWarning, fmt.Errorf("save settings: %w", err)
	}
	if err := audit.Log(s.app, audit.Entry{Actor: actor, Action: "network.homeDomain.remove", Target: domain}); err != nil {
		s.app.Logger().Error("audit write failed", "action", "network.homeDomain.remove", "error", err)
	}
	s.homeReset()
	s.changed()
	if err := s.Reconcile(ctx, actor); err != nil {
		return recordWarning, fmt.Errorf("removed, but the proxy was not updated: %w", err)
	}
	return recordWarning, nil
}

// deleteRecord removes the wildcard address record Yard wrote, best effort.
func (s *Service) deleteRecord(ctx context.Context, cfg homeConfig) error {
	p, _ := cfg.provider()
	prov, err := s.opts.Provider(p, cfg.Creds)
	if err != nil {
		return err
	}
	del, ok := prov.(libdns.RecordDeleter)
	if !ok {
		return errors.New("this provider cannot delete records")
	}
	wctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	t, err := s.target(wctx, p, cfg.Domain)
	if err != nil {
		return err
	}
	_, err = del.DeleteRecords(wctx, t.Zone+".", []libdns.Record{libdns.RR{Name: t.Name, Type: "A"}})
	return err
}

// HomeTestResult is the answer of the test action.
type HomeTestResult struct {
	OK    bool       `json:"ok"`
	Steps []TestStep `json:"steps"`
}

// TestHome writes and deletes `_yard-check.<domain>` with the given credentials, or the stored ones when b has none.
func (s *Service) TestHome(ctx context.Context, b HomeInputBody) (HomeTestResult, error) {
	if strings.TrimSpace(b.Provider) == "" && strings.TrimSpace(b.Domain) == "" {
		cfg, ok, err := s.homeConfig()
		if err != nil || !ok {
			return HomeTestResult{}, invalid("no home domain is set; send the provider, credentials and domain")
		}
		b = HomeInputBody{Provider: cfg.Provider, Domain: cfg.Domain, Credentials: cfg.Creds}
	}
	domain := strings.ToLower(strings.TrimSpace(b.Domain))
	if err := ValidHomeDomain(domain); err != nil {
		return HomeTestResult{}, err
	}
	p, creds, err := s.resolveCredentials(b)
	if err != nil {
		return HomeTestResult{}, err
	}
	prov, err := s.opts.Provider(p, creds)
	if err != nil {
		return HomeTestResult{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	steps := s.testRecords(ctx, p, prov, domain)
	return HomeTestResult{OK: len(steps) > 0 && steps[len(steps)-1].OK && steps[len(steps)-1].Step == "delete", Steps: steps}, nil
}

// HomeDomains lists the domains the credentials can manage.
type HomeDomains struct {
	// Listed is false when the provider cannot list (the form asks for a typed domain).
	Listed  bool     `json:"listed"`
	Domains []string `json:"domains"`
}

// ListHomeDomains asks the provider for its domains.
func (s *Service) ListHomeDomains(ctx context.Context, b HomeInputBody) (HomeDomains, error) {
	p, creds, err := s.resolveCredentials(b)
	if err != nil {
		return HomeDomains{}, err
	}
	prov, err := s.opts.Provider(p, creds)
	if err != nil {
		return HomeDomains{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	domains, listed, err := s.listDomains(ctx, p, creds, prov)
	if err != nil {
		return HomeDomains{}, err
	}
	if domains == nil {
		domains = []string{}
	}
	return HomeDomains{Listed: listed, Domains: domains}, nil
}

// Maintain keeps the home domain true: the address record, the staging-to-production switch, the tailnet route and
// the resolution checks. It is cheap when nothing changed and rate-limits its own retries; force skips the limits.
func (s *Service) Maintain(ctx context.Context, actor string, force bool) {
	cfg, ok, err := s.homeConfig()
	if err != nil || !ok {
		return
	}
	now := s.opts.Now()
	h := &s.home
	p, _ := cfg.provider()
	ip, haveIP := s.opts.LANIP()

	h.mu.Lock()
	// A new address is written at once; a failed write is retried every ten minutes, not every tick.
	due := force || h.nextTry.IsZero() || !now.Before(h.nextTry) || (h.recordState == "ok" && h.recordIP != ip.String())
	needWrite := haveIP && (h.recordState != "ok" || cfg.IP != ip.String() || h.recordIP != ip.String())
	h.mu.Unlock()

	if haveIP && needWrite && due {
		s.syncRecord(ctx, cfg, p, ip)
	}
	if !cfg.Prod && s.ACME().Default {
		if _, found := s.wildcardLeaf(cfg.Domain, true); found {
			s.markProduction(ctx, actor)
		}
	}
	if haveIP {
		s.syncRoute(ctx, actor, ip, force)
		s.checkResolution(ctx, cfg, ip, force)
	}
	// The public names do not depend on the LAN address: they follow the home's public one.
	s.syncPublic(ctx, actor, force)
}

// syncRecord writes the wildcard record and remembers the outcome.
func (s *Service) syncRecord(ctx context.Context, cfg homeConfig, p DNSProvider, ip netip.Addr) {
	h := &s.home
	set := func(state, msg string) {
		h.mu.Lock()
		h.recordState, h.recordErr, h.recordIP = state, msg, ip.String()
		h.recordAt = s.opts.Now()
		h.nextTry = h.recordAt.Add(10 * time.Minute)
		h.mu.Unlock()
	}
	prov, err := s.opts.Provider(p, cfg.Creds)
	if err != nil {
		set("error", err.Error())
		return
	}
	wctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	t, err := s.target(wctx, p, cfg.Domain)
	if err == nil {
		err = writeAddress(wctx, prov, t, ip)
	}
	switch {
	case err == nil:
		set("ok", "")
		if rec, rerr := s.app.FindFirstRecordByFilter("settings", "id != ''"); rerr == nil {
			rec.Set("homeIP", ip.String())
			if serr := s.app.Save(rec); serr != nil {
				s.app.Logger().Warn("save home address", "error", serr)
			}
		}
	case errors.Is(err, errManual):
		set("manual", err.Error())
	default:
		set("error", err.Error())
	}
}

// markProduction moves the wildcard from the staging CA to production, once a staging certificate exists.
func (s *Service) markProduction(ctx context.Context, actor string) {
	rec, err := s.app.FindFirstRecordByFilter("settings", "id != ''")
	if err != nil {
		return
	}
	rec.Set("homeCertProd", true)
	if err := s.app.Save(rec); err != nil {
		s.app.Logger().Warn("save home certificate state", "error", err)
		return
	}
	if err := s.Reconcile(ctx, actor); err != nil {
		s.app.Logger().Warn("network reconcile for the production certificate", "error", err)
		return
	}
	// The proxy still serves the staging certificate from its memory cache, which a config load does not clear: restart
	// it once so it asks the production CA (the staging certificate lives under the staging issuer's folder only).
	if s.opts.Proxy != nil {
		if err := s.opts.Proxy.Restart(ctx, actor); err != nil {
			s.app.Logger().Warn("restart the proxy for the production certificate", "error", err)
		}
	}
}

// syncRoute advertises ip/32 to the tailnet when Tailscale runs, and reads whether it was approved.
func (s *Service) syncRoute(ctx context.Context, actor string, ip netip.Addr, force bool) {
	if s.opts.Routes == nil {
		return
	}
	h := &s.home
	now := s.opts.Now()
	h.mu.Lock()
	if !force && now.Sub(h.tsTried) < 2*time.Minute {
		h.mu.Unlock()
		return
	}
	h.tsTried = now
	h.mu.Unlock()
	cidr := netip.PrefixFrom(ip, 32)
	st, err := s.opts.Routes.RouteState(ctx, cidr)
	if err == nil && st.Running {
		rec, rerr := s.app.FindFirstRecordByFilter("settings", "id != ''")
		if rerr == nil {
			// The address changed: the /32 Yard advertised before goes, every other route stays.
			s.withdrawStored(ctx, actor, rec, cidr)
		}
		if !st.Advertised {
			if err = s.opts.Routes.AdvertiseRoute(ctx, actor, cidr); err == nil {
				st, err = s.opts.Routes.RouteState(ctx, cidr)
				if err == nil && rerr == nil && rec.GetString("homeRoute") != cidr.String() {
					rec.Set("homeRoute", cidr.String())
					if serr := s.app.Save(rec); serr != nil {
						s.app.Logger().Warn("save home route", "error", serr)
					}
				}
			}
		}
	}
	h.mu.Lock()
	h.ts, h.tsErr = st, ""
	if err != nil {
		h.tsErr = err.Error()
	}
	h.mu.Unlock()
}

// withdrawStored stops advertising the /32 Yard advertised before (settings.homeRoute) unless it is keep, and clears
// the setting on success. keep is the zero Prefix when the home domain goes away.
func (s *Service) withdrawStored(ctx context.Context, actor string, rec *core.Record, keep netip.Prefix) {
	if s.opts.Routes == nil {
		return
	}
	old, err := netip.ParsePrefix(rec.GetString("homeRoute"))
	if err != nil || old == keep {
		return
	}
	if err := s.opts.Routes.WithdrawRoute(ctx, actor, old); err != nil {
		s.app.Logger().Warn("withdraw the old home route", "route", old.String(), "error", err)
		return
	}
	rec.Set("homeRoute", "")
	if err := s.app.Save(rec); err != nil {
		s.app.Logger().Warn("save home route", "error", err)
	}
}

// randomLabel is a fresh name no resolver has cached.
func randomLabel() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return "yard-probe-" + hex.EncodeToString(b)
}

// checkResolution tests how the internet and the box's own resolver (the router's) answer. The router's behaviour is
// probed with a fresh random name under the wildcard, so no cached answer skews it; the internet's answer comes from the
// zone's own nameserver. Only when that probe shows the record live is every real name is then checked
// on its own, and the parent domain is probed for a wildcard that may have been cached before the home domain.
func (s *Service) checkResolution(ctx context.Context, cfg homeConfig, ip netip.Addr, force bool) {
	h := &s.home
	now := s.opts.Now()
	h.mu.Lock()
	if !force && now.Sub(h.resolvedAt) < 5*time.Minute {
		h.mu.Unlock()
		return
	}
	h.mu.Unlock()
	look := func(name string, public bool) []netip.Addr {
		cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		addrs, err := s.opts.Resolver.LookupA(cctx, name, public)
		if err != nil {
			return nil
		}
		return addrs
	}
	has := func(addrs []netip.Addr) bool {
		for _, a := range addrs {
			if a == ip {
				return true
			}
		}
		return false
	}
	first := func(addrs []netip.Addr) string {
		if len(addrs) == 0 {
			return ""
		}
		return addrs[0].String()
	}
	probe := randomLabel() + "." + cfg.Domain
	pub, router := has(look(probe, true)), has(look(probe, false))
	var problems []HomeNameProblem
	// Real names are looked up only once the probe shows the record is live: asking the router earlier would make it
	// (and its upstream) cache the parent wildcard's answer for a name that is about to get its own.
	if pub {
		yh, _ := s.yardHost(ctx)
		for _, app := range s.homeApps(cfg.Domain, yh) {
			r, p := look(app.Host, false), look(app.Host, true)
			if (router && !has(r)) || !has(p) {
				problems = append(problems, HomeNameProblem{Name: app.Host, RouterAnswer: first(r), PublicAnswer: first(p)})
			}
		}
	}
	parent := ""
	if _, rest, ok := strings.Cut(cfg.Domain, "."); ok && strings.Contains(rest, ".") {
		if len(look(randomLabel()+"."+rest, true)) > 0 {
			parent = rest
		}
	}
	h.mu.Lock()
	h.publicOK, h.routerOK, h.resolvedAt = pub, router, now
	h.nameProblems, h.parentWildcard = problems, parent
	h.mu.Unlock()
}
