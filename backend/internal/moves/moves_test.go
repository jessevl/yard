// @file moves_test.go
// @description Tests of the moves service: planning (argv, totals, space, refusals), the state machine of each kind with a fake unit and a fake log, verify failures, pause, resume, cancel, the queue, re-attaching after a restart, and the rollback of an app that is unhealthy after the switch.
package moves_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"yard/internal/folders"
	"yard/internal/hostexec"
	"yard/internal/moves"
	"yard/internal/sysbus"
)

// folder makes a folder record on a disk (and its directory).
func (r *rig) folder(name, serial, path string) folders.View {
	r.t.Helper()
	v, err := r.fol.Create("test", folders.Input{Name: name, Disk: r.diskIDs[serial], Path: path})
	if err != nil {
		r.t.Fatal(err)
	}
	return v
}

// copyIn plans a copy of /mnt/usb/Photos into the folder Media on data1.
func (r *rig) copyIn(opts string) moves.Move {
	r.t.Helper()
	r.mkfiles("/mnt/usb/Photos", map[string]string{"a.jpg": "aaa", "b/c.jpg": "ccc"})
	v := r.folder("Media", "DATA1", "Media")
	m, rec := r.plan(fmt.Sprintf(`{"kind":"copy-in","sources":["/mnt/usb/Photos"],"destFolder":%q%s}`, v.ID, opts))
	if rec.Code != http.StatusOK || !m.Plan.OK {
		r.t.Fatalf("plan: %d %s", rec.Code, rec.Body)
	}
	return m
}

func (r *rig) run(m moves.Move) moves.Move {
	r.t.Helper()
	if rec := r.start(m.ID); rec.Code != http.StatusAccepted {
		r.t.Fatalf("start: %d %s", rec.Code, rec.Body)
	}
	r.settle()
	return r.get(m.ID)
}

func TestPlanCopyIn(t *testing.T) {
	r := newRig(t)
	m := r.copyIn("")
	p := m.Plan
	if m.State != moves.StatePlanned || p.Files != 2 || p.Bytes != 3000 || p.TotalBytes != 3000 || p.ConfirmName != "Photos" {
		t.Errorf("plan = %+v state %s", p, m.State)
	}
	if len(p.Items) != 1 || p.Items[0].Dest != "/mnt/data1/Media/Photos" || m.Destination != "/mnt/data1/Media" {
		t.Errorf("items = %+v dest %s", p.Items, m.Destination)
	}
	if d := p.Expires.Sub(r.now); d < 29*time.Minute || d > 31*time.Minute {
		t.Errorf("expires %v", p.Expires)
	}
	// About 1 second: 3 kB at the USB disk's 100 MB/s.
	if p.EstimateSeconds != 1 {
		t.Errorf("estimate %d", p.EstimateSeconds)
	}
	if len(p.Disks) != 2 || p.Disks[0].Serial != "DATA1" || p.Disks[0].FreeBefore != 7e12 || p.Disks[0].FreeAfter != 7e12-3000 || p.Disks[1].Serial != "USB1" || p.Disks[1].FreeAfter != 1e12 {
		t.Errorf("disks = %+v", p.Disks)
	}
	// The dry run is rsync's, with exactly the planned argv, run directly and not in a unit.
	var plans []hostexec.Cmd
	for _, c := range r.exec.Calls() {
		if c.Name == "rsync" {
			plans = append(plans, c)
		}
	}
	if len(plans) != 1 || strings.Join(plans[0].Args, " ") != "-aHAX --numeric-ids --dry-run --stats /mnt/usb/Photos/ /mnt/data1/Media/Photos/" {
		t.Errorf("dry run = %+v", plans)
	}
	if got := r.audited(); len(got) != 1 || got[0] != "move.plan" {
		t.Errorf("audit = %v", got)
	}
}

