// @file service.go
// @description The routes service: reads routes, resolves their targets, builds Caddy's config, pushes it, and keeps the .local names in step.
// Used by: internal/server (wiring), the deploy flow (EnsureAppRoute), the endpoints in api.go.
//
// Reconcile is the single path from state to the running proxy: on start-up, after every route change, when the
// Tailscale certificates change, and when a container's address may have changed. It is serialised, and its result
// (which routes could not be served and why) is kept for the API instead of failing the whole push for one bad route.
package network

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/audit"
	"yard/internal/docker"
	"yard/internal/gate"
	"yard/internal/secrets"
)

// Names publishes the .local names (internal/mdns implements it).
type Names interface {
	// Check reports who already answers host on the network ("" when nobody does).
	Check(ctx context.Context, host string) (answeredBy string, err error)
	// Publish makes the box answer exactly these names, replacing what it published before.
	Publish(ctx context.Context, actor string, hosts []string) error
}

// TailnetSource reports the box's name on the tailnet and the certificates it has for it, or "" when Tailscale is not
// connected (internal/remote implements it).
type TailnetSource func(ctx context.Context) (fqdn string, certs []Cert)

// TokenVerifier checks a Yard sign-in token and names the account it belongs to.
type TokenVerifier interface {
	VerifyToken(token string) (userID string, ok bool)
}

// Options are the Service's collaborators. Admin, Docker, HostName and YardUpstream are required.
type Options struct {
	Admin Admin
	// Proxy starts the container when the admin API is down; nil leaves that to the caller (tests, fake host).
	Proxy  *Proxy
	Docker docker.Engine
	Names  Names
	// Tailnet is optional.
	Tailnet TailnetSource
	// HostName returns the box's host name (sysbus.Hostname).
	HostName func(ctx context.Context) (string, error)
	// YardUpstream is where the proxy reaches Yard: "127.0.0.1:7080".
	YardUpstream string
	// Verifier checks tokens for forward auth; nil makes every forward-auth request fail closed.
	Verifier TokenVerifier
	// CARoot is the file the proxy writes the local CA's root certificate to; empty uses the admin API only.
	CARoot string
	// CertsDir is the proxy's certificate store (<data>/caddy/certificates); empty lists routes without dates.
	CertsDir string
	Now      func() time.Time
	// AdminPathApps are the slugs of apps whose PocketBase dashboard (/_/) is kept to home and tailnet clients on every
	// route: the suite apps that run on PocketBase. Wired by the server so this package knows no app list.
	AdminPathApps []string
	// SuiteApps are the slugs of the bundled suite apps: the gate's rules apply to their routes.
	SuiteApps []string
	// KeyedPaths are, per suite app, the paths that may skip Yard's sign-in on a route with keyed doors (the catalogue's).
	KeyedPaths map[string][]string
	// OnChange is called (in its own goroutine) after the gate setting or a route changed: the suite pushes its apps
	// their public names and the sign-in address then.
	OnChange func()
	// The home domain. Secrets seals the provider credentials; without it a home domain cannot be saved.
	Secrets *secrets.Box
	// Resolver does the zone lookup and the resolution checks; nil uses real DNS.
	Resolver DNSResolver
	// LANIP returns the box's LAN IPv4 address; nil uses the first of LANAddresses.
	LANIP func() (netip.Addr, bool)
	// Routes advertises the box's address to the tailnet; nil leaves Tailscale alone.
	Routes RouteAdvertiser
	// Provider makes the libdns provider from a registry entry and credentials; nil uses DNSProvider.LibdnsProvider.
	Provider func(p DNSProvider, c Credentials) (any, error)
	// TailscaleIPv4 is the home's public IPv4 as Tailscale's own check sees it; false when Tailscale is not running or the
	// check fails (internal/remote implements it). nil goes straight to the lookup URL.
	TailscaleIPv4 func(ctx context.Context) (netip.Addr, bool)
	// Probe is the client the reachability check opens https://<name>/ with; nil makes one with a six-second timeout (tests).
	Probe *http.Client
	// LookupNS finds a domain's nameservers for the provider guess; nil uses real DNS.
	LookupNS NSLookup
	// InfomaniakAPI and HTTP are for the Infomaniak domain list (tests).
	InfomaniakAPI string
	HTTP          *http.Client
}

