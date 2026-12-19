// @file fake_test.go
// @description Tests for the shared gate (validation, confirmation, audit) and the stateful orchard fake.
package sysbus

import (
	"context"
	"errors"
	"slices"
	"testing"
)

type audits struct{ recs []Record }

func (a *audits) add(r Record) { a.recs = append(a.recs, r) }

func confirmWith(token string) func(string, string) bool {
	return func(got, _ string) bool { return got == token }
}

func TestValidNames(t *testing.T) {
	tests := []struct {
		check func(string) error
		ok    []string
		bad   []string
	}{
		{ValidHostname, []string{"orchard", "nas-2", "A1"}, []string{"", "-x", "x-", "a.b", "a b", "orchard\n", string(make([]byte, 64))}},
		{ValidTimezone, []string{"UTC", "Europe/Amsterdam", "America/Argentina/Buenos_Aires", "Etc/GMT+1"}, []string{"", "/etc/passwd", "../x", "Europe/../UTC", "a//b", "Europe/Amsterdam "}},
		{ValidUnit, []string{"ssh.service", "wg-quick@wg0.service", "apt-daily.timer", "srv-yard-disks-data.mount", "yard-move-abcde12345fghij.service", "dev-disk-by\\x2duuid.mount"}, []string{"", "ssh", "-x.service", "ssh.service;reboot", "a b.service", "x..service", "ssh.device", "/etc/ssh.service"}},
	}
	for _, tt := range tests {
		for _, s := range tt.ok {
			if err := tt.check(s); err != nil {
				t.Errorf("%q refused: %v", s, err)
			}
		}
		for _, s := range tt.bad {
			if err := tt.check(s); !errors.Is(err, ErrInvalidName) {
				t.Errorf("%q accepted", s)
			}
		}
	}
}

func TestFakeIsOrchard(t *testing.T) {
	ctx := context.Background()
	f := NewFake(Options{})
	info, _ := f.SystemInfo(ctx)
	if info.Hostname != "orchard" || info.OSPrettyName != "Ubuntu 24.04.3 LTS" || info.Kernel == "" || info.BootTime.IsZero() {
		t.Fatalf("info %+v", info)
	}
	if tz, _ := f.Timezone(ctx); tz != "Europe/Amsterdam" {
		t.Fatalf("tz %q", tz)
	}
	if zones, _ := f.Timezones(ctx); !slices.Contains(zones, "UTC") {
		t.Fatalf("zones %v", zones)
	}
}

func TestFakeChangesAreAudited(t *testing.T) {
	ctx := context.Background()
	a := &audits{}
	f := NewFake(Options{Audit: a.add})

	if err := f.SetHostname(ctx, "user:abc", "pear"); err != nil {
		t.Fatal(err)
	}
	if h, _ := f.Hostname(ctx); h != "pear" {
		t.Fatalf("hostname %q", h)
	}
	if err := f.SetTimezone(ctx, "user:abc", "UTC"); err != nil {
		t.Fatal(err)
	}
	if err := f.SetTimezone(ctx, "user:abc", "Mars/Olympus"); err == nil {
		t.Fatal("unknown zone accepted")
	}
	if tz, _ := f.Timezone(ctx); tz != "UTC" {
		t.Fatalf("tz %q", tz)
	}

	// Refused before anything is sent: neither called nor audited.
	if err := f.SetHostname(ctx, "user:abc", "a.b"); !errors.Is(err, ErrInvalidName) {
		t.Fatalf("err %v", err)
	}

	want := []Record{
		{Actor: "user:abc", Action: ActionSetHostname, Target: "pear"},
		{Actor: "user:abc", Action: ActionSetTimezone, Target: "UTC"},
		{Actor: "user:abc", Action: ActionSetTimezone, Target: "Mars/Olympus", Err: "x"},
	}
	if len(a.recs) != len(want) {
		t.Fatalf("audit %+v", a.recs)
	}
	for i, w := range want {
		r := a.recs[i]
		if r.Actor != w.Actor || r.Action != w.Action || r.Target != w.Target || (r.Err != "") != (w.Err != "") || r.Started.IsZero() {
			t.Errorf("record %d: %+v, want %+v", i, r, w)
		}
	}
}

