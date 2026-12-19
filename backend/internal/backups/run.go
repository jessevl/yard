// @file run.go
// @description Runs a backup job: prepares each source (dump the database or stop the app briefly), writes one restic snapshot per source to every destination, applies retention, records a run per destination and tells the person when something failed.
// Used by: api.go, schedule.go.
//
// A source that fails does not stop the others, and a destination that is unavailable does not stop the rest: the job
// ends with a status per destination. Apps that were stopped for the copy are always started again, even when the copy
// failed or the job was cancelled.
package backups

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/activity"
	"yard/internal/jobs"
	"yard/internal/notify"
)

// Triggers recorded on a run.
const (
	TriggerSchedule  = "schedule"
	TriggerManual    = "manual"
	TriggerPreUpdate = "pre-update"
	TriggerCatchUp   = "catch-up"
)

// ErrBusy: the job is already queued or running.
var ErrBusy = errors.New("that backup is already running")

// SnapRef is a snapshot a run made.
type SnapRef struct {
	Source string `json:"source"`
	ID     string `json:"id"`
	Added  int64  `json:"added"`
	Total  int64  `json:"total"`
}

// unit is one source of a job: one tag, one set of paths, one snapshot per destination.
type unit struct {
	source string
	tag    string
	// prepare makes the source ready (dump, stop). finish undoes it and must always be called when prepare returned nil.
	prepare func(ctx context.Context, log func(string, ...any)) (paths, excludes []string, finish func() error, err error)
}

func jobResource(id string) string { return "backup:" + id }

// Busy reports whether a run of the job is queued or running.
func (s *Service) Busy(jobID string) bool { return s.activeRun(jobID) != "" }

// activeRun is the jobs record id of the job's queued or running run, or "".
func (s *Service) activeRun(jobID string) string {
	recs, err := s.o.App.FindAllRecords(jobs.Collection,
		dbx.In("status", string(jobs.Queued), string(jobs.Running)), dbx.HashExp{"resource": jobResource(jobID)})
	if err != nil || len(recs) == 0 {
		return ""
	}
	return recs[0].Id
}

func (s *Service) appBusy(slug string) bool {
	recs, err := s.o.App.FindAllRecords(jobs.Collection,
		dbx.In("status", string(jobs.Queued), string(jobs.Running)), dbx.HashExp{"resource": "app:" + slug})
	return err == nil && len(recs) > 0
}

// StartRun queues a run of the job. dests limits it to some destinations (the scheduler's catch-up); empty means all.
func (s *Service) StartRun(actor, jobID, trigger string, dests []string) (*jobs.Job, error) {
	rec, err := s.o.App.FindRecordById(ColJobs, jobID)
	if err != nil {
		return nil, ErrNotFound
	}
	if s.Busy(jobID) {
		return nil, ErrBusy
	}
	view := s.jobView(rec)
	if len(view.Destinations) == 0 {
		return nil, invalid("This job has no destination yet. Choose where it backs up to.")
	}
	return s.o.Jobs.Start(s.actorFor(actor), KindRun, jobResource(jobID), func(ctx context.Context, j *jobs.Job) error {
		return s.runJob(ctx, j, jobID, trigger, dests)
	})
}

type destRun struct {
	dest  *core.Record
	rec   *core.Record
	repo  resolved
	live  bool
	snaps []SnapRef
	added int64
	total int64
	errs  []string
	warns []string
	kept  int
	begun time.Time
}

func (d *destRun) name() string { return d.dest.GetString("name") }

func (s *Service) newRun(jobID string, dest *core.Record, trigger, jobRecID string, status string) (*core.Record, error) {
	col, err := s.o.App.FindCachedCollectionByNameOrId(ColRuns)
	if err != nil {
		return nil, err
	}
	r := core.NewRecord(col)
	r.Set("job", jobID)
	r.Set("destination", dest.Id)
	r.Set("status", status)
	r.Set("trigger", trigger)
	r.Set("startedAt", s.o.Now().UTC())
	r.Set("jobId", jobRecID)
	return r, s.o.App.Save(r)
}

