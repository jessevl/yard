// @file scheduler_test.go
// @description Tests the scheduler: the daily check, a one-off install, the nightly install once per day, and that a restart is automatic only when the setting is on and the time is in the install window.
package hostupdates

import (
	"context"
	"slices"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/jobs"
)

// schedHarness has a current 52yard and a fresh check, so a tick has nothing to do until a test changes that.
func schedHarness(t *testing.T, apps ...string) (*harness, *Scheduler) {
	t.Helper()
	h := newHarness(t, apps...)
	h.answerInstall()
	h.writeHost(ConfFile, UnattendedConf("debian", true))
	if err := h.svc.update(func(r *core.Record) { r.Set("checkedAt", dateTime(h.now)) }); err != nil {
		t.Fatal(err)
	}
	return h, NewScheduler(h.svc, SchedulerOptions{})
}

func (h *harness) installs() int {
	n := 0
	for _, l := range h.lines() {
		if l == "apt-get -y -o Dpkg::Options::=--force-confold dist-upgrade" {
			n++
		}
	}
	return n
}

func TestTickChecksOnceADay(t *testing.T) {
	h, sc := schedHarness(t)
	sc.Tick(t.Context())
	h.waitIdle()
	if len(h.exec.Calls()) != 0 {
		t.Fatalf("a fresh list was checked again: %v", h.lines())
	}
	h.now = h.now.Add(25 * time.Hour)
	sc.Tick(t.Context())
	h.waitIdle()
	if got := h.lines(); !slices.Contains(got, "apt-get update") || !slices.Contains(got, "apt-get -s dist-upgrade") {
		t.Errorf("stale list not refreshed: %v", got)
	}
	st, _ := h.svc.Status(t.Context())
	if st.CheckedAt == nil {
		t.Error("no check time stored")
	}
}

func TestTickStartsAOneOffInstallOnce(t *testing.T) {
	h, sc := schedHarness(t)
	later := h.now.Add(time.Hour)
	if err := h.svc.SetOneOff(&later); err != nil {
		t.Fatal(err)
	}
	sc.Tick(t.Context())
	h.waitIdle()
	if h.installs() != 0 {
		t.Fatal("installed before the scheduled time")
	}
	h.now = h.now.Add(2 * time.Hour)
	sc.Tick(t.Context())
	h.waitIdle()
	sc.Tick(t.Context())
	h.waitIdle()
	if h.installs() != 1 {
		t.Errorf("%d installs, want 1", h.installs())
	}
	if st, _ := h.svc.Settings(); st.Schedule.At != nil {
		t.Error("the one-off schedule stays after it ran")
	}
}

func TestTickRunsTheNightlyInstallOncePerDay(t *testing.T) {
	h, sc := schedHarness(t)
	if err := h.svc.SaveSettings(Settings{Unattended: true, Schedule: Schedule{Mode: "nightly", Time: "03:30"}}); err != nil {
		t.Fatal(err)
	}
	h.now = time.Date(2026, 11, 2, 3, 0, 0, 0, time.UTC)
	_ = h.svc.update(func(r *core.Record) { r.Set("checkedAt", dateTime(h.now)) })
	sc.Tick(t.Context())
	h.waitIdle()
	if h.installs() != 0 {
		t.Fatal("installed before 03:30")
	}
	h.now = time.Date(2026, 11, 2, 3, 40, 0, 0, time.UTC)
	sc.Tick(t.Context())
	h.waitIdle()
	sc.Tick(t.Context())
	h.waitIdle()
	if h.installs() != 1 {
		t.Fatalf("%d installs tonight, want 1", h.installs())
	}
	// The next evening it is not yet time; the night after, it runs again.
	h.now = time.Date(2026, 11, 2, 22, 0, 0, 0, time.UTC)
	sc.Tick(t.Context())
	h.waitIdle()
	h.now = time.Date(2026, 11, 3, 3, 31, 0, 0, time.UTC)
	sc.Tick(t.Context())
	h.waitIdle()
	if h.installs() != 2 {
		t.Errorf("%d installs after two nights, want 2", h.installs())
	}
	// Yard was off at 03:30 and starts at 11:00: too late to install under people's feet.
	h.now = time.Date(2026, 11, 4, 11, 0, 0, 0, time.UTC)
	sc.Tick(t.Context())
	h.waitIdle()
	if h.installs() != 2 {
		t.Errorf("a missed night caught up at 11:00 (%d installs)", h.installs())
	}
}

func TestTickRestartsOnlyWhenTurnedOnAndInTheWindow(t *testing.T) {
	h, sc := schedHarness(t, "immich")
	h.runApps("immich")
	h.writeHost("/run/reboot-required", "")
	h.answerApt("")
	// The stored state says a restart is needed (a check normally records it).
	_ = h.svc.update(func(r *core.Record) { r.Set("restartRequired", true) })
	h.now = time.Date(2026, 11, 2, 4, 0, 0, 0, time.UTC)

	sc.Tick(t.Context())
	h.waitIdle()
	if h.bus.Power() != "" {
		t.Fatal("restarted although the setting is off")
	}

	if err := h.svc.SaveSettings(Settings{AutoRestart: true, Unattended: true, Schedule: Schedule{Mode: "off", Time: "03:30"}}); err != nil {
		t.Fatal(err)
	}
	_ = h.svc.update(func(r *core.Record) { r.Set("checkedAt", dateTime(h.now)) })
	h.now = time.Date(2026, 11, 2, 14, 0, 0, 0, time.UTC)
	_ = h.svc.update(func(r *core.Record) { r.Set("checkedAt", dateTime(h.now)) })
	sc.Tick(t.Context())
	h.waitIdle()
	if h.bus.Power() != "" {
		t.Fatal("restarted in the middle of the afternoon")
	}

	h.now = time.Date(2026, 11, 2, 4, 0, 0, 0, time.UTC)
	_ = h.svc.update(func(r *core.Record) { r.Set("checkedAt", dateTime(h.now)) })
	sc.Tick(t.Context())
	h.waitIdle()
	if h.bus.Power() != "reboot" {
		t.Errorf("power = %q, want a restart in the window", h.bus.Power())
	}
	if want := []string{"stop immich-web"}; !slices.Equal(h.eng.log(), want) {
		t.Errorf("engine = %v", h.eng.log())
	}
}

func TestTickAppliesTheUnattendedSettingAndSkipsWhileBusy(t *testing.T) {
	h := newHarness(t)
	h.answerApt("")
	sc := NewScheduler(h.svc, SchedulerOptions{})
	_ = h.svc.update(func(r *core.Record) { r.Set("checkedAt", dateTime(h.now)) })
	sc.Tick(t.Context())
	h.waitIdle()
	if conf, ok := h.readHost(ConfFile); !ok || conf != UnattendedConf("debian", true) {
		t.Fatalf("52yard = %q, %v", conf, ok)
	}
	if h.svc.NeedsUnattendedWork() {
		t.Error("work remains after applying")
	}
	// A busy lane means the tick does nothing.
	block := make(chan struct{})
	if _, err := h.svc.start("t", "host.test", func(_ context.Context, _ *jobs.Job) error { <-block; return nil }); err != nil {
		t.Fatal(err)
	}
	h.now = h.now.Add(48 * time.Hour)
	n := len(h.exec.Calls())
	sc.Tick(t.Context())
	if len(h.exec.Calls()) != n {
		t.Error("the scheduler started work while a job held the lane")
	}
	close(block)
	h.waitIdle()
}
