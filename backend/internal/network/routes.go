// @file routes.go
// @description The routes collection: validation, records to views, and create, update and delete.
// Used by: Service and the endpoints in api.go; the deploy flow calls Service.EnsureAppRoute.
//
// Rules enforced here, not only in the UI, because a route decides who on the internet can reach an app:
//   - a name is a lower-case DNS name; .local names are one label ("photos.local") and .ts.net names belong to
//     the Tailscale integration, so neither is accepted as a custom name;
//   - Yard itself is never a route in the collection (its own route is fixed in Build), and its name is reserved;
//   - Public needs a name that can get a real certificate (not .local), and the checklist: the app has its own
//     login or Yard's sign-in is in front, and admin paths are blocked;
//   - plain HTTP at home needs At home and a .local name, and is refused with Yard's sign-in in front, whose
//     cookie only travels over HTTPS.
package network

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/audit"
	"yard/internal/gate"
)

// Checklist is what the person confirmed before a route went public. HTTPS-only is not asked: the proxy
// always redirects to HTTPS. Sign-in in front is the route's own ForwardAuth flag.
type Checklist struct {
	// AppLogin: the app has its own login (ideally with 2FA).
	AppLogin bool `json:"appLogin"`
	// AdminBlocked: the app's admin pages are not reachable from outside.
	AdminBlocked bool `json:"adminBlocked"`
}

// RouteInput is a route as the API accepts it.
type RouteInput struct {
	Host        string    `json:"host"`
	App         string    `json:"app"`
	Target      string    `json:"target"`
	Home        bool      `json:"home"`
	Tailnet     bool      `json:"tailnet"`
	Public      bool      `json:"public"`
	ForwardAuth bool      `json:"forwardAuth"`
	RateLimit   bool      `json:"rateLimit"`
	Checklist   Checklist `json:"checklist"`
	// HomeHTTP also answers the .local name over plain HTTP to home-network clients.
	HomeHTTP bool `json:"homeHttp"`
	// KeyedDoors, on a suite app's route, lets the app's share links, sync and Cast paths past Yard's sign-in; the app
	// checks its own key there. Only the catalogue's paths, never ones typed here.
	KeyedDoors bool `json:"keyedDoors"`
}

// View is a route as the API returns it.
type View struct {
	ID string `json:"id"`
	RouteInput
	// Problem says why the route is not serving ("" while it is): its target is not running, or the proxy refused it.
	Problem string `json:"problem"`
	// DomainHost is the route's name under the home domain (photos.local -> photos.<domain>), the address people
	// open it at; "" without a home domain or for a name that is not .local. Host stays the .local name (the fallback).
	DomainHost string `json:"domainHost,omitempty"`
	// PublicChecklist is the checklist as it stands, with a Ready flag that gates going public.
	PublicChecklist ChecklistView `json:"publicChecklist"`
	// PublicStatus is the four stations of a route that faces the internet; absent on any other route.
	PublicStatus *PublicStatus `json:"publicStatus,omitempty"`
}

// Sentinel errors, so handlers can pick a status code.
var (
	// ErrInvalid: the input breaks a rule above.
	ErrInvalid = errors.New("invalid route")
	// ErrConflict: the name is taken, by another route or by something else on the network.
	ErrConflict = errors.New("name already in use")
	// ErrNotFound: no such route.
	ErrNotFound = errors.New("route not found")
)

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, args...))
}

