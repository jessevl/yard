// @file identity.go
// @description Step 1 of the wizard: the server's name and time zone, set through hostnamed and timedated (sysbus), and the follow-up that makes Yard's own .local name and proxy config follow a new host name.
// Used by: the endpoints in api.go.
//
// The person types a display name ("Orchard"); the host name (DNS-safe, "orchard") is derived by the UI and may be
// edited. Both go to hostnamed: the static name is what <host>.local and Yard's own route use, the pretty name is
// shown to people. Everything is validated before the first call, so a bad zone does not leave the name half changed.
package firstrun

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"yard/internal/sysbus"
)

// ErrInvalidIdentity is a name or time zone the host would refuse.
var ErrInvalidIdentity = errors.New("invalid server name or time zone")

// Identity is the server's name and time zone as the host has them.
type Identity struct {
	Hostname   string `json:"hostname"`
	PrettyName string `json:"prettyName"`
	Timezone   string `json:"timezone"`
}

// IdentityView is the identity plus the time zones the host offers.
type IdentityView struct {
	Identity
	Timezones []string `json:"timezones"`
}

// Identifier reads and changes the identity.
type Identifier struct {
	bus sysbus.Bus
	// changed runs after a new host name was set, to republish Yard's .local name and rebuild the proxy config
	// (network.Service.Reconcile in production). Nil does nothing.
	changed func(ctx context.Context, actor string) error
}

// NewIdentifier returns an Identifier on bus.
func NewIdentifier(bus sysbus.Bus, changed func(ctx context.Context, actor string) error) *Identifier {
	return &Identifier{bus: bus, changed: changed}
}

// Get reads the identity and the time zones.
func (i *Identifier) Get(ctx context.Context) (IdentityView, error) {
	var v IdentityView
	var err error
	if v.Hostname, err = i.bus.Hostname(ctx); err != nil {
		return v, fmt.Errorf("host name: %w", err)
	}
	if v.PrettyName, err = i.bus.PrettyHostname(ctx); err != nil {
		return v, fmt.Errorf("display name: %w", err)
	}
	if v.Timezone, err = i.bus.Timezone(ctx); err != nil {
		return v, fmt.Errorf("time zone: %w", err)
	}
	if v.Timezones, err = i.bus.Timezones(ctx); err != nil {
		return v, err
	}
	return v, nil
}

// Set changes what differs from the host's current identity and returns the new one. A non-nil warning means the
// change was made but Yard's .local name or the proxy could not follow; the caller reports it without losing the change.
// An error wrapping ErrInvalidIdentity means nothing was changed.
func (i *Identifier) Set(ctx context.Context, actor string, want Identity) (view IdentityView, warning, err error) {
	want.Hostname = strings.ToLower(strings.TrimSpace(want.Hostname))
	want.PrettyName = strings.TrimSpace(want.PrettyName)
	cur, err := i.Get(ctx)
	if err != nil {
		return IdentityView{}, nil, err
	}
	if want.PrettyName == "" {
		want.PrettyName = cur.PrettyName
	}
	if want.Hostname == "" {
		want.Hostname = cur.Hostname
	}
	if want.Timezone == "" {
		want.Timezone = cur.Timezone
	}
	if sysbus.ValidHostname(want.Hostname) != nil {
		return IdentityView{}, nil, fmt.Errorf("%w: a host name uses letters, numbers and hyphens, up to 63 characters", ErrInvalidIdentity)
	}
	if want.PrettyName != "" && sysbus.ValidPrettyHostname(want.PrettyName) != nil {
		return IdentityView{}, nil, fmt.Errorf("%w: the name has to be 1 to 64 characters", ErrInvalidIdentity)
	}
	if !slices.Contains(cur.Timezones, want.Timezone) {
		return IdentityView{}, nil, fmt.Errorf("%w: this server does not know the time zone %q", ErrInvalidIdentity, want.Timezone)
	}

	hostChanged := want.Hostname != cur.Hostname
	if hostChanged {
		if err := i.bus.SetHostname(ctx, actor, want.Hostname); err != nil {
			return IdentityView{}, nil, err
		}
	}
	if want.PrettyName != "" && want.PrettyName != cur.PrettyName {
		if err := i.bus.SetPrettyHostname(ctx, actor, want.PrettyName); err != nil {
			return IdentityView{}, nil, err
		}
	}
	if want.Timezone != cur.Timezone {
		if err := i.bus.SetTimezone(ctx, actor, want.Timezone); err != nil {
			return IdentityView{}, nil, err
		}
	}
	if hostChanged {
		// avahi announces the name it started with; without this <new name>.local does not answer until it restarts.
		if err := i.bus.SetMDNSHostName(ctx, actor, want.Hostname); err != nil {
			warning = fmt.Errorf("saved, but avahi did not take the new name %s: %w", want.Hostname, err)
		}
	}
	if hostChanged && i.changed != nil {
		if err := i.changed(ctx, actor); err != nil {
			warning = fmt.Errorf("saved, but %s.local and the proxy were not updated: %w", want.Hostname, err)
		}
	}
	view, err = i.Get(ctx)
	return view, warning, err
}
