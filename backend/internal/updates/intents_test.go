// @file intents_test.go
// @description The note of an unfinished recreate around an update and a rollback: written before `up` with the old images, still there when Yard is killed mid-run, cleared when the run ends in any way, and RepairRollback putting the old images back under the pin.
package updates

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"yard/internal/compose"
	"yard/internal/hostexec"
	"yard/internal/jobs"
	"yard/internal/recreate"
)

func (h *flowHarness) withIntents() *recreate.Store {
	st := recreate.NewStore(h.app, h.eng)
	h.up.o.Intents = st
	return st
}

func TestUpdateWritesAndClearsTheNote(t *testing.T) {
	h := newFlowHarness(t)
	st := h.withIntents()
	plain := h.base("up", "-d", "--wait", "--wait-timeout", "300")
	h.fake.On(ok(), "docker", h.base("pull")...)
	h.fake.On(ok(), "docker", plain...)
	var during []recreate.Intent
	h.run.onRun = func(c hostexec.Cmd) {
		switch {
		case c.Args[len(c.Args)-1] == "pull":
			h.pullNewServer()
		case argvEq(c.Args, plain):
			during, _ = st.Pending()
			h.recreate(newServer)
		}
	}
	j, err := h.up.StartUpdateWith(who(), "immich", LimitUpdate)
	if err != nil {
		t.Fatal(err)
	}
	if v := h.wait(j); v.Status != jobs.Succeeded {
		t.Fatalf("job = %+v", v)
	}
	if len(during) != 1 || during[0].Op != recreate.OpUpdate || during[0].Project != "immich" || !during[0].WasRunning || len(during[0].Before) == 0 {
		t.Fatalf("note during up = %+v", during)
	}
	if p, _ := st.Pending(); len(p) != 0 {
		t.Fatalf("note left after the update: %+v", p)
	}
}

func TestUpdateThatRollsBackLeavesNoNote(t *testing.T) {
	h := newFlowHarness(t)
	st := h.withIntents()
	plain := h.base("up", "-d", "--wait", "--wait-timeout", "300")
	pinned := h.base("-f", h.compose(), "-f", filepath.Join(h.appDir(), PinFile), "up", "-d", "--wait", "--wait-timeout", "300")
	h.fake.On(ok(), "docker", h.base("pull")...)
	h.fake.On(fail("unhealthy"), "docker", plain...)
	h.fake.On(ok(), "docker", pinned...)
	var atPinned []recreate.Intent
	h.run.onRun = func(c hostexec.Cmd) {
		switch {
		case c.Args[len(c.Args)-1] == "pull":
			h.pullNewServer()
		case argvEq(c.Args, pinned):
			atPinned, _ = st.Pending()
			h.recreate(oldServer)
		}
	}
	j, _ := h.up.StartUpdateWith(who(), "immich", LimitUpdate)
	h.wait(j)
	if len(atPinned) != 1 || atPinned[0].Op != recreate.OpUpdate {
		t.Fatalf("the note must cover the rollback too: %+v", atPinned)
	}
	if p, _ := st.Pending(); len(p) != 0 {
		t.Fatalf("note left: %+v", p)
	}
}

func TestKilledUpdateLeavesTheNoteAndRepairRollbackPinsTheOldImages(t *testing.T) {
	h := newFlowHarness(t)
	st := h.withIntents()
	plain := h.base("up", "-d", "--wait", "--wait-timeout", "300")
	pinned := h.base("-f", h.compose(), "-f", filepath.Join(h.appDir(), PinFile), "up", "-d", "--wait", "--wait-timeout", "300")
	h.fake.On(ok(), "docker", h.base("pull")...)
	h.fake.On(ok(), "docker", plain...)
	h.fake.On(ok(), "docker", pinned...)
	// Yard "dies" inside up: the job's context is cancelled and nothing after it may run, so the test freezes the note there.
	var killed []recreate.Intent
	h.run.onRun = func(c hostexec.Cmd) {
		switch {
		case c.Args[len(c.Args)-1] == "pull":
			h.pullNewServer()
		case argvEq(c.Args, plain):
			killed, _ = st.Pending()
		}
	}
	j, _ := h.up.StartUpdateWith(who(), "immich", LimitUpdate)
	h.wait(j)
	if len(killed) != 1 {
		t.Fatalf("note at the moment of the kill: %+v", killed)
	}
	in := killed[0]
	h.fake.On(ok(), "docker", pinned...)
	before := len(h.commands())
	rj, err := h.jobs.Start("system", "app.repair", "app:immich", func(ctx context.Context, j *jobs.Job) error {
		return h.up.RepairRollback(ctx, j, in)
	})
	if err != nil {
		t.Fatal(err)
	}
	if v := h.wait(rj); v.Status != jobs.Succeeded {
		t.Fatalf("repair rollback = %+v", v)
	}
	got := h.commands()[before:]
	if len(got) != 1 || !argvEq(got[0], pinned) {
		t.Fatalf("commands = %v, want the pinned up", got)
	}
	if !compose.HasPin(h.appDir()) {
		t.Error("the old images must be pinned")
	}
}

// A stop of Yard cancels the job in the middle of `up`. Going back then would be cut off half way, so the update leaves
// its note with the old images and starts no rollback; the next start finishes it.
func TestUpdateCutShortByAStopKeepsTheNoteAndDoesNotGoBack(t *testing.T) {
	h := newFlowHarness(t)
	st := h.withIntents()
	plain := h.base("up", "-d", "--wait", "--wait-timeout", "300")
	h.fake.On(ok(), "docker", h.base("pull")...)
	h.fake.On(fail("signal: killed"), "docker", plain...)
	h.run.onRun = func(c hostexec.Cmd) {
		switch {
		case c.Args[len(c.Args)-1] == "pull":
			h.pullNewServer()
		case argvEq(c.Args, plain):
			st.Stopping()
		}
	}
	j, _ := h.up.StartUpdateWith(who(), "immich", LimitUpdate)
	h.wait(j)
	p, _ := st.Pending()
	if len(p) != 1 || p[0].Op != recreate.OpUpdate || len(p[0].Before) == 0 {
		t.Fatalf("the note must stay with the old images: %+v", p)
	}
	if compose.HasPin(h.appDir()) {
		t.Error("no rollback may begin while Yard is stopping")
	}
	pin := filepath.Join(h.appDir(), PinFile)
	for _, c := range h.commands() {
		if slices.Contains(c, pin) {
			t.Errorf("a pinned up ran while stopping: %v", c)
		}
	}
}
