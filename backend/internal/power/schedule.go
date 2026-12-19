// @file schedule.go
// @description The scheduled restart: once a minute Yard looks at the schedule in the host's time zone, and when the time has come and nothing is running that a restart would cut off, restarts cleanly. A busy host is retried every minute for two hours, then skipped for the day.
// Used by: internal/server (wiring).
package power

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"yard/internal/activity"
)

// window is how long after the scheduled time a busy host is retried before the day's restart is skipped.
const window = 2 * time.Hour

// ParseClock reads "HH:MM".
func ParseClock(s string) (hour, minute int, err error) {
	t, err := time.Parse("15:04", s)
	if err != nil {
		return 0, 0, fmt.Errorf("time %q must look like 04:00", s)
	}
	return t.Hour(), t.Minute(), nil
}

// Tick looks at the schedule once and restarts when it is due. It returns whether a restart was requested. now is in
// any zone; the host's own is used to read the schedule.
func (s *Service) Tick(ctx context.Context, now time.Time) (bool, error) {
	st, err := s.read()
	if err != nil || !st.Schedule.Enabled {
		return false, err
	}
	loc := time.UTC
	if tz, err := s.opts.Bus.Timezone(ctx); err == nil {
		if l, err := time.LoadLocation(tz); err == nil {
			loc = l
		}
	}
	local := now.In(loc)
	h, m, err := ParseClock(st.Schedule.Time)
	if err != nil {
		return false, err
	}
	due := time.Date(local.Year(), local.Month(), local.Day(), h, m, 0, 0, loc)
	today := local.Format("2006-01-02")
	if local.Before(due) || st.Schedule.LastRun == today {
		return false, nil
	}
	if len(st.Schedule.Days) > 0 && !slices.Contains(st.Schedule.Days, int(local.Weekday())) {
		return false, nil
	}
	if busy := s.Busy(); len(busy) > 0 {
		if local.Sub(due) < window {
			return false, nil // try again next minute
		}
		// Give up for today and say why.
		if _, err := s.update(func(st *state) { st.Schedule.LastRun = today }); err != nil {
			return false, err
		}
		_, _ = activity.Record(s.app, activity.Event{Kind: "host.restart_skipped", Level: activity.Watch, Actor: "system",
			Title: "The scheduled restart was skipped", Detail: "Still running after two hours: " + strings.Join(busy, ", ")})
		return false, nil
	}
	// Mark the day first: whatever happens next, one day never restarts twice.
	if _, err := s.update(func(st *state) { st.Schedule.LastRun = today }); err != nil {
		return false, err
	}
	_, _ = activity.Record(s.app, activity.Event{Kind: "host.restart_scheduled", Level: activity.Info, Actor: "system",
		Title: "Restarting the server on schedule"})
	if err := s.RestartCleanly(ctx, "system", "scheduled restart"); err != nil {
		_, _ = activity.Record(s.app, activity.Event{Kind: "host.restart_failed", Level: activity.Failed, Actor: "system",
			Title: "The scheduled restart did not happen", Detail: err.Error()})
		return false, err
	}
	return true, nil
}

// Run checks the schedule every minute until ctx ends.
func (s *Service) Run(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if _, err := s.Tick(ctx, s.opts.Now()); err != nil {
				s.app.Logger().Warn("power: scheduled restart", "error", err)
			}
		}
	}
}
