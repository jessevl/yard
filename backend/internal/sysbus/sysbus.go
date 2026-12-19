// @file sysbus.go
// @description The second host gateway: typed calls to the host's system D-Bus (hostnamed, timedated, logind, systemd, avahi), with names validated, power actions confirmed and every change audited.
// Used by: settings (host name, time zone), hostupdates (reboot), shares and remote (service status and restarts), the Overview's system facts.
//
// There is no generic "call this D-Bus method" entry point on purpose: each thing Yard may do is a method on Bus, so a
// reviewer sees the whole surface here. Two implementations share the same gate: System (the host's bus, production)
// and Fake (tests and `YARD_HOST=fake`), so a test fails when code skips a confirmation or sends a bad name.
package sysbus

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
)

// Bus is everything Yard does over the host's system bus. Methods that change the host take an actor for the audit
// log; reboot and power-off also take the confirmation token the UI got from a typed confirmation.
type Bus interface {
	Hostname(ctx context.Context) (string, error)
	SetHostname(ctx context.Context, actor, name string) error
	// PrettyHostname is the free-form display name ("Orchard"); empty when none was set.
	PrettyHostname(ctx context.Context) (string, error)
	SetPrettyHostname(ctx context.Context, actor, pretty string) error

	Timezone(ctx context.Context) (string, error)
	SetTimezone(ctx context.Context, actor, tz string) error
	Timezones(ctx context.Context) ([]string, error)

	// NTP reads network time (available, on, in sync); SetNTP switches it.
	NTP(ctx context.Context) (NTPStatus, error)
	SetNTP(ctx context.Context, actor string, on bool) error
	// Locale is the system language (LANG); SetLocale changes it to a locale the host has generated.
	Locale(ctx context.Context) (string, error)
	SetLocale(ctx context.Context, actor, lang string) error

	Reboot(ctx context.Context, actor, confirm string) error
	PowerOff(ctx context.Context, actor, confirm string) error

	UnitStatus(ctx context.Context, unit string) (UnitStatus, error)
	// EnableUnit makes the unit start at boot (`systemctl enable`). It does not start it; callers that want it running now call StartUnit too.
	EnableUnit(ctx context.Context, actor, unit string) error
	StartUnit(ctx context.Context, actor, unit string) error
	StopUnit(ctx context.Context, actor, unit string) error
	RestartUnit(ctx context.Context, actor, unit string) error

	SystemInfo(ctx context.Context) (SystemInfo, error)

	// ResolveName asks avahi who answers a .local name; found is false when nobody does.
	ResolveName(ctx context.Context, name string) (address string, found bool, err error)
	// SetMDNSHostName tells avahi-daemon the host's new name (a label, "orchard"), because it keeps announcing the name it started with after hostnamed changes the system's.
	SetMDNSHostName(ctx context.Context, actor, label string) error
	// PublishNames makes the host answer exactly these .local names at these addresses, replacing the previous set.
	PublishNames(ctx context.Context, actor string, names, addrs []string) error
	// PublishServices makes the host announce exactly these DNS-SD services (shares in Finder, Time Machine), replacing the previous set.
	PublishServices(ctx context.Context, actor string, services []Service) error
	// NamesPublished reports whether the names PublishNames last sent are still on the network. They are not after
	// avahi-daemon restarted (an upgrade restarts it; its entry groups die with it) or withdrew them after a collision.
	// Callers that skip unchanged sets ask this first and publish again when it is false.
	NamesPublished(ctx context.Context) (bool, error)
	// ServicesPublished is NamesPublished for the services PublishServices last sent.
	ServicesPublished(ctx context.Context) (bool, error)

	Close() error
}

// UnitStatus is a systemd unit's state as `systemctl status` summarises it.
type UnitStatus struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	// LoadState is "loaded", "not-found", "masked"…
	LoadState string `json:"loadState"`
	// ActiveState is "active", "inactive", "failed", "activating"…
	ActiveState string `json:"activeState"`
	// SubState is the unit type's own state: "running", "dead", "exited"…
	SubState string `json:"subState"`
	// UnitFileState is "enabled", "disabled", "static"… or "" for a unit without a file.
	UnitFileState string `json:"unitFileState"`
	// Since is when the unit last became active; a reload does not move it. Zero when it never ran or systemd does not say.
	Since time.Time `json:"since,omitzero"`
}

