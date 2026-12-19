// @file publicdns.go
// @description Public names kept current through the home domain's DNS token: an A record for each public route name on a domain the token can edit, written, updated when the home's address changes and removed when the name stops being public. Only names Yard wrote are ever changed or removed.
// Used by: homedomain.go (Maintain, RemoveHome), routes.go (after a route changes), service.go (which names get DNS-01 certificates), publicstatus.go.
//
// A name is "managed" when its zone (SOA walk, as for the home record) is one the token can edit: in the provider's zone
// list when it can list zones, else the zone of the home domain itself. A managed name gets an A record (never AAAA: Yard
// learns no public IPv6 address) and its certificate over DNS-01, so port 80 is not needed for it. Any other public
// name uses the person's own record and HTTP-01.
//
// The names Yard wrote live in settings.publicDNS (JSON: host -> address and zone). Deleting uses that address too, so a
// record the person changed by hand since is left alone.
package network

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/libdns/libdns"

	"yard/internal/audit"
	"yard/internal/gate"
)

// publicRecord is an A record Yard wrote.
type publicRecord struct {
	IP   string `json:"ip"`
	Zone string `json:"zone"`
}

// nameState is what the last sync learned about one name's record.
type nameState struct {
	state   string // "ok", "pending", "manual", "error"
	err     string
	nextTry time.Time
}

// zoneEntry is the answer to "can the token edit this name's zone".
type zoneEntry struct {
	zone string
	ok   bool
	at   time.Time
	soft bool // the lookup failed: retried after a minute, and a good earlier answer is kept meanwhile
}

type publicState struct {
	mu    sync.Mutex
	names map[string]nameState
	zones map[string]zoneEntry
	// editable is the provider's zone list (listed false: it cannot say); homeZone the home domain's own zone.
	editable   []string
	listed     bool
	editableAt time.Time
	homeZone   string
	checks     map[string]PublicCheck
}

const zoneTTL = 10 * time.Minute

// publicName is a name the internet may reach.
type publicName struct {
	Host string
	// Gate: the name is the public sign-in name, not a route.
	Gate bool
}

// effectivePublic is whether a route's name faces the internet, as the proxy will serve it: public, a real name, not
// under the home domain, and for a suite app only behind the gate (suiteRules).
func (s *Service) effectivePublic(in RouteInput, home string, gateOn bool) bool {
	switch {
	case !in.Public, IsLocalName(in.Host), IsTailnetName(in.Host):
		return false
	case home != "" && (in.Host == home || strings.HasSuffix(in.Host, "."+home)):
		return false
	case s.isSuite(in.App) && !gateOn:
		return false
	}
	return true
}

// publicNames lists the names that face the internet: public routes and the sign-in name, sorted.
func (s *Service) publicNames() []publicName {
	recs, err := s.app.FindRecordsByFilter("routes", "public = true", "host", 0, 0)
	if err != nil {
		return nil
	}
	g := gate.Load(s.app)
	home := s.HomeDomainName()
	var out []publicName
	seen := map[string]bool{}
	for _, rec := range recs {
		in := inputOf(rec)
		if s.effectivePublic(in, home, g.On) && !seen[in.Host] {
			seen[in.Host] = true
			out = append(out, publicName{Host: in.Host})
		}
	}
	if g.On && g.Host != "" && !seen[g.Host] {
		out = append(out, publicName{Host: g.Host, Gate: true})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Host < out[j].Host })
	return out
}

func (s *Service) hasPublicNames() bool { return len(s.publicNames()) > 0 }

// zoneOf says whether the token can edit host's zone. Answers are cached; a failed lookup keeps the earlier good answer.
func (s *Service) zoneOf(ctx context.Context, cfg homeConfig, p DNSProvider, prov any, host string) zoneEntry {
	st := &s.pub
	now := s.opts.Now()
	st.mu.Lock()
	old, had := st.zones[host]
	if had && now.Sub(old.at) < zoneTTL && !old.soft {
		st.mu.Unlock()
		return old
	}
	if had && old.soft && now.Sub(old.at) < time.Minute {
		st.mu.Unlock()
		return old
	}
	st.mu.Unlock()

	e := zoneEntry{at: now}
	zone, err := s.editableZone(ctx, cfg, p, prov, host)
	switch {
	case err != nil && had && old.ok:
		e = old
		e.at, e.soft = now, true
	case err != nil:
		e.soft = true
	default:
		e.zone, e.ok = zone, zone != ""
	}
	st.mu.Lock()
	if st.zones == nil {
		st.zones = map[string]zoneEntry{}
	}
	st.zones[host] = e
	st.mu.Unlock()
	return e
}