func TestPowerNeedsConfirmation(t *testing.T) {
	ctx := context.Background()
	for _, tt := range []struct {
		name  string
		opts  Options
		token string
	}{
		{"no checker", Options{}, "tok"},
		{"no token", Options{Confirm: confirmWith("tok")}, ""},
		{"wrong token", Options{Confirm: confirmWith("tok")}, "nope"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a := &audits{}
			tt.opts.Audit = a.add
			f := NewFake(tt.opts)
			if err := f.Reboot(ctx, "user:abc", tt.token); !errors.Is(err, ErrNeedsConfirmation) {
				t.Fatalf("reboot: %v", err)
			}
			if err := f.PowerOff(ctx, "user:abc", tt.token); !errors.Is(err, ErrNeedsConfirmation) {
				t.Fatalf("poweroff: %v", err)
			}
			if f.Power() != "" || len(f.Calls()) != 0 || len(a.recs) != 0 {
				t.Fatalf("refused power action went through: %q %v %v", f.Power(), f.Calls(), a.recs)
			}
		})
	}

	var asked []string
	a := &audits{}
	f := NewFake(Options{Audit: a.add, Confirm: func(tok, action string) bool { asked = append(asked, action); return tok == "tok" }})
	if err := f.Reboot(ctx, "user:abc", "tok"); err != nil {
		t.Fatal(err)
	}
	if f.Power() != "reboot" || !slices.Equal(asked, []string{ActionReboot}) || len(a.recs) != 1 || a.recs[0].Action != ActionReboot {
		t.Fatalf("power %q, asked %v, audit %+v", f.Power(), asked, a.recs)
	}
	if err := f.PowerOff(ctx, "user:abc", "tok"); err != nil || f.Power() != "poweroff" {
		t.Fatalf("poweroff: %v, %q", err, f.Power())
	}
}

func TestFakeUnits(t *testing.T) {
	ctx := context.Background()
	a := &audits{}
	f := NewFake(Options{Audit: a.add})

	if u, _ := f.UnitStatus(ctx, "wsdd2.service"); u.ActiveState != "inactive" {
		t.Fatalf("wsdd2 %+v", u)
	}
	if err := f.EnableUnit(ctx, "user:abc", "wsdd2.service"); err != nil {
		t.Fatal(err)
	}
	if u, _ := f.UnitStatus(ctx, "wsdd2.service"); u.UnitFileState != "enabled" {
		t.Errorf("wsdd2 not enabled: %+v", u)
	}
	if err := f.EnableUnit(ctx, "user:abc", "nope.service"); err == nil {
		t.Error("enabled a unit without a file")
	}
	if err := f.StartUnit(ctx, "user:abc", "wsdd2.service"); err != nil {
		t.Fatal(err)
	}
	if u, _ := f.UnitStatus(ctx, "wsdd2.service"); u.ActiveState != "active" || u.SubState != "running" {
		t.Fatalf("after start %+v", u)
	}
	if err := f.StopUnit(ctx, "user:abc", "smbd.service"); err != nil {
		t.Fatal(err)
	}
	if u, _ := f.UnitStatus(ctx, "smbd.service"); u.ActiveState != "inactive" {
		t.Fatalf("after stop %+v", u)
	}
	if err := f.RestartUnit(ctx, "user:abc", "smbd.service"); err != nil {
		t.Fatal(err)
	}
	if u, _ := f.UnitStatus(ctx, "nope.service"); u.LoadState != "not-found" {
		t.Fatalf("missing unit %+v", u)
	}
	if err := f.RestartUnit(ctx, "user:abc", "nope.service"); err == nil {
		t.Fatal("restart of a missing unit succeeded")
	}
	if err := f.StartUnit(ctx, "user:abc", "x;reboot"); !errors.Is(err, ErrInvalidName) {
		t.Fatalf("err %v", err)
	}

	var changes []string
	for _, c := range f.Calls() {
		if c.Actor != "" {
			changes = append(changes, c.Method+" "+c.Args[0])
		}
	}
	want := []string{"EnableUnit wsdd2.service", "EnableUnit nope.service", "StartUnit wsdd2.service", "StopUnit smbd.service", "RestartUnit smbd.service", "RestartUnit nope.service"}
	if !slices.Equal(changes, want) {
		t.Fatalf("calls %v, want %v", changes, want)
	}
	if len(a.recs) != 6 || a.recs[1].Err == "" || a.recs[5].Err == "" {
		t.Fatalf("audit %+v", a.recs)
	}
}

func TestFakePrettyHostname(t *testing.T) {
	ctx := context.Background()
	f := NewFake(Options{})
	if p, _ := f.PrettyHostname(ctx); p != "Orchard" {
		t.Fatalf("pretty %q", p)
	}
	if err := f.SetPrettyHostname(ctx, "user:abc", "Pear"); err != nil {
		t.Fatal(err)
	}
	if p, _ := f.PrettyHostname(ctx); p != "Pear" {
		t.Fatalf("pretty %q", p)
	}
	if err := f.SetPrettyHostname(ctx, "user:abc", ""); !errors.Is(err, ErrInvalidName) {
		t.Fatalf("err %v", err)
	}
}
