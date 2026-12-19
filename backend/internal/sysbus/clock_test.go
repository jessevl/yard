// @file clock_test.go
// @description Tests for network time and language: the exact D-Bus calls, validation, audit, and the fake's state.
package sysbus

import (
	"context"
	"errors"
	"testing"
)

func TestSystemNTPAndLocale(t *testing.T) {
	ctx := context.Background()
	k1, v1 := prop("/org/freedesktop/timedate1", timedateDest, "CanNTP", true)
	k2, v2 := prop("/org/freedesktop/timedate1", timedateDest, "NTP", true)
	k3, v3 := prop("/org/freedesktop/timedate1", timedateDest, "NTPSynchronized", false)
	k4, v4 := prop("/org/freedesktop/locale1", localeDest, "Locale", []string{"LANG=en_US.UTF-8", "LC_TIME=nl_NL.UTF-8"})
	rec := newRec(k1, v1, k2, v2, k3, v3, k4, v4)
	a := &audits{}
	s := newSystem(rec, Options{Audit: a.add}, nil)

	st, err := s.NTP(ctx)
	if err != nil || st != (NTPStatus{Available: true, Enabled: true, Synchronized: false}) {
		t.Fatalf("ntp %+v, %v", st, err)
	}
	if lang, err := s.Locale(ctx); err != nil || lang != "en_US.UTF-8" {
		t.Fatalf("locale %q, %v", lang, err)
	}
	rec.sent = nil
	if err := s.SetNTP(ctx, "user:abc", false); err != nil {
		t.Fatal(err)
	}
	if err := s.SetLocale(ctx, "user:abc", "nl_NL.UTF-8"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "en US", "../x", "en_US.UTF-8;rm", "LANG=C"} {
		if err := s.SetLocale(ctx, "user:abc", bad); !errors.Is(err, ErrInvalidName) {
			t.Errorf("locale %q: %v", bad, err)
		}
	}
	want := []string{
		"/org/freedesktop/timedate1 org.freedesktop.timedate1.SetNTP [false false]",
		"/org/freedesktop/locale1 org.freedesktop.locale1.SetLocale [[LANG=nl_NL.UTF-8] false]",
	}
	if len(rec.sent) != 2 || rec.sent[0] != want[0] || rec.sent[1] != want[1] {
		t.Fatalf("sent %v, want %v", rec.sent, want)
	}
	if len(a.recs) != 2 || a.recs[0].Action != ActionSetNTP || a.recs[0].Target != "off" || a.recs[1].Action != ActionSetLocale {
		t.Fatalf("audit %+v", a.recs)
	}
	// A property of the wrong type is an error.
	bad := newRec(prop("/org/freedesktop/timedate1", timedateDest, "CanNTP", "yes"))
	if _, err := newSystem(bad, Options{}, nil).NTP(ctx); err == nil {
		t.Fatal("wrong property type accepted")
	}
}

func TestFakeNTPAndLocale(t *testing.T) {
	ctx := context.Background()
	a := &audits{}
	f := NewFake(Options{Audit: a.add})
	if st, _ := f.NTP(ctx); !st.Enabled || !st.Available {
		t.Fatalf("ntp %+v", st)
	}
	if err := f.SetNTP(ctx, "user:abc", false); err != nil {
		t.Fatal(err)
	}
	if st, _ := f.NTP(ctx); st.Enabled {
		t.Fatal("ntp still on")
	}
	if err := f.SetLocale(ctx, "user:abc", "nl_NL.UTF-8"); err != nil {
		t.Fatal(err)
	}
	if err := f.SetLocale(ctx, "user:abc", "fr_FR.UTF-8"); err == nil {
		t.Fatal("a locale the box lacks was accepted")
	}
	if lang, _ := f.Locale(ctx); lang != "nl_NL.UTF-8" {
		t.Fatalf("locale %q", lang)
	}
	if len(a.recs) != 3 || a.recs[2].Err == "" {
		t.Fatalf("audit %+v", a.recs)
	}
}