func (s *Service) runJob(ctx context.Context, j *jobs.Job, jobID, trigger string, only []string) error {
	started := s.o.Now()
	rec, err := s.o.App.FindRecordById(ColJobs, jobID)
	if err != nil {
		return ErrNotFound
	}
	view := s.jobView(rec)
	actor := "job:" + j.ID
	j.Logf("Backup job %q (%s).", view.Name, trigger)

	var dests []*destRun
	for _, id := range view.Destinations {
		if len(only) > 0 && !slices.Contains(only, id) {
			continue
		}
		drec, err := s.o.App.FindRecordById(ColDestinations, id)
		if err != nil {
			continue
		}
		d := &destRun{dest: drec, begun: s.o.Now()}
		d.rec, err = s.newRun(jobID, drec, trigger, j.ID, "running")
		if err != nil {
			return fmt.Errorf("record run: %w", err)
		}
		d.repo, err = s.open(ctx, drec)
		if err != nil {
			d.errs = append(d.errs, PlainFor(d.dest.GetString("kind"), err))
			j.Logf("%s: %v", d.name(), err)
			if errors.Is(err, ErrDestinationAbsent) {
				d.rec.Set("status", "waiting")
			}
		} else if err := s.restic.Probe(ctx, d.repo.Repo, actor); err != nil {
			s.noteReach(drec, err)
			d.errs = append(d.errs, PlainFor(d.dest.GetString("kind"), err))
			j.Logf("%s: %v", d.name(), err)
		} else {
			s.noteReach(drec, nil)
			d.live = true
		}
		dests = append(dests, d)
	}
	defer func() {
		for _, d := range dests {
			d.repo.Close()
		}
	}()

	units := s.unitsOf(view, actor)
	var firstErr error
	for i, u := range units {
		if ctx.Err() != nil {
			break
		}
		j.Progress(float64(i)/float64(len(units)+1)*100, "Backing up "+u.source)
		if err := s.runUnit(ctx, j, view, u, dests, actor); err != nil && firstErr == nil {
			firstErr = err
		}
	}

	if ctx.Err() == nil {
		j.Progress(90, "Removing old restore points")
		for _, d := range dests {
			if !d.live || len(d.snaps) == 0 {
				continue
			}
			res, err := s.restic.Forget(ctx, d.repo.Repo, actor, "job:"+jobID, view.Retention)
			if err != nil {
				d.warns = append(d.warns, "Old restore points could not be removed: "+PlainFor(d.dest.GetString("kind"), err))
				j.Logf("%s: forget: %v", d.name(), err)
				continue
			}
			d.kept = (res.Kept + len(units) - 1) / max(1, len(units)) // one restore point holds a snapshot per source
			j.Logf("%s: kept %d restore points, removed %d.", d.name(), res.Kept, res.Removed)
		}
	}
	s.finishRuns(j, view, dests, started, ctx.Err() != nil && j.StopRequested())
	if ctx.Err() != nil {
		return ctx.Err()
	}
	failed := 0
	for _, d := range dests {
		if len(d.snaps) == 0 {
			failed++
		}
	}
	if failed == len(dests) && len(dests) > 0 {
		if firstErr != nil {
			return firstErr
		}
		return errors.New("nothing was backed up")
	}
	return nil
}

// unitsOf lists the job's sources in a fixed order: settings first (small, and the box can be rebuilt from it), apps, folders.
func (s *Service) unitsOf(v BackupJob, actor string) []unit {
	var out []unit
	if v.Sources.Settings {
		out = append(out, unit{source: "settings", tag: "settings", prepare: s.prepareSettings})
	}
	for _, a := range v.Sources.Apps {
		a := a
		out = append(out, unit{source: "app:" + a.Slug, tag: "app:" + a.Slug,
			prepare: func(ctx context.Context, log func(string, ...any)) ([]string, []string, func() error, error) {
				return s.prepareApp(ctx, actor, a, v.DumpMode, false, log)
			}})
	}
	for _, f := range v.Sources.Folders {
		f := f
		out = append(out, unit{source: "folder:" + f, tag: "folder:" + f,
			prepare: func(ctx context.Context, log func(string, ...any)) ([]string, []string, func() error, error) {
				if !s.o.Exists(s.hostPath(f)) {
					return nil, nil, nil, fmt.Errorf("The folder %s is not there", f)
				}
				return []string{s.hostPath(f)}, nil, nil, nil
			}})
	}
	return out
}

