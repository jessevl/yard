// @file check.go
// @description The integrity check of a destination: `restic check` with a subset of the data, monthly or on request, recorded on the destination, with the repository size.
// Used by: schedule.go, api.go.
package backups

import (
	"context"
	"fmt"

	"ganigeorgiev.com/pocketbase/dbx"

	"yard/internal/activity"
	"yard/internal/jobs"
	"yard/internal/notify"
)

func destResource(id string) string { return "backup-dest:" + id }

// StartCheck queues an integrity check reading subsetPercent of the destination's data (0 checks the structure only).
func (s *Service) StartCheck(actor, destID string, subsetPercent int) (*jobs.Job, error) {
	rec, err := s.o.App.FindRecordById(ColDestinations, destID)
	if err != nil {
		return nil, ErrNotFound
	}
	if subsetPercent < 0 || subsetPercent > 100 {
		return nil, invalid("The part of the data to read must be between 0 and 100 percent.")
	}
	runs, err := s.o.App.FindAllRecords(jobs.Collection,
		dbx.In("status", string(jobs.Queued), string(jobs.Running)), dbx.HashExp{"resource": destResource(destID), "kind": KindCheck})
	if err == nil && len(runs) > 0 {
		return nil, ErrBusy
	}
	return s.o.Jobs.Start(s.actorFor(actor), KindCheck, destResource(destID), func(ctx context.Context, j *jobs.Job) error {
		return s.runCheck(ctx, j, rec.Id, subsetPercent)
	})
}

func (s *Service) runCheck(ctx context.Context, j *jobs.Job, destID string, subset int) error {
	rec, err := s.o.App.FindRecordById(ColDestinations, destID)
	if err != nil {
		return ErrNotFound
	}
	name := rec.GetString("name")
	r, err := s.open(ctx, rec)
	if err != nil {
		return err
	}
	defer r.Close()
	actor := "job:" + j.ID
	j.Logf("Checking %s, reading %d%% of its data.", name, subset)
	j.Progress(10, "Checking "+name)
	res, err := s.restic.Check(ctx, r.Repo, actor, subset)
	if err != nil {
		return fmt.Errorf("check %s: %w", name, err)
	}
	rec.Set("lastCheck", CheckStatus{At: s.o.Now(), OK: res.OK, Errors: res.Errors, Detail: res.Detail, Subset: subset})
	j.Progress(80, "Measuring the repository")
	if st, err := s.restic.Stats(ctx, r.Repo, actor); err == nil {
		u := Usage{Bytes: st.Bytes, Snapshots: st.Snapshots, At: s.o.Now()}
		rec.Set("usage", u)
		defer s.recordSize(rec.Id, u)
	}
	if err := s.o.App.Save(rec); err != nil {
		return fmt.Errorf("save the result: %w", err)
	}
	if res.OK {
		j.Logf("The check found no problems.")
		_, _ = activity.Record(s.o.App, activity.Event{Kind: "backup.check", Level: activity.Info, Title: "Backup check passed: " + name, Link: "/backups", Actor: "system"})
		return nil
	}
	msg := fmt.Sprintf("The check of %s found %d problem(s). %s", name, res.Errors, res.Detail)
	j.Logf("%s", msg)
	_, _ = activity.Record(s.o.App, activity.Event{Kind: "backup.check", Level: activity.Failed, Title: "Backup check found problems: " + name, Detail: res.Detail, Link: "/backups", Actor: "system", Key: "backup-check:" + destID})
	if s.o.Notifier != nil {
		s.o.Notifier.Enqueue(notify.Message{Group: "backup-check:" + destID, Level: notify.LevelFailed, Title: "Backup check found problems: " + name, Detail: res.Detail, Link: "/backups"})
	}
	return fmt.Errorf("%s", msg)
}
