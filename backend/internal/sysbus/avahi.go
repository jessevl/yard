// @file avahi.go
// @description Avahi over the host's D-Bus: resolve a .local name before claiming it, and publish address records for <host>.local and each <app>.local in one entry group.
// Used by: internal/mdns.
//
// Why D-Bus and not avahi-publish: nothing is written to the host's disk, and an entry group dies with its D-Bus connection, so a crashed Yard never leaves stale
// names on the network. The price is that names disappear while Yard is stopped; Yard republishes on start.
//
// The entry group is replaced as a whole on every PublishNames, so what the box answers is exactly the list Yard last
// sent. Records are published without reverse (PTR) entries: several names share one address, and only one name can
// own the reverse record.
package sysbus

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
)

// Avahi's D-Bus names and the constants of its API (avahi-common/defs.h).
const (
	avahiDest       = "org.freedesktop.Avahi"
	avahiPath       = dbus.ObjectPath("/")
	avahiServer     = "org.freedesktop.Avahi.Server"
	avahiGroup      = "org.freedesktop.Avahi.EntryGroup"
	avahiTimeoutErr = "org.freedesktop.Avahi.TimeoutError"

	avahiIfUnspec    int32  = -1
	avahiProtoUnspec int32  = -1
	avahiProtoInet   int32  = 0
	avahiProtoInet6  int32  = 1
	avahiNoReverse   uint32 = 16

	groupRegistering int32 = 1
	groupEstablished int32 = 2
	groupCollision   int32 = 3
	groupFailure     int32 = 4
)

// ActionSetMDNSHostName is the audit action for renaming the host in avahi.
const ActionSetMDNSHostName = "mdns.hostname"

// ActionPublishNames is the audit action for changing the published .local names.
const ActionPublishNames = "mdns.publish"

// maxPublishedNames bounds one entry group; avahi allows far more, but Yard has no use for it.
const maxPublishedNames = 200

