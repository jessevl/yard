// @file repair_test.go
// @description The start-up repair against a fake engine that holds the half state a killed Yard leaves (an app's containers exited and a stray compose-named container in state Created) and a fake runner that asserts the exact compose argv: finish for update, settings change and install, no note, stopped on purpose, other projects, no prefix, rollback, failed rollback, two apps, Yard's own project.
package recreate

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/activity"
	"yard/internal/compose"
	"yard/internal/docker"
	"yard/internal/hostexec"
	"yard/internal/jobs"
	"yard/internal/notify"
	"yard/internal/testutil"
)

// engine is a docker.Engine with the calls the repair makes.
type engine struct {
	docker.Engine
	mu         sync.Mutex
	containers []docker.Container
	removed    []string
	stopped    []string
	// started is when a container last started; one that is not listed started long ago. inspectFails makes Inspect fail.
	started      map[string]time.Time
	inspectFails map[string]bool
}

func (e *engine) Inspect(_ context.Context, id string) (docker.ContainerDetails, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.inspectFails[id] {
		return docker.ContainerDetails{}, errors.New("no such container")
	}
	return docker.ContainerDetails{ID: id, State: docker.ContainerState{StartedAt: e.started[id]}}, nil
}

func (e *engine) StopContainer(_ context.Context, id string, _ time.Duration) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.stopped = append(e.stopped, id)
	for i := range e.containers {
		if e.containers[i].ID == id {
			e.containers[i].State = "exited"
		}
	}
	return nil
}

func (e *engine) Version(context.Context) (docker.Version, error) { return docker.Version{}, nil }

func (e *engine) Containers(context.Context) ([]docker.Container, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.containers), nil
}

func (e *engine) RemoveContainer(_ context.Context, id string, _ docker.RemoveOptions) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.removed = append(e.removed, id)
	e.containers = slices.DeleteFunc(e.containers, func(c docker.Container) bool { return c.ID == id })
	return nil
}

func (e *engine) removedIDs() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.removed)
}

func ctr(id, name, project, state string) docker.Container {
	return docker.Container{ID: id, Names: []string{"/" + name}, State: state,
		Labels: map[string]string{docker.LabelProject: project, docker.LabelService: "app"}}
}

// halfState is what a killed `compose up` leaves: the real container exited, a stray one Created.
func halfState(project string) []docker.Container {
	return []docker.Container{
		ctr(project+"-real", project+"-app-1", project, "exited"),
		ctr(project+"-stray", "0a1b2c3d4e5f_"+project+"-app-1", project, "created"),
	}
}

type notes struct {
	mu   sync.Mutex
	msgs []notify.Message
}

func (n *notes) Enqueue(m notify.Message) { n.mu.Lock(); n.msgs = append(n.msgs, m); n.mu.Unlock() }

type harness struct {
	t        *testing.T
	app      core.App
	eng      *engine
	fake     *hostexec.Fake
	store    *Store
	rep      *Repairer
	notes    *notes
	upFails  map[string]string // project → stderr of a failing `up`
	rollback func(in Intent) error
	mu       sync.Mutex
	settled  []string
	rolled   []string
}