// SystemInfo is what the Overview shows about the box itself.
type SystemInfo struct {
	Hostname     string    `json:"hostname"`
	OSPrettyName string    `json:"osPrettyName"`
	Kernel       string    `json:"kernel"`
	BootTime     time.Time `json:"bootTime"`
}

// Audit actions, one per kind of change.
const (
	ActionSetHostname       = "host.hostname"
	ActionSetPrettyHostname = "host.prettyname"
	ActionSetTimezone       = "host.timezone"
	ActionReboot            = "host.reboot"
	ActionPowerOff          = "host.poweroff"
	ActionEnableUnit        = "unit.enable"
	ActionStartUnit         = "unit.start"
	ActionStopUnit          = "unit.stop"
	ActionRestartUnit       = "unit.restart"
)

// Record describes one change that passed the gate, for the audit log.
type Record struct {
	Actor  string
	Action string
	// Target is what changed: the new host name or time zone, the unit; empty for reboot and power-off.
	Target   string
	Err      string
	Started  time.Time
	Duration time.Duration
}

// Options are shared by both implementations.
type Options struct {
	// Confirm checks the confirmation token for a destructive action (ActionReboot, ActionPowerOff). Nil refuses them all.
	Confirm func(token, action string) bool
	// Audit receives a record of every change that passed the gate, successful or not. Nil discards them.
	Audit func(Record)
}

var (
	// ErrNeedsConfirmation: a reboot or power-off without a valid confirmation token.
	ErrNeedsConfirmation = errors.New("this action needs a confirmation")
	// ErrInvalidName: a host name, time zone or unit name that doesn't match its pattern.
	ErrInvalidName = errors.New("invalid name")
)

var (
	// One DNS label: Yard serves itself at <hostname>.local, so a dotted name would break mDNS.
	hostnamePattern = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)
	// tz database names: "UTC", "Europe/Amsterdam", "America/Argentina/Buenos_Aires", "Etc/GMT+1".
	timezonePattern = regexp.MustCompile(`^[A-Za-z0-9_+-]+(/[A-Za-z0-9_+-]+){0,2}$`)
	// systemd unit names of the types Yard looks after, templates included ("wg-quick@wg0.service").
	unitPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9:_.\\@-]{0,240}\.(service|socket|timer|mount|target|path)$`)
)

// ValidHostname reports whether name is a host name Yard will set.
func ValidHostname(name string) error {
	if !hostnamePattern.MatchString(name) {
		return fmt.Errorf("host name %q: %w", name, ErrInvalidName)
	}
	return nil
}

// ValidPrettyHostname reports whether name is a display name hostnamed will take: 1 to 64 characters, no control characters.
func ValidPrettyHostname(name string) error {
	if n := len([]rune(name)); n < 1 || n > 64 {
		return fmt.Errorf("display name %q: %w", name, ErrInvalidName)
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return fmt.Errorf("display name %q: %w", name, ErrInvalidName)
		}
	}
	return nil
}

// ValidTimezone reports whether tz looks like a tz database name. Whether it exists is the host's answer.
func ValidTimezone(tz string) error {
	if !timezonePattern.MatchString(tz) {
		return fmt.Errorf("time zone %q: %w", tz, ErrInvalidName)
	}
	return nil
}

// ValidUnit reports whether unit is a unit name Yard may ask systemd about. A move's unit, yard-move-<id>.service, matches the pattern as it is.
func ValidUnit(unit string) error {
	if !unitPattern.MatchString(unit) || strings.Contains(unit, "..") {
		return fmt.Errorf("unit %q: %w", unit, ErrInvalidName)
	}
	return nil
}

// gate holds what both implementations share: the confirmation check and the audit hook.
type gate struct{ opts Options }

// change runs do for a change that already passed validation, checking the confirmation for destructive actions and
// auditing the outcome. Refusals are returned before anything is sent, and not audited, as in hostexec.
func (g gate) change(actor, action, target, confirm string, destructive bool, do func() error) error {
	if destructive && (confirm == "" || g.opts.Confirm == nil || !g.opts.Confirm(confirm, action)) {
		return fmt.Errorf("%s: %w", action, ErrNeedsConfirmation)
	}
	started := time.Now()
	err := do()
	if g.opts.Audit != nil {
		rec := Record{Actor: actor, Action: action, Target: target, Started: started, Duration: time.Since(started)}
		if err != nil {
			rec.Err = err.Error()
		}
		g.opts.Audit(rec)
	}
	if err != nil {
		return fmt.Errorf("%s: %w", strings.TrimSpace(action+" "+target), err)
	}
	return nil
}