var (
	// ErrNameTaken: another device on the network already answers a name Yard tried to publish.
	ErrNameTaken = errors.New("name already answered on the network")
	// local names are one lower-case DNS label plus .local.
	mdnsNamePattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.local$`)
)

// ValidMDNSName reports whether name is a .local name Yard will publish.
func ValidMDNSName(name string) error {
	if !mdnsNamePattern.MatchString(name) {
		return fmt.Errorf("mDNS name %q: %w", name, ErrInvalidName)
	}
	return nil
}

func validatePublish(names, addrs []string) ([]netip.Addr, error) {
	if len(names) > maxPublishedNames {
		return nil, fmt.Errorf("%d names: %w", len(names), ErrInvalidName)
	}
	seen := map[string]bool{}
	for _, n := range names {
		if err := ValidMDNSName(n); err != nil {
			return nil, err
		}
		if seen[n] {
			return nil, fmt.Errorf("mDNS name %q twice: %w", n, ErrInvalidName)
		}
		seen[n] = true
	}
	var out []netip.Addr
	for _, a := range addrs {
		ip, err := netip.ParseAddr(a)
		if err != nil || ip.IsUnspecified() || ip.IsLoopback() || ip.IsMulticast() {
			return nil, fmt.Errorf("address %q: %w", a, ErrInvalidName)
		}
		out = append(out, ip.Unmap())
	}
	if len(names) > 0 && len(out) == 0 {
		return nil, fmt.Errorf("no address to publish %d names at: %w", len(names), ErrInvalidName)
	}
	return out, nil
}

// ResolveName asks the network who answers name over mDNS. found is false when nobody does within avahi's timeout
// (about five seconds). The answer includes records Yard itself published, so callers compare it with their own
// addresses.
func (s *System) ResolveName(ctx context.Context, name string) (address string, found bool, err error) {
	if err := ValidMDNSName(name); err != nil {
		return "", false, err
	}
	var ifc, proto, aproto int32
	var gotName, addr string
	var flags uint32
	err = s.c.Call(ctx, avahiDest, avahiPath, avahiServer+".ResolveHostName",
		[]any{avahiIfUnspec, avahiProtoUnspec, name, avahiProtoUnspec, uint32(0)}, &ifc, &proto, &gotName, &aproto, &addr, &flags)
	var dbusErr dbus.Error
	if errors.As(err, &dbusErr) && dbusErr.Name == avahiTimeoutErr {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("resolve %s: %w", name, err)
	}
	return addr, true, nil
}

// SetMDNSHostName renames the host in avahi-daemon (org.freedesktop.Avahi.Server.SetHostName), so <label>.local answers
// after the system host name changed: avahi reads the name once, at start.
func (s *System) SetMDNSHostName(ctx context.Context, actor, label string) error {
	if err := ValidHostname(label); err != nil {
		return err
	}
	return s.change(actor, ActionSetMDNSHostName, label, "", false, func() error {
		err := s.c.Call(ctx, avahiDest, avahiPath, avahiServer+".SetHostName", []any{label})
		// Avahi refuses to set the name it already has ("... invalid because redundant"): that is the goal reached.
		if err != nil && strings.Contains(err.Error(), "redundant") {
			return nil
		}
		return err
	})
}

// PublishNames makes the host answer exactly names, each pointing at every address in addrs, and returns once avahi
// has probed and established them. An empty names list withdraws everything.
//
// Avahi refuses a name that is already published locally, so the old group is withdrawn before the new one is built.
// When the new set fails (a name another device answers, ErrNameTaken), the previous set is published again, so one
// bad name never takes the others off the network.
func (s *System) PublishNames(ctx context.Context, actor string, names, addrs []string) error {
	ips, err := validatePublish(names, addrs)
	if err != nil {
		return err
	}
	return s.change(actor, ActionPublishNames, strings.Join(names, ","), "", false, func() error {
		s.avahiMu.Lock()
		defer s.avahiMu.Unlock()
		if err := s.freeGroup(ctx); err != nil {
			return err
		}
		if len(names) == 0 {
			s.lastNames, s.lastIPs = nil, nil
			return nil
		}
		group, err := s.buildGroup(ctx, names, ips)
		if err != nil {
			if len(s.lastNames) > 0 {
				if prev, rerr := s.buildGroup(ctx, s.lastNames, s.lastIPs); rerr == nil {
					s.group = prev
				}
			}
			return err
		}
		s.group, s.lastNames, s.lastIPs = group, append([]string(nil), names...), ips
		return nil
	})
}

// buildGroup creates an entry group with an address record per name and address, commits it and waits for avahi to
// establish it. A group that fails is freed.
func (s *System) buildGroup(ctx context.Context, names []string, ips []netip.Addr) (dbus.ObjectPath, error) {
	var group dbus.ObjectPath
	if err := s.c.Call(ctx, avahiDest, avahiPath, avahiServer+".EntryGroupNew", nil, &group); err != nil {
		return "", fmt.Errorf("new entry group: %w", err)
	}
	fail := func(err error) (dbus.ObjectPath, error) {
		_ = s.c.Call(ctx, avahiDest, group, avahiGroup+".Free", nil)
		return "", err
	}
	for _, name := range names {
		for _, ip := range ips {
			proto := avahiProtoInet
			if ip.Is6() {
				proto = avahiProtoInet6
			}
			if err := s.c.Call(ctx, avahiDest, group, avahiGroup+".AddAddress",
				[]any{avahiIfUnspec, proto, avahiNoReverse, name, ip.String()}); err != nil {
				return fail(fmt.Errorf("add %s: %w", name, err))
			}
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

// freeGroup withdraws the current group, if any. Caller holds avahiMu.
func (s *System) freeGroup(ctx context.Context) error {
	if s.group == "" {
		return nil
	}
	old := s.group
	s.group = ""
	// A daemon that is stopped or gone took its entry groups with it: nothing is left to withdraw.
	if err := s.c.Call(ctx, avahiDest, old, avahiGroup+".Free", nil); err != nil && !avahiGone(err) {
		return fmt.Errorf("withdraw old names: %w", err)
	}
	return nil
}

// NamesPublished implements Bus.
func (s *System) NamesPublished(ctx context.Context) (bool, error) {
	s.avahiMu.Lock()
	defer s.avahiMu.Unlock()
	return s.groupLive(ctx, &s.group, len(s.lastNames) > 0)
}

// groupLive reports whether *group still answers on the network; want says whether a group should exist at all.
// A group avahi no longer knows (it restarted, or is not running) is forgotten, so the next publish does not try to
// free it and fail. A group in collision or failure is kept: it still exists, and the next publish frees it.
// Any other error (the system bus itself) is returned and the group is kept. Caller holds avahiMu.
func (s *System) groupLive(ctx context.Context, group *dbus.ObjectPath, want bool) (bool, error) {
	if *group == "" {
		return !want, nil
	}
	var state int32
	err := s.c.Call(ctx, avahiDest, *group, avahiGroup+".GetState", nil, &state)
	if avahiGone(err) {
		*group = ""
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("entry group state: %w", err)
	}
	return state == groupRegistering || state == groupEstablished, nil
}

// avahiGone reports whether err says the entry group no longer exists: avahi-daemon restarted and knows none of the
// old object paths (UnknownObject; UnknownMethod on older libdbus), it is not running (ServiceUnknown,
// NameHasNoOwner), or the path now belongs to another client.
func avahiGone(err error) bool {
	var dbusErr dbus.Error
	if !errors.As(err, &dbusErr) {
		return false
	}
	switch dbusErr.Name {
	case "org.freedesktop.DBus.Error.UnknownObject", "org.freedesktop.DBus.Error.UnknownMethod",
		"org.freedesktop.DBus.Error.ServiceUnknown", "org.freedesktop.DBus.Error.NameHasNoOwner",
		"org.freedesktop.Avahi.AccessDeniedError":
		return true
	}
	return false
}

// waitEstablished polls the group until probing ends: avahi probes for about a second before announcing.
func (s *System) waitEstablished(ctx context.Context, group dbus.ObjectPath) error {
	every := s.pollEvery
	if every == 0 {
		every = 200 * time.Millisecond
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		var state int32
		if err := s.c.Call(ctx, avahiDest, group, avahiGroup+".GetState", nil, &state); err != nil {
			return fmt.Errorf("entry group state: %w", err)
		}
		switch state {
		case groupEstablished:
			return nil
		case groupCollision:
			return fmt.Errorf("avahi reports a collision: %w", ErrNameTaken)
		case groupFailure:
			return fmt.Errorf("avahi could not register the names")
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("avahi did not establish the names in time")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(every):
		}
	}
}