// editableZone returns host's zone when the token can edit it, "" when it cannot, and an error when that is not known.
func (s *Service) editableZone(ctx context.Context, cfg homeConfig, p DNSProvider, prov any, host string) (string, error) {
	if p.ZoneIsDomain {
		return "", nil // DuckDNS: the one name of the account only, and that is the home domain, never public
	}
	zone, err := FindZone(ctx, s.opts.Resolver, host)
	if errors.Is(err, ErrNoZone) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	domains, listed, err := s.editableDomains(ctx, cfg, p, prov)
	if err != nil {
		return "", err
	}
	if listed {
		for _, d := range domains {
			if d == zone {
				return zone, nil
			}
		}
		return "", nil
	}
	// The provider cannot list zones: trust the one zone it is known to work for, the home domain's.
	hz, err := s.homeZoneOf(ctx, cfg)
	if err != nil {
		return "", err
	}
	if hz == zone {
		return zone, nil
	}
	return "", nil
}

func (s *Service) editableDomains(ctx context.Context, cfg homeConfig, p DNSProvider, prov any) ([]string, bool, error) {
	st := &s.pub
	now := s.opts.Now()
	st.mu.Lock()
	if !st.editableAt.IsZero() && now.Sub(st.editableAt) < zoneTTL {
		d, l := st.editable, st.listed
		st.mu.Unlock()
		return d, l, nil
	}
	st.mu.Unlock()
	domains, listed, err := s.listDomains(ctx, p, cfg.Creds, prov)
	if err != nil {
		return nil, false, err
	}
	st.mu.Lock()
	st.editable, st.listed, st.editableAt = domains, listed, now
	st.mu.Unlock()
	return domains, listed, nil
}

func (s *Service) homeZoneOf(ctx context.Context, cfg homeConfig) (string, error) {
	st := &s.pub
	st.mu.Lock()
	hz := st.homeZone
	st.mu.Unlock()
	if hz != "" {
		return hz, nil
	}
	zone, err := FindZone(ctx, s.opts.Resolver, cfg.Domain)
	if err != nil {
		return "", err
	}
	st.mu.Lock()
	st.homeZone = zone
	st.mu.Unlock()
	return zone, nil
}

// forgetZones drops the cached zone answers (the home domain or its credentials changed).
func (s *Service) forgetZones() {
	s.pub.mu.Lock()
	s.pub.zones, s.pub.editableAt, s.pub.homeZone = nil, time.Time{}, ""
	s.pub.mu.Unlock()
}

// managedHosts maps each public name whose zone the token can edit to that zone. It is empty without a home domain
// or when the provider cannot be built.
func (s *Service) managedHosts(ctx context.Context, cfg homeConfig, names []publicName) map[string]string {
	p, _ := cfg.provider()
	prov, err := s.opts.Provider(p, cfg.Creds)
	if err != nil {
		return map[string]string{}
	}
	zctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out := map[string]string{}
	stored := s.loadPublicDNS()
	for _, n := range names {
		e := s.zoneOf(zctx, cfg, p, prov, n.Host)
		if rec, have := stored[n.Host]; have && !e.ok && e.soft {
			// The lookup failed and nothing good is cached (after a restart): a name Yard wrote stays managed, so a
			// network blip neither deletes its record nor drops its DNS-01 certificate.
			e = zoneEntry{zone: rec.Zone, ok: true, soft: true}
		}
		if e.ok {
			out[n.Host] = e.zone
		}
	}
	return out
}

