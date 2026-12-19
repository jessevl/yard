// @file reuse_test.go
// @description Tests of moving an app back onto the old copy a finished move kept: what the plan allows and refuses, the exact rsync argv, marking the copy as live at the switch (and not before), and the removal that is then refused.
package moves_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"yard/internal/hostexec"
	"yard/internal/moves"
)

const backBody = `{"kind":"app-state","app":"immich","destDisk":"SYS"}`

// movedAway is a rig whose app's state moved from the system disk to data2 and was done; the old copy is kept.
func movedAway(t *testing.T) (*rig, moves.Move) {
	t.Helper()
	r := stateRig(t)
	first := r.run(r.stateMove())
	if first.State != moves.StateDone {
		t.Fatalf("first move = %s %q", first.State, first.Error)
	}
	return r, first
}

func (r *rig) removeSource(id, name string) *httptest.ResponseRecorder {
	return r.do("POST", "/api/yard/moves/"+id+"/remove-source/confirmation", fmt.Sprintf(`{"name":%q}`, name))
}

// editMove changes the record of a move directly, for states the flow reaches only after long steps.
func (r *rig) editMove(id string, fn func(rep *moves.Report, app *string)) {
	r.t.Helper()
	rec, err := r.app.FindRecordById(moves.Collection, id)
	if err != nil {
		r.t.Fatal(err)
	}
	var rep moves.Report
	_ = rec.UnmarshalJSONField("report", &rep)
	app := rec.GetString("app")
	fn(&rep, &app)
	rec.Set("report", rep)
	rec.Set("app", app)
	if err := r.app.Save(rec); err != nil {
		r.t.Fatal(err)
	}
}

func TestPlanAllowsExactlyTheKeptCopy(t *testing.T) {
	r, first := movedAway(t)
	m, rec := r.plan(backBody)
	if rec.Code != http.StatusOK || !m.Plan.OK || len(m.Plan.Reuses) != 1 {
		t.Fatalf("plan: %d %+v", rec.Code, m.Plan)
	}
	re := m.Plan.Reuses[0]
	if re.Path != "/srv/yard/apps/immich/data" || re.MoveID != first.ID ||
		!strings.Contains(re.Message, "/srv/yard/apps/immich/data holds the copy Yard kept from the move on ") ||
		!strings.HasSuffix(re.Message, ". Yard brings it up to date and the app uses it again.") {
		t.Errorf("reuse = %+v", re)
	}
}

func TestPlanRefusesFilesThatAreNotTheKeptCopy(t *testing.T) {
	const words = "already has files that Yard did not put there. Move or remove them first, then plan again."
	refused := func(t *testing.T, r *rig) {
		t.Helper()
		m, _ := r.plan(backBody)
		if m.Plan == nil || m.Plan.OK || len(m.Plan.Reuses) != 0 || !strings.Contains(strings.Join(m.Plan.Problems, " "), words) {
			t.Errorf("plan = %+v", m.Plan)
		}
	}
	t.Run("never moved", func(t *testing.T) {
		r := stateRig(t)
		r.mkfiles("/mnt/data2/apps/immich/data", map[string]string{"old": "x"})
		m, _ := r.plan(`{"kind":"app-state","app":"immich","destDisk":"DATA2"}`)
		if m.Plan.OK || len(m.Plan.Reuses) != 0 || !strings.Contains(strings.Join(m.Plan.Problems, " "), words) {
			t.Errorf("plan = %+v", m.Plan)
		}
	})
	t.Run("copy already removed", func(t *testing.T) {
		r, first := movedAway(t)
		r.editMove(first.ID, func(rep *moves.Report, _ *string) { rep.SourceRemoved = true })
		refused(t, r)
	})
	t.Run("copy being removed", func(t *testing.T) {
		r, first := movedAway(t)
		r.editMove(first.ID, func(rep *moves.Report, _ *string) { rep.Removing = true })
		refused(t, r)
	})
	t.Run("copy already reused", func(t *testing.T) {
		r, first := movedAway(t)
		r.editMove(first.ID, func(rep *moves.Report, _ *string) { rep.SourceReused = true })
		refused(t, r)
	})
	t.Run("copy of another app", func(t *testing.T) {
		r, first := movedAway(t)
		r.editMove(first.ID, func(_ *moves.Report, app *string) { *app = "other" })
		refused(t, r)
	})
	t.Run("a move that did not finish", func(t *testing.T) {
		r, first := movedAway(t)
		rec, _ := r.app.FindRecordById(moves.Collection, first.ID)
		rec.Set("state", moves.StateFailed)
		if err := r.app.Save(rec); err != nil {
			t.Fatal(err)
		}
		refused(t, r)
	})
}

