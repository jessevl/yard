// @file schedule.go
// @description When each disk runs its SMART self-tests: a short test weekly, a long one monthly, both editable per disk, and the pure arithmetic that decides whether one is due.
// Used by: internal/disks (the scheduler loop and the schedule endpoint).
//
// Yard schedules the tests itself rather than configuring smartd: the times are then visible and editable in one
// place, the results come back through the same smartctl reading as everything else, and nothing is written under /etc.
// Times are in the server's local time zone, which is what a person reading the schedule expects.
package disks

import (
	"fmt"
	"time"
)

// ShortSlot is the weekly short test.
type ShortSlot struct {
	Enabled bool `json:"enabled"`
	Weekday int  `json:"weekday"` // 0 Sunday … 6 Saturday
	Hour    int  `json:"hour"`    // 0–23
}

// LongSlot is the monthly long test.
type LongSlot struct {
	Enabled bool `json:"enabled"`
	// Day is the day of the month, 1–28, so every month has it.
	Day  int `json:"day"`
	Hour int `json:"hour"`
}

// Schedule is a disk's test times and when each test last started.
type Schedule struct {
	Short     ShortSlot `json:"short"`
	Long      LongSlot  `json:"long"`
	LastShort time.Time `json:"lastShort"`
	LastLong  time.Time `json:"lastLong"`
}

// DefaultSchedule is a short test on Sunday at 03:00 and a long one on the 1st at 02:00. Both "last" times start at
// now, so a disk that was just added waits for its first slot instead of starting a long test at once.
func DefaultSchedule(now time.Time) Schedule {
	return Schedule{
		Short:     ShortSlot{Enabled: true, Weekday: 0, Hour: 3},
		Long:      LongSlot{Enabled: true, Day: 1, Hour: 2},
		LastShort: now, LastLong: now,
	}
}

// Validate checks the times a person sent.
func (s Schedule) Validate() error {
	if s.Short.Weekday < 0 || s.Short.Weekday > 6 {
		return fmt.Errorf("the weekly test day must be 0 (Sunday) to 6 (Saturday)")
	}
	if s.Short.Hour < 0 || s.Short.Hour > 23 || s.Long.Hour < 0 || s.Long.Hour > 23 {
		return fmt.Errorf("the hour must be 0 to 23")
	}
	if s.Long.Day < 1 || s.Long.Day > 28 {
		return fmt.Errorf("the monthly test day must be 1 to 28")
	}
	return nil
}

// lastWeekly is the latest weekly slot at or before now.
func lastWeekly(now time.Time, weekday, hour int) time.Time {
	t := time.Date(now.Year(), now.Month(), now.Day(), hour, 0, 0, 0, now.Location())
	t = t.AddDate(0, 0, -((int(now.Weekday()) - weekday + 7) % 7))
	if t.After(now) {
		t = t.AddDate(0, 0, -7)
	}
	return t
}

// lastMonthly is the latest monthly slot at or before now.
func lastMonthly(now time.Time, day, hour int) time.Time {
	t := time.Date(now.Year(), now.Month(), day, hour, 0, 0, 0, now.Location())
	if t.After(now) {
		t = time.Date(now.Year(), now.Month()-1, day, hour, 0, 0, 0, now.Location())
	}
	return t
}

// Due says which tests should start now: the enabled ones whose latest slot has passed since the last start. A long
// test due together with a short one wins, because it covers the short one.
func (s Schedule) Due(now time.Time) (short, long bool) {
	now = now.In(time.Local)
	if s.Long.Enabled && s.LastLong.Before(lastMonthly(now, s.Long.Day, s.Long.Hour)) {
		return false, true
	}
	if s.Short.Enabled && s.LastShort.Before(lastWeekly(now, s.Short.Weekday, s.Short.Hour)) {
		return true, false
	}
	return false, false
}

// nextWeekly is the first weekly slot after now.
func nextWeekly(now time.Time, weekday, hour int) time.Time {
	return lastWeekly(now, weekday, hour).AddDate(0, 0, 7)
}

// nextMonthly is the first monthly slot after now.
func nextMonthly(now time.Time, day, hour int) time.Time {
	t := lastMonthly(now, day, hour)
	return time.Date(t.Year(), t.Month()+1, day, hour, 0, 0, 0, now.Location())
}

// TestPlan is a disk's own test times and when each runs next, for lists that show every disk's schedule
// (Scheduled tasks). It is nil for a disk Yard has not recorded or one it ignores.
type TestPlan struct {
	Short     ShortSlot  `json:"short"`
	Long      LongSlot   `json:"long"`
	NextShort *time.Time `json:"nextShort"`
	NextLong  *time.Time `json:"nextLong"`
}

// PlanOf derives the plan from a schedule; a test that is switched off has no next time.
func PlanOf(sch Schedule, now time.Time) *TestPlan {
	now = now.In(time.Local)
	p := &TestPlan{Short: sch.Short, Long: sch.Long}
	if sch.Short.Enabled {
		t := nextWeekly(now, sch.Short.Weekday, sch.Short.Hour)
		p.NextShort = &t
	}
	if sch.Long.Enabled {
		t := nextMonthly(now, sch.Long.Day, sch.Long.Hour)
		p.NextLong = &t
	}
	return p
}
