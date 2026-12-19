// @file gatesettings.go
// @description The "Sign in from the internet" setting: reading and saving it, and keeping the stored routes in step with what the proxy config enforces (a suite route is not public while the gate is off; a public one has Yard's sign-in in front while it is on).
// Used by: api.go (GET and PUT /api/yard/network/gate), service.go (reconcile).
//
// Off is the default and the only state that needs no name. Turning it off keeps the name for the next time but makes
// every suite route non-public at once, in the stored records as well as in the proxy config, so nothing a later
// turn-on could surprise anyone with stays public.
package network

import (
	"context"
	"fmt"
	"strings"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/audit"
	"yard/internal/gate"
)

// GateSettings is the setting as the API shows it.
type GateSettings struct {
	// Enabled is the switch; Host is the public sign-in name (kept while off, so turning it on again remembers it).
	Enabled bool   `json:"enabled"`
	Host    string `json:"host"`
	// URL is the sign-in address the suite apps are given, "" while off.
	URL string `json:"url"`
	// Paths are everything the name serves (gate.Allowlist), for the page to list.
	Paths []string `json:"paths"`
	// PublicRoutes are the hosts of the public routes that need the gate: every public suite route, and every public route
	// with Yard's sign-in. Turning the gate off locks them from the internet; the page warns first.
	PublicRoutes []string `json:"publicRoutes"`
}

// Gate reads the setting.
func (s *Service) Gate() GateSettings {
	out := GateSettings{Paths: allowlistLines(), PublicRoutes: s.gateDependents()}
	rec, err := s.app.FindFirstRecordByFilter("settings", "id != ''")
	if err != nil {
		return out
	}
	out.Host = strings.ToLower(strings.TrimSpace(rec.GetString("gateHost")))
	if cfg := gate.Load(s.app); cfg.On {
		out.Enabled, out.URL = true, "https://"+cfg.Host
	}
	return out
}

// gateDependents lists the public routes that stop answering the internet when the gate goes off.
func (s *Service) gateDependents() []string {
	out := []string{}
	recs, err := s.app.FindRecordsByFilter("routes", "public = true", "host", 0, 0)
	if err != nil {
		return out
	}
	for _, rec := range recs {
		if s.isSuite(rec.GetString("app")) || rec.GetBool("forwardAuth") {
			out = append(out, rec.GetString("host"))
		}
	}
	return out
}

func allowlistLines() []string {
	var out []string
	for _, r := range gate.Allowlist {
		for _, p := range r.Paths {
			out = append(out, strings.Join(r.Methods, "/")+" "+p)
		}
	}
	return out
}

// SetGate switches the gate on or off and saves the name, then reconciles. Turning it on needs a name that can get a
// certificate and is not taken by a route or by Yard itself; turning it off needs none.
func (s *Service) SetGate(ctx context.Context, actor string, enabled bool, host string) (GateSettings, error) {
	host = strings.ToLower(strings.TrimSpace(host))
	if enabled || host != "" {
		if err := ValidGateHost(host); err != nil {
			return GateSettings{}, invalid("%v", err)
		}
		if home := s.HomeDomainName(); home != "" && (host == home || strings.HasSuffix(host, "."+home)) {
			return GateSettings{}, invalid("%s is under the home domain, whose names never face the internet", host)
		}
		yard, err := s.yardHost(ctx)
		if err != nil {
			return GateSettings{}, err
		}
		if host == yard {
			return GateSettings{}, invalid("%s is Yard's own name", host)
		}
		if taken, err := s.hostTaken(host, ""); err != nil {
			return GateSettings{}, err
		} else if taken {
			return GateSettings{}, fmt.Errorf("%w: %s already has a route", ErrConflict, host)
		}
	}
	rec, err := s.app.FindFirstRecordByFilter("settings", "id != ''")
	if err != nil {
		return GateSettings{}, fmt.Errorf("settings: %w", err)
	}
	was := rec.GetBool("gateEnabled")
	rec.Set("gateEnabled", enabled)
	if enabled || host != "" {
		rec.Set("gateHost", host)
	}
	if err := s.app.Save(rec); err != nil {
		return GateSettings{}, fmt.Errorf("save settings: %w", err)
	}
	if err := audit.Log(s.app, audit.Entry{Actor: actor, Action: "network.gate", Target: host, Detail: map[string]any{"enabled": enabled, "was": was}}); err != nil {
		s.app.Logger().Error("audit write failed", "action", "network.gate", "error", err)
	}
	out := s.Gate()
	s.changed()
	rerr := s.Reconcile(ctx, actor)
	s.syncPublic(ctx, actor, false)
	if rerr != nil {
		return out, fmt.Errorf("saved, but the proxy was not updated: %w", rerr)
	}
	return out, nil
}

// syncSuiteRoutes makes the stored suite routes say what the proxy enforces: with the gate off none is public (one left
// with no way in gets At home, so it stays reachable where the person is); with it on, public ones have forward auth.
func (s *Service) syncSuiteRoutes(actor string) error {
	if len(s.opts.SuiteApps) == 0 {
		return nil
	}
	recs, err := s.app.FindRecordsByFilter("routes", "public = true", "host", 0, 0)
	if err != nil {
		return fmt.Errorf("list public routes: %w", err)
	}
	on := gate.Load(s.app).On
	for _, rec := range recs {
		if !s.isSuite(rec.GetString("app")) {
			continue
		}
		in := inputOf(rec)
		switch {
		case !on:
			rec.Set("public", false)
			rec.Set("keyedDoors", rec.GetBool("keyedDoors") && rec.GetBool("forwardAuth"))
			if !rec.GetBool("home") && !rec.GetBool("tailnet") {
				rec.Set("home", true)
			}
		case !in.ForwardAuth:
			rec.Set("forwardAuth", true)
		default:
			continue
		}
		if err := s.saveSystem(rec, actor); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) saveSystem(rec *core.Record, actor string) error {
	if err := s.app.Save(rec); err != nil {
		return fmt.Errorf("save route %s: %w", rec.GetString("host"), err)
	}
	s.auditRoute(actor, "route.update", inputOf(rec))
	return nil
}

// changed tells the owner of the suite push that public names or the sign-in name may have changed. It never blocks.
func (s *Service) changed() {
	if s.opts.OnChange != nil {
		go s.opts.OnChange()
	}
}

// SetOnChange sets the hook of Options.OnChange after New, for a service that is made later (the suite).
func (s *Service) SetOnChange(f func()) { s.opts.OnChange = f }
