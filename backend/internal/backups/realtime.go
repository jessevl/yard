// @file realtime.go
// @description The admin-only realtime topic "backups": a small message whenever a run, a job or a destination changes, so the Backups page refreshes without polling.
// Used by: service.go (WatchRecords is called from New), destinations.go (test result), schedule.go (USB plugged or unplugged); frontend/src/features/backups.
//
// The message only says what changed ({kind, id, jobId, status}); the page fetches the new state through the normal
// endpoints, so nothing sensitive travels on the topic. Runs, jobs and destinations are watched at the record level
// (PocketBase hooks) so every code path that saves them is covered; the two changes that are not record writes, a
// test result and a USB disk coming or going, are sent where they are found.
package backups

import (
	"context"
	"errors"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/activity"
)

// Topic is the realtime topic backup changes are sent on, to admins only.
const Topic = "backups"

// Change is the message on Topic. Kind is "run", "job" or "destination"; ID is that record's id; JobID is the backup
// job a run belongs to (the job's own id for a job, empty for a destination); Status is the new status when there is
// one: a run's status, a destination's "ok", "unreachable", "error", "available" or "unavailable", else empty.
type Change struct {
	Kind   string `json:"kind"`
	ID     string `json:"id"`
	JobID  string `json:"jobId"`
	Status string `json:"status"`
}

func (s *Service) emit(c Change) {
	if activity.Subscribed(s.o.App, Topic) {
		activity.Broadcast(s.o.App, Topic, c)
	}
}

func changeOf(rec *core.Record) (Change, bool) {
	switch rec.Collection().Name {
	case ColRuns:
		return Change{Kind: "run", ID: rec.Id, JobID: rec.GetString("job"), Status: rec.GetString("status")}, true
	case ColJobs:
		return Change{Kind: "job", ID: rec.Id, JobID: rec.Id}, true
	case ColDestinations:
		return Change{Kind: "destination", ID: rec.Id}, true
	}
	return Change{}, false
}

// WatchRecords sends a Change whenever a run, job or destination record is created, saved or deleted. Handler ids make
// a second call on the same app replace the first instead of doubling the messages.
func (s *Service) WatchRecords() {
	send := func(e *core.RecordEvent, deleted bool) error {
		if c, ok := changeOf(e.Record); ok {
			if deleted && c.Kind == "run" {
				c.Status = ""
			}
			s.emit(c)
		}
		return e.Next()
	}
	cols := []string{ColRuns, ColJobs, ColDestinations}
	app := s.o.App
	app.OnRecordAfterCreateSuccess(cols...).BindFunc(func(e *core.RecordEvent) error { return send(e, false) })
	app.OnRecordAfterUpdateSuccess(cols...).BindFunc(func(e *core.RecordEvent) error { return send(e, false) })
	app.OnRecordAfterDeleteSuccess(cols...).BindFunc(func(e *core.RecordEvent) error { return send(e, true) })
}

// destStatusOf names a test result for the topic.
func destStatusOf(err error) string {
	switch {
	case err == nil:
		return "ok"
	case errors.Is(err, ErrUnreachable), errors.Is(err, ErrDestinationAbsent):
		return "unreachable"
	}
	return "error"
}

// watchUSB sends "available" or "unavailable" when a USB destination's disk comes or goes. The first look only
// records the state. The scheduler calls it every minute.
func (s *Service) watchUSB(ctx context.Context) {
	recs, err := s.o.App.FindAllRecords(ColDestinations)
	if err != nil {
		return
	}
	s.usbMu.Lock()
	defer s.usbMu.Unlock()
	if s.usbSeen == nil {
		s.usbSeen = map[string]bool{}
	}
	for _, d := range recs {
		if d.GetString("kind") != KindUSB {
			continue
		}
		_, err := s.usbMount(ctx, destSerial(d))
		up := err == nil
		if prev, known := s.usbSeen[d.Id]; known && prev != up {
			status := "unavailable"
			if up {
				status = "available"
			}
			s.emit(Change{Kind: "destination", ID: d.Id, Status: status})
		}
		s.usbSeen[d.Id] = up
	}
}
