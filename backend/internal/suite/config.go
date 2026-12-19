// @file config.go
// @description The optional config push of the gate (docs/api/suite-accounts.md): PUT /api/suite/config {"publicOrigins": [...], "signinUrl": "https://signin.<domain>"} tells a suite app the public names it answers at and where people sign in, so that on one of those names it can answer its sign-in URL (/api/suite/info) with the public sign-in name instead of Yard's home address. An empty or off state is sent as empty values and clears them. It also carries homeNets, the IPv6 prefixes the apps (in Docker bridge networks) cannot see for themselves; an app that predates the field answers 400, which stays "config pending". It uses the same Suite push key, the same loopback client, the same background queue per app and the same retry as the people push. An app that answers 404 predates the route and is treated as "doesn't support public sign-in": nothing is retried until the app is deployed again.
// Used by: push.go (reconcile), internal/server (the gate and route changes call ConfigChanged).
package suite

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sort"

	"yard/internal/clientip"
	"yard/internal/gate"
)

// ConfigBody is the body of PUT /api/suite/config.
type ConfigBody struct {
	PublicOrigins []string `json:"publicOrigins"`
	SigninURL     string   `json:"signinUrl"`
	// HomeNets are the IPv6 prefixes on-link on the box's LAN (clientip.LocalList). Always sent, empty when none, whatever the gate does.
	HomeNets []string `json:"homeNets"`
}

// DesiredConfig is what the app should hold now: while the gate is on, its public names (https origins of its public
// routes) and the sign-in address; otherwise both empty.
func (s *Service) DesiredConfig(a App) ConfigBody {
	out := ConfigBody{PublicOrigins: []string{}, HomeNets: append([]string{}, clientip.LocalList()...)}
	cfg := gate.Load(s.app)
	if !cfg.On {
		return out
	}
	recs, err := s.app.FindRecordsByFilter("routes", "app = {:app} && public = true", "host", 0, 0, map[string]any{"app": a.ID})
	if err != nil {
		return out
	}
	for _, r := range recs {
		if h := r.GetString("host"); h != "" {
			out.PublicOrigins = append(out.PublicOrigins, "https://"+h)
		}
	}
	sort.Strings(out.PublicOrigins)
	if len(out.PublicOrigins) > 0 {
		out.SigninURL = "https://" + cfg.Host
	}
	return out
}

// pushConfigNow sends the app its config, once, and records the outcome. It runs inside the app's background slot.
func (s *Service) pushConfigNow(ctx context.Context, a App) {
	want := s.DesiredConfig(a)
	status, raw, err := s.call(ctx, a, http.MethodPut, "/api/suite/config", want, 4<<10)
	if err == nil && status != http.StatusOK && status != http.StatusNoContent {
		err = errors.New(messageOf(raw, status))
	}
	sent, _ := json.Marshal(want)
	p := s.push
	p.mu.Lock()
	defer p.mu.Unlock()
	switch {
	case err == nil:
		delete(p.configPending, a.ID)
		delete(p.configUnsupported, a.ID)
		p.configSent[a.ID] = string(sent)
	case errors.Is(err, errUnsupported):
		p.configUnsupported[a.ID] = true
		delete(p.configPending, a.ID)
	default:
		p.configPending[a.ID] = err.Error()
		s.app.Logger().Warn("suite config push", "app", a.ID, "error", err)
	}
}

// ConfigChanged pushes every installed app whose config differs from what it last accepted: the gate was switched, its
// name changed, or a route went public or private. An app that does not support the route is left alone.
func (s *Service) ConfigChanged() {
	for _, a := range s.installedApps() {
		s.push.mu.Lock()
		skip := s.push.configUnsupported[a.ID]
		last := s.push.configSent[a.ID]
		s.push.mu.Unlock()
		want, _ := json.Marshal(s.DesiredConfig(a))
		if skip || last == string(want) {
			continue
		}
		s.push.mu.Lock()
		s.push.configPending[a.ID] = "Not sent yet"
		s.push.mu.Unlock()
		s.background(a.ID, func(ctx context.Context) { s.pushConfigNow(ctx, a) })
	}
}

// ConfigState is what Yard knows about an app's config: "ok", "pending" or "unsupported".
func (s *Service) ConfigState(app string) string {
	p := s.push
	p.mu.Lock()
	defer p.mu.Unlock()
	switch {
	case p.configUnsupported[app]:
		return "unsupported"
	case p.configPending[app] != "":
		return "pending"
	}
	return "ok"
}

// markConfigPending notes that an unreachable app still owes a config, when there is one to send or to clear.
func (s *Service) markConfigPending(a App) {
	want, _ := json.Marshal(s.DesiredConfig(a))
	s.push.mu.Lock()
	defer s.push.mu.Unlock()
	if s.push.configSent[a.ID] != string(want) && !s.push.configUnsupported[a.ID] {
		s.push.configPending[a.ID] = "Not sent yet"
	}
}
