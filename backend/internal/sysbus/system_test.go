// @file system_test.go
// @description Tests for the real Bus against a recording caller: the exact destination, object, method and arguments each call sends.
package sysbus

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

// recCaller records calls and answers from canned reply bodies keyed by "path method args".
type recCaller struct {
	sent    []string
	replies map[string][]any
	fail    map[string]error
}

func (r *recCaller) Call(_ context.Context, dest string, path dbus.ObjectPath, method string, args []any, out ...any) error {
	if !strings.HasPrefix(string(path), "/org/freedesktop/") || !strings.HasPrefix(dest, "org.freedesktop.") {
		return fmt.Errorf("unexpected destination %s %s", dest, path)
	}
	k := fmt.Sprintf("%s %s %v", path, method, args)
	r.sent = append(r.sent, k)
	if err := r.fail[k]; err != nil {
		return err
	}
	if len(out) == 0 {
		return nil
	}
	body, ok := r.replies[k]
	if !ok {
		return fmt.Errorf("no reply for %q", k)
	}
	return dbus.Store(body, out...)
}

func prop(path, iface, name string, v any) (string, []any) {
	return fmt.Sprintf("%s %s [%s %s]", path, propertiesGet, iface, name), []any{dbus.MakeVariant(v)}
}

func newRec(pairs ...any) *recCaller {
	r := &recCaller{replies: map[string][]any{}, fail: map[string]error{}}
	for i := 0; i < len(pairs); i += 2 {
		r.replies[pairs[i].(string)] = pairs[i+1].([]any)
	}
	return r
}