func TestReuseCopiesWithDeleteInEveryPassAndMarksAtTheSwitch(t *testing.T) {
	r, first := movedAway(t)
	before := len(r.passes())
	m, _ := r.plan(backBody)
	got := r.run(m)
	if got.State != moves.StateDone || !got.Report.Verified {
		t.Fatalf("move = %s %q %+v", got.State, got.Error, got.Report)
	}
	src, dst := "/mnt/data2/apps/immich/data", "/srv/yard/apps/immich/data"
	calls := r.passes()[before:]
	want := strings.Join(hostexec.MoveUnitArgs(m.ID, true, hostexec.CopyArgs(src, dst, true)), " ")
	for i, phase := range []string{"copy", "copy-again", "last"} {
		if i >= len(calls) || strings.Join(calls[i].Argv, " ") != want {
			t.Fatalf("%s pass argv = %v, want %s", phase, calls, want)
		}
	}
	rep := r.get(first.ID).Report
	if !rep.SourceReused || rep.ReusedBy != m.ID {
		t.Errorf("earlier report = %+v", rep)
	}
	if !contains(r.audited(), "move.reuse-source") {
		t.Errorf("audit = %v", r.audited())
	}
	// The old copy of the earlier move is live: no removal, 409.
	rec := r.removeSource(first.ID, "data")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "That copy is in use again by Immich: it is not an old copy any more.") {
		t.Errorf("remove reused copy: %d %s", rec.Code, rec.Body)
	}
	// The new move has its own old copy, with the usual typed removal.
	if rec := r.removeSource(m.ID, "data"); rec.Code != http.StatusOK {
		t.Errorf("remove the new move's old copy: %d %s", rec.Code, rec.Body)
	}
}

func TestReuseIsNotMarkedWhenTheMoveRollsBack(t *testing.T) {
	r, first := movedAway(t)
	m, _ := r.plan(backBody)
	r.apps.health = func(text string) (bool, string) {
		if strings.Contains(text, "/srv/yard/apps/immich/data") {
			return false, "web is restarting"
		}
		return true, ""
	}
	got := r.run(m)
	if got.State != moves.StateFailed || !got.Report.RolledBack {
		t.Fatalf("move = %s %q %+v", got.State, got.Error, got.Report)
	}
	// The app still runs from data2, so the kept copy is still an old copy, only fresher.
	if r.get(first.ID).Report.SourceReused {
		t.Error("marked reused although the app did not switch")
	}
	if rec := r.removeSource(first.ID, "data"); rec.Code != http.StatusOK {
		t.Errorf("remove-source: %d %s", rec.Code, rec.Body)
	}
}

func TestReuseIsNotMarkedWhenVerifyFails(t *testing.T) {
	r, first := movedAway(t)
	m, _ := r.plan(backBody)
	r.verifyOut = func(passCall) string { return ">fcst...... db.sqlite\n" }
	if got := r.run(m); got.State != moves.StateFailed {
		t.Fatalf("move = %s", got.State)
	}
	if r.get(first.ID).Report.SourceReused {
		t.Error("marked reused before the switch")
	}
}
