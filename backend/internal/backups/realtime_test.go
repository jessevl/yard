// @file realtime_test.go
// @description Tests for the admin-only "backups" realtime topic: runs, jobs and destinations send {kind, id, jobId, status}; a shares-only account hears nothing.
package backups

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/subscriptions"

	"yard/internal/auth"
)

func (h *harness) listen(role string) *subscriptions.DefaultClient {
	h.t.Helper()
	tok := h.token(role)
	rec, err := h.app.FindAuthRecordByToken(tok, core.TokenTypeAuth)
	if err != nil {
		h.t.Fatal(err)
	}
	c := subscriptions.NewDefaultClient()
	c.Subscribe(Topic)
	c.Set(apis.RealtimeClientAuthKey, rec)
	h.app.SubscriptionsBroker().Register(c)
	h.t.Cleanup(func() { h.app.SubscriptionsBroker().Unregister(c.Id()) })
	return c
}

// drain collects messages until none arrives for a moment.
func drain(c *subscriptions.DefaultClient) []Change {
	var out []Change
	for {
		select {
		case m := <-c.Channel():
			var ch Change
			if json.Unmarshal(m.Data, &ch) == nil {
				out = append(out, ch)
			}
		case <-time.After(300 * time.Millisecond):
			return out
		}
	}
}

func has(cs []Change, want Change) bool {
	for _, c := range cs {
		if c == want {
			return true
		}
	}
	return false
}

func TestBackupsTopicSendsRunJobAndDestinationChangesToAdminsOnly(t *testing.T) {
	h := newHarness(t)
	admin, shares := h.listen(auth.RoleAdmin), h.listen(auth.RoleMember)
	dest := h.localDest("local", "/mnt/b")
	j, err := h.svc.CreateJob(JobInput{Name: "J", Destinations: []string{dest}, Schedule: Schedule{Kind: "daily", Time: "02:00"}, Sources: Sources{Folders: []string{"/mnt/data/docs"}}})
	if err != nil {
		t.Fatal(err)
	}
	job, _ := h.svc.StartRun("t", j.ID, TriggerManual, nil)
	rec := h.wait(job)
	if err := h.svc.TestDestination(context.Background(), "t", dest); err != nil {
		t.Fatal(err)
	}
	got := drain(admin)
	if !has(got, Change{Kind: "destination", ID: dest}) || !has(got, Change{Kind: "job", ID: j.ID, JobID: j.ID}) ||
		!has(got, Change{Kind: "destination", ID: dest, Status: "ok"}) {
		t.Errorf("destination and job changes missing: %+v", got)
	}
	var running, succeeded bool
	for _, c := range got {
		if c.Kind == "run" && c.JobID == j.ID {
			running = running || c.Status == "running"
			succeeded = succeeded || c.Status == "succeeded"
		}
	}
	if !running || !succeeded {
		t.Errorf("a run should be announced as it starts and when it finishes (%s): %+v", rec.GetString("status"), got)
	}
	if err := h.svc.DeleteJob(j.ID); err != nil {
		t.Fatal(err)
	}
	if got := drain(admin); !has(got, Change{Kind: "job", ID: j.ID, JobID: j.ID}) {
		t.Errorf("a deleted job is announced: %+v", got)
	}
	if heard := drain(shares); len(heard) != 0 {
		t.Errorf("a shares-only account heard %+v", heard)
	}
}

func TestBackupsTopicAnnouncesADiskComingAndGoing(t *testing.T) {
	h := newHarness(t)
	h.disks.set(Disk{Serial: "SN1", Mount: "/mnt/usb1"})
	d, err := h.svc.CreateDestination(context.Background(), "t", DestinationInput{Name: "usb", Kind: KindUSB, Config: DestConfig{DiskSerial: "SN1"}})
	if err != nil {
		t.Fatal(err)
	}
	admin := h.listen(auth.RoleAdmin)
	ctx := context.Background()
	h.svc.watchUSB(ctx) // first look: only remembers
	h.disks.set(Disk{Serial: "SN1"})
	h.svc.watchUSB(ctx)
	h.disks.set(Disk{Serial: "SN1", Mount: "/mnt/usb1"})
	h.svc.watchUSB(ctx)
	got := drain(admin)
	if !has(got, Change{Kind: "destination", ID: d.ID, Status: "unavailable"}) || !has(got, Change{Kind: "destination", ID: d.ID, Status: "available"}) {
		t.Errorf("plug changes: %+v", got)
	}
}
