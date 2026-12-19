// @file system.go
// @description The real Bus: method calls on hostnamed, timedated, logind and systemd over the host's system bus socket.
//
// The calls go through the small caller interface, so tests can assert the exact destination, object, method and
// arguments each Bus method sends, the way hostexec tests assert argv. Connect (dial_linux.go) supplies the godbus one.
package sysbus

import (
	"context"
	"fmt"
	"net/netip"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
)

// SocketAddress is the host's system bus as mounted into the container.
const SocketAddress = "unix:path=/run/dbus/system_bus_socket"

// D-Bus names Yard talks to; nothing else is ever called.
const (
	hostnameDest  = "org.freedesktop.hostname1"
	hostnamePath  = dbus.ObjectPath("/org/freedesktop/hostname1")
	timedateDest  = "org.freedesktop.timedate1"
	timedatePath  = dbus.ObjectPath("/org/freedesktop/timedate1")
	loginDest     = "org.freedesktop.login1"
	loginPath     = dbus.ObjectPath("/org/freedesktop/login1")
	loginManager  = "org.freedesktop.login1.Manager"
	systemdDest   = "org.freedesktop.systemd1"
	systemdPath   = dbus.ObjectPath("/org/freedesktop/systemd1")
	systemdMgr    = "org.freedesktop.systemd1.Manager"
	systemdUnit   = "org.freedesktop.systemd1.Unit"
	propertiesGet = "org.freedesktop.DBus.Properties.Get"
	propertiesAll = "org.freedesktop.DBus.Properties.GetAll"
)

// caller sends one method call and stores its reply in out (nothing is stored when out is empty).
type caller interface {
	Call(ctx context.Context, dest string, path dbus.ObjectPath, method string, args []any, out ...any) error
}

// godbusCaller is the caller over a godbus connection.
type godbusCaller struct{ conn *dbus.Conn }

func (g godbusCaller) Call(ctx context.Context, dest string, path dbus.ObjectPath, method string, args []any, out ...any) error {
	call := g.conn.Object(dest, path).CallWithContext(ctx, method, 0, args...)
	if call.Err != nil {
		return call.Err
	}
	if len(out) == 0 {
		return nil
	}
	return call.Store(out...)
}

// System is the Bus on the host's system bus.
type System struct {
	gate
	c     caller
	close func() error

	// Avahi: the entry group holding the published .local names and what it was built from (avahi.go).
	avahiMu      sync.Mutex
	group        dbus.ObjectPath
	svcGroup     dbus.ObjectPath
	lastServices []Service
	lastNames    []string
	lastIPs      []netip.Addr
	pollEvery    time.Duration
}

var _ Bus = (*System)(nil)

func newSystem(c caller, opts Options, closeFn func() error) *System {
	return &System{gate: gate{opts: opts}, c: c, close: closeFn}
}

// Close closes the bus connection.
func (s *System) Close() error {
	if s.close == nil {
		return nil
	}
	return s.close()
}

func (s *System) prop(ctx context.Context, dest string, path dbus.ObjectPath, iface, name string) (dbus.Variant, error) {
	var v dbus.Variant
	if err := s.c.Call(ctx, dest, path, propertiesGet, []any{iface, name}, &v); err != nil {
		return v, fmt.Errorf("read %s.%s: %w", iface, name, err)
	}
	return v, nil
}

func (s *System) stringProp(ctx context.Context, dest string, path dbus.ObjectPath, iface, name string) (string, error) {
	v, err := s.prop(ctx, dest, path, iface, name)
	if err != nil {
		return "", err
	}
	str, ok := v.Value().(string)
	if !ok {
		return "", fmt.Errorf("read %s.%s: got %s, want a string", iface, name, v.Signature())
	}
	return str, nil
}

// Hostname is the static host name (/etc/hostname), the one Yard sets and shows.
func (s *System) Hostname(ctx context.Context) (string, error) {
	return s.stringProp(ctx, hostnameDest, hostnamePath, hostnameDest, "StaticHostname")
}

