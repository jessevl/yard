// @file unsplit_test.go
// @description Tests of moving an app's files back to the disk that holds its state (the reverse of the split): the destination is the folder the files' path maps to inside ./data, the separate bind leaves the compose file and the label stays (golden before and after), an empty or kept split copy is reused, a failed switch puts the compose file back, and removing the old copy takes the folder on the Files disk only.
package moves_test

import (
	"net/http"
	"os"
	"strings"
	"testing"

	"yard/internal/hostexec"
	"yard/internal/moves"
)

const toSystem = `{"kind":"app-files","app":"immich","destDisk":"SYS"}`

// splitDone is a rig whose app was split: state in ./data on the system disk, files on data1, and the split's old copy kept.
func splitDone(t *testing.T) (*rig, moves.Move) {
	t.Helper()
	r, _ := splitRig(t)
	r.mu.Lock()
	for i := range r.views {
		switch r.views[i].Serial {
		case "DATA1":
			r.views[i].Use = []string{"files"}
		case "SYS":
			r.views[i].Use = []string{"apps", "files"}
		}
	}
	r.mu.Unlock()
	first := r.run(r.splitMove())
	if first.State != moves.StateDone {
		t.Fatalf("split = %s %q", first.State, first.Error)
	}
	return r, first
}

func TestUnsplitTargetsTheFolderInsideState(t *testing.T) {
	r, first := splitDone(t)
	m, rec := r.plan(toSystem)
	if rec.Code != http.StatusOK || !m.Plan.OK {
		t.Fatalf("plan: %d %s", rec.Code, rec.Body)
	}
	if len(m.Pairs) != 1 || m.Pairs[0].Src != "/mnt/data1/apps/immich/storage" || m.Pairs[0].Dst != "/srv/yard/apps/immich/data/storage" {
		t.Errorf("pairs = %+v", m.Pairs)
	}
	if m.Plan.Items[0].Dest != "/srv/yard/apps/immich/data/storage" || m.Plan.ConfirmName != "storage" {
		t.Errorf("plan = %+v", m.Plan)
	}
	// The kept copy of the split is the destination: reused, not refused.
	if len(m.Plan.Reuses) != 1 || m.Plan.Reuses[0].MoveID != first.ID {
		t.Errorf("reuses = %+v", m.Plan.Reuses)
	}
}

func TestUnsplitTakesTheBindOutAndKeepsTheLabel(t *testing.T) {
	r, first := splitDone(t)
	m, _ := r.plan(toSystem)
	before := len(r.passes())
	got := r.run(m)
	if got.State != moves.StateDone || !got.Report.Verified || got.Report.RolledBack {
		t.Fatalf("move = %s %q %+v", got.State, got.Error, got.Report)
	}
	src, dst := "/mnt/data1/apps/immich/storage", "/srv/yard/apps/immich/data/storage"
	calls := r.passes()[before:]
	want := strings.Join(hostexec.MoveUnitArgs(m.ID, true, hostexec.CopyArgs(src, dst, true)), " ")
	if len(calls) < 3 || strings.Join(calls[0].Argv, " ") != want || strings.Join(calls[2].Argv, " ") != want {
		t.Errorf("argv = %v, want %s", calls, want)
	}
	text, _ := r.apps.Compose("immich")
	if golden := readGolden(t, "unsplit-after.golden"); text != golden {
		t.Errorf("compose differs from unsplit-after.golden:\n%s", text)
	}
	if strings.Contains(text, "/mnt/data1") || !strings.Contains(text, "yard.files: /app/pb_data/storage") {
		t.Errorf("the second mount must be gone and the label kept:\n%s", text)
	}
	if !r.get(first.ID).Report.SourceReused {
		t.Error("the split's kept copy is live again and must be marked")
	}
	// The typed removal takes the folder on the Files disk, never the app folder.
	rec := r.removeSource(m.ID, "storage")
	if rec.Code != http.StatusOK {
		t.Fatalf("confirmation: %d %s", rec.Code, rec.Body)
	}
	tok := between(rec.Body.String(), `"token":"`, `"`)
	if rec := r.do("POST", "/api/yard/moves/"+m.ID+"/remove-source", `{"confirm":"`+tok+`"}`); rec.Code != http.StatusAccepted {
		t.Fatal(rec.Body)
	}
	r.settle()
	if r.exists(src) || !r.exists("/srv/yard/apps/immich/data/storage/a/photo.jpg") || !r.exists("/mnt/data1/apps/immich") {
		t.Error("removal took the wrong paths")
	}
}

func TestUnsplitGoesIntoAnEmptiedSplitCopy(t *testing.T) {
	r, first := splitDone(t)
	// The typed removal of the split's old copy keeps the folder, empty.
	r.editMove(first.ID, func(rep *moves.Report, _ *string) { rep.SourceRemoved = true })
	if err := os.RemoveAll(r.root + "/srv/yard/apps/immich/data/storage"); err != nil {
		t.Fatal(err)
	}
	r.mkfiles("/srv/yard/apps/immich/data/storage", nil)
	m, _ := r.plan(toSystem)
	if !m.Plan.OK || len(m.Plan.Reuses) != 0 {
		t.Fatalf("plan = %+v", m.Plan)
	}
	if got := r.run(m); got.State != moves.StateDone {
		t.Fatalf("move = %s %q", got.State, got.Error)
	}
}

func TestUnsplitRefusesAFolderWithOtherFiles(t *testing.T) {
	r, first := splitDone(t)
	r.editMove(first.ID, func(rep *moves.Report, _ *string) { rep.SourceRemoved = true })
	m, _ := r.plan(toSystem)
	if m.Plan.OK || !strings.Contains(strings.Join(m.Plan.Problems, " "), "already has files that Yard did not put there") {
		t.Errorf("plan = %+v", m.Plan)
	}
}

func TestUnsplitRollsBackTheComposeFile(t *testing.T) {
	r, first := splitDone(t)
	afterSplit, _ := r.apps.Compose("immich")
	m, _ := r.plan(toSystem)
	r.apps.health = func(text string) (bool, string) {
		if !strings.Contains(text, "/mnt/data1") {
			return false, "web is restarting"
		}
		return true, ""
	}
	got := r.run(m)
	if got.State != moves.StateFailed || !got.Report.RolledBack {
		t.Fatalf("move = %s %q %+v", got.State, got.Error, got.Report)
	}
	if text, _ := r.apps.Compose("immich"); text != afterSplit {
		t.Errorf("the compose file was not put back:\n%s", text)
	}
	if r.get(first.ID).Report.SourceReused {
		t.Error("marked reused although the app did not switch")
	}
}
