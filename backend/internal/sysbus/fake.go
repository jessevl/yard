// @file fake.go
// @description A stateful Bus for tests and `YARD_HOST=fake`: the "orchard" example box, which remembers changes and records every call.
// Used by: tests in every package that uses sysbus; internal/fakehost (development).
package sysbus

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
)

// Call is one call the fake received after validation.
type Call struct {
	Method string
	// Args are the method's arguments after the context, without the confirmation token.
	Args  []string
	Actor string
}

// fakeBoot is when the orchard box started.
var fakeBoot = time.Date(2026, 10, 1, 7, 12, 4, 0, time.UTC)

// FakeUnits are the services the orchard box runs, as `systemctl status` would report them.
func FakeUnits() map[string]UnitStatus {
	unit := func(name, desc, active, sub, file string) UnitStatus {
		return UnitStatus{Name: name, Description: desc, LoadState: "loaded", ActiveState: active, SubState: sub, UnitFileState: file}
	}
	docker := unit("docker.service", "Docker Application Container Engine", "active", "running", "enabled")
	docker.Since = fakeBoot.Add(16 * time.Second)
	return map[string]UnitStatus{
		"docker.service":              docker,
		"ssh.service":                 unit("ssh.service", "OpenBSD Secure Shell server", "active", "running", "enabled"),
		"smbd.service":                unit("smbd.service", "Samba SMB Daemon", "active", "running", "enabled"),
		"nmbd.service":                unit("nmbd.service", "Samba NMB Daemon", "active", "running", "enabled"),
		"avahi-daemon.service":        unit("avahi-daemon.service", "Avahi mDNS/DNS-SD Stack", "active", "running", "enabled"),
		"wsdd2.service":               unit("wsdd2.service", "WSD/LLMNR Discovery/Name Service Daemon", "inactive", "dead", "disabled"),
		"tailscaled.service":          unit("tailscaled.service", "Tailscale node agent", "active", "running", "enabled"),
		"unattended-upgrades.service": unit("unattended-upgrades.service", "Unattended Upgrades Shutdown", "active", "running", "enabled"),
		"apt-daily-upgrade.timer":     unit("apt-daily-upgrade.timer", "Daily apt upgrade and clean activities", "active", "waiting", "enabled"),
	}
}

// Fake is an in-memory Bus.
type Fake struct {
	gate
	mu       sync.Mutex
	hostname string
	pretty   string
	timezone string
	zones    []string
	units    map[string]UnitStatus
	info     SystemInfo
	calls    []Call
	// lan holds names other devices answer; published and publishedAddrs are what the box announces (avahi.go).
	lan            map[string]string
	published      []string
	publishedAddrs []string
	services       []Service
	// namesLost and servicesLost: avahi restarted (RestartAvahi) and dropped what the box published, until the next
	// successful publish.
	namesLost, servicesLost bool
	// Power is "" while the box runs, then "reboot" or "poweroff".
	power  string
	ntp    bool
	locale string
}

var _ Bus = (*Fake)(nil)

// NewFake returns the orchard box: Ubuntu 24.04.3 LTS in Europe/Amsterdam, booted on 2026-10-01.
func NewFake(opts Options) *Fake {
	return &Fake{
		gate:     gate{opts: opts},
		hostname: "orchard",
		pretty:   "Orchard",
		timezone: "Europe/Amsterdam",
		ntp:      true,
		locale:   "en_US.UTF-8",
		zones: []string{
			"America/Los_Angeles", "America/New_York", "America/Sao_Paulo", "Asia/Kolkata", "Asia/Tokyo",
			"Australia/Sydney", "Europe/Amsterdam", "Europe/Berlin", "Europe/London", "Europe/Paris", "UTC",
		},
		units: FakeUnits(),
		info: SystemInfo{
			OSPrettyName: "Ubuntu 24.04.3 LTS",
			Kernel:       "6.8.0-85-generic",
			BootTime:     fakeBoot,
		},
	}
}

// Calls returns the calls that passed validation, in order.
func (f *Fake) Calls() []Call {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

// Power reports "" while the fake box runs, or the last power action it accepted.
func (f *Fake) Power() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.power
}

// SetUnit adds or replaces a unit, for tests that need a failed or missing service.
func (f *Fake) SetUnit(u UnitStatus) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.units[u.Name] = u
}

// Boot makes the box look freshly started at the given time: the boot time, Docker's start and the power state.
func (f *Fake) Boot(at time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.power, f.info.BootTime = "", at
	d := f.units["docker.service"]
	d.Since = at
	f.units[d.Name] = d
}