// SetHostname sets the static and the running host name, so the change shows at once and survives a reboot.
func (s *System) SetHostname(ctx context.Context, actor, name string) error {
	if err := ValidHostname(name); err != nil {
		return err
	}
	return s.change(actor, ActionSetHostname, name, "", false, func() error {
		// interactive=false: Yard is root on the bus, and there is no one to answer a polkit prompt.
		if err := s.c.Call(ctx, hostnameDest, hostnamePath, hostnameDest+".SetStaticHostname", []any{name, false}); err != nil {
			return err
		}
		return s.c.Call(ctx, hostnameDest, hostnamePath, hostnameDest+".SetHostname", []any{name, false})
	})
}

// PrettyHostname is the display name from hostnamed; empty when none was set.
func (s *System) PrettyHostname(ctx context.Context) (string, error) {
	return s.stringProp(ctx, hostnameDest, hostnamePath, hostnameDest, "PrettyHostname")
}

// SetPrettyHostname sets the display name people see ("Orchard"); the static name stays the DNS-safe one.
func (s *System) SetPrettyHostname(ctx context.Context, actor, pretty string) error {
	if err := ValidPrettyHostname(pretty); err != nil {
		return err
	}
	return s.change(actor, ActionSetPrettyHostname, pretty, "", false, func() error {
		return s.c.Call(ctx, hostnameDest, hostnamePath, hostnameDest+".SetPrettyHostname", []any{pretty, false})
	})
}

// Timezone is the host's time zone ("Europe/Amsterdam").
func (s *System) Timezone(ctx context.Context) (string, error) {
	return s.stringProp(ctx, timedateDest, timedatePath, timedateDest, "Timezone")
}

// SetTimezone sets the host's time zone; timedated refuses names it doesn't know.
func (s *System) SetTimezone(ctx context.Context, actor, tz string) error {
	if err := ValidTimezone(tz); err != nil {
		return err
	}
	return s.change(actor, ActionSetTimezone, tz, "", false, func() error {
		return s.c.Call(ctx, timedateDest, timedatePath, timedateDest+".SetTimezone", []any{tz, false})
	})
}

// Timezones lists the time zones the host knows.
func (s *System) Timezones(ctx context.Context) ([]string, error) {
	var zones []string
	if err := s.c.Call(ctx, timedateDest, timedatePath, timedateDest+".ListTimezones", nil, &zones); err != nil {
		return nil, fmt.Errorf("list time zones: %w", err)
	}
	return zones, nil
}

// Reboot restarts the host. It needs a confirmation token.
func (s *System) Reboot(ctx context.Context, actor, confirm string) error {
	return s.change(actor, ActionReboot, "", confirm, true, func() error {
		return s.c.Call(ctx, loginDest, loginPath, loginManager+".Reboot", []any{false})
	})
}

// PowerOff shuts the host down. It needs a confirmation token.
func (s *System) PowerOff(ctx context.Context, actor, confirm string) error {
	return s.change(actor, ActionPowerOff, "", confirm, true, func() error {
		return s.c.Call(ctx, loginDest, loginPath, loginManager+".PowerOff", []any{false})
	})
}

