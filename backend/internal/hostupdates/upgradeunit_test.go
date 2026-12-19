// @file upgradeunit_test.go
// @description Tests the Docker upgrade unit: the package step runs as the pinned systemd-run argv, a resumed update waits for a unit that still runs instead of starting apt again, and a unit that never finishes fails the run.
package hostupdates

import (
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/types"

	"yard/internal/hostexec"
	"yard/internal/sysbus"
)

func runningUnit(active string) sysbus.UnitStatus {
	return sysbus.UnitStatus{Name: upgradeUnit, LoadState: "loaded", ActiveState: active, SubState: "running"}
}

// seedUpgradeRun stores a run that Yard's restart interrupted while the upgrade step was under way.
func (h *harness) seedUpgradeRun() {
	h.t.Helper()
	col, _ := h.app.FindCollectionByNameOrId(ColDocker)
	rec := core.NewRecord(col)
	rec.Set("status", "running")
	rec.Set("step", "unheld")
	rec.Set("apps", []string{"immich"})
	rec.Set("attempts", 1)
	rec.Set("startedAt", types.NowDateTime())
	if err := h.app.Save(rec); err != nil {
		h.t.Fatal(err)
	}
}

func TestUpgradeStepRunsOnlyThePinnedUnitArgv(t *testing.T) {
	h := newHarness(t, "immich")
	h.answerDocker()
	j, err := h.svc.StartDockerUpdate("user:ada")
	if err != nil {
		t.Fatal(err)
	}
	h.wait(j)
	var units [][]string
	for _, c := range h.exec.Calls() {
		// Only the list refresh at the end (`update` and the `-s` simulations) may run outside the unit; nothing installs.
		if c.Name == "apt-get" && len(c.Args) > 0 && c.Args[0] != "update" && c.Args[0] != "-s" {
			t.Errorf("apt-get ran outside the unit: %v", c.Args)
		}
		if c.Name == "systemd-run" {
			units = append(units, c.Args)
		}
	}
	want := [][]string{hostexec.UpgradeArgs(true), hostexec.UpgradeArgs(false, dockerPkgs...)}
	if !reflect.DeepEqual(units, want) {
		t.Fatalf("units = %v", units)
	}
	if !strings.Contains(strings.Join(units[1], " "), "--unit=yard-docker-upgrade --collect --wait --pipe --quiet --setenv=DEBIAN_FRONTEND=noninteractive -- /usr/bin/apt-get") {
		t.Errorf("argv = %v", units[1])
	}
}

func TestResumeWaitsForARunningUpgradeUnitBeforeAnyApt(t *testing.T) {
	h := newHarness(t, "immich")
	h.answerDocker()
	h.apps.apps["immich"].Running, h.apps.apps["immich"].Healthy = false, false
	h.seedUpgradeRun()
	// The upgrade started before Yard's container stopped is still running on the host.
	h.bus.SetUnit(runningUnit("active"))

	var mu sync.Mutex
	var seenWhileRunning []string
	go func() {
		time.Sleep(60 * time.Millisecond)
		mu.Lock()
		seenWhileRunning = h.lines()
		mu.Unlock()
		h.bus.SetUnit(sysbus.UnitStatus{Name: upgradeUnit, LoadState: "not-found", ActiveState: "inactive", SubState: "dead"})
	}()
	h.svc.Resume(t.Context())
	h.waitIdle()

	mu.Lock()
	defer mu.Unlock()
	for _, l := range seenWhileRunning {
		if strings.HasPrefix(l, "systemd-run") || strings.HasPrefix(l, "apt-get -y") {
			t.Fatalf("apt started while the unit ran: %v", seenWhileRunning)
		}
	}
	if r := runOf(h.lastDocker()); r.Status != "succeeded" {
		t.Fatalf("run = %+v", r)
	}
	// After the unit finished, the idempotent steps ran once each.
	if got := h.lines(); !reflect.DeepEqual(got, dockerUpdateCommands[1:]) {
		t.Fatalf("commands:\n%s", strings.Join(got, "\n"))
	}
}

func TestAnUpgradeUnitThatNeverFinishesFailsTheRun(t *testing.T) {
	h := newHarness(t, "immich")
	h.exec.On(hostexec.Answer{}, "apt-mark", "hold", "docker-ce", "docker-ce-cli", "containerd.io")
	h.exec.On(hostexec.Answer{}, "apt-get", "update")
	h.svc.o.UpgradeTimeout = 40 * time.Millisecond
	h.bus.SetUnit(runningUnit("activating"))
	h.apps.apps["immich"].Running, h.apps.apps["immich"].Healthy = false, false
	h.seedUpgradeRun()
	h.svc.Resume(t.Context())
	h.waitIdle()
	r := runOf(h.lastDocker())
	if r.Status != "failed" || !strings.Contains(r.Error, "still running") {
		t.Fatalf("run = %+v", r)
	}
	for _, l := range h.lines() {
		if strings.HasPrefix(l, "systemd-run") {
			t.Errorf("a second upgrade started next to the first: %s", l)
		}
	}
}

func TestUnitBusyStates(t *testing.T) {
	for state, want := range map[string]bool{"active": true, "activating": true, "deactivating": true, "reloading": true,
		"inactive": false, "failed": false, "": false} {
		if unitBusy(state) != want {
			t.Errorf("unitBusy(%q) = %v", state, !want)
		}
	}
}
