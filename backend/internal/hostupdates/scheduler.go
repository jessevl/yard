// @file scheduler.go
// @description The host updates scheduler: resumes interrupted work at start, applies the unattended-upgrades setting, checks daily, starts scheduled installs and, only when turned on, the restart an update needs.
// Used by: internal/server (wiring).
package hostupdates

import (
	"context"
	"strconv"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

// SchedulerOptions configure the scheduler; zero values mean the defaults.
type SchedulerOptions struct {
	// Tick is how often the scheduler looks; default one minute.
	Tick time.Duration
	// StartDelay is the wait after start-up before the first look; default 30 seconds, so Yard serves before it resumes work.
	StartDelay time.Duration
	// CheckEvery is the age at which the list is stale; default 24 hours.
	CheckEvery time.Duration
	// RestartWindow is how long after the install time an automatic restart is allowed; default 3 hours.
	RestartWindow time.Duration
	// CatchUp is how late a missed nightly install still runs (Yard was off at the time); default 6 hours.
	CatchUp time.Duration
}

// Scheduler drives the Service on a timer.
type Scheduler struct {
	s *Service
	o SchedulerOptions
}

// NewScheduler returns a scheduler for s.
func NewScheduler(s *Service, o SchedulerOptions) *Scheduler {
	if o.Tick <= 0 {
		o.Tick = time.Minute
	}
	if o.StartDelay <= 0 {
		o.StartDelay = 30 * time.Second
	}
	if o.CheckEvery <= 0 {
		o.CheckEvery = 24 * time.Hour
	}
	if o.RestartWindow <= 0 {
		o.RestartWindow = 3 * time.Hour
	}
	if o.CatchUp <= 0 {
		o.CatchUp = 6 * time.Hour
	}
	return &Scheduler{s: s, o: o}
}

// Run resumes, then looks every Tick until ctx ends.
func (sc *Scheduler) Run(ctx context.Context) {
	select {
	case <-ctx.Done():
		return
	case <-time.After(sc.o.StartDelay):
	}
	sc.s.Resume(ctx)
	t := time.NewTicker(sc.o.Tick)
	defer t.Stop()
	for {
		sc.Tick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Tick starts at most one thing: the host's apt state is one lane.
func (sc *Scheduler) Tick(ctx context.Context) {
	s := sc.s
	if s.busy() {
		return
	}
	now := s.now()
	rec, err := s.state()
	if err != nil {
		s.o.App.Logger().Warn("host updates scheduler", "error", err)
		return
	}
	st := settingsOf(rec)
	const actor = "schedule:updates"

	// Unattended upgrades follow the setting, including on a box that never had the package.
	if s.NeedsUnattendedWork() {
		if _, err := s.StartUnattended(actor); err == nil {
			return
		}
	}
	// A one-off install a person scheduled.
	if st.Schedule.At != nil && !st.Schedule.At.After(now) {
		_ = s.SetOneOff(nil)
		if _, err := s.StartInstall(actor, true); err != nil {
			s.o.App.Logger().Warn("scheduled install", "error", err)
		}
		return
	}
	// The nightly install, once per day.
	if st.Schedule.Mode == "nightly" {
		if sc.nightlyDue(ctx, rec, st, now) {
			_ = s.update(func(r *core.Record) { r.Set("lastScheduled", dateTime(now)) })
			if _, err := s.StartInstall(actor, true); err != nil {
				s.o.App.Logger().Warn("nightly install", "error", err)
			}
			return
		}
	}
	// The daily look.
	checked := rec.GetDateTime("checkedAt")
	if checked.IsZero() || now.Sub(checked.Time()) >= sc.o.CheckEvery {
		if _, err := s.StartCheck(actor); err != nil {
			s.o.App.Logger().Warn("daily update check", "error", err)
		}
		return
	}
	// The restart an update needs, only when the person turned that on, in the install window and not under a backup.
	if st.AutoRestart && rec.GetBool("restartRequired") && sc.inRestartWindow(ctx, st, now) && !s.backupsRunning() {
		if _, err := s.StartRestart(actor, false); err != nil {
			s.o.App.Logger().Warn("automatic restart", "error", err)
		}
	}
}

// momentToday is the install time on now's date in the box's time zone.
func (sc *Scheduler) momentToday(ctx context.Context, st Settings, now time.Time) time.Time {
	loc := sc.s.location(ctx)
	local := now.In(loc)
	h, _ := strconv.Atoi(st.Schedule.Time[:2])
	m, _ := strconv.Atoi(st.Schedule.Time[3:])
	return time.Date(local.Year(), local.Month(), local.Day(), h, m, 0, 0, loc)
}

// nightlyDue is true once today's install time has passed (within CatchUp) and no install ran since it.
func (sc *Scheduler) nightlyDue(ctx context.Context, rec *core.Record, st Settings, now time.Time) bool {
	if st.Validate() != "" {
		return false
	}
	at := sc.momentToday(ctx, st, now)
	if now.Before(at) || now.Sub(at) > sc.o.CatchUp {
		return false
	}
	last := rec.GetDateTime("lastScheduled")
	return last.IsZero() || last.Time().Before(at)
}

func (sc *Scheduler) inRestartWindow(ctx context.Context, st Settings, now time.Time) bool {
	if st.Validate() != "" {
		return false
	}
	at := sc.momentToday(ctx, st, now)
	return !now.Before(at) && now.Sub(at) < sc.o.RestartWindow
}