// dnsHosts are the public names that get their certificate over DNS-01 (sorted), for the proxy config.
func (s *Service) dnsHosts(ctx context.Context, cfg homeConfig) []string {
	m := s.managedHosts(ctx, cfg, s.publicNames())
	out := make([]string, 0, len(m))
	for h := range m {
		out = append(out, h)
	}
	sort.Strings(out)
	return out
}

func (s *Service) loadPublicDNS() map[string]publicRecord {
	out := map[string]publicRecord{}
	if rec, err := s.app.FindFirstRecordByFilter("settings", "id != ''"); err == nil {
		if raw := rec.GetString("publicDNS"); raw != "" {
			_ = json.Unmarshal([]byte(raw), &out)
		}
	}
	return out
}

func (s *Service) savePublicDNS(m map[string]publicRecord) {
	rec, err := s.app.FindFirstRecordByFilter("settings", "id != ''")
	if err != nil {
		return
	}
	raw := ""
	if len(m) > 0 {
		b, _ := json.Marshal(m)
		raw = string(b)
	}
	rec.Set("publicDNS", raw)
	if err := s.app.Save(rec); err != nil {
		s.app.Logger().Warn("save public DNS names", "error", err)
	}
}

// syncPublic brings the A records in line with the public names. Writes and removals are retried every ten minutes
// when they fail, at once when force.
func (s *Service) syncPublic(ctx context.Context, actor string, force bool) {
	s.pubSync.Lock()
	defer s.pubSync.Unlock()
	cfg, ok, _ := s.homeConfig()
	if !ok {
		return
	}
	p, _ := cfg.provider()
	prov, perr := s.opts.Provider(p, cfg.Creds)
	if perr != nil {
		return
	}
	names := s.publicNames()
	managed := s.managedHosts(ctx, cfg, names)
	stored := s.loadPublicDNS()
	changed := false

	// The address is learned for every public name: the ones the person points by hand are shown it too.
	var ip netip.Addr
	if len(names) > 0 {
		if a, err := netip.ParseAddr(s.PublicIP(ctx, true, force).Address); err == nil {
			ip = a
		}
	}
	now := s.opts.Now()
	st := &s.pub
	set := func(host string, n nameState) {
		st.mu.Lock()
		if st.names == nil {
			st.names = map[string]nameState{}
		}
		st.names[host] = n
		st.mu.Unlock()
	}
	get := func(host string) nameState {
		st.mu.Lock()
		defer st.mu.Unlock()
		return st.names[host]
	}
	for host, zone := range managed {
		cur, have := stored[host]
		prev := get(host)
		switch {
		case !ip.IsValid():
			if !have {
				set(host, nameState{state: "pending", err: "the public address is not known yet"})
			}
			continue
		case have && cur.IP == ip.String() && cur.Zone == zone:
			if prev.state != "ok" {
				set(host, nameState{state: "ok"})
			}
			continue
		case !force && !prev.nextTry.IsZero() && now.Before(prev.nextTry):
			continue
		}
		wctx, cancel := context.WithTimeout(ctx, 60*time.Second)
		var err error
		adopt := false
		if !have {
			// A name Yard has not written yet may already be someone's: never replace what is there.
			adopt, err = claimName(wctx, prov, zone, host, ip)
		}
		if err == nil && !adopt {
			err = writeAddress(wctx, prov, RecordTarget{Zone: zone, Name: libdns.RelativeName(host, zone+".")}, ip)
		}
		cancel()
		switch {
		case err == nil:
			stored[host] = publicRecord{IP: ip.String(), Zone: zone}
			changed = true
			set(host, nameState{state: "ok"})
			if adopt {
				s.auditPublicDNS(actor, "network.publicDNS.adopt", host, ip.String())
			} else {
				s.auditPublicDNS(actor, "network.publicDNS.write", host, ip.String())
			}
		case errors.Is(err, errManual):
			set(host, nameState{state: "manual", err: err.Error()})
		default:
			set(host, nameState{state: "error", err: err.Error(), nextTry: now.Add(10 * time.Minute)})
		}
	}
	// Names that stopped being public (or whose zone the token lost): remove what Yard wrote, and only that.
	for host, rec := range stored {
		if _, still := managed[host]; still {
			continue
		}
		if wait := get(host).nextTry; !force && !wait.IsZero() && now.Before(wait) {
			continue
		}
		if s.removePublicRecord(ctx, prov, host, rec) {
			delete(stored, host)
			changed = true
			st.mu.Lock()
			delete(st.names, host)
			st.mu.Unlock()
			s.auditPublicDNS(actor, "network.publicDNS.delete", host, rec.IP)
		} else {
			set(host, nameState{state: "error", err: "the record could not be removed at the provider", nextTry: now.Add(10 * time.Minute)})
		}
	}
	st.mu.Lock()
	for host := range st.names {
		if _, still := managed[host]; !still {
			if _, kept := stored[host]; !kept {
				delete(st.names, host)
			}
		}
	}
	st.mu.Unlock()
	if changed {
		s.savePublicDNS(stored)
	}
}

