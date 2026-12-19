// @file cancel_test.go
// @description A backup a person stops is saved as cancelled in every destination, raises no failure, and is not started again by the scheduler until the job's next time.
package backups

import (
	"context"
	"testing"
	"time"

	"yard/internal/activity"
)

func TestStoppedRunIsCancelledAndWaitsForTheNextTime(t *testing.T) {
	h := newHarness(t)
	h.addApp("immich")
	dest := h.localDest("local", "/mnt/b")
	j, err := h.svc.CreateJob(JobInput{Name: "Nightly", Destinations: []string{dest}, Schedule: Schedule{Kind: "daily", Time: "02:00"},
		Sources: Sources{Apps: []AppSource{{Slug: "immich"}}}})
	if err != nil {
		t.Fatal(err)
	}
	// A scheduled time has passed since the job was made, so it is due.
	h.advance(25 * time.Hour)
	rec, _ := h.app.FindRecordById(ColJobs, j.ID)
	if due, _ := h.svc.dueFor(h.svc.jobView(rec), rec, dest); !due {
		t.Fatal("the job is not due before the run")
	}

	started := make(chan struct{})
	h.ex.block = func(ctx context.Context) error {
		close(started)
		<-ctx.Done()
		return ctx.Err()
	}
	job, err := h.svc.StartRun("schedule:backups", j.ID, TriggerSchedule, nil)
	if err != nil {
		t.Fatal(err)
	}
	<-started
	if view, _ := h.app.FindRecordById(ColJobs, j.ID); h.svc.jobState(view).JobID != job.ID {
		t.Errorf("the running run's job id is not shown, so it cannot be stopped")
	}
	if err := h.jobs.Cancel(job.ID); err != nil {
		t.Fatal(err)
	}
	if r := h.wait(job); r.GetString("status") != "cancelled" {
		t.Fatalf("job %s %q", r.GetString("status"), r.GetString("error"))
	}

	runs, _ := h.svc.Runs(j.ID, 5)
	if len(runs) != 1 || runs[0].Status != StatusCancelled || runs[0].FinishedAt == nil {
		t.Fatalf("runs %+v", runs)
	}
	if view, _ := h.app.FindRecordById(ColJobs, j.ID); h.svc.jobState(view).Status == "failed" || h.svc.jobState(view).JobID != "" {
		t.Errorf("after the stop the job shows %+v", h.svc.jobState(view))
	}
	evs, _ := h.app.FindAllRecords(activity.Collection)
	for _, e := range evs {
		if e.GetString("level") != string(activity.Info) {
			t.Errorf("a stopped run raised %q: %s", e.GetString("level"), e.GetString("title"))
		}
	}

	rec, _ = h.app.FindRecordById(ColJobs, j.ID)
	if due, _ := h.svc.dueFor(h.svc.jobView(rec), rec, dest); due {
		t.Error("the scheduler would start the stopped run again right away")
	}
	h.advance(24 * time.Hour)
	if due, _ := h.svc.dueFor(h.svc.jobView(rec), rec, dest); !due {
		t.Error("the job is not due at its next time after a stop")
	}
}