// AppAccess answers whether a person has a suite app in the Access matrix (any role). Forward auth asks it on every
// request for a suite app's route, so removing a tick locks the person out at once.
type AppAccess interface {
	HasApp(personID, app string) bool
}

// SetAccess connects forward auth to the Access matrix. Without it every suite route fails closed for members.
func (s *Service) SetAccess(a AppAccess) { s.access = a }

// HomeApps is what the home domain needs from the suite: the apps whose environment differs from what they would get
// now, and the job that recreates them.
type HomeApps interface {
	HomeAppsPending() []HomeAppPending
	ApplyHomeApps(actor string) (jobID string, err error)
}

// SetHomeApps connects the home domain to the suite apps. Without it the status lists no pending apps.
func (s *Service) SetHomeApps(h HomeApps) { s.homeApps_ = h }

// Service owns the routes.
type Service struct {
	app  core.App
	opts Options

	mu      sync.Mutex // serialises Reconcile
	stateMu sync.RWMutex
	byHost  map[string]string
	applied time.Time
	lastErr string

	home  homeState
	pubIP publicIPState
	pub   publicState
	// pubSync serialises the writes of public names' records.
	pubSync sync.Mutex
	grants  *grantStore
	limit   *failLimiter
	access  AppAccess
	// homeApps_ is the suite, for the apps that still wait for the home domain's names.
	homeApps_ HomeApps
	// homeRefresh re-reads the home IPv6 prefixes after the IPv6 setting changes (set by the server).
	homeRefresh func(ctx context.Context)
}

// New returns a Service.
func New(app core.App, opts Options) *Service {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Resolver == nil {
		opts.Resolver = NewResolver()
	}
	if opts.LANIP == nil {
		opts.LANIP = firstLANIPv4
	}
	if opts.Provider == nil {
		opts.Provider = func(p DNSProvider, c Credentials) (any, error) { return p.LibdnsProvider(c) }
	}
	return &Service{app: app, opts: opts, byHost: map[string]string{}, grants: newGrantStore(opts.Now), limit: newFailLimiter(opts.Now)}
}

func (s *Service) problems() map[string]string {
	s.stateMu.RLock()
	defer s.stateMu.RUnlock()
	out := make(map[string]string, len(s.byHost))
	for k, v := range s.byHost {
		out[k] = v
	}
	return out
}

// yardHost is Yard's own name: <host name>.local.
func (s *Service) yardHost(ctx context.Context) (string, error) {
	name, err := s.opts.HostName(ctx)
	if err != nil {
		return "", fmt.Errorf("host name: %w", err)
	}
	return strings.ToLower(name) + ".local", nil
}

// checkName refuses a .local name something else on the network already answers.
func (s *Service) checkName(ctx context.Context, host string) error {
	// While local names are off Yard publishes nothing, so a name answered elsewhere is no conflict.
	if s.opts.Names == nil || !IsLocalName(host) || s.LocalNamesOff() {
		return nil
	}
	by, err := s.opts.Names.Check(ctx, host)
	if err != nil {
		return fmt.Errorf("check %s on the network: %w", host, err)
	}
	if by != "" {
		return fmt.Errorf("%w: %s is already answered on your network by %s", ErrConflict, host, by)
	}
	return nil
}

// dial turns a route target into the address the proxy dials.
//
// The proxy shares the host's network namespace, so it cannot use Docker's service names; it dials the container's
// address on a Docker network instead, which the host can reach. "host:<port>" means a service on the box itself.
func (s *Service) dial(ctx context.Context, containers []docker.Container, target string) (string, error) {
	name, port, err := ParseTarget(target)
	if err != nil {
		return "", err
	}
	if name == HostTarget {
		return fmt.Sprintf("127.0.0.1:%d", port), nil
	}
	for _, c := range containers {
		if c.Name() != name {
			continue
		}
		if c.State != "running" {
			return "", fmt.Errorf("%s is not running", name)
		}
		if c.HostConfig.NetworkMode == "host" {
			return fmt.Sprintf("127.0.0.1:%d", port), nil
		}
		for _, ep := range sortedEndpoints(c.NetworkSettings.Networks) {
			if ip, err := netip.ParseAddr(ep.IPAddress); err == nil {
				return netip.AddrPortFrom(ip, uint16(port)).String(), nil
			}
		}
		return "", fmt.Errorf("%s has no network address", name)
	}
	return "", fmt.Errorf("no container named %s", name)
}