func TestPlanRefusals(t *testing.T) {
	r := newRig(t)
	r.mkfiles("/mnt/usb/Photos", map[string]string{"a.jpg": "aaa"})
	r.mkfiles("/tmp/stray", map[string]string{"a": "a"})
	v := r.folder("Media", "DATA1", "Media")
	cases := map[string]string{
		"no kind":            `{"sources":["/mnt/usb/Photos"],"destFolder":"` + v.ID + `"}`,
		"no sources":         `{"kind":"copy-in","sources":[],"destFolder":"` + v.ID + `"}`,
		"source off disks":   `{"kind":"copy-in","sources":["/tmp/stray"],"destFolder":"` + v.ID + `"}`,
		"source climbs":      `{"kind":"copy-in","sources":["/mnt/usb/../../etc"],"destFolder":"` + v.ID + `"}`,
		"source is a file":   `{"kind":"copy-in","sources":["/mnt/usb/Photos/a.jpg"],"destFolder":"` + v.ID + `"}`,
		"yard state":         `{"kind":"copy-in","sources":["/srv/yard/pb_data"],"destFolder":"` + v.ID + `"}`,
		"no destination":     `{"kind":"copy-in","sources":["/mnt/usb/Photos"]}`,
		"unknown folder":     `{"kind":"copy-in","sources":["/mnt/usb/Photos"],"destFolder":"nope"}`,
		"dest climbs":        `{"kind":"copy-in","sources":["/mnt/usb/Photos"],"destDisk":"DATA1","destPath":"../x"}`,
		"dest outside srv":   `{"kind":"copy-in","sources":["/mnt/usb/Photos"],"destDisk":"SYS","destPath":"etc"}`,
		"dest inside source": `{"kind":"copy-in","sources":["/mnt/usb/Photos"],"destDisk":"USB1","destPath":"Photos/inside"}`,
		"app not managed":    `{"kind":"app-files","app":"other","sources":["/mnt/data1/x"],"destDisk":"DATA2"}`,
		"app wrong folder":   `{"kind":"app-files","app":"immich","sources":["/mnt/usb/Photos"],"destDisk":"DATA2"}`,
		"new folder on dest": `{"kind":"copy-in","sources":["/mnt/usb/Photos"],"destFolder":"` + v.ID + `","options":{"newFolder":"X"}}`,
	}
	for name, body := range cases {
		if _, rec := r.plan(body); rec.Code != http.StatusBadRequest && rec.Code != http.StatusConflict {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if got := len(r.passes()); got != 0 {
		t.Errorf("a refused plan started %d units", got)
	}
}

func TestPlanSpaceAndDryRunProblemsBlockStart(t *testing.T) {
	r := newRig(t)
	r.mu.Lock()
	r.views[1].Usage.Used = r.views[1].Usage.Size - 1000 // data1 has 1 kB free
	r.mu.Unlock()
	m := r.copyInRaw()
	if m.Plan.OK || len(m.Plan.Problems) == 0 || !strings.Contains(m.Plan.Problems[0], "does not have the room") || m.Plan.Disks[0].Fits {
		t.Fatalf("plan = %+v", m.Plan)
	}
	if rec := r.start(m.ID); rec.Code != http.StatusConflict {
		t.Errorf("start with problems: %d %s", rec.Code, rec.Body)
	}
	r2 := newRig(t)
	r2.planFail = "rsync: [sender] opendir \"/mnt/usb/Photos/x\" failed: Permission denied (13)"
	m2 := r2.copyInRaw()
	if m2.Plan.OK || !strings.Contains(m2.Plan.Problems[0], "Permission denied") {
		t.Errorf("dry run failure: %+v", m2.Plan)
	}
}

// copyInRaw plans like copyIn but returns the plan whether or not it is OK.
func (r *rig) copyInRaw() moves.Move {
	r.t.Helper()
	r.mkfiles("/mnt/usb/Photos", map[string]string{"a.jpg": "aaa"})
	v := r.folder("Media", "DATA1", "Media")
	m, rec := r.plan(fmt.Sprintf(`{"kind":"copy-in","sources":["/mnt/usb/Photos"],"destFolder":%q}`, v.ID))
	if rec.Code != http.StatusOK {
		r.t.Fatalf("plan: %d %s", rec.Code, rec.Body)
	}
	return m
}

func TestPlanExpiresAndStartsOnce(t *testing.T) {
	r := newRig(t)
	m := r.copyIn("")
	r.advance(31 * time.Minute)
	if rec := r.start(m.ID); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "Plan the move again") {
		t.Fatalf("expired plan: %d %s", rec.Code, rec.Body)
	}
	r.advance(-31 * time.Minute)
	if got := r.run(m); got.State != moves.StateDone {
		t.Fatalf("state %s: %s", got.State, got.Error)
	}
	if rec := r.start(m.ID); rec.Code != http.StatusConflict {
		t.Errorf("second start: %d", rec.Code)
	}
}

func TestCopyInRunsTwoUnitsAndVerifies(t *testing.T) {
	r := newRig(t)
	m := r.run(r.copyIn(""))
	if m.State != moves.StateDone || m.Phase != "done" || m.Report == nil || !m.Report.Verified || m.Report.VerifyMode != "checksum" {
		t.Fatalf("move = %s %s %+v err %q", m.State, m.Phase, m.Report, m.Error)
	}
	if m.Report.CopiedBytes != 3000 || m.Report.CopiedFiles != 2 || m.Progress.Percent != 100 || m.Finished == nil {
		t.Errorf("report %+v progress %+v", m.Report, m.Progress)
	}
	id := m.ID
	pair := moves.Pair{Src: "/mnt/usb/Photos", Dst: "/mnt/data1/Media/Photos"}
	wantCopy := hostexec.MoveUnitArgs(id, true, hostexec.CopyArgs(pair.Src, pair.Dst, false))
	wantVerify := hostexec.MoveUnitArgs(id, true, hostexec.VerifyArgs(pair.Src, pair.Dst, true))
	calls := r.passes()
	if len(calls) != 2 || strings.Join(calls[0].Argv, " ") != strings.Join(wantCopy, " ") || strings.Join(calls[1].Argv, " ") != strings.Join(wantVerify, " ") {
		t.Fatalf("calls = %+v", calls)
	}
	if calls[0].Unit != "yard-move-"+id {
		t.Errorf("unit %s", calls[0].Unit)
	}
	if got := strings.Join(r.audited(), ","); got != "move.plan,move.start" {
		t.Errorf("audit = %s", got)
	}
	if !r.exists("/mnt/data1/Media/Photos") {
		t.Error("the destination directory was not made")
	}
	if !r.exists("/mnt/usb/Photos/a.jpg") {
		t.Error("the source changed")
	}
}

func TestLowPriorityOffAndQuickVerify(t *testing.T) {
	r := newRig(t)
	m := r.run(r.copyIn(`,"options":{"verifyChecksum":false,"lowPriority":false}`))
	calls := r.passes()
	if m.State != moves.StateDone || m.Report.VerifyMode != "size-and-time" || len(calls) != 2 {
		t.Fatalf("move %s %+v", m.State, m.Report)
	}
	for _, c := range calls {
		if c.Low {
			t.Errorf("low priority on: %v", c.Argv)
		}
	}
	if strings.Contains(strings.Join(calls[1].Args, " "), "--checksum") {
		t.Errorf("quick verify used --checksum: %v", calls[1].Args)
	}
}

func TestNewFolderIsRegisteredAtCopyIn(t *testing.T) {
	r := newRig(t)
	r.mkfiles("/mnt/usb/Drive", map[string]string{"a": "a"})
	m, rec := r.plan(`{"kind":"copy-in","sources":["/mnt/usb/Drive"],"destDisk":"DATA2","destPath":"Backups/Drive","options":{"verifyChecksum":true,"lowPriority":true,"newFolder":"Drive backup"}}`)
	if rec.Code != 200 {
		t.Fatal(rec.Body)
	}
	if got := r.run(m); got.State != moves.StateDone {
		t.Fatalf("%s: %s", got.State, got.Error)
	}
	vs, _ := r.fol.List(t.Context())
	found := false
	for _, v := range vs {
		found = found || (v.Name == "Drive backup" && v.Path == "Backups/Drive" && v.DiskName == "data2")
	}
	if !found {
		t.Errorf("folders = %+v", vs)
	}
}

func TestVerifyCatchesADifferenceAndResumeCopiesAgain(t *testing.T) {
	r := newRig(t)
	r.verifyOut = func(passCall) string { return ">fcst...... b/c.jpg\n.f..t...... a.jpg\n" }
	m := r.run(r.copyIn(""))
	if m.State != moves.StateFailed || m.Report == nil || m.Report.Verified || m.Report.DifferenceCnt != 2 || len(m.Report.Differences) != 2 {
		t.Fatalf("move = %s %q %+v", m.State, m.Error, m.Report)
	}
	if d := m.Report.Differences[0]; d.Path != "Photos/b/c.jpg" || d.Kind != "content" {
		t.Errorf("difference = %+v", d)
	}
	if !strings.Contains(m.Error, "2 files") {
		t.Errorf("error = %q", m.Error)
	}
	// Removing the old copy is never offered for a move that did not verify.
	if rec := r.do(http.MethodPost, "/api/yard/moves/"+m.ID+"/remove-source/confirmation", `{"name":"Photos"}`); rec.Code != http.StatusConflict {
		t.Errorf("confirmation after a failed verify: %d", rec.Code)
	}
	r.verifyOut = nil
	if rec := r.do(http.MethodPost, "/api/yard/moves/"+m.ID+"/resume", ""); rec.Code != http.StatusAccepted {
		t.Fatalf("resume: %d %s", rec.Code, rec.Body)
	}
	r.settle()
	if got := r.get(m.ID); got.State != moves.StateDone || !got.Report.Verified {
		t.Fatalf("after resume: %s %q %+v", got.State, got.Error, got.Report)
	}
	if seq := strings.Join(r.sequence(), ","); seq != "copy,verify,copy,verify" {
		t.Errorf("passes = %s", seq)
	}
	// The second copy is a repair: by content, naming exactly the listed files relative to the source.
	ps := r.passes()
	repair := strings.Join(ps[2].Args, " ")
	want := "-aHAX --numeric-ids --checksum --files-from=/srv/yard/moves/" + m.ID + "/repair.list --info=progress2 --partial --no-inc-recursive --stats "
	if !strings.HasPrefix(repair, want) {
		t.Errorf("repair argv = %q", repair)
	}
	// "." is last: rsync sets the top folder's time only when it is named (a file replaced in it changes that time, and the
	// check then lists the folder itself; seen on a real host).
	list, err := os.ReadFile(filepath.Join(r.root, "srv/yard/moves", m.ID, "repair.list"))
	if err != nil || string(list) != "b/c.jpg\na.jpg\n.\n" {
		t.Errorf("repair.list = %q, %v", list, err)
	}
	if strings.Contains(strings.Join(ps[0].Args, " "), "--checksum") {
		t.Errorf("the first copy was a repair: %v", ps[0].Args)
	}
}

func TestAFailedCopyEndsFailedWithRsyncsWords(t *testing.T) {
	r := newRig(t)
	r.copyFail = func(passCall) string {
		return "rsync: [sender] send_files failed to open \"/mnt/usb/Photos/a.jpg\": Permission denied (13)\nrsync error: some files/attrs were not transferred (see previous errors) (code 23) at main.c(1356) [sender=3.4.1]\n"
	}
	m := r.run(r.copyIn(""))
	if m.State != moves.StateFailed || !strings.Contains(m.Error, "Permission denied") || len(r.passes()) != 1 {
		t.Errorf("state %s error %q passes %d", m.State, m.Error, len(r.passes()))
	}
	if rec := r.do(http.MethodPost, "/api/yard/moves/"+m.ID+"/resume", ""); rec.Code != http.StatusConflict {
		t.Errorf("resume of a copy that failed: %d", rec.Code)
	}
}

func TestPauseResumeAndCancel(t *testing.T) {
	r := newRig(t)
	r.auto = false
	m := r.copyIn("")
	if rec := r.start(m.ID); rec.Code != http.StatusAccepted {
		t.Fatal(rec.Body)
	}
	r.waitFor("the unit", func() bool { return len(r.passes()) == 1 })
	r.waitFor("progress", func() bool { p := r.get(m.ID).Progress; return p != nil && p.Bytes == 500 })
	if got := r.get(m.ID); got.State != moves.StateRunning || got.Phase != "copy" || got.Progress.Rate != 10*1024*1024 || got.Progress.Percent != 16 {
		t.Errorf("running move = %s %s %+v", got.State, got.Phase, got.Progress)
	}
	if rec := r.do(http.MethodPost, "/api/yard/moves/"+m.ID+"/pause", ""); rec.Code != http.StatusAccepted {
		t.Fatalf("pause: %d %s", rec.Code, rec.Body)
	}
	r.settle()
	if got := r.get(m.ID); got.State != moves.StatePaused || got.Phase != "copy" {
		t.Fatalf("paused move = %s %s %q", got.State, got.Phase, got.Error)
	}
	var stops []string
	for _, c := range r.bus.Calls() {
		if c.Method == "StopUnit" {
			stops = append(stops, c.Args[0])
		}
	}
	if len(stops) != 1 || stops[0] != "yard-move-"+m.ID+".service" {
		t.Errorf("stops = %v", stops)
	}
	// Resume starts the same pass again, in a new unit with the same name.
	r.auto = true
	if rec := r.do(http.MethodPost, "/api/yard/moves/"+m.ID+"/resume", ""); rec.Code != http.StatusAccepted {
		t.Fatalf("resume: %d %s", rec.Code, rec.Body)
	}
	r.settle()
	got := r.get(m.ID)
	calls := r.passes()
	if got.State != moves.StateDone || len(calls) != 3 || calls[0].Unit != calls[1].Unit || strings.Join(calls[0].Args, " ") != strings.Join(calls[1].Args, " ") {
		t.Fatalf("state %s calls %+v", got.State, calls)
	}
	if want := "move.plan,move.start,move.pause,move.resume"; strings.Join(r.audited(), ",") != want {
		t.Errorf("audit = %v", r.audited())
	}
}

func TestCancelRunningAndQueued(t *testing.T) {
	r := newRig(t)
	r.auto = false
	m := r.copyIn("")
	r.mkfiles("/mnt/usb/Docs", map[string]string{"d": "d"})
	m2, rec := r.plan(`{"kind":"copy-in","sources":["/mnt/usb/Docs"],"destDisk":"DATA1","destPath":"Docs"}`)
	if rec.Code != 200 {
		t.Fatal(rec.Body)
	}
	r.start(m.ID)
	r.waitFor("the unit", func() bool { return len(r.passes()) == 1 })
	r.start(m2.ID)
	r.waitFor("a queued move", func() bool { return r.get(m2.ID).State == moves.StateQueued })
	if rec := r.do(http.MethodPost, "/api/yard/moves/"+m2.ID+"/cancel", ""); rec.Code != http.StatusAccepted || r.get(m2.ID).State != moves.StateCancelled {
		t.Errorf("cancel queued: %d %s", rec.Code, r.get(m2.ID).State)
	}
	if rec := r.do(http.MethodPost, "/api/yard/moves/"+m.ID+"/cancel", ""); rec.Code != http.StatusAccepted {
		t.Fatalf("cancel running: %d %s", rec.Code, rec.Body)
	}
	r.settle()
	got := r.get(m.ID)
	if got.State != moves.StateCancelled || got.Report == nil || len(got.Report.Warnings) == 0 || !strings.Contains(got.Report.Warnings[0], "original files were not touched") {
		t.Fatalf("cancelled move = %s %+v", got.State, got.Report)
	}
	if !r.exists("/mnt/usb/Photos/a.jpg") {
		t.Error("the source changed")
	}
	if rec := r.do(http.MethodPost, "/api/yard/moves/"+m.ID+"/cancel", ""); rec.Code != http.StatusConflict {
		t.Errorf("cancel twice: %d", rec.Code)
	}
}

func TestOneMoveRunsPerDiskAndOthersWait(t *testing.T) {
	r := newRig(t)
	r.auto = false
	a := r.copyIn("")
	r.mkfiles("/mnt/usb/Docs", map[string]string{"d": "d"})
	b, _ := r.plan(`{"kind":"copy-in","sources":["/mnt/usb/Docs"],"destDisk":"DATA2","destPath":"Docs"}`)
	c, _ := r.plan(`{"kind":"copy-in","sources":["/mnt/data1/Media"],"destDisk":"SYS","destPath":"srv/x"}`)
	r.start(a.ID)
	r.waitFor("a to run", func() bool { return len(r.passes()) == 1 })
	r.start(b.ID)
	if got := r.get(b.ID); got.State != moves.StateQueued {
		t.Fatalf("b = %s", got.State)
	}
	if msg := r.svc.Busy("USB1"); !strings.Contains(msg, "Photos to data1") {
		t.Errorf("busy usb = %q", msg)
	}
	if msg := r.svc.Busy("DATA2"); msg == "" {
		t.Error("a queued move does not hold its disk")
	}
	if r.svc.Busy("SYS") != "" || r.svc.Busy("") != "" {
		t.Error("a free disk is busy")
	}
	_ = c
	time.Sleep(30 * time.Millisecond)
	if len(r.passes()) != 1 {
		t.Fatalf("b started while a ran: %d units", len(r.passes()))
	}
	r.auto = true
	r.finishUnit()
	r.settle()
	if r.get(a.ID).State != moves.StateDone || r.get(b.ID).State != moves.StateDone {
		t.Fatalf("a %s b %s", r.get(a.ID).State, r.get(b.ID).State)
	}
	var units []string
	for _, c := range r.passes() {
		units = append(units, strings.TrimPrefix(c.Unit, "yard-move-"))
	}
	want := []string{a.ID, a.ID, b.ID, b.ID}
	if strings.Join(units, ",") != strings.Join(want, ",") {
		t.Errorf("units in order = %v, want %v", units, want)
	}
	if r.svc.Busy("USB1") != "" {
		t.Error("a finished move still holds a disk")
	}
}

func TestRestartReattachesToTheUnitWithoutStartingAnother(t *testing.T) {
	r := newRig(t)
	r.auto = false
	m := r.copyIn("")
	r.start(m.ID)
	r.waitFor("the unit", func() bool { return len(r.passes()) == 1 })
	r.waitFor("progress", func() bool { p := r.get(m.ID).Progress; return p != nil && p.Bytes == 500 })

	r.svc.Close() // Yard stops; the unit does not
	st, _ := r.bus.UnitStatus(t.Context(), "yard-move-"+m.ID+".service")
	if st.ActiveState != "active" || r.get(m.ID).State != moves.StateRunning {
		t.Fatalf("after Close: unit %s, move %s", st.ActiveState, r.get(m.ID).State)
	}
	svc2 := r.newService(r.app)
	t.Cleanup(svc2.Close)
	if err := svc2.Recover(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	if len(r.passes()) != 1 {
		t.Fatalf("Yard started another unit instead of finding the first: %d", len(r.passes()))
	}
	r.auto = true
	r.finishUnit() // the copy ends while Yard follows it again; the verify starts as a new unit
	svc2.Wait()
	got, _ := svc2.Get(m.ID)
	if got.State != moves.StateDone || !got.Report.Verified || got.Report.CopiedBytes != 3000 {
		t.Fatalf("after restart: %s %q %+v", got.State, got.Error, got.Report)
	}
	if seq := strings.Join(r.sequence(), ","); seq != "copy,verify" {
		t.Errorf("passes = %s", seq)
	}
}

func TestRestartWithTheUnitGoneAndUnfinishedPauses(t *testing.T) {
	r := newRig(t)
	r.auto = false
	m := r.copyIn("")
	r.start(m.ID)
	r.waitFor("the unit", func() bool { return len(r.passes()) == 1 })
	r.svc.Close()
	// The box lost power: the unit is gone and the log has no closing line.
	r.bus.SetUnit(sysbus.UnitStatus{Name: "yard-move-" + m.ID + ".service", LoadState: "not-found", ActiveState: "inactive", SubState: "dead"})
	svc2 := r.newService(r.app)
	t.Cleanup(svc2.Close)
	if err := svc2.Recover(); err != nil {
		t.Fatal(err)
	}
	svc2.Wait()
	got, _ := svc2.Get(m.ID)
	if got.State != moves.StatePaused || !strings.Contains(got.Error, "Resume continues it") {
		t.Fatalf("after restart: %s %q", got.State, got.Error)
	}
	r.auto = true
	if _, err := svc2.Resume("test", "", m.ID); err != nil {
		t.Fatal(err)
	}
	svc2.Wait()
	if got, _ := svc2.Get(m.ID); got.State != moves.StateDone {
		t.Fatalf("after resume: %s %q", got.State, got.Error)
	}
	if seq := strings.Join(r.sequence(), ","); seq != "copy,copy,verify" {
		t.Errorf("passes = %s", seq)
	}
}

func TestADiskThatIsGoneStopsTheMoveGently(t *testing.T) {
	r := newRig(t)
	m := r.copyIn("")
	r.setMounted("USB1", false)
	if rec := r.start(m.ID); rec.Code != http.StatusConflict {
		t.Fatalf("start with the source disk missing: %d %s", rec.Code, rec.Body)
	}
	r.setMounted("USB1", true)
	r.auto = false
	r.start(m.ID)
	r.waitFor("the unit", func() bool { return len(r.passes()) == 1 })
	r.setMounted("USB1", false)
	r.finishUnit()
	r.settle()
	if got := r.get(m.ID); got.State != moves.StatePaused || !strings.Contains(got.Error, "usb is not ready") {
		t.Fatalf("move = %s %q", got.State, got.Error)
	}
}

func TestEndpointsNeedAnAdmin(t *testing.T) {
	r := newRig(t)
	for _, c := range []struct{ method, path string }{
		{"POST", "/api/yard/moves/plan"}, {"POST", "/api/yard/moves"}, {"GET", "/api/yard/moves"}, {"GET", "/api/yard/moves/abc"},
		{"POST", "/api/yard/moves/abc/pause"}, {"POST", "/api/yard/moves/abc/resume"}, {"POST", "/api/yard/moves/abc/cancel"},
		{"POST", "/api/yard/moves/abc/remove-source/confirmation"}, {"POST", "/api/yard/moves/abc/remove-source"},
	} {
		req := newRequest(c.method, c.path)
		if rec := r.srv.Do(req); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without a token: %d", c.method, c.path, rec.Code)
		}
	}
	if rec := r.do("GET", "/api/yard/moves/nope", ""); rec.Code != http.StatusNotFound {
		t.Errorf("unknown move: %d", rec.Code)
	}
	m := r.copyIn("")
	rec := r.do("GET", "/api/yard/moves", "")
	var list []moves.Move
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || len(list) != 1 || list[0].ID != m.ID {
		t.Errorf("list = %s", rec.Body)
	}
}

// Right after Yard restarts the disk service has not read the host's disks yet, so every disk looks unmounted. A move
// found again must wait for the list instead of pausing with "not mounted" while its unit is copying (seen on a real host).
func TestRestartWaitsForTheDiskListBeforePausing(t *testing.T) {
	r := newRig(t)
	r.auto = false
	m := r.copyIn("")
	r.start(m.ID)
	r.waitFor("the unit", func() bool { return len(r.passes()) == 1 })
	r.svc.Close()
	r.setMounted(m.SourceDisk, false)
	r.setMounted(m.DestDisk, false)
	r.onSleep = func() { r.setMounted(m.SourceDisk, true); r.setMounted(m.DestDisk, true) }
	svc2 := r.newService(r.app)
	t.Cleanup(svc2.Close)
	if err := svc2.Recover(); err != nil {
		t.Fatal(err)
	}
	r.auto = true
	r.finishUnit()
	svc2.Wait()
	if got, _ := svc2.Get(m.ID); got.State != moves.StateDone {
		t.Fatalf("after restart with a late disk list: %s %q", got.State, got.Error)
	}
}

func TestRestartWithADiskReallyGonePausesAfterTheWait(t *testing.T) {
	r := newRig(t)
	r.auto = false
	m := r.copyIn("")
	r.start(m.ID)
	r.waitFor("the unit", func() bool { return len(r.passes()) == 1 })
	r.svc.Close()
	r.setMounted(m.SourceDisk, false)
	svc2 := r.newService(r.app)
	t.Cleanup(svc2.Close)
	if err := svc2.Recover(); err != nil {
		t.Fatal(err)
	}
	svc2.Wait()
	if got, _ := svc2.Get(m.ID); got.State != moves.StatePaused || !strings.Contains(got.Error, "not ready") {
		t.Fatalf("a gone disk: %s %q", got.State, got.Error)
	}
}