// prepareApp dumps databases or stops the app, and returns the paths of its snapshot.
func (s *Service) prepareApp(ctx context.Context, actor string, a AppSource, def string, skipBusy bool, log func(string, ...any)) ([]string, []string, func() error, error) {
	p, err := s.plan(ctx, a.Slug, a.Consistency, def, a.SkipFiles)
	if err != nil {
		return nil, nil, nil, err
	}
	if !skipBusy && p.Mode == ConsistencyStop && p.Running && s.appBusy(a.Slug) {
		return nil, nil, nil, fmt.Errorf("%s is being updated or changed right now; it will be backed up next time", a.Slug)
	}
	log("%s: %s (%d paths).", a.Slug, modeWords(p.Mode), len(p.Paths))
	if len(p.LeftOut) > 0 {
		log("%s: left out %s: a Yard folder is backed up only by a job that includes it.", a.Slug, strings.Join(p.LeftOut, ", "))
	}
	switch p.Mode {
	case ConsistencyDump:
		dir := s.stagingDir(a.Slug)
		_ = os.RemoveAll(dir)
		for _, db := range p.DBs {
			n, err := s.Dump(ctx, db, dir)
			if err != nil {
				_ = os.RemoveAll(dir)
				return nil, nil, nil, err
			}
			log("Dumped %s (%s): %s.", db.Service, db.Kind, humanBytes(n))
		}
		return p.Paths, p.Excludes, func() error { return os.RemoveAll(dir) }, nil
	case ConsistencyStop:
		restart, err := s.stopFor(ctx, actor, p, log)
		if err != nil {
			return nil, nil, nil, err
		}
		return p.Paths, p.Excludes, restart, nil
	}
	return p.Paths, p.Excludes, nil, nil
}

func modeWords(m string) string {
	switch m {
	case ConsistencyDump:
		return "database dumped first, app keeps running"
	case ConsistencyStop:
		return "app stopped briefly for the copy"
	}
	return "copied while it runs"
}

func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}

