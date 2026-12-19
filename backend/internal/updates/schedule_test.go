// @file schedule_test.go
// @description The patch policy: which updates may be applied unattended, the nightly window, and that apps set to ask or off, or run recently, are left alone.
package updates

import (
	"context"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/jobs"
)

func TestPatchEligible(t *testing.T) {
	img := func(image string, available bool) ImageStatus {
		return ImageStatus{Service: "s", Image: image, Available: available}
	}
	cases := []struct {
		name   string
		images []ImageStatus
		want   bool
	}{
		{"full version", []ImageStatus{img("ghcr.io/a/b:1.4.2", true)}, true},
		{"v prefix, two parts", []ImageStatus{img("a/b:v16.2", true)}, true},
		{"floating minor", []ImageStatus{img("nginx:1.27", true)}, true},
		{"latest", []ImageStatus{img("nginx:latest", true)}, false},
		{"untagged", []ImageStatus{img("nginx", true)}, false},
		{"one number", []ImageStatus{img("postgres:16", true)}, false},
		{"one blocks the rest", []ImageStatus{img("a/b:1.4.2", true), img("postgres:16", true)}, false},
		{"unchanged images do not count", []ImageStatus{img("a/b:1.4.2", true), img("postgres:16", false)}, true},
		{"nothing available", []ImageStatus{img("a/b:1.4.2", false)}, false},
		{"pinned by digest", []ImageStatus{img("a/b:1.4.2@sha256:"+"ab12cd34ab12cd34ab12cd34ab12cd34ab12cd34ab12cd34ab12cd34ab12cd34", true)}, false},
	}
	for _, c := range cases {
		if got := PatchEligible(State{Images: c.images}); got != c.want {
			t.Errorf("%s: PatchEligible = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestWindow(t *testing.T) {
	s := NewScheduler(nil, nil, SchedulerOptions{})
	at := func(h int) time.Time { return time.Date(2026, 10, 28, h, 30, 0, 0, time.Local) }
	for h, want := range map[int]bool{2: false, 3: true, 4: true, 5: false, 12: false} {
		if got := s.inWindow(at(h)); got != want {
			t.Errorf("hour %d: %v, want %v", h, got, want)
		}
	}
	late := NewScheduler(nil, nil, SchedulerOptions{WindowStart: 23, WindowHours: 3})
	for h, want := range map[int]bool{22: false, 23: true, 0: true, 1: true, 2: false} {
		if got := late.inWindow(at(h)); got != want {
			t.Errorf("window over midnight, hour %d: %v, want %v", h, got, want)
		}
	}
}

// storeState writes a check result straight into the table, so the scheduler test does not depend on the registry.
func storeState(t *testing.T, c *Checker, slug string, p Policy, available bool, image string) {
	t.Helper()
	if _, err := c.appRecord(slug); err != nil {
		addAppRecord(t, c.app, slug)
	}
	if err := c.SetPolicy(slug, p); err != nil {
		t.Fatal(err)
	}
	rec, err := c.record(slug)
	if err != nil {
		t.Fatal(err)
	}
	rec.Set("available", available)
	rec.Set("images", []ImageStatus{{Service: "server", Image: image, Available: available}})
	if err := c.app.Save(rec); err != nil {
		t.Fatal(err)
	}
}

func countJobs(t *testing.T, app core.App) int {
	t.Helper()
	recs, err := app.FindAllRecords(jobs.Collection)
	if err != nil {
		t.Fatal(err)
	}
	return len(recs)
}

func TestPatchPolicyAppliesOnlyInTheWindow(t *testing.T) {
	h := newFlowHarness(t)
	h.fake.On(ok(), "docker", h.base("pull")...)
	checker := h.up.o.Checker
	storeState(t, checker, "immich", PolicyPatch, true, "ghcr.io/immich-app/immich-server:1.131.3")

	now := time.Date(2026, 10, 28, 12, 0, 0, 0, time.Local)
	s := NewScheduler(checker, h.up, SchedulerOptions{Now: func() time.Time { return now }})
	s.applyPatches(bg())
	if n := countJobs(t, h.app); n != 0 {
		t.Fatalf("a job started at noon: %d", n)
	}

	now = time.Date(2026, 10, 28, 3, 10, 0, 0, time.Local)
	s.applyPatches(bg())
	if n := countJobs(t, h.app); n != 1 {
		t.Fatalf("jobs after the window opened = %d, want 1", n)
	}
	recs, _ := h.app.FindAllRecords(jobs.Collection)
	if recs[0].GetString("actor") != "schedule:updates" || recs[0].GetString("kind") != KindUpdate || recs[0].GetString("resource") != "app:immich" {
		t.Errorf("job = %v", recs[0].FieldsData())
	}
	waitIdle(t, h)

	// Not again within the retry time, even though the update is still shown as available.
	s.applyPatches(bg())
	if n := countJobs(t, h.app); n != 1 {
		t.Errorf("jobs after a second look = %d, want still 1", n)
	}
}

func TestPatchPolicyLeavesOtherPoliciesAlone(t *testing.T) {
	for _, p := range []Policy{PolicyAsk, PolicyOff} {
		h := newFlowHarness(t)
		storeState(t, h.up.o.Checker, "immich", p, true, "ghcr.io/immich-app/immich-server:1.131.3")
		s := NewScheduler(h.up.o.Checker, h.up, SchedulerOptions{Now: func() time.Time { return time.Date(2026, 10, 28, 3, 10, 0, 0, time.Local) }})
		s.applyPatches(bg())
		if n := countJobs(t, h.app); n != 0 {
			t.Errorf("policy %s started %d jobs", p, n)
		}
	}
	h := newFlowHarness(t)
	storeState(t, h.up.o.Checker, "immich", PolicyPatch, true, "ghcr.io/immich-app/immich-server:latest")
	s := NewScheduler(h.up.o.Checker, h.up, SchedulerOptions{Now: func() time.Time { return time.Date(2026, 10, 28, 3, 10, 0, 0, time.Local) }})
	s.applyPatches(bg())
	if n := countJobs(t, h.app); n != 0 {
		t.Errorf("an update on latest started %d jobs under the patch policy", n)
	}
}

func waitIdle(t *testing.T, h *flowHarness) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for h.up.Busy("immich") {
		if time.Now().After(deadline) {
			t.Fatal("the job did not finish")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func bg() context.Context { return context.Background() }

func TestPatchPolicyAppliesAPatchMoveButNotAMinorOne(t *testing.T) {
	for _, tc := range []struct {
		name  string
		newer Newer
		jobs  int
	}{
		{"patch", Newer{Patch: "1.0.2", Minor: "1.2.0"}, 1},
		{"minor only", Newer{Minor: "1.2.0"}, 0},
		{"major only", Newer{Major: "2.0.0"}, 0},
	} {
		h := newFlowHarness(t)
		h.fake.On(ok(), "docker", h.base("pull")...)
		versionBox(t, h, fileOld, ImageStatus{Newer: tc.newer})
		rec, _ := h.up.o.Checker.record("immich")
		var st ImageStatus
		st.Service, st.Image, st.Available, st.Newer = "server", oldTag, true, tc.newer
		st.Target = tc.newer.Minor
		if st.Target == "" {
			st.Target = tc.newer.Patch
		}
		if tc.newer.Minor == "" && tc.newer.Patch == "" {
			st.Available, st.Target = false, ""
		}
		rec.Set("images", []ImageStatus{st})
		rec.Set("available", st.Available)
		_ = h.app.Save(rec)
		if err := h.up.o.Checker.SetPolicy("immich", PolicyPatch); err != nil {
			addAppRecord(t, h.app, "immich")
			_ = h.up.o.Checker.SetPolicy("immich", PolicyPatch)
		}
		s := NewScheduler(h.up.o.Checker, h.up, SchedulerOptions{Now: func() time.Time { return time.Date(2026, 10, 28, 3, 10, 0, 0, time.Local) }})
		s.applyPatches(bg())
		if n := countJobs(t, h.app); n != tc.jobs {
			t.Errorf("%s: jobs = %d, want %d", tc.name, n, tc.jobs)
		}
		if tc.jobs == 1 {
			waitIdle(t, h)
			// The move is to the patch tag, not the newest minor.
			if ms, err := h.up.planMoves("immich", LimitPatch); err != nil || len(ms) != 1 || ms[0].To != "1.0.2" {
				t.Errorf("%s: moves = %+v, %v", tc.name, ms, err)
			}
		}
	}
}