func sortedEndpoints(m map[string]docker.EndpointSettings) []docker.EndpointSettings {
	names := make([]string, 0, len(m))
	for n := range m {
		names = append(names, n)
	}
	// Stable choice when a container sits on several networks.
	sort.Strings(names)
	out := make([]docker.EndpointSettings, 0, len(names))
	for _, n := range names {
		out = append(out, m[n])
	}
	return out
}

// ACMESettings are the certificate settings for custom domains, with the default directory filled in.
type ACMESettings struct {
	// Directory is the ACME CA's directory URL; Default says whether it is the built-in default.
	Directory string `json:"directory"`
	Default   bool   `json:"default"`
	Email     string `json:"email"`
}

// ACME reads the ACME settings.
func (s *Service) ACME() ACMESettings {
	out := ACMESettings{Directory: DefaultACMEDirectory, Default: true}
	rec, err := s.app.FindFirstRecordByFilter("settings", "id != ''")
	if err != nil {
		return out
	}
	if dir := rec.GetString("acmeCA"); dir != "" {
		out.Directory, out.Default = dir, false
	}
	out.Email = rec.GetString("acmeEmail")
	return out
}

// SetACME saves the CA directory ("" restores the default) and the contact address, then reconciles.
func (s *Service) SetACME(ctx context.Context, actor, directory, email string) (ACMESettings, error) {
	directory = strings.TrimSpace(directory)
	email = strings.TrimSpace(email)
	if directory != "" {
		u, err := url.Parse(directory)
		if err != nil || u.Scheme != "https" || u.Host == "" {
			return ACMESettings{}, invalid("the certificate authority must be an https:// directory URL")
		}
	}
	if email != "" && (!strings.Contains(email, "@") || strings.ContainsAny(email, " \t\r\n")) {
		return ACMESettings{}, invalid("%q is not an e-mail address", email)
	}
	rec, err := s.app.FindFirstRecordByFilter("settings", "id != ''")
	if err != nil {
		return ACMESettings{}, fmt.Errorf("settings: %w", err)
	}
	rec.Set("acmeCA", directory)
	rec.Set("acmeEmail", email)
	if err := s.app.Save(rec); err != nil {
		return ACMESettings{}, fmt.Errorf("save settings: %w", err)
	}
	if err := audit.Log(s.app, audit.Entry{Actor: actor, Action: "network.acme", Target: directory}); err != nil {
		s.app.Logger().Error("audit write failed", "action", "network.acme", "error", err)
	}
	out := s.ACME()
	if err := s.Reconcile(ctx, actor); err != nil {
		return out, fmt.Errorf("saved, but the proxy was not updated: %w", err)
	}
	return out, nil
}

// Reconcile pushes the current routes to the proxy and publishes the .local names. A route whose target cannot be
// resolved is left out and reported in Status; the rest are served. The proxy container is started first when its
// admin API does not answer.
func (s *Service) Reconcile(ctx context.Context, actor string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneAccess()
	err := s.reconcile(ctx, actor)
	s.stateMu.Lock()
	s.lastErr = ""
	if err != nil {
		s.lastErr = err.Error()
	} else {
		s.applied = s.opts.Now()
	}
	s.stateMu.Unlock()
	return err
}

