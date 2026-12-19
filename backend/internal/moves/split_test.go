// @file split_test.go
// @description Tests of "Move an app's files" for an app whose files are still inside `./data` (./data/storage): the plan finds the folder, the move is the app-files flow with exact argv, the switch writes the same mount and label a fresh install has (golden compose before and after), the folder record is made, the rollback puts the old file back, and removing the old copy empties the folder but never removes it or ./data.
package moves_test

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"

	"yard/internal/compose"
	"yard/internal/hostexec"
	"yard/internal/moves"
)

func readGolden(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// splitRig is a rig with an app that has one ./data: it holds the state and the files folder storage.
func splitRig(t *testing.T) (*rig, string) {
	t.Helper()
	r := newRig(t)
	before := readGolden(t, "split-before.yml")
	r.apps.mu.Lock()
	r.apps.compose = before
	r.apps.wantFiles = []compose.Mount{{Service: "web", Target: "/app/pb_data/storage"}}
	r.apps.mu.Unlock()
	r.mkfiles("/srv/yard/apps/immich/data", map[string]string{"data.db": "dddd", "storage/a/photo.jpg": "p", "storage/.immich-files": "id"})
	return r, before
}

func (r *rig) splitMove() moves.Move {
	r.t.Helper()
	m, rec := r.plan(`{"kind":"app-files","app":"immich","destDisk":"DATA1"}`)
	if rec.Code != http.StatusOK || !m.Plan.OK {
		r.t.Fatalf("plan: %d %s", rec.Code, rec.Body)
	}
	return m
}

func TestSplitPlanFindsTheFilesFolderInsideData(t *testing.T) {
	r, _ := splitRig(t)
	m := r.splitMove()
	if m.Kind != moves.KindAppFiles || m.Destination != "/mnt/data1/apps/immich" || len(m.Sources) != 1 || m.Sources[0] != "/srv/yard/apps/immich/data/storage" {
		t.Fatalf("move = %+v", m)
	}
	if len(m.Pairs) != 1 || m.Pairs[0].Dst != "/mnt/data1/apps/immich/storage" {
		t.Errorf("pairs = %+v", m.Pairs)
	}
	if m.Plan.ConfirmName != "storage" || len(m.Plan.AppStops) != 1 {
		t.Errorf("plan = %+v", m.Plan)
	}
	// Naming the folder is the same as naming nothing.
	if m2, rec := r.plan(`{"kind":"app-files","app":"immich","sources":["/srv/yard/apps/immich/data/storage"],"destDisk":"DATA1"}`); rec.Code != http.StatusOK || m2.Sources[0] != m.Sources[0] {
		t.Errorf("named folder: %d %s", rec.Code, rec.Body)
	}
	// A folder that is not one of the app's is refused.
	if _, rec := r.plan(`{"kind":"app-files","app":"immich","sources":["/srv/yard/apps/immich/data/other"],"destDisk":"DATA1"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("other folder: %d", rec.Code)
	}
	// A suite app's whole ./data holds its database: refused with a plain sentence.
	if _, rec := r.plan(`{"kind":"app-files","app":"immich","sources":["/srv/yard/apps/immich/data"],"destDisk":"DATA1"}`); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "data folder holds its database. Move only its files with Move files.") {
		t.Errorf("./data of a suite app: %d %s", rec.Code, rec.Body)
	}
	// An unlabelled app that is not a suite app keeps moving the bind the person picks.
	r.apps.mu.Lock()
	r.apps.wantFiles = nil
	r.apps.mu.Unlock()
	if m2, rec := r.plan(`{"kind":"app-files","app":"immich","sources":["/srv/yard/apps/immich/data"],"destDisk":"DATA1"}`); rec.Code != http.StatusOK || m2.Sources[0] != "/srv/yard/apps/immich/data" {
		t.Errorf("./data of another app: %d %s", rec.Code, rec.Body)
	}
	r.apps.mu.Lock()
	r.apps.wantFiles = []compose.Mount{{Service: "web", Target: "/app/pb_data/storage"}}
	r.apps.mu.Unlock()
	// The files are already on the system disk: that is not a move.
	if _, rec := r.plan(`{"kind":"app-files","app":"immich","destDisk":"SYS"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("to the disk they are on: %d", rec.Code)
	}
}

func TestSplitMoveWritesTheFreshInstallsMountAndLabel(t *testing.T) {
	r, before := splitRig(t)
	m := r.splitMove()
	got := r.run(m)
	if got.State != moves.StateDone || !got.Report.Verified || got.Report.AppStopped || got.Report.RolledBack {
		t.Fatalf("move = %s %q %+v", got.State, got.Error, got.Report)
	}
	if want := "copy,copy,stop,last,verify,write-compose,recreate"; strings.Join(r.sequence(), ",") != want {
		t.Errorf("sequence = %v, want %s", r.sequence(), want)
	}
	src, dst := "/srv/yard/apps/immich/data/storage", "/mnt/data1/apps/immich/storage"
	calls := r.passes()
	if got := strings.Join(calls[2].Argv, " "); got != strings.Join(hostexec.MoveUnitArgs(m.ID, true, hostexec.CopyArgs(src, dst, true)), " ") {
		t.Errorf("last pass argv = %s", got)
	}
	if !contains(calls[2].Args, "--delete") || contains(calls[0].Args, "--delete") {
		t.Errorf("--delete belongs to the last pass only: %v / %v", calls[2].Args, calls[0].Args)
	}
	text, _ := r.apps.Compose("immich")
	if want := readGolden(t, "split-after.golden"); text != want {
		t.Errorf("compose differs from split-after.golden:\n%s", text)
	}
	if before == text || !strings.Contains(text, "- ./data:/app/pb_data\n") {
		t.Error("the ./data bind must stay")
	}
	an := compose.Analyze(context.Background(), text, compose.Options{Slug: "immich"})
	if !an.Valid || len(an.Services[0].Files) != 1 || an.Services[0].Files[0] != "/app/pb_data/storage" {
		t.Errorf("analysis = %+v", an)
	}
	if got := r.apps.Splits("immich", text); len(got) != 0 {
		t.Errorf("still offered after the split: %+v", got)
	}
	vs, _ := r.fol.List(t.Context())
	var found bool
	for _, v := range vs {
		if v.Name == "Immich files" {
			found = v.Path == "apps/immich/storage" && v.DiskID == r.diskIDs["DATA1"]
		}
	}
	if !found {
		t.Errorf("folders = %+v", vs)
	}
	if !r.exists(src+"/a/photo.jpg") || !r.exists(src+"/.immich-files") {
		t.Error("the source changed")
	}
	if want := "move.plan,move.start,move.switch"; strings.Join(r.audited(), ",") != want {
		t.Errorf("audit = %v", r.audited())
	}
}

func TestSplitRemovalEmptiesTheFolderAndKeepsData(t *testing.T) {
	r, _ := splitRig(t)
	m := r.splitMove()
	r.run(m)
	src := "/srv/yard/apps/immich/data/storage"
	// The confirmation is the folder's own name, not "data".
	if rec := r.do("POST", "/api/yard/moves/"+m.ID+"/remove-source/confirmation", `{"name":"data"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("wrong name: %d", rec.Code)
	}
	rec := r.do("POST", "/api/yard/moves/"+m.ID+"/remove-source/confirmation", `{"name":"storage"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("confirmation: %d %s", rec.Code, rec.Body)
	}
	tok := between(rec.Body.String(), `"token":"`, `"`)
	if rec := r.do("POST", "/api/yard/moves/"+m.ID+"/remove-source", fmt.Sprintf(`{"confirm":%q}`, tok)); rec.Code != http.StatusAccepted {
		t.Fatal(rec.Body)
	}
	r.settle()
	if r.exists(src+"/a") || r.exists(src+"/a/photo.jpg") || r.exists(src+"/.immich-files") {
		t.Error("the old files are still there")
	}
	if !r.exists(src) {
		t.Error("the folder is the new bind's mount point and must stay")
	}
	if !r.exists("/srv/yard/apps/immich/data/data.db") {
		t.Error("./data lost its state")
	}
	if got := r.get(m.ID); got.Report == nil || !got.Report.SourceRemoved || got.Report.RemoveError != "" {
		t.Errorf("report = %+v", got.Report)
	}
}

func TestSplitUnhealthyRollsBackToTheOldCopy(t *testing.T) {
	r, before := splitRig(t)
	r.apps.health = func(text string) (bool, string) {
		if strings.Contains(text, "/mnt/data1/") {
			return false, "web is restarting"
		}
		return true, ""
	}
	got := r.run(r.splitMove())
	if got.State != moves.StateFailed || !got.Report.RolledBack || got.Report.AppStopped {
		t.Fatalf("move = %s %q %+v", got.State, got.Error, got.Report)
	}
	if text, _ := r.apps.Compose("immich"); text != before {
		t.Errorf("the old compose file was not put back:\n%s", text)
	}
	if log := r.apps.log(); strings.Join(log, ",") != "stop,write-compose,recreate,write-compose,recreate" {
		t.Errorf("events = %v", log)
	}
	if !r.exists("/srv/yard/apps/immich/data/storage/a/photo.jpg") {
		t.Error("the old files are gone")
	}
	if vs, _ := r.fol.List(t.Context()); len(vs) != 0 {
		t.Errorf("a failed move left folders: %+v", vs)
	}
	// Nothing to remove after a failed move.
	if rec := r.do("POST", "/api/yard/moves/"+got.ID+"/remove-source/confirmation", `{"name":"storage"}`); rec.Code != http.StatusConflict {
		t.Errorf("confirmation after a failure: %d", rec.Code)
	}
}

func TestSplitIsNotOfferedForAnAppWithItsOwnFilesBind(t *testing.T) {
	r, _ := splitRig(t)
	r.apps.mu.Lock()
	r.apps.compose = readGolden(t, "split-after.golden")
	r.apps.mu.Unlock()
	if _, rec := r.plan(`{"kind":"app-files","app":"immich","destDisk":"DATA2"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("split app: %d %s", rec.Code, rec.Body)
	}
	// Without the catalogue's knowledge (any app that is not a suite app) ./data is state and nothing moves.
	r.apps.mu.Lock()
	r.apps.compose = readGolden(t, "split-before.yml")
	r.apps.wantFiles = nil
	r.apps.mu.Unlock()
	if _, rec := r.plan(`{"kind":"app-files","app":"immich","destDisk":"DATA1"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("other app: %d %s", rec.Code, rec.Body)
	}
}