// claimName checks a name Yard has no record for before it writes one. It reports adopt when the only address there is
// already Yard's ip; any other A, AAAA or CNAME, or the zone apex, is an error and nothing is written. A provider that
// cannot read records gives errManual (the person points the name by hand).
func claimName(ctx context.Context, prov any, zone, host string, ip netip.Addr) (adopt bool, err error) {
	if host == zone {
		return false, errors.New(host + " is the top of the DNS zone: choose a name under it")
	}
	get, ok := prov.(libdns.RecordGetter)
	if !ok {
		return false, errManual
	}
	recs, err := get.GetRecords(ctx, zone+".")
	if err != nil {
		return false, fmt.Errorf("read the records of %s: %w", zone, err)
	}
	rel := libdns.RelativeName(host, zone+".")
	for _, r := range recs {
		rr := r.RR()
		if libdns.RelativeName(rr.Name, zone+".") != rel {
			continue
		}
		switch strings.ToUpper(rr.Type) {
		case "A":
			if a, perr := netip.ParseAddr(rr.Data); perr == nil && a == ip {
				adopt = true
				continue
			}
		case "AAAA", "CNAME":
		default:
			continue
		}
		return false, errors.New(host + " already has an address at the DNS provider: remove it there or choose another name")
	}
	return adopt, nil
}

// removePublicRecord deletes the A record Yard wrote for host. It reports true when the record is gone or cannot be
// removed by Yard (a provider without delete: the person is told by the log, and the name is forgotten).
func (s *Service) removePublicRecord(ctx context.Context, prov any, host string, rec publicRecord) bool {
	del, ok := prov.(libdns.RecordDeleter)
	if !ok {
		s.app.Logger().Warn("public name: this provider cannot delete records; remove the A record by hand", "host", host)
		return true
	}
	ip, err := netip.ParseAddr(rec.IP)
	if err != nil {
		return true
	}
	wctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	_, err = del.DeleteRecords(wctx, rec.Zone+".", []libdns.Record{libdns.Address{Name: libdns.RelativeName(host, rec.Zone+"."), IP: ip}})
	if err != nil {
		s.app.Logger().Warn("public name: remove the A record", "host", host, "error", err)
		return false
	}
	return true
}

// dropPublicRecords removes every record Yard wrote, before the home domain (and with it the token) goes away.
func (s *Service) dropPublicRecords(ctx context.Context, cfg homeConfig) {
	s.pubSync.Lock()
	defer s.pubSync.Unlock()
	stored := s.loadPublicDNS()
	if len(stored) == 0 {
		return
	}
	p, _ := cfg.provider()
	prov, err := s.opts.Provider(p, cfg.Creds)
	if err != nil {
		return
	}
	for host, rec := range stored {
		if s.removePublicRecord(ctx, prov, host, rec) {
			delete(stored, host)
		}
	}
	s.savePublicDNS(stored)
	s.pub.mu.Lock()
	s.pub.names = nil
	s.pub.mu.Unlock()
}

func (s *Service) auditPublicDNS(actor, action, host, ip string) {
	if err := audit.Log(s.app, audit.Entry{Actor: actor, Action: action, Target: host, Detail: map[string]any{"ip": ip}}); err != nil {
		s.app.Logger().Error("audit write failed", "action", action, "error", err)
	}
}
