// @file avahi_services.go
// @description Avahi service records over the host's D-Bus: the DNS-SD announcements that make shares show up in Finder (_smb._tcp, _device-info._tcp) and offer Time Machine (_adisk._tcp).
// Used by: internal/shares.
//
// Kept apart from the address records of avahi.go: they live in their own entry group, so republishing the shares
// never drops the app names (and the other way round). Like the names, the group is replaced as a whole and belongs
// to Yard's D-Bus connection, so a stopped Yard leaves nothing behind on the network.
//
// Only the three service types shares need are accepted: a typed surface, not "publish anything".
package sysbus

import (
	"context"
	"fmt"
	"strings"

	"github.com/godbus/dbus/v5"
)

// ActionPublishServices is the audit action for changing the announced services.
const ActionPublishServices = "mdns.services"

// Service types shares announce.
const (
	ServiceSMB         = "_smb._tcp"
	ServiceDeviceInfo  = "_device-info._tcp"
	ServiceTimeMachine = "_adisk._tcp"
)

var allowedServiceTypes = map[string]bool{ServiceSMB: true, ServiceDeviceInfo: true, ServiceTimeMachine: true}

// maxServices bounds one entry group.
const maxServices = 64

// Service is one DNS-SD service instance the box announces.
type Service struct {
	// Name is the instance name people see in Finder ("orchard").
	Name string `json:"name"`
	// Type is one of ServiceSMB, ServiceDeviceInfo, ServiceTimeMachine.
	Type string `json:"type"`
	Port uint16 `json:"port"`
	// Text holds the TXT record's "key=value" strings.
	Text []string `json:"text"`
}

func hasControl(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f })
}

// ValidService reports whether s is a service Yard will announce.
func ValidService(s Service) error {
	if !allowedServiceTypes[s.Type] {
		return fmt.Errorf("service type %q: %w", s.Type, ErrInvalidName)
	}
	if s.Name == "" || len(s.Name) > 63 || hasControl(s.Name) {
		return fmt.Errorf("service name %q: %w", s.Name, ErrInvalidName)
	}
	for _, t := range s.Text {
		if len(t) > 255 || !strings.Contains(t, "=") || hasControl(t) {
			return fmt.Errorf("service text %q: %w", t, ErrInvalidName)
		}
	}
	return nil
}

func validateServices(services []Service) error {
	if len(services) > maxServices {
		return fmt.Errorf("%d services: %w", len(services), ErrInvalidName)
	}
	seen := map[string]bool{}
	for _, s := range services {
		if err := ValidService(s); err != nil {
			return err
		}
		k := s.Type + "\x00" + s.Name
		if seen[k] {
			return fmt.Errorf("service %s %q twice: %w", s.Type, s.Name, ErrInvalidName)
		}
		seen[k] = true
	}
	return nil
}

func serviceTargets(services []Service) string {
	var out []string
	for _, s := range services {
		out = append(out, s.Type+" "+s.Name)
	}
	return strings.Join(out, ",")
}

// PublishServices makes the host announce exactly these services, replacing the previous set; an empty list withdraws
// them all. When the new set fails, the previous one is announced again.
func (s *System) PublishServices(ctx context.Context, actor string, services []Service) error {
	if err := validateServices(services); err != nil {
		return err
	}
	return s.change(actor, ActionPublishServices, serviceTargets(services), "", false, func() error {
		s.avahiMu.Lock()
		defer s.avahiMu.Unlock()
		if s.svcGroup != "" {
			old := s.svcGroup
			s.svcGroup = ""
			if err := s.c.Call(ctx, avahiDest, old, avahiGroup+".Free", nil); err != nil {
				return fmt.Errorf("withdraw old services: %w", err)
			}
		}
		if len(services) == 0 {
			s.lastServices = nil
			return nil
		}
		group, err := s.buildServiceGroup(ctx, services)
		if err != nil {
			if len(s.lastServices) > 0 {
				if prev, rerr := s.buildServiceGroup(ctx, s.lastServices); rerr == nil {
					s.svcGroup = prev
				}
			}
			return err
		}
		s.svcGroup, s.lastServices = group, append([]Service(nil), services...)
		return nil
	})
}

// ServicesPublished implements Bus.
func (s *System) ServicesPublished(ctx context.Context) (bool, error) {
	s.avahiMu.Lock()
	defer s.avahiMu.Unlock()
	return s.groupLive(ctx, &s.svcGroup, len(s.lastServices) > 0)
}

func (s *System) buildServiceGroup(ctx context.Context, services []Service) (dbus.ObjectPath, error) {
	var group dbus.ObjectPath
	if err := s.c.Call(ctx, avahiDest, avahiPath, avahiServer+".EntryGroupNew", nil, &group); err != nil {
		return "", fmt.Errorf("new entry group: %w", err)
	}
	fail := func(err error) (dbus.ObjectPath, error) {
		_ = s.c.Call(ctx, avahiDest, group, avahiGroup+".Free", nil)
		return "", err
	}
	for _, svc := range services {
		txt := make([][]byte, 0, len(svc.Text))
		for _, t := range svc.Text {
			txt = append(txt, []byte(t))
		}
		// Empty domain and host: avahi uses .local and this machine.
		if err := s.c.Call(ctx, avahiDest, group, avahiGroup+".AddService",
			[]any{avahiIfUnspec, avahiProtoUnspec, uint32(0), svc.Name, svc.Type, "", "", svc.Port, txt}); err != nil {
			return fail(fmt.Errorf("add %s %s: %w", svc.Type, svc.Name, err))
		}
	}
	if err := s.c.Call(ctx, avahiDest, group, avahiGroup+".Commit", nil); err != nil {
		return fail(fmt.Errorf("commit: %w", err))
	}
	if err := s.waitEstablished(ctx, group); err != nil {
		return fail(err)
	}
	return group, nil
}

// ServiceKey is a stable string for a set of services, so callers can skip republishing an unchanged set (a republish
// makes the names flicker on the network while avahi probes).
func ServiceKey(services []Service) string {
	var b strings.Builder
	for _, s := range services {
		fmt.Fprintf(&b, "%s|%s|%d|%s\n", s.Type, s.Name, s.Port, strings.Join(s.Text, "\x1f"))
	}
	return b.String()
}