func (s *Service) reconcile(ctx context.Context, actor string) error {
	yardHost, err := s.yardHost(ctx)
	if err != nil {
		return err
	}
	recs, err := s.app.FindRecordsByFilter("routes", "id != ''", "host", 0, 0)
	if err != nil {
		return fmt.Errorf("list routes: %w", err)
	}
	containers, err := s.opts.Docker.Containers(ctx)
	if err != nil {
		return fmt.Errorf("list containers: %w", err)
	}
	if err := s.syncSuiteRoutes(actor); err != nil {
		return err
	}
	in := Input{YardHost: yardHost, YardUpstream: s.opts.YardUpstream}
	if g := gate.Load(s.app); g.On {
		in.Gate = GateInput{On: true, Host: g.Host}
	}
	acme := s.ACME()
	in.ACMEDirectory, in.ACMEEmail = acme.Directory, acme.Email
	problems := map[string]string{}
	// Yard's own name is not published here: avahi-daemon answers <host name>.local for the box itself once it runs, and
	// a second record for it would collide. Apply makes sure it runs; Publish only installs it for app names.
	var locals []string
	for _, rec := range recs {
		r := inputOf(rec)
		d, err := s.dial(ctx, containers, r.Target)
		if err != nil {
			problems[r.Host] = err.Error()
			// The name stays published: the person typed it and the app may be restarting.
			if IsLocalName(r.Host) {
				locals = append(locals, r.Host)
			}
			continue
		}
		route := r.Route()
		if r.App != "" && slices.Contains(s.opts.AdminPathApps, r.App) {
			route.AdminPaths, route.AdminRegexps = DashboardPaths, DashboardRegexps
		}
		if s.isSuite(r.App) {
			route.Suite = true
			if r.KeyedDoors {
				route.KeyedPaths = s.opts.KeyedPaths[r.App]
			}
		}
		in.Sites = append(in.Sites, Site{Route: route, Dial: d})
		if IsLocalName(r.Host) {
			locals = append(locals, r.Host)
		}
	}
	if s.opts.Tailnet != nil {
		in.YardTailnetHost, in.TailnetCerts = s.opts.Tailnet(ctx)
	}
	if hc, ok, herr := s.homeConfig(); ok {
		in.Home = s.homeInput(hc)
		in.Sites = append(in.Sites, homeSites(hc.Domain, in.YardHost, aliasesOf(recs), in.Sites)...)
		in.DNSHosts = s.dnsHosts(ctx, hc)
	} else if herr != nil {
		s.app.Logger().Warn("home domain skipped", "error", herr)
	}
	cfg, err := Build(in)
	if err != nil {
		return fmt.Errorf("build proxy config: %w", err)
	}
	// A changed compose file (a new Caddy pin) recreates the container; --resume and the Load below bring the routes back.
	if s.opts.Proxy != nil && (s.opts.Proxy.Stale() || !s.opts.Admin.Ready(ctx)) {
		if err := s.opts.Proxy.EnsureRunning(ctx, actor); err != nil {
			return err
		}
		if err := s.waitReady(ctx); err != nil {
			return err
		}
	}
	if err := s.opts.Admin.Load(ctx, cfg); err != nil {
		return fmt.Errorf("push config to the proxy: %w", err)
	}
	s.stateMu.Lock()
	s.byHost = problems
	s.stateMu.Unlock()
	if s.opts.Names != nil {
		// With local names off the list is empty: what was published is withdrawn and avahi is not set up.
		if s.LocalNamesOff() {
			locals = nil
		}
		if err := s.opts.Names.Publish(ctx, actor, locals); err != nil {
			return fmt.Errorf("publish local names: %w", err)
		}
	}
	return nil
}

