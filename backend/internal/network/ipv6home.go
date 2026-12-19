// @file ipv6home.go
// @description The switch "Count this network's IPv6 addresses as home": the stored setting, saving it, and the hook that re-reads the home prefixes at once.
// Used by: api.go (PUT /api/yard/network/ipv6-home), service.go (Status), internal/server (the home prefix watcher).
//
// On by default, so a box that treats its LAN's IPv6 prefix as home keeps doing so. Off, no IPv6 prefix is home: only the
// private IPv4 ranges and the other fixed ranges are. The stored flag is "off" so the default is on.
package network

import (
	"context"
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/audit"
)

// IPv6HomeSetting reports whether the on-link IPv6 prefixes of the box's LAN count as home. The one place that decides it.
func IPv6HomeSetting(app core.App) bool {
	rec, err := app.FindFirstRecordByFilter("settings", "id != ''")
	if err != nil {
		return true
	}
	return !rec.GetBool("ipv6HomeOff")
}

// IPv6Home is IPv6HomeSetting for this service.
func (s *Service) IPv6Home() bool { return IPv6HomeSetting(s.app) }

// SetHomeRefresh sets what runs after the setting changes: re-read the prefixes and re-apply the proxy, Samba and apps.
func (s *Service) SetHomeRefresh(f func(ctx context.Context)) { s.homeRefresh = f }

// SetIPv6Home saves the setting, audits it and re-reads the home prefixes at once.
func (s *Service) SetIPv6Home(ctx context.Context, actor string, on bool) error {
	rec, err := s.app.FindFirstRecordByFilter("settings", "id != ''")
	if err != nil {
		return fmt.Errorf("settings: %w", err)
	}
	was := s.IPv6Home()
	rec.Set("ipv6HomeOff", !on)
	if err := s.app.Save(rec); err != nil {
		return fmt.Errorf("save settings: %w", err)
	}
	action := "network.ipv6home.on"
	if !on {
		action = "network.ipv6home.off"
	}
	if err := audit.Log(s.app, audit.Entry{Actor: actor, Action: action, Detail: map[string]any{"was": was}}); err != nil {
		s.app.Logger().Error("audit write failed", "action", action, "error", err)
	}
	if s.homeRefresh != nil {
		s.homeRefresh(ctx)
	}
	return nil
}
