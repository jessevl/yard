// @file setup_test.go
// @description Tests for the avahi-daemon install: exact argv, the unit start, the visible state, the retry pause, the no-op when avahi already runs, and EnsureReady starting it with no names.
package mdns

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/tests"

	"yard/internal/hostexec"
	"yard/internal/jobs"
	"yard/internal/sysbus"
	"yard/internal/testutil"
)

type setupHarness struct {
	exec  *hostexec.Fake
	bus   *sysbus.Fake
	jobs  *jobs.Runner
	p     *Publisher
	ready chan struct{}
	now   time.Time
}

func newSetupHarness(t *testing.T, avahi string) *setupHarness {
	t.Helper()
	h := &setupHarness{exec: hostexec.NewFake(hostexec.Options{}), bus: sysbus.NewFake(sysbus.Options{}), ready: make(chan struct{}, 4), now: time.Now()}
	switch avahi {
	case "missing":
		h.bus.SetUnit(sysbus.UnitStatus{Name: Unit, LoadState: "not-found", ActiveState: "inactive", SubState: "dead"})
	case "stopped":
		h.bus.SetUnit(sysbus.UnitStatus{Name: Unit, LoadState: "loaded", ActiveState: "inactive", SubState: "dead", UnitFileState: "enabled"})
	}
	// The apt install creates the unit, as the package does on a real host.
	h.exec.Handle(func(c hostexec.Cmd) (hostexec.Answer, bool) {
		if c.Name == "apt-get" && len(c.Args) > 0 && c.Args[0] == "install" {
			h.bus.SetUnit(sysbus.UnitStatus{Name: Unit, LoadState: "loaded", ActiveState: "inactive", SubState: "dead", UnitFileState: "enabled"})
		}
		return hostexec.Answer{}, true
	})
	srv := testutil.NewServer(t, func(app *tests.TestApp) {
		r, err := jobs.New(app, jobs.Options{DataRoot: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		r.ShutdownOnCleanup(t)
		h.jobs = r
	})
	_ = srv
	h.p = New(h.bus, lan("192.168.1.5")).WithSetup(SetupOptions{
		Exec: h.exec, Jobs: h.jobs, OnReady: func() { h.ready <- struct{}{} }, Now: func() time.Time { return h.now },
	})
	return h
}

func (h *setupHarness) waitJob(t *testing.T) {
	t.Helper()
	_, _, id := h.p.SetupState()
	select {
	case <-h.jobs.Done(id):
	case <-time.After(10 * time.Second):
		t.Fatal("setup job did not finish")
	}
}

func TestPublishInstallsAndStartsAvahiFirst(t *testing.T) {
	h := newSetupHarness(t, "missing")
	ctx := context.Background()
	if err := h.p.Publish(ctx, "user:a", []string{"photos.local"}); err != nil {
		t.Fatal(err)
	}
	if st, _, _ := h.p.SetupState(); st != StateSettingUp {
		t.Fatalf("state = %q", st)
	}
	h.waitJob(t)
	select {
	case <-h.ready:
	case <-time.After(5 * time.Second):
		t.Fatal("OnReady not called")
	}
	env := []string{"DEBIAN_FRONTEND=noninteractive"}
	var got [][]string
	for _, c := range h.exec.Calls() {
		if c.Name != "apt-get" || !reflect.DeepEqual(c.Env, env) {
			t.Errorf("unexpected command %v env %v", c.Line(), c.Env)
		}
		got = append(got, c.Args)
	}
	want := [][]string{{"update"}, {"install", "-y", "--no-install-recommends", "avahi-daemon"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("argv = %v, want %v", got, want)
	}
	enabled := false
	for _, c := range h.bus.Calls() {
		if c.Method == "EnableUnit" && len(c.Args) > 0 && c.Args[len(c.Args)-1] == Unit {
			enabled = true
		}
	}
	if !enabled {
		t.Errorf("avahi-daemon was not enabled: %v", h.bus.Calls())
	}
	started := false
	for _, c := range h.bus.Calls() {
		if c.Method == "StartUnit" && len(c.Args) > 0 && c.Args[len(c.Args)-1] == Unit {
			started = true
		}
		if c.Method == "PublishNames" {
			t.Error("published before avahi was up")
		}
	}
	if !started {
		t.Errorf("avahi-daemon was not started: %v", h.bus.Calls())
	}
	if st, _, _ := h.p.SetupState(); st != StateReady {
		t.Errorf("state = %q", st)
	}
	// Now that it runs, the next Publish goes through.
	if err := h.p.Publish(ctx, "system", []string{"photos.local"}); err != nil || publishCalls(h.bus) != 1 {
		t.Errorf("publish: %v, calls %d", err, publishCalls(h.bus))
	}
}

func TestPublishStartsAStoppedAvahiWithoutApt(t *testing.T) {
	h := newSetupHarness(t, "stopped")
	if err := h.p.Publish(context.Background(), "system", []string{"a.local"}); err != nil {
		t.Fatal(err)
	}
	h.waitJob(t)
	if n := len(h.exec.Calls()); n != 0 {
		t.Errorf("apt ran %d times for an installed package", n)
	}
	if st, _, _ := h.p.SetupState(); st != StateReady {
		t.Errorf("state = %q", st)
	}
}

func TestFailedSetupIsReportedAndRetriedLater(t *testing.T) {
	h := newSetupHarness(t, "missing")
	h.exec.Handle(func(c hostexec.Cmd) (hostexec.Answer, bool) {
		return hostexec.Answer{Stderr: "E: Unable to locate package avahi-daemon", ExitCode: 100}, true
	})
	ctx := context.Background()
	if err := h.p.Publish(ctx, "system", []string{"a.local"}); err != nil {
		t.Fatal(err)
	}
	h.waitJob(t)
	st, msg, _ := h.p.SetupState()
	if st != StateFailed || !strings.Contains(msg, "avahi-daemon") {
		t.Fatalf("state %q %q", st, msg)
	}
	calls := len(h.exec.Calls())
	if err := h.p.Publish(ctx, "system", []string{"a.local"}); err == nil || !strings.Contains(err.Error(), "set up .local names") {
		t.Errorf("failure not returned: %v", err)
	}
	if len(h.exec.Calls()) != calls {
		t.Error("retried before the pause was over")
	}
	h.now = h.now.Add(retryAfter + time.Second)
	if err := h.p.Publish(ctx, "system", []string{"a.local"}); err != nil {
		t.Fatal(err)
	}
	h.waitJob(t)
	if len(h.exec.Calls()) == calls {
		t.Error("did not retry after the pause")
	}
}

func TestRunningAvahiNeedsNoSetupAndNoNamesNeedsNone(t *testing.T) {
	h := newSetupHarness(t, "running")
	if err := h.p.Publish(context.Background(), "system", []string{"a.local"}); err != nil {
		t.Fatal(err)
	}
	if len(h.exec.Calls()) != 0 || publishCalls(h.bus) != 1 {
		t.Errorf("calls %v, publishes %d", h.exec.Calls(), publishCalls(h.bus))
	}
	m := newSetupHarness(t, "missing")
	if err := m.p.Publish(context.Background(), "system", nil); err != nil {
		t.Fatal(err)
	}
	if st, _, _ := m.p.SetupState(); st != "" || len(m.exec.Calls()) != 0 {
		t.Errorf("setup started without names: %q", st)
	}
	// Check does not fail while avahi is absent: the route is saved and the setup starts when it is published.
	if by, err := m.p.Check(context.Background(), "a.local"); err != nil || by != "" {
		t.Errorf("check: %q %v", by, err)
	}
}

// "Set up local name" on a box with no apps: no names to publish, but avahi must still be installed and started, because
// it answers the box's own <host>.local.
func TestEnsureReadyInstallsAvahiWithoutNames(t *testing.T) {
	h := newSetupHarness(t, "missing")
	if err := h.p.EnsureReady(context.Background(), "user:admin"); err != nil {
		t.Fatal(err)
	}
	if st, _, _ := h.p.SetupState(); st != StateSettingUp {
		t.Fatalf("state = %q, want settingUp", st)
	}
	h.waitJob(t)
	if st, _, _ := h.p.SetupState(); st != StateReady {
		t.Errorf("state = %q, want ready", st)
	}
	if !installed(h.exec) {
		t.Errorf("apt did not install avahi-daemon: %v", h.exec.Calls())
	}
	// Running already: ready at once, nothing installed.
	r := newSetupHarness(t, "running")
	if err := r.p.EnsureReady(context.Background(), "user:admin"); err != nil {
		t.Fatal(err)
	}
	if st, _, _ := r.p.SetupState(); st != StateReady || len(r.exec.Calls()) != 0 {
		t.Errorf("running avahi: state %q, calls %v", st, r.exec.Calls())
	}
}

func installed(f *hostexec.Fake) bool {
	for _, c := range f.Calls() {
		if c.Name == "apt-get" && len(c.Args) > 0 && c.Args[0] == "install" && strings.Contains(strings.Join(c.Args, " "), "avahi-daemon") {
			return true
		}
	}
	return false
}

func TestPublishNothingNeverSetsAvahiUp(t *testing.T) {
	for _, state := range []string{"missing", "stopped"} {
		h := newSetupHarness(t, state)
		ctx := context.Background()
		// Local names are off: the empty list withdraws names and must not install, enable or start avahi.
		if err := h.p.Publish(ctx, "system", nil); err != nil {
			t.Fatalf("%s: %v", state, err)
		}
		// Once more, the same-set path asks avahi whether the names are live.
		if err := h.p.Publish(ctx, "system", []string{}); err != nil {
			t.Fatalf("%s again: %v", state, err)
		}
		if st, _, job := h.p.SetupState(); st != "" || job != "" {
			t.Errorf("%s: setup state %q job %q", state, st, job)
		}
		if n := len(h.exec.Calls()); n != 0 {
			t.Errorf("%s: %d host commands ran", state, n)
		}
		for _, c := range h.bus.Calls() {
			if c.Method == "EnableUnit" || c.Method == "StartUnit" {
				t.Errorf("%s: %s was called", state, c.Method)
			}
		}
	}
}