func (f *Fake) record(method, actor string, args ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, Call{Method: method, Args: args, Actor: actor})
}

// Close implements Bus.
func (f *Fake) Close() error { return nil }

// Hostname implements Bus.
func (f *Fake) Hostname(context.Context) (string, error) {
	f.record("Hostname", "")
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.hostname, nil
}

// SetHostname implements Bus.
func (f *Fake) SetHostname(_ context.Context, actor, name string) error {
	if err := ValidHostname(name); err != nil {
		return err
	}
	return f.change(actor, ActionSetHostname, name, "", false, func() error {
		f.record("SetHostname", actor, name)
		f.mu.Lock()
		defer f.mu.Unlock()
		f.hostname = name
		return nil
	})
}

// PrettyHostname implements Bus.
func (f *Fake) PrettyHostname(context.Context) (string, error) {
	f.record("PrettyHostname", "")
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.pretty, nil
}

// SetPrettyHostname implements Bus.
func (f *Fake) SetPrettyHostname(_ context.Context, actor, pretty string) error {
	if err := ValidPrettyHostname(pretty); err != nil {
		return err
	}
	return f.change(actor, ActionSetPrettyHostname, pretty, "", false, func() error {
		f.record("SetPrettyHostname", actor, pretty)
		f.mu.Lock()
		defer f.mu.Unlock()
		f.pretty = pretty
		return nil
	})
}

// Timezone implements Bus.
func (f *Fake) Timezone(context.Context) (string, error) {
	f.record("Timezone", "")
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.timezone, nil
}

// SetTimezone implements Bus. Like timedated, it refuses a zone it doesn't list.
func (f *Fake) SetTimezone(_ context.Context, actor, tz string) error {
	if err := ValidTimezone(tz); err != nil {
		return err
	}
	return f.change(actor, ActionSetTimezone, tz, "", false, func() error {
		f.record("SetTimezone", actor, tz)
		f.mu.Lock()
		defer f.mu.Unlock()
		if !slices.Contains(f.zones, tz) {
			return fmt.Errorf("invalid or not installed time zone %q", tz)
		}
		f.timezone = tz
		return nil
	})
}

// Timezones implements Bus.
func (f *Fake) Timezones(context.Context) ([]string, error) {
	f.record("Timezones", "")
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.zones), nil
}

// Reboot implements Bus.
func (f *Fake) Reboot(_ context.Context, actor, confirm string) error {
	return f.powerAction(ActionReboot, "Reboot", "reboot", actor, confirm)
}

// PowerOff implements Bus.
func (f *Fake) PowerOff(_ context.Context, actor, confirm string) error {
	return f.powerAction(ActionPowerOff, "PowerOff", "poweroff", actor, confirm)
}

func (f *Fake) powerAction(action, method, state, actor, confirm string) error {
	return f.change(actor, action, "", confirm, true, func() error {
		f.record(method, actor)
		f.mu.Lock()
		defer f.mu.Unlock()
		f.power = state
		return nil
	})
}

// UnitStatus implements Bus. An unknown unit reads as not-found, as systemd's LoadUnit reports it.
func (f *Fake) UnitStatus(_ context.Context, unit string) (UnitStatus, error) {
	if err := ValidUnit(unit); err != nil {
		return UnitStatus{}, err
	}
	f.record("UnitStatus", "", unit)
	f.mu.Lock()
	defer f.mu.Unlock()
	if u, ok := f.units[unit]; ok {
		return u, nil
	}
	return UnitStatus{Name: unit, LoadState: "not-found", ActiveState: "inactive", SubState: "dead"}, nil
}

// EnableUnit implements Bus. Like systemd, it refuses a unit that has no file.
func (f *Fake) EnableUnit(_ context.Context, actor, unit string) error {
	if err := ValidUnit(unit); err != nil {
		return err
	}
	return f.change(actor, ActionEnableUnit, unit, "", false, func() error {
		f.record("EnableUnit", actor, unit)
		f.mu.Lock()
		defer f.mu.Unlock()
		u, ok := f.units[unit]
		if !ok || u.LoadState != "loaded" {
			return fmt.Errorf("unit %s not found", unit)
		}
		u.UnitFileState = "enabled"
		f.units[unit] = u
		return nil
	})
}

// StartUnit implements Bus.
func (f *Fake) StartUnit(_ context.Context, actor, unit string) error {
	return f.unitJob(ActionStartUnit, "StartUnit", actor, unit, "active", "running")
}

// StopUnit implements Bus.
func (f *Fake) StopUnit(_ context.Context, actor, unit string) error {
	return f.unitJob(ActionStopUnit, "StopUnit", actor, unit, "inactive", "dead")
}

