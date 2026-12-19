// @file schedule.go
// @description The backup scheduler and the monthly integrity check: looks every minute, starts jobs whose scheduled time has passed since their last success in a destination, and catches up runs a missing USB disk made impossible.
// Used by: internal/server (wiring).
//
// "Due" is per job and destination: the latest scheduled moment (or, for a new job, its creation) must be later than
// the destination's last successful run, or than its last run a person stopped. After a failed run the job waits before
// it tries again: 15 minutes, then 30, doubling to at most 6 hours, until it succeeds or its next scheduled moment comes. A destination that is unavailable is skipped without a failed run, so the job
// stays due and starts the moment the disk is back (Poke makes that immediate when Storage reports an attach).
package backups

import (
	"context"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

// SchedulerOptions configure the scheduler; zero values mean the defaults.
type SchedulerOptions struct {
	// Tick is how often the scheduler looks; default one minute.
	Tick time.Duration
	// StartDelay is the wait after start-up before the first look; default 2 minutes, so apps are up before backups stop any.
	StartDelay time.Duration
	// CheckEvery is the age at which a destination's integrity check is due; default 30 days.
	CheckEvery time.Duration
	// CheckSubset is the percentage of data a monthly check reads; default 5.
	CheckSubset int
}

// Scheduler starts due backups and checks.
type Scheduler struct {
	s    *Service
	o    SchedulerOptions
	poke chan struct{}
}

// NewScheduler returns a scheduler for s.
func NewScheduler(s *Service, o SchedulerOptions) *Scheduler {
	if o.Tick <= 0 {
		o.Tick = time.Minute
	}
	if o.StartDelay <= 0 {
		o.StartDelay = 2 * time.Minute
	}
	if o.CheckEvery <= 0 {
		o.CheckEvery = 30 * 24 * time.Hour
	}
	if o.CheckSubset <= 0 {
		o.CheckSubset = 5
	}
	return &Scheduler{s: s, o: o, poke: make(chan struct{}, 1)}
}

// Poke makes the scheduler look now (a backup disk was attached).
func (sc *Scheduler) Poke() {
	select {
	case sc.poke <- struct{}{}:
	default:
	}
}

// Run looks every Tick until ctx ends.
func (sc *Scheduler) Run(ctx context.Context) {
	select {
	case <-ctx.Done():
		return
	case <-time.After(sc.o.StartDelay):
	}
	t := time.NewTicker(sc.o.Tick)
	defer t.Stop()
	for {
		sc.Tick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-sc.poke:
		}
	}
}

func destSerial(d *core.Record) string {
	c := DestConfig{}
	_ = d.UnmarshalJSONField("config", &c)
	return c.DiskSerial
}

// dueFor reports whether the job should run in destination destID now, and for which scheduled moment.
func (s *Service) dueFor(v BackupJob, rec *core.Record, destID string) (bool, time.Time) {
	slot := v.Schedule.slotBefore(s.o.Now())
	if slot.IsZero() {
		return false, slot
	}
	base := rec.GetDateTime("created").Time()
	if _, ok := s.lastRuns(rec.Id, destID); ok != nil {
		if t := ok.GetDateTime("startedAt").Time(); t.After(base) {
			base = t
		}
	}
	// A run a person stopped counts as this slot's run: starting it again a minute later would undo the stop.
	if r, err := s.o.App.FindRecordsByFilter(ColRuns, "job = {:j} && destination = {:d} && status = {:s}", "-startedAt", 1, 0,
		map[string]any{"j": rec.Id, "d": destID, "s": StatusCancelled}); err == nil && len(r) > 0 {
		if t := r[0].GetDateTime("startedAt").Time(); t.After(base) {
			base = t
		}
	}
	if !slot.After(base) {
		return false, slot
	}
	// Runs that failed since: try again after a growing pause, not at every look (a refused key or a full disk would
	// otherwise run the job, stop its apps and send a notice every minute). A scheduled moment later than the last
	// failure is a new run of the schedule and starts at once.
	recs, err := s.o.App.FindRecordsByFilter(ColRuns, "job = {:j} && destination = {:d} && status = 'failed'", "-startedAt", maxFailedLooked, 0,
		map[string]any{"j": rec.Id, "d": destID})
	if err != nil {
		return true, slot
	}
	failed := 0
	var last time.Time
	for _, r := range recs {
		t := r.GetDateTime("startedAt").Time()
		if !t.After(base) {
			break
		}
		if failed == 0 {
			last = t
		}
		failed++
	}
	if failed == 0 || slot.After(last) {
		return true, slot
	}
	return !s.o.Now().Before(last.Add(retryAfter(failed))), slot
}

