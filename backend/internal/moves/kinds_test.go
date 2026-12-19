// @file kinds_test.go
// @description Tests of the folder and app-files moves: the repoint, the app's stop, last pass with --delete, compose rewrite, recreate and health, the roll back when the app is unhealthy, and removing the old copy with and without a token.
package moves_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"yard/internal/disks"
	"yard/internal/hostexec"
	"yard/internal/moves"
)

func (r *rig) folderMove() (moves.Move, string) {
	r.t.Helper()
	r.mkfiles("/mnt/data1/Docs", map[string]string{"a.txt": "aaa", "sub/b.txt": "bbb"})
	v := r.folder("Docs", "DATA1", "Docs")
	m, rec := r.plan(fmt.Sprintf(`{"kind":"folder","folder":%q,"destDisk":"DATA2"}`, v.ID))
	if rec.Code != http.StatusOK || !m.Plan.OK {
		r.t.Fatalf("plan: %d %s", rec.Code, rec.Body)
	}
	return m, v.ID
}

func TestFolderMoveRepointsTheFolderAfterVerify(t *testing.T) {
	r := newRig(t)
	m, folderID := r.folderMove()
	if m.Destination != "/mnt/data2/Docs" || m.Plan.Disks[0].Serial != "DATA2" || m.Plan.Disks[1].FreeAfterRemoval != 7e12+3000 {
		t.Errorf("plan: dest %s disks %+v", m.Destination, m.Plan.Disks)
	}
	got := r.run(m)
	if got.State != moves.StateDone || !got.Report.Verified {
		t.Fatalf("move = %s %q", got.State, got.Error)
	}
	if seq := strings.Join(r.sequence(), ","); seq != "copy,copy,verify" {
		t.Errorf("passes = %s", seq)
	}
	v, _ := r.fol.Get(folderID)
	if v.DiskName != "data2" || v.Path != "Docs" || v.Abs != "/mnt/data2/Docs" {
		t.Errorf("folder = %+v", v)
	}
	if len(r.switched) != 1 || r.switched[0] != folderID {
		t.Errorf("switched = %v", r.switched)
	}
	if want := "move.plan,move.start,move.switch"; strings.Join(r.audited(), ",") != want {
		t.Errorf("audit = %v", r.audited())
	}
	if !r.exists("/mnt/data1/Docs/a.txt") {
		t.Error("the source was removed by the move itself")
	}
}

func TestFolderMoveRefusals(t *testing.T) {
	r := newRig(t)
	r.mkfiles("/mnt/data1/Docs", map[string]string{"a.txt": "aaa"})
	r.mkfiles("/mnt/data2/Docs", map[string]string{"old.txt": "x"})
	v := r.folder("Docs", "DATA1", "Docs")
	m, _ := r.plan(fmt.Sprintf(`{"kind":"folder","folder":%q,"destDisk":"DATA2"}`, v.ID))
	if m.Plan.OK || !strings.Contains(strings.Join(m.Plan.Problems, " "), "already has files in it. Choose an empty place.") {
		t.Errorf("a destination with files: %+v", m.Plan.Problems)
	}
	if _, rec := r.plan(fmt.Sprintf(`{"kind":"folder","folder":%q,"destDisk":"DATA1","destPath":"Docs"}`, v.ID)); rec.Code != http.StatusBadRequest {
		t.Errorf("the same place: %d", rec.Code)
	}
	if _, rec := r.plan(fmt.Sprintf(`{"kind":"folder","folder":%q,"destDisk":"DATA1","destPath":"Docs/inner"}`, v.ID)); rec.Code != http.StatusBadRequest {
		t.Errorf("inside itself: %d", rec.Code)
	}
	// Yard's own container binds "/" at /host; that is no use of a folder, or it would block every folder move.
	r.appMounts = append(r.appMounts, disks.AppMounts{Slug: "yard", Name: "yard", Paths: []string{"/"}})
	r.appMounts = append(r.appMounts, disks.AppMounts{Slug: "jellyfin", Name: "Jellyfin", Paths: []string{"/mnt/data1/Docs/cache"}})
	r.mkfiles("/mnt/data2/Other", nil)
	m2, _ := r.plan(fmt.Sprintf(`{"kind":"folder","folder":%q,"destDisk":"DATA2","destPath":"Other/Docs"}`, v.ID))
	if m2.Plan.OK || !strings.Contains(strings.Join(m2.Plan.Problems, " "), "Jellyfin uses this folder") {
		t.Errorf("an app uses the folder: %+v", m2.Plan.Problems)
	}
	if strings.Contains(strings.Join(m2.Plan.Problems, " "), "yard") {
		t.Errorf("a bind of / counted as a use: %+v", m2.Plan.Problems)
	}
}