// RestartUnit implements Bus.
func (f *Fake) RestartUnit(_ context.Context, actor, unit string) error {
	return f.unitJob(ActionRestartUnit, "RestartUnit", actor, unit, "active", "running")
}

func (f *Fake) unitJob(action, method, actor, unit, active, sub string) error {
	if err := ValidUnit(unit); err != nil {
		return err
	}
	return f.change(actor, action, unit, "", false, func() error {
		f.record(method, actor, unit)
		f.mu.Lock()
		defer f.mu.Unlock()
		u, ok := f.units[unit]
		if !ok {
			return fmt.Errorf("unit %s not found", unit)
		}
		u.ActiveState, u.SubState = active, sub
		f.units[unit] = u
		return nil
	})
}

// SystemInfo implements Bus.
func (f *Fake) SystemInfo(context.Context) (SystemInfo, error) {
	f.record("SystemInfo", "")
	f.mu.Lock()
	defer f.mu.Unlock()
	info := f.info
	info.Hostname = f.hostname
	return info, nil
}

// SetLANName makes the fake network answer name at addr, as if another device announced it. An empty addr removes it.
func (f *Fake) SetLANName(name, addr string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.lan == nil {
		f.lan = map[string]string{}
	}
	if addr == "" {
		delete(f.lan, name)
		return
	}
	f.lan[name] = addr
}

// PublishedNames returns the names the box currently publishes, sorted, and the addresses they point at.
func (f *Fake) PublishedNames() (names, addrs []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	names = slices.Clone(f.published)
	slices.Sort(names)
	return names, slices.Clone(f.publishedAddrs)
}

// ResolveName implements Bus. Names the box publishes itself answer too, as they do on a real network.
func (f *Fake) ResolveName(_ context.Context, name string) (string, bool, error) {
	if err := ValidMDNSName(name); err != nil {
		return "", false, err
	}
	f.record("ResolveName", "", name)
	f.mu.Lock()
	defer f.mu.Unlock()
	if addr, ok := f.lan[name]; ok {
		return addr, true, nil
	}
	if slices.Contains(f.published, name) && len(f.publishedAddrs) > 0 {
		return f.publishedAddrs[0], true, nil
	}
	return "", false, nil
}

// SetMDNSHostName implements Bus.
func (f *Fake) SetMDNSHostName(_ context.Context, actor, label string) error {
	if err := ValidHostname(label); err != nil {
		return err
	}
	return f.change(actor, ActionSetMDNSHostName, label, "", false, func() error {
		f.record("SetMDNSHostName", actor, label)
		return nil
	})
}

// PublishNames implements Bus. Like avahi, it refuses a name another device answers (ErrNameTaken), and then keeps
// the previous set.
func (f *Fake) PublishNames(_ context.Context, actor string, names, addrs []string) error {
	if _, err := validatePublish(names, addrs); err != nil {
		return err
	}
	return f.change(actor, ActionPublishNames, strings.Join(names, ","), "", false, func() error {
		f.record("PublishNames", actor, append(slices.Clone(names), "@"+strings.Join(addrs, ","))...)
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, n := range names {
			if other, ok := f.lan[n]; ok {
				return fmt.Errorf("%s is answered by %s: %w", n, other, ErrNameTaken)
			}
		}
		f.published, f.publishedAddrs = slices.Clone(names), slices.Clone(addrs)
		f.namesLost = false
		return nil
	})
}

// PublishServices implements Bus.
func (f *Fake) PublishServices(_ context.Context, actor string, services []Service) error {
	if err := validateServices(services); err != nil {
		return err
	}
	return f.change(actor, ActionPublishServices, serviceTargets(services), "", false, func() error {
		f.record("PublishServices", actor, serviceTargets(services))
		f.mu.Lock()
		defer f.mu.Unlock()
		f.services = slices.Clone(services)
		f.servicesLost = false
		return nil
	})
}

// PublishedServices returns the services the box currently announces.
func (f *Fake) PublishedServices() []Service {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.services)
}

// RestartAvahi drops everything the box publishes, as a restart of avahi-daemon does to its entry groups.
func (f *Fake) RestartAvahi() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.namesLost = f.namesLost || len(f.published) > 0
	f.servicesLost = f.servicesLost || len(f.services) > 0
	f.published, f.publishedAddrs, f.services = nil, nil, nil
}

// NamesPublished implements Bus.
func (f *Fake) NamesPublished(context.Context) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return !f.namesLost, nil
}

// ServicesPublished implements Bus.
func (f *Fake) ServicesPublished(context.Context) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return !f.servicesLost, nil
}