func TestSystemReads(t *testing.T) {
	ctx := context.Background()
	boot := time.Date(2026, 10, 1, 7, 12, 4, 0, time.UTC)
	k1, v1 := prop("/org/freedesktop/hostname1", hostnameDest, "StaticHostname", "orchard")
	k2, v2 := prop("/org/freedesktop/hostname1", hostnameDest, "OperatingSystemPrettyName", "Ubuntu 24.04.3 LTS")
	k3, v3 := prop("/org/freedesktop/hostname1", hostnameDest, "KernelRelease", "6.8.0-85-generic")
	k4, v4 := prop("/org/freedesktop/systemd1", systemdMgr, "KernelTimestamp", uint64(boot.UnixMicro()))
	k5, v5 := prop("/org/freedesktop/timedate1", timedateDest, "Timezone", "Europe/Amsterdam")
	rec := newRec(k1, v1, k2, v2, k3, v3, k4, v4, k5, v5,
		"/org/freedesktop/timedate1 org.freedesktop.timedate1.ListTimezones []", []any{[]string{"Europe/Amsterdam", "UTC"}},
		"/org/freedesktop/systemd1 org.freedesktop.systemd1.Manager.LoadUnit [ssh.service]", []any{dbus.ObjectPath("/org/freedesktop/systemd1/unit/ssh_2eservice")},
		"/org/freedesktop/systemd1/unit/ssh_2eservice org.freedesktop.DBus.Properties.GetAll [org.freedesktop.systemd1.Unit]", []any{map[string]dbus.Variant{
			"Description": dbus.MakeVariant("OpenBSD Secure Shell server"), "LoadState": dbus.MakeVariant("loaded"),
			"ActiveState": dbus.MakeVariant("active"), "SubState": dbus.MakeVariant("running"), "UnitFileState": dbus.MakeVariant("enabled"),
			"ActiveEnterTimestamp": dbus.MakeVariant(uint64(1_790_838_740_123_456)),
		}},
	)
	s := newSystem(rec, Options{}, nil)

	info, err := s.SystemInfo(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if info != (SystemInfo{Hostname: "orchard", OSPrettyName: "Ubuntu 24.04.3 LTS", Kernel: "6.8.0-85-generic", BootTime: boot}) {
		t.Fatalf("info %+v", info)
	}
	if tz, err := s.Timezone(ctx); err != nil || tz != "Europe/Amsterdam" {
		t.Fatalf("tz %q, %v", tz, err)
	}
	if zones, err := s.Timezones(ctx); err != nil || len(zones) != 2 {
		t.Fatalf("zones %v, %v", zones, err)
	}
	u, err := s.UnitStatus(ctx, "ssh.service")
	if err != nil || u != (UnitStatus{Name: "ssh.service", Description: "OpenBSD Secure Shell server", LoadState: "loaded", ActiveState: "active", SubState: "running", UnitFileState: "enabled", Since: time.UnixMicro(1_790_838_740_123_456).UTC()}) {
		t.Fatalf("unit %+v, %v", u, err)
	}
	if _, err := s.UnitStatus(ctx, "ssh"); !errors.Is(err, ErrInvalidName) {
		t.Fatalf("err %v", err)
	}

	// A property of the wrong type is an error, not a zero value.
	bad := newRec(prop("/org/freedesktop/hostname1", hostnameDest, "StaticHostname", uint32(1)))
	if _, err := newSystem(bad, Options{}, nil).Hostname(ctx); err == nil {
		t.Fatal("wrong property type accepted")
	}
}

func TestSystemChangesSendExactCalls(t *testing.T) {
	ctx := context.Background()
	// EnableUnitFiles answers a(sss), which godbus decodes as [][]any, not [][]string.
	job := []any{dbus.ObjectPath("/org/freedesktop/systemd1/job/42")}
	rec := newRec(
		"/org/freedesktop/systemd1 org.freedesktop.systemd1.Manager.EnableUnitFiles [[smbd.service] false false]", []any{true, [][]any{{"symlink", "a", "b"}}},
		"/org/freedesktop/systemd1 org.freedesktop.systemd1.Manager.StartUnit [smbd.service replace]", job,
		"/org/freedesktop/systemd1 org.freedesktop.systemd1.Manager.StopUnit [smbd.service replace]", job,
		"/org/freedesktop/systemd1 org.freedesktop.systemd1.Manager.RestartUnit [wg-quick@wg0.service replace]", job,
	)
	a := &audits{}
	s := newSystem(rec, Options{Audit: a.add, Confirm: confirmWith("tok")}, nil)

	steps := []func() error{
		func() error { return s.SetHostname(ctx, "user:abc", "pear") },
		func() error { return s.SetTimezone(ctx, "user:abc", "UTC") },
		func() error { return s.EnableUnit(ctx, "user:abc", "smbd.service") },
		func() error { return s.StartUnit(ctx, "user:abc", "smbd.service") },
		func() error { return s.StopUnit(ctx, "user:abc", "smbd.service") },
		func() error { return s.RestartUnit(ctx, "user:abc", "wg-quick@wg0.service") },
		func() error { return s.Reboot(ctx, "user:abc", "tok") },
		func() error { return s.PowerOff(ctx, "user:abc", "tok") },
	}
	for i, step := range steps {
		if err := step(); err != nil {
			t.Fatalf("step %d: %v", i, err)
		}
	}
	// Refused: nothing is sent.
	if err := s.Reboot(ctx, "user:abc", "wrong"); !errors.Is(err, ErrNeedsConfirmation) {
		t.Fatalf("err %v", err)
	}
	if err := s.SetTimezone(ctx, "user:abc", "../../etc/shadow"); !errors.Is(err, ErrInvalidName) {
		t.Fatalf("err %v", err)
	}

	want := []string{
		"/org/freedesktop/hostname1 org.freedesktop.hostname1.SetStaticHostname [pear false]",
		"/org/freedesktop/hostname1 org.freedesktop.hostname1.SetHostname [pear false]",
		"/org/freedesktop/timedate1 org.freedesktop.timedate1.SetTimezone [UTC false]",
		"/org/freedesktop/systemd1 org.freedesktop.systemd1.Manager.EnableUnitFiles [[smbd.service] false false]",
		"/org/freedesktop/systemd1 org.freedesktop.systemd1.Manager.Reload []",
		"/org/freedesktop/systemd1 org.freedesktop.systemd1.Manager.StartUnit [smbd.service replace]",
		"/org/freedesktop/systemd1 org.freedesktop.systemd1.Manager.StopUnit [smbd.service replace]",
		"/org/freedesktop/systemd1 org.freedesktop.systemd1.Manager.RestartUnit [wg-quick@wg0.service replace]",
		"/org/freedesktop/login1 org.freedesktop.login1.Manager.Reboot [false]",
		"/org/freedesktop/login1 org.freedesktop.login1.Manager.PowerOff [false]",
	}
	if strings.Join(rec.sent, "\n") != strings.Join(want, "\n") {
		t.Fatalf("sent\n%s\nwant\n%s", strings.Join(rec.sent, "\n"), strings.Join(want, "\n"))
	}
	if len(a.recs) != len(steps) {
		t.Fatalf("%d audit records, want %d", len(a.recs), len(steps))
	}
}

func TestSystemFailureIsAudited(t *testing.T) {
	rec := newRec()
	rec.fail["/org/freedesktop/timedate1 org.freedesktop.timedate1.SetTimezone [Mars/Olympus false]"] = errors.New("Invalid or not installed time zone")
	a := &audits{}
	s := newSystem(rec, Options{Audit: a.add}, nil)
	err := s.SetTimezone(context.Background(), "user:abc", "Mars/Olympus")
	if err == nil || !strings.Contains(err.Error(), "host.timezone Mars/Olympus") {
		t.Fatalf("err %v", err)
	}
	if len(a.recs) != 1 || a.recs[0].Err == "" {
		t.Fatalf("audit %+v", a.recs)
	}
}

func TestSystemPrettyHostname(t *testing.T) {
	ctx := context.Background()
	k, v := prop("/org/freedesktop/hostname1", hostnameDest, "PrettyHostname", "Orchard")
	rec := newRec(k, v)
	a := &audits{}
	s := newSystem(rec, Options{Audit: a.add}, nil)
	if got, err := s.PrettyHostname(ctx); err != nil || got != "Orchard" {
		t.Fatalf("pretty %q, %v", got, err)
	}
	if err := s.SetPrettyHostname(ctx, "user:abc", "Jelle's server"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPrettyHostname(ctx, "user:abc", "bad\nname"); !errors.Is(err, ErrInvalidName) {
		t.Fatalf("err %v", err)
	}
	want := "/org/freedesktop/hostname1 org.freedesktop.hostname1.SetPrettyHostname [Jelle's server false]"
	if got := rec.sent[len(rec.sent)-1]; got != want {
		t.Fatalf("sent %q, want %q", got, want)
	}
	if len(a.recs) != 1 || a.recs[0].Action != ActionSetPrettyHostname || a.recs[0].Target != "Jelle's server" {
		t.Fatalf("audit %+v", a.recs)
	}
}
