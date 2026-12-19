// @file state_test.go
// @description Tests of the app-state move: which of an app's folders count as state, which disks may receive it, the same stop-last-pass-verify-switch flow as an app's files with exact argv, the rollback, and removing the old copy.
package moves_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"yard/internal/hostexec"
	"yard/internal/moves"
)

// stateCompose keeps state on the system disk (./data resolved) and files on data1, the way a placed suite app looks.
const stateCompose = `services:
  web:
    image: example/web:1
    labels:
      yard.files: /data/library
    volumes:
      - /srv/yard/apps/immich/data:/data
      - type: bind
        source: /mnt/data1/apps/immich/library
        target: /data/library
        bind:
          create_host_path: false
`

// stateRig is a rig with data2 set up for apps and an app whose state is on the system disk.
func stateRig(t *testing.T) *rig {
	t.Helper()
	r := newRig(t)
	r.mu.Lock()
	for i := range r.views {
		switch r.views[i].Serial {
		case "DATA2":
			r.views[i].Use = []string{"apps"}
		case "DATA1":
			r.views[i].Use = []string{"files"}
		case "SYS":
			r.views[i].Use = []string{"apps", "files"}
		}
	}
	r.mu.Unlock()
	r.apps.mu.Lock()
	r.apps.compose = stateCompose
	r.apps.mu.Unlock()
	r.mkfiles("/srv/yard/apps/immich/data", map[string]string{"db.sqlite": "dddd", "wal/1": "w"})
	r.mkfiles("/mnt/data1/apps/immich/library", map[string]string{"photo.jpg": "p"})
	return r
}

func (r *rig) stateMove() moves.Move {
	r.t.Helper()
	m, rec := r.plan(`{"kind":"app-state","app":"immich","destDisk":"DATA2"}`)
	if rec.Code != http.StatusOK || !m.Plan.OK {
		r.t.Fatalf("plan: %d %s", rec.Code, rec.Body)
	}
	return m
}

