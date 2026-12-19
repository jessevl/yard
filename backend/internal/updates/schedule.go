// @file schedule.go
// @description The daily update check and the "patch versions" policy: checks apps once a day, and in a nightly window starts updates for apps whose policy says to apply them unattended.
// Used by: internal/server (wiring).
//
// Policies: "ask" only shows the update; "off" skips the check; "patch" applies an update unattended when it stays
// inside the version line the tag names, which means a new digest for a tag with at least two version numbers
// ("1.4.2", "v16.2", "1.27") and never for "latest", an untagged image or a one-number tag like "16". A newer
// version tag of the same minor version (1.4.2 → 1.4.9) is a patch move and is applied too; minor and major
// moves are never unattended.
package updates

import (
	"context"
	"time"

	"yard/internal/jobs"
)

// SchedulerOptions configure the scheduler; zero values mean the defaults.
type SchedulerOptions struct {
	// Tick is how often the scheduler looks; default 15 minutes.
	Tick time.Duration
	// CheckEvery is the age at which an app's check is due; default 24 hours.
	CheckEvery time.Duration
	// WindowStart and WindowHours are the nightly window for unattended updates, in the box's local time; default 03:00 for 2 hours.
	WindowStart, WindowHours int
	// Retry is how long after a run (any result) the scheduler leaves an app alone; default 24 hours, so an update that rolled back is not retried all night.
	Retry time.Duration
	// StartDelay is the wait before the first look after start-up; default 2 minutes.
	StartDelay time.Duration
	Now        func() time.Time
}

// Scheduler runs checks and unattended updates.
type Scheduler struct {
	c *Checker
	u *Updater
	o SchedulerOptions
}

// NewScheduler returns a scheduler over a checker and an updater.
func NewScheduler(c *Checker, u *Updater, o SchedulerOptions) *Scheduler {
	if o.Tick <= 0 {
		o.Tick = 15 * time.Minute
	}
	if o.CheckEvery <= 0 {
		o.CheckEvery = 24 * time.Hour
	}
	if o.WindowHours <= 0 {
		o.WindowStart, o.WindowHours = 3, 2
	}
	if o.Retry <= 0 {
		o.Retry = 24 * time.Hour
	}
	if o.StartDelay <= 0 {
		o.StartDelay = 2 * time.Minute
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Scheduler{c: c, u: u, o: o}
}

// Run looks every Tick until ctx ends.
func (s *Scheduler) Run(ctx context.Context) {
	select {
	case <-ctx.Done():
		return
	case <-time.After(s.o.StartDelay):
	}
	t := time.NewTicker(s.o.Tick)
	defer t.Stop()
	for {
		s.Tick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Tick checks the apps that are due, then applies unattended updates if it is night.
func (s *Scheduler) Tick(ctx context.Context) {
	if err := s.c.CheckDue(ctx, s.o.Now().Add(-s.o.CheckEvery)); err != nil && ctx.Err() == nil {
		s.c.app.Logger().Warn("daily update check", "error", err)
	}
	s.applyPatches(ctx)
}

func (s *Scheduler) inWindow(now time.Time) bool {
	h := now.Local().Hour()
	end := s.o.WindowStart + s.o.WindowHours
	if end <= 24 {
		return h >= s.o.WindowStart && h < end
	}
	return h >= s.o.WindowStart || h < end-24
}

func (s *Scheduler) applyPatches(ctx context.Context) {
	now := s.o.Now()
	if !s.inWindow(now) {
		return
	}
	states, err := s.c.States()
	if err != nil {
		s.c.app.Logger().Warn("unattended updates", "error", err)
		return
	}
	for _, st := range states {
		if ctx.Err() != nil {
			return
		}
		if st.Policy != PolicyPatch || !st.Available || !PatchEligible(st) || s.ranRecently(st.Slug, now) {
			continue
		}
		if _, err := s.u.StartUpdateWith(Who{Actor: "schedule:updates"}, st.Slug, LimitPatch); err != nil {
			if err != ErrBusy {
				s.c.app.Logger().Warn("unattended update", "app", st.Slug, "error", err)
			}
			continue
		}
	}
}

// ranRecently is true when History or the jobs table has a run of this app within the retry time.
func (s *Scheduler) ranRecently(slug string, now time.Time) bool {
	cutoff := now.Add(-s.o.Retry).UTC().Format("2006-01-02 15:04:05.000Z")
	rows, err := s.c.app.FindRecordsByFilter(VersionsCollection, "slug = {:slug} && created > {:cutoff}", "-created", 1, 0,
		map[string]any{"slug": slug, "cutoff": cutoff})
	if err == nil && len(rows) > 0 {
		return true
	}
	// A run that failed before it wrote History (a pull error) is in the jobs table.
	jrows, err := s.c.app.FindRecordsByFilter(jobs.Collection, "resource = {:res} && actor = 'schedule:updates' && created > {:cutoff}", "-created", 1, 0,
		map[string]any{"res": resource(slug), "cutoff": cutoff})
	return err == nil && len(jrows) > 0
}

// PatchEligible is true when every image with an update is on a tag a patch policy may follow (see the file comment).
func PatchEligible(st State) bool {
	any := false
	for _, i := range st.Images {
		if !i.Available {
			continue
		}
		ref, err := ParseRef(i.Image)
		if err != nil || ref.Pinned() {
			return false
		}
		if i.Target != "" {
			// A version move: only a patch step stays inside the version line.
			if i.Newer.Patch != "" {
				any = true
				continue
			}
			// No patch step: fine only when the move is beside a new build of the same tag, which is what runs.
			if i.Current == i.Latest {
				return false
			}
		}
		v, ok := ParseVersion(ref.Tag)
		if !ok || len(v.Parts) < 2 {
			return false
		}
		any = true
	}
	return any
}