// runUnit prepares one source and snapshots it to every live destination.
func (s *Service) runUnit(ctx context.Context, j *jobs.Job, v BackupJob, u unit, dests []*destRun, actor string) error {
	paths, excludes, finish, err := u.prepare(ctx, j.Logf)
	if err != nil {
		msg := fmt.Sprintf("%s: %s", u.source, Plain(err))
		j.Logf("%s", msg)
		for _, d := range dests {
			d.warns = append(d.warns, msg)
		}
		return err
	}
	var firstErr error
	for _, d := range dests {
		if !d.live {
			continue
		}
		tags := []string{"yard", "job:" + v.ID, u.tag}
		res, err := s.restic.Backup(ctx, d.repo.Repo, actor, BackupSpec{Paths: paths, Excludes: excludes, Tags: tags,
			OnProgress: func(p Progress) { j.Logf("%s: %.0f%% (%s)", u.source, p.Percent, humanBytes(p.BytesDone)) }})
		if err != nil {
			j.Logf("%s to %s failed: %v", u.source, d.name(), err)
			d.warns = append(d.warns, fmt.Sprintf("%s: %s", u.source, PlainFor(d.dest.GetString("kind"), err)))
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		sum := res.Summary
		d.snaps = append(d.snaps, SnapRef{Source: u.source, ID: sum.SnapshotID, Added: sum.DataAdded, Total: sum.TotalBytes})
		d.added += sum.DataAdded
		d.total += sum.TotalBytes
		j.Logf("%s to %s: snapshot %s, %s changed.", u.source, d.name(), shortID(sum.SnapshotID), humanBytes(sum.DataAdded))
		if n := len(res.Errors); n > 0 {
			d.warns = append(d.warns, fmt.Sprintf("%s: %d file(s) could not be read, for example %s.", u.source, n, res.Errors[0].Item))
		}
	}
	if finish != nil {
		if ferr := finish(); ferr != nil {
			j.Logf("%v", ferr)
			for _, d := range dests {
				d.warns = append(d.warns, ferr.Error())
			}
			s.notify(v, "An app did not start again after its backup", ferr.Error(), false)
			if firstErr == nil {
				firstErr = ferr
			}
		}
	}
	return firstErr
}

func shortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

// finishRuns saves each destination's outcome and notifies. stopped is true when a person cancelled the run: each
// destination's run is saved as cancelled, nothing is reported as a failure, and the scheduler waits for the job's
// next time (dueFor).
func (s *Service) finishRuns(j *jobs.Job, v BackupJob, dests []*destRun, started time.Time, stopped bool) {
	allOK := true
	var problems []string
	for _, d := range dests {
		status := "succeeded"
		switch {
		case stopped:
			status = StatusCancelled
			d.errs = append(d.errs, "Stopped before it finished.")
		case d.rec.GetString("status") == "waiting" && len(d.snaps) == 0:
			status = "waiting"
		case len(d.snaps) == 0:
			status = "failed"
		case len(d.errs) > 0 || len(d.warns) > 0:
			status = "warning"
		}
		d.rec.Set("status", status)
		d.rec.Set("finishedAt", s.o.Now().UTC())
		d.rec.Set("changedBytes", d.added)
		d.rec.Set("totalBytes", d.total)
		d.rec.Set("duration", s.o.Now().Sub(d.begun).Seconds())
		d.rec.Set("restorePoints", d.kept)
		d.rec.Set("snapshots", d.snaps)
		d.rec.Set("error", truncate(strings.Join(append(slices.Clone(d.errs), d.warns...), " "), 1900))
		if err := s.o.App.Save(d.rec); err != nil {
			j.Logf("Could not save the run of %s: %v", d.name(), err)
		}
		if status != "succeeded" && status != "waiting" {
			allOK = false
			problems = append(problems, d.name()+": "+d.rec.GetString("error"))
		}
		if status == "succeeded" || status == "warning" {
			s.updateUsage(j, d)
		}
	}
	if stopped {
		j.Logf("Stopped before it finished; the next run is at the job's next time.")
		_, _ = activity.Record(s.o.App, activity.Event{Kind: "backup.run", Level: activity.Info, Title: "Backup stopped: " + v.Name, Link: "/backups", Actor: "system", Key: "backup:" + v.ID})
		return
	}
	level := activity.Info
	title := "Backup finished: " + v.Name
	if !allOK {
		level, title = activity.Watch, "Backup problem: "+v.Name
	}
	_, _ = activity.Record(s.o.App, activity.Event{Kind: "backup.run", Level: level, Title: title, Detail: strings.Join(problems, "\n"), Link: "/backups", Actor: "system", Key: "backup:" + v.ID})
	s.notify(v, "Backup failed: "+v.Name, strings.Join(problems, "\n"), allOK)
}

// updateUsage records the repository size after a run on a local or USB destination (cheap there; remote sizes are read by the check).
func (s *Service) updateUsage(j *jobs.Job, d *destRun) {
	k := d.dest.GetString("kind")
	if k != KindLocal && k != KindUSB {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	st, err := s.restic.Stats(ctx, d.repo.Repo, "job:"+j.ID)
	if err != nil {
		return
	}
	u := Usage{Bytes: st.Bytes, Snapshots: st.Snapshots, At: s.o.Now()}
	d.dest.Set("usage", u)
	_ = s.o.App.Save(d.dest)
	s.recordSize(d.dest.Id, u)
}

func (s *Service) notify(v BackupJob, title, detail string, resolved bool) {
	if s.o.Notifier == nil {
		return
	}
	if resolved && !s.wasFailing(v.ID) {
		return
	}
	level := notify.LevelFailed
	s.o.Notifier.Enqueue(notify.Message{Group: "backup:" + v.ID, Resolved: resolved, Level: level, Title: title, Detail: detail, Link: "/backups"})
}

// wasFailing is true when the run before the latest one did not succeed, so a recovery is announced once.
func (s *Service) wasFailing(jobID string) bool {
	recs, err := s.o.App.FindRecordsByFilter(ColRuns, "job = {:j}", "-startedAt", 3, 0, map[string]any{"j": jobID})
	if err != nil || len(recs) < 2 {
		return false
	}
	st := recs[1].GetString("status")
	return st == "failed" || st == "warning"
}
