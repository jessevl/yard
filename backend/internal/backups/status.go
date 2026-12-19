// @file status.go
// @description What a job shows: last run, changed size, duration, restore points and the error in plain words, per destination, with the next scheduled run and whether it is waiting for a disk.
// Used by: backupjobs.go (ListJobs), api.go.
package backups

import (
	"context"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

// RunView is one run of a job in one destination.
type RunView struct {
	ID            string     `json:"id"`
	Job           string     `json:"job"`
	Destination   string     `json:"destination"`
	Status        string     `json:"status"`
	Trigger       string     `json:"trigger"`
	StartedAt     time.Time  `json:"startedAt"`
	FinishedAt    *time.Time `json:"finishedAt,omitempty"`
	ChangedBytes  int64      `json:"changedBytes"`
	TotalBytes    int64      `json:"totalBytes"`
	Duration      float64    `json:"duration"`
	RestorePoints int        `json:"restorePoints"`
	Snapshots     []SnapRef  `json:"snapshots"`
	Error         string     `json:"error,omitempty"`
	// JobID is the jobs record whose log shows the details (GET /api/yard/jobs/{id}/log).
	JobID string `json:"jobId,omitempty"`
}

func runView(r *core.Record) RunView {
	v := RunView{ID: r.Id, Job: r.GetString("job"), Destination: r.GetString("destination"), Status: r.GetString("status"),
		Trigger: r.GetString("trigger"), StartedAt: r.GetDateTime("startedAt").Time(), ChangedBytes: int64(r.GetFloat("changedBytes")),
		TotalBytes: int64(r.GetFloat("totalBytes")), Duration: r.GetFloat("duration"), RestorePoints: int(r.GetFloat("restorePoints")),
		Error: r.GetString("error"), JobID: r.GetString("jobId"), Snapshots: []SnapRef{}}
	if t := r.GetDateTime("finishedAt"); !t.IsZero() {
		tt := t.Time()
		v.FinishedAt = &tt
	}
	_ = r.UnmarshalJSONField("snapshots", &v.Snapshots)
	if v.Snapshots == nil {
		v.Snapshots = []SnapRef{}
	}
	return v
}

// DestState is how one destination stands for a job.
type DestState struct {
	Destination string `json:"destination"`
	Name        string `json:"name"`
	// Last is the most recent run, whatever its outcome; LastSuccess the most recent one that made restore points.
	Last        *RunView `json:"last,omitempty"`
	LastSuccess *RunView `json:"lastSuccess,omitempty"`
	// Waiting is true when a run is due but the destination's disk is not connected.
	Waiting bool `json:"waiting"`
}

// JobState is a job's status.
type JobState struct {
	Running bool `json:"running"`
	// JobID is the jobs record of the queued or running run, so it can be stopped (POST /api/yard/jobs/{id}/cancel).
	JobID        string      `json:"jobId,omitempty"`
	NextRun      *time.Time  `json:"nextRun,omitempty"`
	Destinations []DestState `json:"destinations"`
	// Status is the worst of the destinations' last runs: succeeded, warning, failed, waiting, never.
	Status string `json:"status"`
}

func (s *Service) lastRuns(jobID, destID string) (last, success *core.Record) {
	filter := "job = {:j} && destination = {:d}"
	p := map[string]any{"j": jobID, "d": destID}
	if r, err := s.o.App.FindRecordsByFilter(ColRuns, filter, "-startedAt", 1, 0, p); err == nil && len(r) > 0 {
		last = r[0]
	}
	if r, err := s.o.App.FindRecordsByFilter(ColRuns, filter+" && (status = 'succeeded' || status = 'warning')", "-startedAt", 1, 0, p); err == nil && len(r) > 0 {
		success = r[0]
	}
	return
}

func (s *Service) jobState(rec *core.Record) JobState {
	v := s.jobView(rec)
	st := JobState{Destinations: []DestState{}, Status: "never"}
	st.JobID = s.activeRun(rec.Id)
	st.Running = st.JobID != ""
	if v.Enabled {
		if t := v.Schedule.nextSlot(s.o.Now()); !t.IsZero() {
			st.NextRun = &t
		}
	}
	// A stopped run is not a problem: it ranks with a success, so the job keeps showing its last real trouble.
	rank := map[string]int{"never": 0, StatusCancelled: 1, "succeeded": 1, "waiting": 2, "warning": 3, "failed": 4}
	for _, id := range v.Destinations {
		d, err := s.o.App.FindRecordById(ColDestinations, id)
		if err != nil {
			continue
		}
		ds := DestState{Destination: id, Name: d.GetString("name")}
		last, ok := s.lastRuns(rec.Id, id)
		if last != nil {
			lv := runView(last)
			ds.Last = &lv
			if rank[lv.Status] > rank[st.Status] || st.Status == "never" {
				st.Status = lv.Status
			}
		}
		if ok != nil {
			sv := runView(ok)
			ds.LastSuccess = &sv
		}
		if due, _ := s.dueFor(v, rec, id); due && v.Enabled && d.GetString("kind") == KindUSB {
			if _, err := s.usbMount(context.Background(), destSerial(d)); err != nil {
				ds.Waiting = true
			}
		}
		st.Destinations = append(st.Destinations, ds)
	}
	return st
}

// Runs lists the latest runs of a job, newest first.
func (s *Service) Runs(jobID string, limit int) ([]RunView, error) {
	recs, err := s.o.App.FindRecordsByFilter(ColRuns, "job = {:j}", "-startedAt", limit, 0, map[string]any{"j": jobID})
	if err != nil {
		return nil, err
	}
	out := make([]RunView, 0, len(recs))
	for _, r := range recs {
		out = append(out, runView(r))
	}
	return out, nil
}