// UnitStatus reads a unit's state. LoadUnit, unlike GetUnit, answers for units that aren't loaded too, so a stopped
// or missing service reads as inactive or not-found instead of an error.
func (s *System) UnitStatus(ctx context.Context, unit string) (UnitStatus, error) {
	if err := ValidUnit(unit); err != nil {
		return UnitStatus{}, err
	}
	var path dbus.ObjectPath
	if err := s.c.Call(ctx, systemdDest, systemdPath, systemdMgr+".LoadUnit", []any{unit}, &path); err != nil {
		return UnitStatus{}, fmt.Errorf("load unit %s: %w", unit, err)
	}
	var props map[string]dbus.Variant
	if err := s.c.Call(ctx, systemdDest, path, propertiesAll, []any{systemdUnit}, &props); err != nil {
		return UnitStatus{}, fmt.Errorf("unit %s: %w", unit, err)
	}
	str := func(k string) string {
		v, _ := props[k].Value().(string)
		return v
	}
	// ActiveEnterTimestamp is in microseconds since the epoch, 0 for never.
	var since time.Time
	if usec, _ := props["ActiveEnterTimestamp"].Value().(uint64); usec > 0 {
		since = time.UnixMicro(int64(usec)).UTC()
	}
	return UnitStatus{
		Since:         since,
		Name:          unit,
		Description:   str("Description"),
		LoadState:     str("LoadState"),
		ActiveState:   str("ActiveState"),
		SubState:      str("SubState"),
		UnitFileState: str("UnitFileState"),
	}, nil
}

// EnableUnit enables the unit for boot: EnableUnitFiles, then a daemon reload so systemd sees the new links, as `systemctl enable` does.
func (s *System) EnableUnit(ctx context.Context, actor, unit string) error {
	if err := ValidUnit(unit); err != nil {
		return err
	}
	return s.change(actor, ActionEnableUnit, unit, "", false, func() error {
		var carries bool
		var changes []struct{ Type, Name, Dest string } // a(sss)
		// runtime=false (persistent), force=false (never replace a link the person made).
		if err := s.c.Call(ctx, systemdDest, systemdPath, systemdMgr+".EnableUnitFiles", []any{[]string{unit}, false, false}, &carries, &changes); err != nil {
			return err
		}
		return s.c.Call(ctx, systemdDest, systemdPath, systemdMgr+".Reload", nil)
	})
}

// StartUnit queues a start job ("replace" mode, as systemctl does). It returns once systemd accepted the job; callers
// that need the outcome read UnitStatus.
func (s *System) StartUnit(ctx context.Context, actor, unit string) error {
	return s.unitJob(ctx, actor, ActionStartUnit, "StartUnit", unit)
}

// StopUnit queues a stop job.
func (s *System) StopUnit(ctx context.Context, actor, unit string) error {
	return s.unitJob(ctx, actor, ActionStopUnit, "StopUnit", unit)
}

// RestartUnit queues a restart job.
func (s *System) RestartUnit(ctx context.Context, actor, unit string) error {
	return s.unitJob(ctx, actor, ActionRestartUnit, "RestartUnit", unit)
}

func (s *System) unitJob(ctx context.Context, actor, action, method, unit string) error {
	if err := ValidUnit(unit); err != nil {
		return err
	}
	return s.change(actor, action, unit, "", false, func() error {
		var job dbus.ObjectPath
		return s.c.Call(ctx, systemdDest, systemdPath, systemdMgr+"."+method, []any{unit, "replace"}, &job)
	})
}

// SystemInfo reads the host name, OS and kernel from hostnamed and the boot time from systemd.
func (s *System) SystemInfo(ctx context.Context) (SystemInfo, error) {
	var info SystemInfo
	var err error
	if info.Hostname, err = s.Hostname(ctx); err != nil {
		return info, err
	}
	if info.OSPrettyName, err = s.stringProp(ctx, hostnameDest, hostnamePath, hostnameDest, "OperatingSystemPrettyName"); err != nil {
		return info, err
	}
	if info.Kernel, err = s.stringProp(ctx, hostnameDest, hostnamePath, hostnameDest, "KernelRelease"); err != nil {
		return info, err
	}
	// KernelTimestamp is the wall-clock time the kernel started, in microseconds since the epoch.
	v, err := s.prop(ctx, systemdDest, systemdPath, systemdMgr, "KernelTimestamp")
	if err != nil {
		return info, err
	}
	usec, ok := v.Value().(uint64)
	if !ok {
		return info, fmt.Errorf("read KernelTimestamp: got %s, want uint64", v.Signature())
	}
	info.BootTime = time.UnixMicro(int64(usec)).UTC()
	return info, nil
}
