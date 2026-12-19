// @file schedule_test.go
// @description Tests for when a self-test is due: weekly and monthly slots, a disk that was just added, a missed slot, and the long test covering the short one.
package disks

import (
	"testing"
	"time"
)

func TestDue(t *testing.T) {
	loc := time.Local
	at := func(m time.Month, d, h int) time.Time { return time.Date(2026, m, d, h, 30, 0, 0, loc) }
	s := DefaultSchedule(at(10, 20, 12)) // Tuesday 20 October 2026, noon

	if sh, lg := s.Due(at(10, 21, 12)); sh || lg {
		t.Errorf("nothing is due on the day after adding: %v %v", sh, lg)
	}
	// Sunday 25 October 03:30 is past the weekly slot.
	if sh, lg := s.Due(at(10, 25, 3)); !sh || lg {
		t.Errorf("sunday: short=%v long=%v", sh, lg)
	}
	s.LastShort = at(10, 25, 3)
	if sh, _ := s.Due(at(10, 25, 9)); sh {
		t.Error("short test due again right after it ran")
	}
	// 1 November 02:30: the monthly slot, and the Sunday 1 November slot too: long wins.
	if sh, lg := s.Due(at(11, 1, 2)); sh || !lg {
		t.Errorf("1 november: short=%v long=%v", sh, lg)
	}
	// A box that was off at the slot runs the test when it is next up.
	if _, lg := s.Due(at(11, 9, 20)); !lg {
		t.Error("missed long test not due")
	}
	s.Short.Enabled, s.Long.Enabled = false, false
	if sh, lg := s.Due(at(12, 31, 23)); sh || lg {
		t.Error("disabled tests due")
	}
}

func TestScheduleValidate(t *testing.T) {
	ok := DefaultSchedule(time.Now())
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []func(*Schedule){
		func(s *Schedule) { s.Short.Weekday = 7 },
		func(s *Schedule) { s.Short.Hour = 24 },
		func(s *Schedule) { s.Long.Day = 29 },
		func(s *Schedule) { s.Long.Day = 0 },
	} {
		s := ok
		bad(&s)
		if s.Validate() == nil {
			t.Errorf("accepted %+v", s)
		}
	}
}

func TestLoopDevicesOnlyWhenAllowed(t *testing.T) {
	devs := []Device{
		{Name: "loop0", Type: "loop", Size: 77365248, FSType: "squashfs"},
		{Name: "loop7", Type: "loop", Size: 1 << 30},
		{Name: "sda", Type: "disk", Size: 1 << 40, Serial: "S1"},
	}
	if got := PhysicalDisks(devs); len(got) != 1 || got[0].Name != "sda" {
		t.Errorf("default: %+v", got)
	}
	got := PhysicalDisksOrLoop(devs)
	if len(got) != 2 || got[1].Name != "loop7" {
		t.Errorf("with loop devices: %+v", got)
	}
	if k := diskKey(got[1]); k != "loop-loop7" {
		t.Errorf("loop key %q", k)
	}
}

func TestPlanOfGivesTheNextSlots(t *testing.T) {
	loc := time.Local
	at := func(m time.Month, d, h int) time.Time { return time.Date(2026, m, d, h, 0, 0, 0, loc) }
	p := PlanOf(DefaultSchedule(at(10, 20, 12)), at(10, 20, 12)) // Tuesday noon; defaults: Sunday 03:00, the 1st 02:00
	if p.NextShort == nil || !p.NextShort.Equal(at(10, 25, 3)) {
		t.Errorf("next short = %v", p.NextShort)
	}
	if p.NextLong == nil || !p.NextLong.Equal(at(11, 1, 2)) {
		t.Errorf("next long = %v", p.NextLong)
	}
	// Exactly at a slot the next one is a period away; in December the month rolls over.
	if p := PlanOf(DefaultSchedule(at(12, 2, 0)), at(12, 15, 12)); !p.NextLong.Equal(time.Date(2027, 1, 1, 2, 0, 0, 0, loc)) {
		t.Errorf("december next long = %v", p.NextLong)
	}
	s := DefaultSchedule(at(10, 20, 12))
	s.Long.Enabled = false
	if p := PlanOf(s, at(10, 20, 12)); p.NextLong != nil || p.NextShort == nil {
		t.Errorf("switched-off test has a next time: %+v", p)
	}
}