// waitReady gives a freshly started proxy a few seconds to open its admin API.
func (s *Service) waitReady(ctx context.Context) error {
	for i := 0; i < 20; i++ {
		if s.opts.Admin.Ready(ctx) {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
	return fmt.Errorf("the proxy started but its admin API does not answer: %w", ErrProxyDown)
}

// NamesSetup is what the network page shows about avahi-daemon.
type NamesSetup struct {
	State string `json:"state"`
	Error string `json:"error"`
	Job   string `json:"job"`
}

// SetupReporter is implemented by a Names that installs its own daemon (internal/mdns).
type SetupReporter interface {
	SetupState() (state, errMsg, job string)
}

// NamesStarter is implemented by a Names that can set its daemon up before any app name exists (internal/mdns): the
// daemon answers the box's own name, so "Set up local name" must start it even on a box without apps.
type NamesStarter interface {
	EnsureReady(ctx context.Context, actor string) error
}

// Apply is the person's "Set up local name" (and the Network page's apply): it starts what .local names need, then
// reconciles. The setup is started before the reconcile so a proxy problem does not also hold back the names.
func (s *Service) Apply(ctx context.Context, actor string) error {
	var setupErr error
	if n, ok := s.opts.Names.(NamesStarter); ok && !s.LocalNamesOff() {
		setupErr = n.EnsureReady(ctx, actor)
	}
	if err := s.Reconcile(ctx, actor); err != nil {
		return err
	}
	if setupErr != nil {
		return fmt.Errorf("set up local names: %w", setupErr)
	}
	return nil
}

// Status is the network page's view of the proxy.
type Status struct {
	ProxyRunning bool `json:"proxyRunning"`
	// Error is the last reconcile's error, "" after a good one.
	Error string `json:"error"`
	// Applied is when the config was last pushed.
	Applied time.Time `json:"applied"`
	// YardHost is where Yard answers at home.
	YardHost string `json:"yardHost"`
	// Names are the .local names the box publishes; empty while local names are off.
	Names []string `json:"names"`
	// LocalNames is true while Yard announces .local names, false once they are turned off.
	LocalNames bool `json:"localNames"`
	// IPv6Home is true while this network's IPv6 addresses count as home.
	IPv6Home bool `json:"ipv6Home"`
	// NamesSetup is the install of avahi-daemon that .local names need: state "settingUp", "ready" or "failed" (with the
	// error and the job to follow), or empty when no name was published yet.
	NamesSetup NamesSetup   `json:"namesSetup"`
	ACME       ACMESettings `json:"acme"`
	// HideHomeHttp and HideCATrust are true while a home domain is set: plain HTTP is not offered for its names and
	// the CA trust steps are hidden. A box with .local names only keeps both.
	HideHomeHttp bool `json:"hideHomeHttp"`
	HideCATrust  bool `json:"hideCATrust"`
	// HomeDomain is the home domain, "" when none is set.
	HomeDomain string `json:"homeDomain"`
	// Problems maps a route's name to why it is not served.
	Problems map[string]string `json:"problems"`
}

// Status reports the proxy and the last reconcile.
func (s *Service) Status(ctx context.Context) (Status, error) {
	yardHost, err := s.yardHost(ctx)
	if err != nil {
		return Status{}, err
	}
	s.stateMu.RLock()
	st := Status{Error: s.lastErr, Applied: s.applied}
	s.stateMu.RUnlock()
	st.ProxyRunning = s.opts.Admin.Ready(ctx)
	st.YardHost = yardHost
	st.ACME = s.ACME()
	if d := s.HomeDomainName(); d != "" {
		st.HomeDomain, st.HideHomeHttp, st.HideCATrust = d, true, true
	}
	st.Problems = s.problems()
	if r, ok := s.opts.Names.(SetupReporter); ok {
		st.NamesSetup.State, st.NamesSetup.Error, st.NamesSetup.Job = r.SetupState()
	}
	st.LocalNames = !s.LocalNamesOff()
	st.IPv6Home = s.IPv6Home()
	if !st.LocalNames {
		st.Names = []string{}
		return st, nil
	}
	st.Names = []string{yardHost}
	recs, err := s.app.FindRecordsByFilter("routes", "id != ''", "host", 0, 0)
	if err != nil {
		return st, err
	}
	for _, r := range recs {
		if h := r.GetString("host"); IsLocalName(h) {
			st.Names = append(st.Names, h)
		}
	}
	return st, nil
}

// Run reconciles at start-up and then every interval, so container address changes (a recreated app) reach the
// proxy without anyone touching a route. It returns when ctx ends.
func (s *Service) Run(ctx context.Context, interval time.Duration) {
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		if err := s.Reconcile(ctx, "system"); err != nil && !errors.Is(err, context.Canceled) {
			s.app.Logger().Warn("network reconcile", "error", err)
		}
		s.Maintain(ctx, "system", false)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