func TestAppStateMoveCarriesOnlyTheStateAndStopsForTheLastPass(t *testing.T) {
	r := stateRig(t)
	m := r.stateMove()
	if m.Kind != moves.KindAppState || m.Destination != "/mnt/data2/apps/immich" || len(m.Sources) != 1 || m.Sources[0] != "/srv/yard/apps/immich/data" {
		t.Fatalf("move = %+v", m)
	}
	if len(m.Plan.AppStops) != 1 || m.Plan.AppStops[0] != "Immich" || m.Plan.ConfirmName != "data" {
		t.Errorf("plan = %+v", m.Plan)
	}
	got := r.run(m)
	if got.State != moves.StateDone || !got.Report.Verified || got.Report.AppStopped {
		t.Fatalf("move = %s %q %+v", got.State, got.Error, got.Report)
	}
	want := "copy,copy,stop,last,verify,write-compose,recreate"
	if seq := strings.Join(r.sequence(), ","); seq != want {
		t.Errorf("sequence = %s, want %s", seq, want)
	}
	src, dst := "/srv/yard/apps/immich/data", "/mnt/data2/apps/immich/data"
	calls := r.passes()
	if got := strings.Join(calls[2].Argv, " "); got != strings.Join(hostexec.MoveUnitArgs(m.ID, true, hostexec.CopyArgs(src, dst, true)), " ") {
		t.Errorf("last pass argv = %s", got)
	}
	if !contains(calls[2].Args, "--delete") || contains(calls[0].Args, "--delete") {
		t.Errorf("--delete belongs to the last pass only: %v / %v", calls[2].Args, calls[0].Args)
	}
	text, _ := r.apps.Compose("immich")
	if !strings.Contains(text, "source: "+dst) || strings.Contains(text, src) || !strings.Contains(text, "source: /mnt/data1/apps/immich/library") {
		t.Errorf("compose = %s", text)
	}
	if !strings.Contains(text, "create_host_path: false") {
		t.Errorf("the new mount may create its folder: %s", text)
	}
	if !r.exists(src + "/db.sqlite") {
		t.Error("the source changed")
	}
	if want := "move.plan,move.start,move.switch"; strings.Join(r.audited(), ",") != want {
		t.Errorf("audit = %v", r.audited())
	}
	// The old copy goes only through the typed name and a token.
	if rec := r.do("POST", "/api/yard/moves/"+m.ID+"/remove-source/confirmation", `{"name":"library"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("wrong name: %d", rec.Code)
	}
	rec := r.do("POST", "/api/yard/moves/"+m.ID+"/remove-source/confirmation", `{"name":"data"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("confirmation: %d %s", rec.Code, rec.Body)
	}
	tok := between(rec.Body.String(), `"token":"`, `"`)
	if rec := r.do("POST", "/api/yard/moves/"+m.ID+"/remove-source", fmt.Sprintf(`{"confirm":%q}`, tok)); rec.Code != http.StatusAccepted {
		t.Fatal(rec.Body)
	}
	r.settle()
	if r.exists(src) || !r.exists("/srv/yard/apps/immich") || !r.exists("/mnt/data1/apps/immich/library/photo.jpg") {
		t.Error("removal took the wrong paths")
	}
}

func TestAppStateMoveRefusals(t *testing.T) {
	r := stateRig(t)
	cases := map[string]string{
		"disk is files only":  `{"kind":"app-state","app":"immich","destDisk":"DATA1"}`,
		"state already there": `{"kind":"app-state","app":"immich","destDisk":"SYS"}`,
		"unknown disk":        `{"kind":"app-state","app":"immich","destDisk":"NOPE"}`,
		"not managed":         `{"kind":"app-state","app":"other","destDisk":"DATA2"}`,
		"a files folder":      `{"kind":"app-state","app":"immich","sources":["/mnt/data1/apps/immich/library"],"destDisk":"DATA2"}`,
		"a folder of no app":  `{"kind":"app-state","app":"immich","sources":["/mnt/usb/Photos"],"destDisk":"DATA2"}`,
		"the backup disk":     `{"kind":"app-state","app":"immich","destDisk":"USB1"}`,
	}
	for name, body := range cases {
		if _, rec := r.plan(body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	r.setMounted("DATA2", false)
	if _, rec := r.plan(`{"kind":"app-state","app":"immich","destDisk":"DATA2"}`); rec.Code != http.StatusConflict {
		t.Errorf("unmounted disk: %d", rec.Code)
	}
	r.setMounted("DATA2", true)
	// A destination that already has the folder is a problem on the plan, not a copy over it.
	r.mkfiles("/mnt/data2/apps/immich/data", map[string]string{"old": "x"})
	if m, _ := r.plan(`{"kind":"app-state","app":"immich","destDisk":"DATA2"}`); m.Plan == nil || m.Plan.OK || !strings.Contains(strings.Join(m.Plan.Problems, " "), "already has files") {
		t.Errorf("destination with files: %+v", m.Plan)
	}
	if got := len(r.passes()); got != 0 {
		t.Errorf("a refused plan started %d units", got)
	}
}

func TestAppStateUnhealthyAfterTheSwitchRollsBack(t *testing.T) {
	r := stateRig(t)
	r.apps.health = func(text string) (bool, string) {
		if strings.Contains(text, "/mnt/data2/") {
			return false, "web is restarting"
		}
		return true, ""
	}
	got := r.run(r.stateMove())
	if got.State != moves.StateFailed || !got.Report.RolledBack || got.Report.AppStopped {
		t.Fatalf("move = %s %q %+v", got.State, got.Error, got.Report)
	}
	text, _ := r.apps.Compose("immich")
	if text != stateCompose {
		t.Errorf("the old compose file was not put back: %s", text)
	}
	if !r.exists("/srv/yard/apps/immich/data/db.sqlite") {
		t.Error("the old state is gone")
	}
}

func TestAppStateVerifyFailureStartsTheAppAgain(t *testing.T) {
	r := stateRig(t)
	r.verifyOut = func(passCall) string { return ">fcst...... db.sqlite\n" }
	got := r.run(r.stateMove())
	if got.State != moves.StateFailed || got.Report.AppStopped {
		t.Fatalf("move = %s %q %+v", got.State, got.Error, got.Report)
	}
	if log := r.apps.log(); log[len(log)-1] != "start" {
		t.Errorf("events = %v", log)
	}
}