// maxFailedLooked bounds how many failed runs dueFor reads; past it the pause is at its longest anyway.
const maxFailedLooked = 10

// retryAfter is the pause after the nth failed run in a row: 15 minutes, doubling, at most 6 hours.
func retryAfter(n int) time.Duration {
	d := 15 * time.Minute
	for i := 1; i < n && d < 6*time.Hour; i++ {
		d *= 2
	}
	return min(d, 6*time.Hour)
}

// Tick starts what is due.
func (sc *Scheduler) Tick(ctx context.Context) {
	s := sc.s
	s.watchUSB(ctx)
	recs, err := s.o.App.FindAllRecords(ColJobs)
	if err != nil {
		s.o.App.Logger().Warn("backup scheduler", "error", err)
		return
	}
	for _, rec := range recs {
		if ctx.Err() != nil {
			return
		}
		v := s.jobView(rec)
		if !v.Enabled || len(v.Destinations) == 0 || s.Busy(rec.Id) {
			continue
		}
		var due []string
		catchUp := false
		for _, id := range v.Destinations {
			d, err := s.o.App.FindRecordById(ColDestinations, id)
			if err != nil {
				continue
			}
			ok, slot := s.dueFor(v, rec, id)
			if !ok {
				continue
			}
			if d.GetString("kind") == KindUSB {
				if _, err := s.usbMount(ctx, destSerial(d)); err != nil {
					continue // waiting for the disk; due again at the next look
				}
			}
			if s.o.Now().Sub(slot) > 10*time.Minute {
				catchUp = true // the moment passed while the disk or Yard was away
			}
			due = append(due, id)
		}
		if len(due) == 0 {
			continue
		}
		trigger := TriggerSchedule
		if catchUp {
			trigger = TriggerCatchUp
		}
		if _, err := s.StartRun("schedule:backups", rec.Id, trigger, due); err != nil && err != ErrBusy {
			s.o.App.Logger().Warn("scheduled backup", "job", v.Name, "error", err)
		}
	}
	sc.checksDue(ctx)
}

// checksDue starts an integrity check for each destination whose last check is older than CheckEvery.
func (sc *Scheduler) checksDue(ctx context.Context) {
	s := sc.s
	recs, err := s.o.App.FindAllRecords(ColDestinations)
	if err != nil {
		return
	}
	for _, d := range recs {
		if ctx.Err() != nil {
			return
		}
		if s.jobsUsing(d.Id) == 0 {
			continue
		}
		var c CheckStatus
		_ = d.UnmarshalJSONField("lastCheck", &c)
		if !c.At.IsZero() && s.o.Now().Sub(c.At) < sc.o.CheckEvery {
			continue
		}
		if d.GetString("kind") == KindUSB {
			if _, err := s.usbMount(ctx, destSerial(d)); err != nil {
				continue
			}
		}
		// A destination that never had a run has nothing to check yet.
		if recs, err := s.o.App.FindRecordsByFilter(ColRuns, "destination = {:d} && (status = 'succeeded' || status = 'warning')", "", 1, 0, map[string]any{"d": d.Id}); err != nil || len(recs) == 0 {
			continue
		}
		if _, err := s.StartCheck("schedule:backups", d.Id, sc.o.CheckSubset); err != nil && err != ErrBusy {
			s.o.App.Logger().Warn("scheduled backup check", "destination", d.GetString("name"), "error", err)
		}
	}
}
