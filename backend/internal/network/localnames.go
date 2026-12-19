// @file localnames.go
// @description The switch that turns .local names off: the effective value, saving it, and the rule that it needs a home domain.
// Used by: api.go (PUT /api/yard/network/local-names), service.go (reconcile, Apply, checkName, Status), homedomain.go (RemoveHome).
//
// Off only counts while a home domain is set, so every app keeps one working address. The stored flag is "off" so the
// default is on. Yard stops announcing the names; avahi-daemon itself, the box's own <host>.local and
// the share announcements are left alone.
package network

import (
	"context"
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/audit"
)

// LocalNamesOffSetting reports whether Yard publishes no .local names: the stored flag, and only while a home domain is
// set. The one place that decides it.
func LocalNamesOffSetting(app core.App) bool {
	rec, err := app.FindFirstRecordByFilter("settings", "id != ''")
	if err != nil {
		return false
	}
	return rec.GetBool("localNamesOff") && HomeDomainSetting(app) != ""
}

// LocalNamesOff is LocalNamesOffSetting for this service.
func (s *Service) LocalNamesOff() bool { return LocalNamesOffSetting(s.app) }

// LocalNamesSettings is the answer of the setting's endpoint.
type LocalNamesSettings struct {
	// On is true while Yard announces .local names.
	On bool `json:"on"`
}

// SetLocalNames turns the announcing of .local names on or off, then reconciles. Off is refused without a home domain.
func (s *Service) SetLocalNames(ctx context.Context, actor string, on bool) (LocalNamesSettings, error) {
	rec, err := s.app.FindFirstRecordByFilter("settings", "id != ''")
	if err != nil {
		return LocalNamesSettings{}, fmt.Errorf("settings: %w", err)
	}
	if !on && HomeDomainSetting(s.app) == "" {
		return LocalNamesSettings{}, invalid("Set a home domain first: .local names can only be turned off while your apps have another address")
	}
	was := !s.LocalNamesOff()
	rec.Set("localNamesOff", !on)
	if err := s.app.Save(rec); err != nil {
		return LocalNamesSettings{}, fmt.Errorf("save settings: %w", err)
	}
	action := "network.localnames.on"
	if !on {
		action = "network.localnames.off"
	}
	if err := audit.Log(s.app, audit.Entry{Actor: actor, Action: action, Detail: map[string]any{"was": was}}); err != nil {
		s.app.Logger().Error("audit write failed", "action", action, "error", err)
	}
	out := LocalNamesSettings{On: !s.LocalNamesOff()}
	s.changed()
	if err := s.Reconcile(ctx, actor); err != nil {
		return out, fmt.Errorf("saved, but the proxy was not updated: %w", err)
	}
	return out, nil
}
