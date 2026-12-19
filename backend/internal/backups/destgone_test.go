// @file destgone_test.go
// @description Tests for a destination whose backups were deleted outside Yard: a run marks it, Start again
// makes a new repository there, and nothing is ever replaced or created on a disk that is not mounted.
package backups

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

func TestARunMarksADestinationWhoseBackupsAreGoneAndStartAgainMakesNewOnes(t *testing.T) {
	h := newHarness(t)
	dest := h.localDest("Shelf", "/mnt/b")
	j, err := h.svc.CreateJob(JobInput{Name: "Docs", Destinations: []string{dest}, Schedule: Schedule{Kind: "daily", Time: "02:00"}, Sources: Sources{Folders: []string{"/mnt/data/docs"}}})
	if err != nil {
		t.Fatal(err)
	}
	loc := h.svc.hostPath("/mnt/b")
	h.fr.Drop(loc)

	job, _ := h.svc.StartRun("t", j.ID, TriggerManual, nil)
	run := h.wait(job)
	runs, _ := h.app.FindAllRecords(ColRuns)
	if len(runs) != 1 || runs[0].GetString("status") != "failed" || !strings.Contains(runs[0].GetString("error"), "Start again") {
		t.Fatalf("run = %v %+v", run.GetString("status"), runs[0].FieldsData())
	}
	if d := h.dest(dest); !d.Gone {
		t.Fatal("destination not marked gone")
	}
	if h.fr.Snapshots(loc) != -1 {
		t.Fatal("a run created a repository by itself")
	}

	admin := h.admin()
	res := h.call("POST", "/api/yard/backups/destinations/"+dest+"/start-again", admin, "")
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"id":"`+dest+`"`) || !strings.Contains(res.Body.String(), `"gone":false`) {
		t.Fatalf("start again = %d %s", res.Code, res.Body)
	}
	if h.fr.Snapshots(loc) != 0 {
		t.Fatal("no new repository")
	}
	if d := h.dest(dest); d.Gone || d.Usage != nil || d.LastCheck != nil {
		t.Fatalf("destination after start again: %+v", d)
	}
	if a, _ := h.app.FindAllRecords("audit"); !hasAudit(a, "backups.destination.start-again") {
		t.Error("not audited")
	}
	job, _ = h.svc.StartRun("t", j.ID, TriggerManual, nil)
	if h.wait(job); h.fr.Snapshots(loc) != 1 {
		t.Error("the next run did not back up")
	}

	// Backups that are there are never replaced.
	res = h.call("POST", "/api/yard/backups/destinations/"+dest+"/start-again", admin, "")
	if res.Code != http.StatusBadRequest || !strings.Contains(res.Body.String(), "still there") || h.fr.Snapshots(loc) != 1 {
		t.Fatalf("second start again = %d %s", res.Code, res.Body)
	}
}

func TestTestClearsAndSetsTheGoneMark(t *testing.T) {
	h := newHarness(t)
	dest := h.localDest("Shelf", "/mnt/b")
	loc := h.svc.hostPath("/mnt/b")
	h.fr.Drop(loc)
	if err := h.svc.TestDestination(context.Background(), "t", dest); err == nil || !h.dest(dest).Gone {
		t.Fatalf("test = %v, gone %v", err, h.dest(dest).Gone)
	}
	h.fr.Seed(loc, h.svc.DerivedPassword())
	if err := h.svc.TestDestination(context.Background(), "t", dest); err != nil || h.dest(dest).Gone {
		t.Fatalf("test = %v, gone %v", err, h.dest(dest).Gone)
	}
}

func TestStartAgainRefusesADiskThatIsNotMounted(t *testing.T) {
	h := newHarness(t)
	dest := h.localDest("Shelf", "/mnt/b")
	loc := h.svc.hostPath("/mnt/b")
	h.fr.Drop(loc)
	h.svc.o.DiskGuard = func(paths []string) []string {
		for _, p := range paths {
			if strings.HasPrefix(p, "/mnt/b") {
				return []string{"shelf"}
			}
		}
		return nil
	}
	res := h.call("POST", "/api/yard/backups/destinations/"+dest+"/start-again", h.admin(), "")
	if res.Code != http.StatusConflict || h.fr.Snapshots(loc) != -1 {
		t.Fatalf("start again = %d %s", res.Code, res.Body)
	}
	res = h.call("POST", "/api/yard/backups/destinations/"+dest+"/start-again", h.token("member"), "")
	if res.Code != http.StatusForbidden {
		t.Errorf("member = %d", res.Code)
	}
}

func TestRepoGoneCountsAMissingAzureContainerButNotMissingRights(t *testing.T) {
	if !repoGone(ErrRepoMissing) || !repoGone(ErrAzureContainer) || repoGone(ErrUnreachable) || repoGone(nil) {
		t.Error("gone classification")
	}
	if repoGone(fmt.Errorf("%w: %w", ErrAzureContainer, ErrAzurePermission)) {
		t.Error("missing rights counted as gone")
	}
}

func (h *harness) dest(id string) Destination {
	h.t.Helper()
	rec, err := h.app.FindRecordById(ColDestinations, id)
	if err != nil {
		h.t.Fatal(err)
	}
	return h.svc.destView(context.Background(), rec)
}

func hasAudit(recs []*core.Record, action string) bool {
	for _, r := range recs {
		if r.GetString("action") == action {
			return true
		}
	}
	return false
}