func newHarness(t *testing.T, cs ...docker.Container) *harness {
	t.Helper()
	app := testutil.NewApp(t)
	h := &harness{t: t, app: app, eng: &engine{containers: cs}, notes: &notes{}, upFails: map[string]string{}}
	h.fake = hostexec.NewFake(hostexec.Options{Allow: hostexec.Allowlist{"docker": {Path: "/usr/bin/docker"}}})
	h.fake.Handle(func(c hostexec.Cmd) (hostexec.Answer, bool) {
		if len(c.Args) > 4 && c.Args[0] == "compose" && slices.Contains(c.Args, "up") {
			if msg, bad := h.upFails[c.Args[2]]; bad {
				return hostexec.Answer{ExitCode: 1, Stderr: msg}, true
			}
			return hostexec.Answer{}, true
		}
		return hostexec.Answer{}, false
	})
	runner, err := jobs.New(app, jobs.Options{DataRoot: t.TempDir(), ProgressEvery: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	runner.ShutdownOnCleanup(t)
	h.store = NewStore(app, h.eng)
	h.rep = &Repairer{App: app, Store: h.store, Docker: h.eng, Exec: h.fake, Jobs: runner, Notifier: h.notes,
		Name:   func(slug string) string { return strings.ToUpper(slug[:1]) + slug[1:] },
		Pinned: func(string) bool { return false },
		Rollback: func(_ context.Context, _ *jobs.Job, in Intent) error {
			h.mu.Lock()
			h.rolled = append(h.rolled, in.Slug)
			h.mu.Unlock()
			if h.rollback != nil {
				return h.rollback(in)
			}
			return nil
		},
		Settled: func(slug string, ok bool) {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.settled = append(h.settled, slug+"="+map[bool]string{true: "ok", false: "failed"}[ok])
		},
	}
	return h
}

// leave writes a note and does not end it: a Yard that was killed.
func (h *harness) leave(in Intent) {
	h.t.Helper()
	if in.Dir == "" {
		in.Dir = "/srv/yard/apps/" + in.Slug
	}
	if in.Project == "" {
		in.Project = in.Slug
	}
	_ = h.store.Begin(in)
	// A new process owns nothing.
	h.store.owned = map[string]bool{}
}

// repair runs the repair and waits until n repair lines are in the feed.
func (h *harness) repair(n int) []string {
	h.t.Helper()
	if err := h.rep.Run(context.Background()); err != nil {
		h.t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		recs, _ := h.app.FindAllRecords(activity.Collection)
		var titles []string
		for _, r := range recs {
			if r.GetString("kind") == "app.repair" {
				titles = append(titles, r.GetString("title"))
			}
		}
		if len(titles) >= n {
			time.Sleep(50 * time.Millisecond) // let the job finish its record
			return titles
		}
		if time.Now().After(deadline) {
			h.t.Fatalf("timed out; repair lines so far: %v", titles)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (h *harness) ups() [][]string {
	var out [][]string
	for _, c := range h.fake.Calls() {
		if slices.Contains(c.Args, "up") {
			out = append(out, c.Args)
		}
	}
	return out
}

func (h *harness) pending() int {
	p, _ := h.store.Pending()
	return len(p)
}

func upArgv(project, dir string) []string {
	return []string{"compose", "-p", project, "--project-directory", dir, "up", "-d", "--wait", "--wait-timeout", "300"}
}

func TestFinishesAnInterruptedRecreate(t *testing.T) {
	for _, tc := range []struct{ op, want string }{
		{OpUpdate, "Yard was stopped while it was updating Drift. It finished the update when it started again."},
		{OpSettings, "Yard was stopped while it was changing the settings of Drift. It finished the change when it started again."},
		{OpInstall, "Yard was stopped while it was installing Drift. It finished installing it when it started again."},
		{OpRecreate, "Yard was stopped while it was restarting Drift. It finished restarting it when it started again."},
	} {
		t.Run(tc.op, func(t *testing.T) {
			h := newHarness(t, append(halfState("drift"), halfState("harbour")...)...)
			h.leave(Intent{Slug: "drift", Op: tc.op, WasRunning: true})
			got := h.repair(1)
			if len(got) != 1 || got[0] != tc.want {
				t.Fatalf("message = %q, want %q", got, tc.want)
			}
			if r := h.eng.removedIDs(); len(r) != 1 || r[0] != "drift-stray" {
				t.Errorf("removed = %v, want only drift's stray container", r)
			}
			if u := h.ups(); len(u) != 1 || !slices.Equal(u[0], upArgv("drift", "/srv/yard/apps/drift")) {
				t.Errorf("up = %v", u)
			}
			if h.pending() != 0 {
				t.Error("the note must be cleared")
			}
			if (tc.op == OpInstall || tc.op == OpSettings) && !slices.Equal(h.settled, []string{"drift=ok"}) {
				t.Errorf("settled = %v", h.settled)
			}
			if len(h.notes.msgs) != 1 || h.notes.msgs[0].Title != tc.want {
				t.Errorf("notifications = %+v", h.notes.msgs)
			}
			rec, _ := h.app.FindFirstRecordByData("audit", "action", "app.repair")
			if rec == nil || rec.GetString("target") != "drift" {
				t.Error("no audit record")
			}
		})
	}
}

func TestNoNoteTouchesNothing(t *testing.T) {
	h := newHarness(t, halfState("drift")...)
	if err := h.rep.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if len(h.eng.removedIDs()) != 0 || len(h.fake.Calls()) != 0 {
		t.Fatalf("removed %v, ran %v", h.eng.removedIDs(), h.fake.Calls())
	}
}

func TestNoteStruckOutAtTheEndIsNotRepeated(t *testing.T) {
	h := newHarness(t, halfState("drift")...)
	end := h.store.Begin(Intent{Slug: "drift", Project: "drift", Op: OpUpdate, WasRunning: true})
	if h.pending() != 1 {
		t.Fatal("Begin must write the note")
	}
	// A nested operation of the same app (the rollback of an update) writes nothing and ends nothing.
	h.store.Begin(Intent{Slug: "drift", Project: "drift", Op: OpRollback})()
	if h.pending() != 1 {
		t.Fatal("a nested end must leave the outer note")
	}
	end()
	if h.pending() != 0 {
		t.Fatal("end must clear the note")
	}
	_ = h.rep.Run(context.Background())
	time.Sleep(100 * time.Millisecond)
	if len(h.eng.removedIDs()) != 0 || len(h.fake.Calls()) != 0 {
		t.Fatal("a finished operation must not be repeated")
	}
}

func TestStoppedOnPurposeStaysStopped(t *testing.T) {
	h := newHarness(t, halfState("drift")...)
	h.leave(Intent{Slug: "drift", Op: OpSettings, WasRunning: false})
	got := h.repair(1)
	if !strings.Contains(got[0], "stays stopped") {
		t.Fatalf("message = %q", got)
	}
	if len(h.ups()) != 0 {
		t.Fatalf("a stopped app was started: %v", h.ups())
	}
	if len(h.eng.removedIDs()) != 1 {
		t.Errorf("the stray container should still go: %v", h.eng.removedIDs())
	}
}

func TestOnlyStrayCreatedContainersOfTheProjectGo(t *testing.T) {
	cs := halfState("drift")
	cs = append(cs,
		ctr("plain-created", "drift-extra-1", "drift", "created"),        // Created, but compose's own name: never ran, not temporary
		ctr("ran", "0a1b2c3d4e5f_drift-ran-1", "drift", "exited"),        // prefix, but it has run
		ctr("short", "0a1b2c3d4e_drift-short-1", "drift", "created"),     // prefix too short
		ctr("other", "0a1b2c3d4e5f_harbour-app-1", "harbour", "created"), // another project
		ctr("nolabel", "0a1b2c3d4e5f_drift-nolabel-1", "", "created"),    // no project label
	)
	h := newHarness(t, cs...)
	h.leave(Intent{Slug: "drift", Op: OpUpdate, WasRunning: true})
	h.repair(1)
	if r := h.eng.removedIDs(); len(r) != 1 || r[0] != "drift-stray" {
		t.Fatalf("removed = %v, want only drift-stray", r)
	}
}

func TestFailedFinishRollsBackAnUpdate(t *testing.T) {
	h := newHarness(t, halfState("drift")...)
	h.upFails["drift"] = "container drift-app-1 is unhealthy"
	h.leave(Intent{Slug: "drift", Op: OpUpdate, WasRunning: true, Before: json.RawMessage(`[{"service":"app"}]`)})
	got := h.repair(1)
	want := "Yard was stopped while it was updating Drift. It could not finish; Drift is back on the version before."
	if got[0] != want {
		t.Fatalf("message = %q", got[0])
	}
	if !slices.Equal(h.rolled, []string{"drift"}) {
		t.Errorf("rolled = %v", h.rolled)
	}
}

func TestSettingsChangeIsNotRolledBack(t *testing.T) {
	h := newHarness(t, halfState("drift")...)
	h.upFails["drift"] = "port is already allocated"
	h.leave(Intent{Slug: "drift", Op: OpSettings, WasRunning: true})
	got := h.repair(1)
	want := "Yard was stopped while it was changing the settings of Drift and could not start Drift again: port is already allocated. Open Drift on the Apps page to start it."
	if got[0] != want || len(h.rolled) != 0 {
		t.Fatalf("message = %q, rolled = %v", got[0], h.rolled)
	}
	if !slices.Equal(h.settled, []string{"drift=failed"}) {
		t.Errorf("settled = %v", h.settled)
	}
	if len(h.notes.msgs) != 1 || h.notes.msgs[0].Level != notify.LevelFailed || h.notes.msgs[0].Resolved {
		t.Errorf("notifications = %+v", h.notes.msgs)
	}
}

func TestFailedRollbackSaysSoAndDoesNotLoop(t *testing.T) {
	h := newHarness(t, halfState("drift")...)
	h.upFails["drift"] = "unhealthy"
	h.rollback = func(Intent) error { return errors.New("the images are gone") }
	h.leave(Intent{Slug: "drift", Op: OpUpdate, WasRunning: true, Before: json.RawMessage(`[{"service":"app"}]`)})
	got := h.repair(1)
	if !strings.Contains(got[0], "could not start Drift again") || !strings.Contains(got[0], "Open Drift on the Apps page to start it.") {
		t.Fatalf("message = %q", got[0])
	}
	if h.pending() != 0 {
		t.Fatal("the note must be cleared after the one attempt")
	}
	// The next start finds nothing.
	before := len(h.fake.Calls())
	_ = h.rep.Run(context.Background())
	time.Sleep(100 * time.Millisecond)
	if len(h.fake.Calls()) != before || len(h.rolled) != 1 {
		t.Fatal("the repair repeated")
	}
}

func TestTwoAppsInterruptedAtOnce(t *testing.T) {
	h := newHarness(t, append(halfState("drift"), halfState("harbour")...)...)
	h.leave(Intent{Slug: "drift", Op: OpUpdate, WasRunning: true})
	h.leave(Intent{Slug: "harbour", Op: OpSettings, WasRunning: true})
	h.upFails["harbour"] = "boom"
	got := h.repair(2)
	slices.Sort(got)
	if !strings.Contains(got[0], "Drift") && !strings.Contains(got[1], "Drift") {
		t.Fatalf("messages = %v", got)
	}
	if len(h.ups()) != 2 || len(h.eng.removedIDs()) != 2 {
		t.Errorf("ups = %v, removed = %v", h.ups(), h.eng.removedIDs())
	}
}

func TestYardsOwnProjectIsNeverRepaired(t *testing.T) {
	h := newHarness(t, halfState("yard")...)
	h.leave(Intent{Slug: "yard", Project: "yard", Op: OpUpdate, WasRunning: true})
	_ = h.rep.Run(context.Background())
	time.Sleep(150 * time.Millisecond)
	if len(h.eng.removedIDs()) != 0 || len(h.fake.Calls()) != 0 {
		t.Fatalf("Yard's own project was touched: %v %v", h.eng.removedIDs(), h.fake.Calls())
	}
}

func TestAnAppThatIsGoneIsDropped(t *testing.T) {
	h := newHarness(t, halfState("drift")...)
	h.rep.Known = func(string) bool { return false }
	h.leave(Intent{Slug: "drift", Op: OpUpdate, WasRunning: true})
	_ = h.rep.Run(context.Background())
	time.Sleep(150 * time.Millisecond)
	if h.pending() != 0 || len(h.fake.Calls()) != 0 || len(h.eng.removedIDs()) != 0 {
		t.Fatal("a removed app must not be touched, and its note goes")
	}
}

// A normal stop (docker stop, a self-update, a reboot) cancels Yard's jobs: the cancelled `compose up` returns and the
// operation ends like a failure. The note must outlive that, or only a hard kill would ever be repaired.
func TestAStopOfYardKeepsTheNote(t *testing.T) {
	h := newHarness(t, halfState("drift")...)
	end := h.store.Begin(Intent{Slug: "drift", Project: "drift", Dir: "/srv/yard/apps/drift", Op: OpRecreate, WasRunning: true})
	h.store.Stopping()
	if !h.store.IsStopping() {
		t.Fatal("IsStopping must say so")
	}
	end()
	if h.pending() != 1 {
		t.Fatal("an operation that ends because Yard is stopping must leave its note")
	}
	// The next start is a new process.
	h.store = NewStore(h.app, h.eng)
	h.rep.Store = h.store
	got := h.repair(1)
	want := "Yard was stopped while it was restarting Drift. It finished restarting it when it started again."
	if len(got) != 1 || got[0] != want {
		t.Fatalf("message = %q, want %q", got, want)
	}
	if r := h.eng.removedIDs(); len(r) != 1 || r[0] != "drift-stray" {
		t.Errorf("removed = %v", r)
	}
	if h.pending() != 0 {
		t.Error("the note must be cleared by the repair")
	}
}

// An update clears an earlier pin before it recreates, so a pin found by the repair means the update had failed and Yard
// was stopped while it was going back: the app comes up under the pin and the message must not call that a finished update.
func TestUpdateThatWasGoingBackSaysSo(t *testing.T) {
	h := newHarness(t, halfState("drift")...)
	h.rep.Pinned = func(string) bool { return true }
	h.leave(Intent{Slug: "drift", Op: OpUpdate, WasRunning: true})
	got := h.repair(1)
	want := "Yard was stopped while it was updating Drift. The update had not worked, so Drift is back on the version before."
	if len(got) != 1 || got[0] != want {
		t.Fatalf("message = %q, want %q", got, want)
	}
	dir := "/srv/yard/apps/drift"
	argv := []string{"compose", "-p", "drift", "--project-directory", dir, "-f", dir + "/compose.yml", "-f", dir + "/" + compose.PinFile,
		"up", "-d", "--wait", "--wait-timeout", "300"}
	if u := h.ups(); len(u) != 1 || !slices.Equal(u[0], argv) {
		t.Errorf("up = %v, want %v", u, argv)
	}
	if len(h.rolled) != 0 {
		t.Errorf("no second way back is needed: %v", h.rolled)
	}
}

// A recreate of an app that was stopped on purpose may have started a service before Yard stopped: the repair stops it again.
func TestStoppedOnPurposeStopsWhatTheInterruptedStepStarted(t *testing.T) {
	oneoff := ctr("a-run", "drift-app-run-1", "drift", "running")
	oneoff.Labels[docker.LabelOneoff] = "True"
	h := newHarness(t, ctr("a-first", "drift-first-1", "drift", "running"), ctr("a-loop", "drift-loop-1", "drift", "restarting"),
		ctr("a-second", "drift-second-1", "drift", "created"), ctr("a-old", "drift-old-1", "drift", "running"),
		ctr("a-unknown", "drift-unknown-1", "drift", "running"), oneoff, ctr("other", "x-app-1", "other", "running"))
	h.leave(Intent{Slug: "drift", Op: OpRecreate, WasRunning: false})
	after := time.Now().Add(time.Minute)
	// a-old ran before the note (the listing that said "stopped" was wrong); a-unknown cannot be inspected.
	h.eng.started = map[string]time.Time{"a-first": after, "a-loop": after, "a-run": after, "a-unknown": after, "other": after,
		"a-old": time.Now().Add(-time.Hour)}
	h.eng.inspectFails = map[string]bool{"a-unknown": true}
	got := h.repair(1)
	if !strings.Contains(got[0], "stays stopped") {
		t.Fatalf("message = %q", got)
	}
	if !slices.Equal(h.eng.stopped, []string{"a-first", "a-loop"}) {
		t.Errorf("stopped %v, want only what started in this project after the note", h.eng.stopped)
	}
	if len(h.ups()) != 0 {
		t.Errorf("a stopped app was started: %v", h.ups())
	}
}