func TestRemoveSourceNeedsTheNameAndATokenAndOnlyTheMovesOwnPaths(t *testing.T) {
	r := newRig(t)
	m, _ := r.folderMove()
	if got := r.run(m); got.State != moves.StateDone {
		t.Fatalf("%s %q", got.State, got.Error)
	}
	url := "/api/yard/moves/" + m.ID + "/remove-source"
	// Without a token, with a made-up one, and with the name typed wrong: nothing is removed.
	if rec := r.do("POST", url, `{}`); rec.Code != http.StatusBadRequest {
		t.Errorf("no token: %d", rec.Code)
	}
	if rec := r.do("POST", url, `{"confirm":"made-up"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("bad token: %d", rec.Code)
	}
	if rec := r.do("POST", url+"/confirmation", `{"name":"docs"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("wrong name: %d %s", rec.Code, rec.Body)
	}
	if !r.exists("/mnt/data1/Docs/a.txt") {
		t.Fatal("removed without a confirmation")
	}
	// A token for another action or another move is no good.
	other, _ := r.tokens2("disk.erase", m.ID)
	if rec := r.do("POST", url, fmt.Sprintf(`{"confirm":%q}`, other)); rec.Code != http.StatusBadRequest {
		t.Errorf("token of another action: %d", rec.Code)
	}
	rec := r.do("POST", url+"/confirmation", `{"name":"Docs"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("confirmation: %d %s", rec.Code, rec.Body)
	}
	tok := between(rec.Body.String(), `"token":"`, `"`)
	if rec := r.do("POST", url, fmt.Sprintf(`{"confirm":%q}`, tok)); rec.Code != http.StatusAccepted {
		t.Fatalf("remove: %d %s", rec.Code, rec.Body)
	}
	r.settle()
	got := r.get(m.ID)
	if r.exists("/mnt/data1/Docs") || !got.Report.SourceRemoved || got.Report.FreedBytes != 3000 || got.Report.Removing {
		t.Fatalf("after removal: exists=%v report=%+v", r.exists("/mnt/data1/Docs"), got.Report)
	}
	if !r.exists("/mnt/data2/Docs") || !r.exists("/mnt") || !r.exists("/mnt/data1") {
		t.Error("removed more than the source")
	}
	if want := "move.plan,move.start,move.switch,move.remove-source"; strings.Join(r.audited(), ",") != want {
		t.Errorf("audit = %v", r.audited())
	}
	if rec := r.do("POST", url, fmt.Sprintf(`{"confirm":%q}`, tok)); rec.Code != http.StatusConflict {
		t.Errorf("a second removal: %d", rec.Code)
	}
}

func TestRemoveSourceIsRefusedWhereItMustBe(t *testing.T) {
	r := newRig(t)
	// A copy in never has an old copy to remove.
	ci := r.run(r.copyIn(""))
	if rec := r.do("POST", "/api/yard/moves/"+ci.ID+"/remove-source/confirmation", `{"name":"Photos"}`); rec.Code != http.StatusConflict {
		t.Errorf("copy-in: %d", rec.Code)
	}
	// A folder move whose folder was pointed elsewhere since: the copy is not what is in use.
	m, folderID := r.folderMove()
	if got := r.run(m); got.State != moves.StateDone {
		t.Fatal(got.Error)
	}
	if _, err := r.fol.Repoint(folderID, r.diskIDs["DATA1"], "Docs"); err != nil {
		t.Fatal(err)
	}
	if rec := r.do("POST", "/api/yard/moves/"+m.ID+"/remove-source/confirmation", `{"name":"Docs"}`); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "does not use the copy") {
		t.Errorf("folder back on the source: %d %s", rec.Code, rec.Body)
	}
	// A record that names a disk's mount point or a top-level directory as its source is never removed.
	for _, src := range []string{"/mnt/data1", "/mnt", "/"} {
		rec, _ := r.app.FindRecordById("moves", m.ID)
		rec.Set("sources", []string{src})
		if err := r.app.Save(rec); err != nil {
			t.Fatal(err)
		}
		if _, err := r.fol.Repoint(folderID, r.diskIDs["DATA2"], "Docs"); err != nil {
			t.Fatal(err)
		}
		if resp := r.do("POST", "/api/yard/moves/"+m.ID+"/remove-source/confirmation", fmt.Sprintf(`{"name":%q}`, strings.TrimPrefix(src, "/"))); resp.Code == http.StatusOK {
			t.Errorf("a confirmation for %s was issued", src)
		}
	}
	if !r.exists("/mnt/data1/Docs/a.txt") {
		t.Error("something was removed")
	}
}

func between(s, a, b string) string {
	i := strings.Index(s, a)
	if i < 0 {
		return ""
	}
	s = s[i+len(a):]
	return s[:strings.Index(s, b)]
}

func (r *rig) appMove() moves.Move {
	r.t.Helper()
	r.mkfiles("/mnt/data1/apps/immich/library", map[string]string{"photo.jpg": "p", "x/y.jpg": "y"})
	m, rec := r.plan(`{"kind":"app-files","app":"immich","sources":["/mnt/data1/apps/immich/library"],"destDisk":"DATA2"}`)
	if rec.Code != http.StatusOK || !m.Plan.OK {
		r.t.Fatalf("plan: %d %s", rec.Code, rec.Body)
	}
	return m
}

func TestAppFilesMoveStopsOnlyForTheLastPass(t *testing.T) {
	r := newRig(t)
	m := r.appMove()
	if m.Destination != "/mnt/data2/apps/immich" || len(m.Plan.AppStops) != 1 || m.Plan.AppStops[0] != "Immich" || m.Plan.ConfirmName != "library" {
		t.Errorf("plan = %+v dest %s", m.Plan, m.Destination)
	}
	got := r.run(m)
	if got.State != moves.StateDone || !got.Report.Verified || got.Report.AppStopped {
		t.Fatalf("move = %s %q %+v", got.State, got.Error, got.Report)
	}
	want := "copy,copy,stop,last,verify,write-compose,recreate"
	if seq := strings.Join(r.sequence(), ","); seq != want {
		t.Errorf("sequence = %s, want %s", seq, want)
	}
	calls := r.passes()
	src, dst := "/mnt/data1/apps/immich/library", "/mnt/data2/apps/immich/library"
	if got := strings.Join(calls[2].Argv, " "); got != strings.Join(hostexec.MoveUnitArgs(m.ID, true, hostexec.CopyArgs(src, dst, true)), " ") {
		t.Errorf("last pass argv = %s", got)
	}
	if !contains(calls[2].Args, "--delete") {
		t.Errorf("the last pass has no --delete: %v", calls[2].Args)
	}
	for _, i := range []int{0, 1, 3} {
		if contains(calls[i].Args, "--delete") {
			t.Errorf("pass %d deletes: %v", i, calls[i].Args)
		}
	}
	text, _ := r.apps.Compose("immich")
	if !strings.Contains(text, "source: "+dst) || !strings.Contains(text, "create_host_path: false") || strings.Contains(text, src) {
		t.Errorf("compose = %s", text)
	}
	if !r.exists("/mnt/data1/apps/immich/library/photo.jpg") {
		t.Error("the source changed")
	}
	if want := "move.plan,move.start,move.switch"; strings.Join(r.audited(), ",") != want {
		t.Errorf("audit = %v", r.audited())
	}
	// The old copy goes only through remove-source, and only now that the app uses the new one.
	rec := r.do("POST", "/api/yard/moves/"+m.ID+"/remove-source/confirmation", `{"name":"library"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("confirmation: %d %s", rec.Code, rec.Body)
	}
	tok := between(rec.Body.String(), `"token":"`, `"`)
	if rec := r.do("POST", "/api/yard/moves/"+m.ID+"/remove-source", fmt.Sprintf(`{"confirm":%q}`, tok)); rec.Code != http.StatusAccepted {
		t.Fatal(rec.Body)
	}
	r.settle()
	if r.exists("/mnt/data1/apps/immich/library") || !r.exists("/mnt/data1/apps/immich") {
		t.Error("removal took the wrong paths")
	}
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func TestAppUnhealthyAfterTheSwitchRollsBack(t *testing.T) {
	r := newRig(t)
	r.apps.health = func(text string) (bool, string) {
		if strings.Contains(text, "/mnt/data2") {
			return false, "web is unhealthy"
		}
		return true, ""
	}
	before, _ := r.apps.Compose("immich")
	m := r.run(r.appMove())
	if m.State != moves.StateFailed || m.Report == nil || !m.Report.RolledBack || m.Report.AppStopped {
		t.Fatalf("move = %s %q %+v", m.State, m.Error, m.Report)
	}
	if !strings.Contains(m.Error, "put back on its old files") || !strings.Contains(m.Error, "web is unhealthy") || !strings.Contains(m.Error, "never touched") {
		t.Errorf("error = %q", m.Error)
	}
	if after, _ := r.apps.Compose("immich"); after != before {
		t.Errorf("compose not restored:\n%s", after)
	}
	want := "copy,copy,stop,last,verify,write-compose,recreate,write-compose,recreate"
	if seq := strings.Join(r.sequence(), ","); seq != want {
		t.Errorf("sequence = %s, want %s", seq, want)
	}
	if !r.exists("/mnt/data1/apps/immich/library/photo.jpg") {
		t.Error("the source changed")
	}
	// A move that rolled back has no old copy to remove: the app never used the new one.
	if rec := r.do("POST", "/api/yard/moves/"+m.ID+"/remove-source/confirmation", `{"name":"library"}`); rec.Code != http.StatusConflict {
		t.Errorf("remove-source after a rollback: %d", rec.Code)
	}
	for _, a := range r.audited() {
		if a == "move.switch" {
			t.Error("a rolled back switch was audited as a switch")
		}
	}
}

func TestAppVerifyFailureStartsTheAppAgainOnItsOldFiles(t *testing.T) {
	r := newRig(t)
	r.verifyOut = func(passCall) string { return ">fcst...... x/y.jpg\n" }
	m := r.run(r.appMove())
	if m.State != moves.StateFailed || m.Report.DifferenceCnt != 1 {
		t.Fatalf("move = %s %q", m.State, m.Error)
	}
	if seq := strings.Join(r.sequence(), ","); seq != "copy,copy,stop,last,verify,start" {
		t.Errorf("sequence = %s", seq)
	}
	if text, _ := r.apps.Compose("immich"); !strings.Contains(text, "/mnt/data1/apps/immich/library") {
		t.Error("the compose file changed although the check failed")
	}
	if m.Report.AppStopped {
		t.Error("the report says the app is still stopped")
	}
}

func TestAppStopFailureAndAFailedLastPassStartTheAppAgain(t *testing.T) {
	r := newRig(t)
	r.copyFail = func(c passCall) string {
		if c.Phase == "last" {
			return "rsync error: error in rsync protocol data stream (code 12) at io.c(228) [sender=3.4.1]\n"
		}
		return ""
	}
	m := r.run(r.appMove())
	if m.State != moves.StateFailed || !strings.Contains(m.Error, "last pass") {
		t.Fatalf("move = %s %q", m.State, m.Error)
	}
	if seq := strings.Join(r.sequence(), ","); seq != "copy,copy,stop,last,start" {
		t.Errorf("sequence = %s", seq)
	}
}

func TestPauseIsRefusedWhileTheAppIsStopped(t *testing.T) {
	r := newRig(t)
	r.auto = false
	m := r.appMove()
	r.start(m.ID)
	for i := 1; i <= 2; i++ { // copy and copy again
		r.waitFor("a pass", func() bool { return len(r.passes()) == i })
		r.finishUnit()
	}
	r.waitFor("the last pass", func() bool { return len(r.passes()) == 3 })
	if rec := r.do("POST", "/api/yard/moves/"+m.ID+"/pause", ""); rec.Code != http.StatusConflict {
		t.Errorf("pause while the app is stopped: %d %s", rec.Code, rec.Body)
	}
	r.auto = true
	r.finishUnit()
	r.settle()
	if got := r.get(m.ID); got.State != moves.StateDone {
		t.Errorf("state %s %q", got.State, got.Error)
	}
}