var targetPattern = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9_.-]{0,127}):([0-9]{1,5})$`)

// HostTarget is the target name for a service on the box itself ("host:8123").
const HostTarget = "host"

// ParseTarget splits "<container>:<port>" into its parts; the container "host" means the box itself.
func ParseTarget(target string) (name string, port int, err error) {
	m := targetPattern.FindStringSubmatch(target)
	if m == nil {
		return "", 0, invalid("target %q: want <container>:<port> or host:<port>", target)
	}
	port, _ = strconv.Atoi(m[2])
	if port < 1 || port > 65535 {
		return "", 0, invalid("target %q: port out of range", target)
	}
	return m[1], port, nil
}

// normalize lower-cases and trims the input; validation happens on the result.
func (in RouteInput) normalize() RouteInput {
	in.Host = strings.ToLower(strings.TrimSpace(in.Host))
	in.App = strings.TrimSpace(in.App)
	in.Target = strings.TrimSpace(in.Target)
	return in
}

// validate checks in against the rules in the file header. yardHost is Yard's reserved name.
func (s *Service) validate(in RouteInput, yardHost string) error {
	cfg := gate.Load(s.app)
	suite := s.isSuite(in.App)
	if suite && in.Public && !cfg.On {
		return invalid("%s: turn on Sign in from the internet first; a suite app can only be public behind it", in.Host)
	}
	if in.Public && in.ForwardAuth && !suite && !cfg.On {
		// Yard's sign-in can guard a public app that is not the suite's only through the gate, whose public name hosts the
		// sign-in page. With the gate off that page is on Yard's own name, which the internet cannot reach.
		return invalid("%s: Turn on Sign in from the internet first, or let the app's own login guard it.", in.Host)
	}
	home := s.HomeDomainName()
	check := in
	if home != "" && !check.Home && !check.Tailnet {
		// With a home domain every name answers on the tailnet: "no way in" cannot happen any more.
		check.Tailnet = true
	}
	if err := check.validateBasics(yardHost); err != nil {
		return err
	}
	if home != "" {
		if err := in.validateHome(home, yardHost); err != nil {
			return err
		}
		if err := s.labelFree(in, home, yardHost); err != nil {
			return err
		}
	}
	if cfg.On && in.Host == cfg.Host {
		return invalid("%s is the sign-in name for the internet", in.Host)
	}
	if in.KeyedDoors && !suite {
		return invalid("%s: share links, sync and Cast pass through only for the suite apps", in.Host)
	}
	return nil
}

// isSuite reports whether app is one of the bundled suite apps (the gate's rules apply to their routes).
func (s *Service) isSuite(app string) bool {
	return app != "" && slices.Contains(s.opts.SuiteApps, app)
}

// applySuite makes the stored route say what the proxy will do (suiteRules in caddyconf.go): a public suite route has
// Yard's sign-in in front, and its checklist is answered by that and by the superuser-path rule.
func (s *Service) applySuite(in RouteInput) RouteInput {
	if s.isSuite(in.App) && in.Public && gate.Load(s.app).On {
		in.ForwardAuth = true
		in.Checklist.AppLogin, in.Checklist.AdminBlocked = true, true
	}
	return in
}

// validateHome applies the home domain's rules: its names are one label below it (the wildcard covers no
// more), Yard's and the aliases' names are reserved, and a name under it is never public, whatever else the form says.
func (in RouteInput) validateHome(domain, yardHost string) error {
	under := in.Host == domain || strings.HasSuffix(in.Host, "."+domain)
	switch {
	case !under:
		return nil
	case in.Host == HomeYardHost(domain, yardHost):
		return invalid("%s is Yard's own name", in.Host)
	case !IsUnder(in.Host, domain):
		return invalid("%s: names under %s are one word plus .%s; the certificate covers no more", in.Host, domain, domain)
	case in.Public:
		return invalid("%s: names under the home domain point at a home address and are never public", in.Host)
	case in.HomeHTTP:
		return invalid("%s: plain HTTP is only for .local names; this name has a real certificate", in.Host)
	}
	return nil
}

// labelFree refuses a .local name whose prefix is already taken under the home domain (one prefix, two names): Yard's
// own name, or a route typed by hand under the domain.
func (s *Service) labelFree(in RouteInput, domain, yardHost string) error {
	alias := HomeHostOf(in.Host, domain)
	if alias == "" || in.App == "" {
		return nil
	}
	if alias == HomeYardHost(domain, yardHost) {
		return invalid("%s: the name %s is Yard's own; pick another name", in.Host, alias)
	}
	var n int
	err := s.app.DB().NewQuery("SELECT COUNT(*) FROM routes WHERE host = {:h}").Bind(dbx.Params{"h": alias}).Row(&n)
	if err != nil {
		return err
	}
	if n > 0 {
		return invalid("%s: the name %s is already taken under %s; pick another name", in.Host, alias, domain)
	}
	return nil
}

func (in RouteInput) validateBasics(yardHost string) error {
	if err := ValidHost(in.Host); err != nil {
		return invalid("%v", err)
	}
	if in.Host == yardHost {
		return invalid("%s is Yard's own name", in.Host)
	}
	if IsTailnetName(in.Host) {
		return invalid("%s is a Tailscale name; those are set up under Tailscale", in.Host)
	}
	if IsLocalName(in.Host) && strings.Count(in.Host, ".") != 1 {
		return invalid("%s: local names are one word plus .local, so every device can find them", in.Host)
	}
	name, _, err := ParseTarget(in.Target)
	if err != nil {
		return err
	}
	if name == "yard" || strings.HasPrefix(name, "yard-") {
		return invalid("target %q: routes to Yard's own services are fixed and cannot be added", in.Target)
	}
	if !in.Home && !in.Tailnet && !in.Public {
		return invalid("%s: switch on at least one way in", in.Host)
	}
	if in.HomeHTTP {
		switch {
		case !in.Home:
			return invalid("%s: plain HTTP is only for the home network; switch on At home", in.Host)
		case !IsLocalName(in.Host):
			return invalid("%s: plain HTTP is only for .local names", in.Host)
		case in.ForwardAuth:
			return invalid("%s: Yard's sign-in works over HTTPS only; switch it off to allow plain HTTP", in.Host)
		}
	}
	if in.Public {
		if IsLocalName(in.Host) {
			return invalid("%s: a .local name cannot be public; use your own domain", in.Host)
		}
		if view := Evaluate(in.Route(), in.Checklist); !view.Ready {
			return invalid("%s: the public checklist is not complete", in.Host)
		}
	}
	return nil
}

// Route converts the input to the proxy's Route.
func (in RouteInput) Route() Route {
	return Route{Host: in.Host, App: in.App, Target: in.Target, Home: in.Home, Tailnet: in.Tailnet, Public: in.Public,
		ForwardAuth: in.ForwardAuth, RateLimit: in.RateLimit, HomeHTTP: in.HomeHTTP, KeyedDoors: in.KeyedDoors}
}

func inputOf(rec *core.Record) RouteInput {
	in := RouteInput{
		Host: rec.GetString("host"), App: rec.GetString("app"), Target: rec.GetString("target"),
		Home: rec.GetBool("home"), Tailnet: rec.GetBool("tailnet"), Public: rec.GetBool("public"),
		ForwardAuth: rec.GetBool("forwardAuth"), RateLimit: rec.GetBool("rateLimit"), HomeHTTP: rec.GetBool("homeHttp"),
		KeyedDoors: rec.GetBool("keyedDoors"),
	}
	_ = rec.UnmarshalJSONField("checklist", &in.Checklist)
	return in
}

func (s *Service) view(rec *core.Record, problems map[string]string) View {
	in := inputOf(rec)
	home := s.HomeDomainName()
	if home != "" {
		in.Tailnet = true // with a home domain every name answers on the tailnet; the stored switch is ignored
	}
	v := View{ID: rec.Id, RouteInput: in, Problem: problems[in.Host], DomainHost: HomeHostOf(in.Host, home), PublicChecklist: Evaluate(in.Route(), in.Checklist)}
	if s.effectivePublic(in, home, gate.Load(s.app).On) {
		v.PublicStatus = s.publicStatus(in.Host)
	}
	return v
}

func apply(rec *core.Record, in RouteInput) {
	rec.Set("host", in.Host)
	rec.Set("app", in.App)
	rec.Set("target", in.Target)
	rec.Set("home", in.Home)
	rec.Set("tailnet", in.Tailnet)
	rec.Set("public", in.Public)
	rec.Set("forwardAuth", in.ForwardAuth)
	rec.Set("rateLimit", in.RateLimit)
	rec.Set("checklist", in.Checklist)
	rec.Set("homeHttp", in.HomeHTTP)
	rec.Set("keyedDoors", in.KeyedDoors)
}

// List returns every route, ordered by name.
func (s *Service) List(_ context.Context) ([]View, error) {
	recs, err := s.app.FindRecordsByFilter("routes", "id != ''", "host", 0, 0)
	if err != nil {
		return nil, fmt.Errorf("list routes: %w", err)
	}
	problems := s.problems()
	out := make([]View, 0, len(recs))
	for _, r := range recs {
		out = append(out, s.view(r, problems))
	}
	return out, nil
}

// Get returns one route.
func (s *Service) Get(id string) (View, error) {
	rec, err := s.app.FindRecordById("routes", id)
	if err != nil {
		return View{}, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	return s.view(rec, s.problems()), nil
}

func (s *Service) hostTaken(host, exceptID string) (bool, error) {
	var n int
	err := s.app.DB().NewQuery("SELECT COUNT(*) FROM routes WHERE host = {:h} AND id != {:id}").
		Bind(dbx.Params{"h": host, "id": exceptID}).Row(&n)
	return n > 0, err
}

// defaultForwardAuth is the Yard sign-in switch of a new route: what the request said, or on when it left the field out.
// The default stays off where it cannot be on: a suite route (the gate sets it where it applies), a public route
// (see validate) and plain HTTP at home (the cookie needs HTTPS).
func (s *Service) defaultForwardAuth(in RouteInput, asked *bool) bool {
	if asked != nil {
		return *asked
	}
	return !s.isSuite(in.App) && !in.Public && !in.HomeHTTP
}

// Create validates and saves a route, claims its .local name, and pushes the new config. The route is kept when the
// push fails (the proxy may be down); the error says so, and the next reconcile retries.
func (s *Service) Create(ctx context.Context, actor string, in RouteInput) (View, error) {
	in = s.applySuite(in.normalize())
	yardHost, err := s.yardHost(ctx)
	if err != nil {
		return View{}, err
	}
	if err := s.validate(in, yardHost); err != nil {
		return View{}, err
	}
	if taken, err := s.hostTaken(in.Host, ""); err != nil {
		return View{}, err
	} else if taken {
		return View{}, fmt.Errorf("%w: %s already has a route", ErrConflict, in.Host)
	}
	if err := s.checkName(ctx, in.Host); err != nil {
		return View{}, err
	}
	col, err := s.app.FindCachedCollectionByNameOrId("routes")
	if err != nil {
		return View{}, err
	}
	rec := core.NewRecord(col)
	apply(rec, in)
	if err := s.app.Save(rec); err != nil {
		return View{}, fmt.Errorf("save route %s: %w", in.Host, err)
	}
	s.auditRoute(actor, "route.create", in)
	s.changed()
	v := s.view(rec, nil)
	rerr := s.Reconcile(ctx, actor)
	s.syncPublic(ctx, actor, false)
	if rerr != nil {
		return v, fmt.Errorf("route saved, but the proxy was not updated: %w", rerr)
	}
	return s.view(rec, s.problems()), nil
}

// Update replaces a route's fields (the same rules as Create).
func (s *Service) Update(ctx context.Context, actor, id string, in RouteInput) (View, error) {
	rec, err := s.app.FindRecordById("routes", id)
	if err != nil {
		return View{}, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	in = s.applySuite(in.normalize())
	yardHost, err := s.yardHost(ctx)
	if err != nil {
		return View{}, err
	}
	if err := s.validate(in, yardHost); err != nil {
		return View{}, err
	}
	if taken, err := s.hostTaken(in.Host, id); err != nil {
		return View{}, err
	} else if taken {
		return View{}, fmt.Errorf("%w: %s already has a route", ErrConflict, in.Host)
	}
	if in.Host != rec.GetString("host") {
		if err := s.checkName(ctx, in.Host); err != nil {
			return View{}, err
		}
	}
	apply(rec, in)
	if err := s.app.Save(rec); err != nil {
		return View{}, fmt.Errorf("save route %s: %w", in.Host, err)
	}
	s.auditRoute(actor, "route.update", in)
	s.changed()
	v := s.view(rec, nil)
	rerr := s.Reconcile(ctx, actor)
	s.syncPublic(ctx, actor, false)
	if rerr != nil {
		return v, fmt.Errorf("route saved, but the proxy was not updated: %w", rerr)
	}
	return s.view(rec, s.problems()), nil
}

// Delete removes a route and pushes the new config.
func (s *Service) Delete(ctx context.Context, actor, id string) error {
	rec, err := s.app.FindRecordById("routes", id)
	if err != nil {
		return fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	in := inputOf(rec)
	if err := s.app.Delete(rec); err != nil {
		return fmt.Errorf("delete route %s: %w", in.Host, err)
	}
	s.auditRoute(actor, "route.delete", in)
	s.changed()
	rerr := s.Reconcile(ctx, actor)
	s.syncPublic(ctx, actor, false)
	if rerr != nil {
		return fmt.Errorf("route deleted, but the proxy was not updated: %w", rerr)
	}
	return nil
}

func (s *Service) auditRoute(actor, action string, in RouteInput) {
	err := audit.Log(s.app, audit.Entry{Actor: actor, Action: action, Target: in.Host, Detail: map[string]any{
		"target": in.Target, "home": in.Home, "tailnet": in.Tailnet, "public": in.Public, "forwardAuth": in.ForwardAuth, "homeHttp": in.HomeHTTP, "keyedDoors": in.KeyedDoors,
	}})
	if err != nil {
		s.app.Logger().Error("audit write failed", "action", action, "error", err)
	}
}

// AppRouteSpec describes the route a deployed app gets.
type AppRouteSpec struct {
	// App is the app's slug; the name becomes <slug>.local unless Host says otherwise.
	App string
	// Host is the .local name to use; empty takes the one FreeAppHost gives.
	Host string
	// Container and Port are where the app's web port is: "immich-server", 2283.
	Container string
	Port      int
}

// AppRoutes is what the deploy flow needs from this package: "create the route, publish <route>.local".
// Service implements it; the deploy worker takes the interface so tests can fake it.
type AppRoutes interface {
	// EnsureAppRoute creates the app's home route when it has none, and returns the route either way. When every name
	// Yard would give is taken it returns ErrConflict and leaves no route behind; the deploy can continue and the
	// person picks another name later.
	EnsureAppRoute(ctx context.Context, actor string, spec AppRouteSpec) (View, error)
	// FreeAppHost is the .local name a new app gets: the first of AppHosts nobody else uses, or ErrConflict.
	FreeAppHost(ctx context.Context, app string) (string, error)
	// RemoveAppRoutes deletes every route of the app (when the app is removed).
	RemoveAppRoutes(ctx context.Context, actor, app string) error
}

var _ AppRoutes = (*Service)(nil)

// AppHosts are the .local names Yard gives an app, in order: <app>.local, then <app>-<box>.local for a network where
// another server already answers the first. yardHost is the box's own name (orchard.local).
func AppHosts(app, yardHost string) []string {
	hosts := []string{app + ".local"}
	if box := HomeLabel(yardHost); box != "" {
		hosts = append(hosts, app+"-"+box+".local")
	}
	return hosts
}

// FreeAppHost is the first of AppHosts that no route here has and nothing else on the network answers. With none free
// the error is the first name's ErrConflict.
func (s *Service) FreeAppHost(ctx context.Context, app string) (string, error) {
	yardHost, err := s.yardHost(ctx)
	if err != nil {
		return "", err
	}
	var first error
	for _, host := range AppHosts(app, yardHost) {
		taken, err := s.hostTaken(host, "")
		switch {
		case err != nil:
			return "", err
		case taken:
			err = fmt.Errorf("%w: %s already has a route", ErrConflict, host)
		case host == yardHost:
			err = fmt.Errorf("%w: %s is this server's own name", ErrConflict, host)
		default:
			err = s.checkName(ctx, host)
		}
		if err == nil {
			return host, nil
		}
		if !errors.Is(err, ErrConflict) {
			return "", err
		}
		if first == nil {
			first = err
		}
	}
	return "", first
}

// EnsureAppRoute implements AppRoutes.
func (s *Service) EnsureAppRoute(ctx context.Context, actor string, spec AppRouteSpec) (View, error) {
	if spec.App == "" || spec.Container == "" {
		return View{}, invalid("an app route needs the app and its container")
	}
	if recs, err := s.app.FindRecordsByFilter("routes", "app = {:app}", "host", 1, 0, dbx.Params{"app": spec.App}); err == nil && len(recs) > 0 {
		return s.view(recs[0], s.problems()), nil
	}
	host := spec.Host
	if host == "" {
		var err error
		if host, err = s.FreeAppHost(ctx, spec.App); err != nil {
			return View{}, err
		}
	}
	// With a home domain, suite apps are reachable over the tailnet by default.
	return s.Create(ctx, actor, RouteInput{
		Host: host, App: spec.App, Target: fmt.Sprintf("%s:%d", spec.Container, spec.Port), Home: true,
		Tailnet: s.isSuite(spec.App) && s.HomeDomainName() != "",
	})
}

// RemoveAppRoutes implements AppRoutes.
func (s *Service) RemoveAppRoutes(ctx context.Context, actor, app string) error {
	recs, err := s.app.FindRecordsByFilter("routes", "app = {:app}", "host", 0, 0, dbx.Params{"app": app})
	if err != nil {
		return err
	}
	if len(recs) == 0 {
		return nil
	}
	for _, rec := range recs {
		in := inputOf(rec)
		if err := s.app.Delete(rec); err != nil {
			return fmt.Errorf("delete route %s: %w", in.Host, err)
		}
		s.auditRoute(actor, "route.delete", in)
	}
	s.changed()
	rerr := s.Reconcile(ctx, actor)
	s.syncPublic(ctx, actor, false)
	return rerr
}
