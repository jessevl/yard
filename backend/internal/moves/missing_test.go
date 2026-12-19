// @file missing_test.go
// @description Tests of an app move whose files folder does not exist yet (a split of a Lighthouse with no books): the plan says so with 0 files, the run copies nothing, makes the folder through hostfs and switches, a first file written before the stop is copied by the last pass, no old copy is left to remove, and any other missing source is still an error.
package moves_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"yard/internal/moves"
)

// emptySplitRig is the split rig of an app that has not made its files folder: ./data exists, ./data/storage does not.
func emptySplitRig(t *testing.T) *rig {
	t.Helper()
	r, _ := splitRig(t)
	if err := os.RemoveAll(filepath.Join(r.root, "srv/yard/apps/immich/data/storage")); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestPlanForAFilesFolderTheAppHasNotMade(t *testing.T) {
	r := emptySplitRig(t)
	m, rec := r.plan(`{"kind":"app-files","app":"immich","destDisk":"DATA1"}`)
	if rec.Code != http.StatusOK || !m.Plan.OK {
		t.Fatalf("plan: %d %s", rec.Code, rec.Body)
	}
	p := m.Plan
	if p.Files != 0 || p.Bytes != 0 || len(p.Items) != 1 || !p.Items[0].Missing || p.Items[0].Dest != "/mnt/data1/apps/immich/storage" {
		t.Errorf("plan = %+v", p)
	}
	want := "Immich has no storage yet. Yard makes the folder on data1 and points Immich at it; nothing is copied."
	if len(p.Notes) != 1 || p.Notes[0] != want {
		t.Errorf("notes = %q, want %q", p.Notes, want)
	}
}

func TestMissingFilesFolderIsMadeAndSwitchedWithoutCopying(t *testing.T) {
	r := emptySplitRig(t)
	m, _ := r.plan(`{"kind":"app-files","app":"immich","destDisk":"DATA1"}`)
	got := r.run(m)
	if got.State != moves.StateDone || got.Report.RolledBack || got.Report.AppStopped {
		t.Fatalf("move = %s %q %+v", got.State, got.Error, got.Report)
	}
	if n := len(r.passes()); n != 0 {
		t.Errorf("%d units ran: %+v", n, r.passes())
	}
	if want := "stop,write-compose,recreate"; strings.Join(r.sequence(), ",") != want {
		t.Errorf("sequence = %v, want %s", r.sequence(), want)
	}
	if fi, err := os.Stat(filepath.Join(r.root, "mnt/data1/apps/immich/storage")); err != nil || !fi.IsDir() {
		t.Errorf("the destination folder was not made: %v", err)
	}
	text, _ := r.apps.Compose("immich")
	if want := readGolden(t, "split-after.golden"); text != want {
		t.Errorf("compose differs from split-after.golden:\n%s", text)
	}
	if !got.Report.NoOldCopy {
		t.Errorf("report = %+v", got.Report)
	}
	rec := r.do("POST", "/api/yard/moves/"+m.ID+"/remove-source/confirmation", `{"name":"storage"}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "Nothing was left behind.") {
		t.Errorf("remove-source: %d %s", rec.Code, rec.Body)
	}
}

// Docker makes an empty folder at the old path when the app is recreated with the nested files bind; that is still nothing left behind.
func TestAnEmptyMountPointAfterTheSwitchIsNothingLeftBehind(t *testing.T) {
	r := emptySplitRig(t)
	m, _ := r.plan(`{"kind":"app-files","app":"immich","destDisk":"DATA1"}`)
	r.apps.onRecreate = func() {
		if err := os.MkdirAll(filepath.Join(r.root, "srv/yard/apps/immich/data/storage"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	got := r.run(m)
	if got.State != moves.StateDone || !got.Report.NoOldCopy {
		t.Fatalf("move = %s %q %+v", got.State, got.Error, got.Report)
	}
}

func TestAMountPointWithFilesAfterTheSwitchIsAnOldCopy(t *testing.T) {
	r := emptySplitRig(t)
	m, _ := r.plan(`{"kind":"app-files","app":"immich","destDisk":"DATA1"}`)
	r.apps.onRecreate = func() { r.mkfiles("/srv/yard/apps/immich/data/storage", map[string]string{"late.txt": "1"}) }
	got := r.run(m)
	if got.State != moves.StateDone || got.Report.NoOldCopy {
		t.Fatalf("move = %s %q %+v", got.State, got.Error, got.Report)
	}
}

func TestFirstFileWrittenBeforeTheStopIsCopiedByTheLastPass(t *testing.T) {
	r := emptySplitRig(t)
	m, _ := r.plan(`{"kind":"app-files","app":"immich","destDisk":"DATA1"}`)
	r.apps.onStop = func() { r.mkfiles("/srv/yard/apps/immich/data/storage", map[string]string{"first.txt": "1"}) }
	got := r.run(m)
	if got.State != moves.StateDone || !got.Report.Verified || got.Report.NoOldCopy {
		t.Fatalf("move = %s %q %+v", got.State, got.Error, got.Report)
	}
	if want := "stop,last,verify,write-compose,recreate"; strings.Join(r.sequence(), ",") != want {
		t.Errorf("sequence = %v, want %s", r.sequence(), want)
	}
	calls := r.passes()
	if len(calls) != 2 || !contains(calls[0].Args, "--delete") {
		t.Fatalf("passes = %+v", calls)
	}
	if rec := r.do("POST", "/api/yard/moves/"+m.ID+"/remove-source/confirmation", `{"name":"storage"}`); rec.Code != http.StatusOK {
		t.Errorf("the old copy exists now and may be removed: %d %s", rec.Code, rec.Body)
	}
}

func TestAnotherMissingSourceIsStillAnError(t *testing.T) {
	r := emptySplitRig(t)
	// The parent bind folder is missing too.
	if err := os.RemoveAll(filepath.Join(r.root, "srv/yard/apps/immich/data")); err != nil {
		t.Fatal(err)
	}
	if _, rec := r.plan(`{"kind":"app-files","app":"immich","destDisk":"DATA1"}`); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "is not a folder on this server") {
		t.Errorf("missing parent: %d %s", rec.Code, rec.Body)
	}
	// A folder that is not a known files path is no exception, whether or not its parent exists.
	r2 := emptySplitRig(t)
	r2.apps.mu.Lock()
	r2.apps.wantFiles = nil
	r2.apps.mu.Unlock()
	if _, rec := r2.plan(`{"kind":"app-files","app":"immich","sources":["/srv/yard/apps/immich/data/storage"],"destDisk":"DATA1"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("not a known files path: %d %s", rec.Code, rec.Body)
	}
	// A state move never gets the exception.
	if _, rec := stateRig(t).plan(`{"kind":"app-state","app":"immich","sources":["/srv/yard/apps/immich/nothere"],"destDisk":"DATA2"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("state: %d", rec.Code)
	}
}
