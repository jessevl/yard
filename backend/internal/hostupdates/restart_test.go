// @file restart_test.go
// @description Tests restarting the server: the typed confirmation, the restart going through power's single clean-restart path, one resume after the boot, the warning wait and its cancel, and a reboot that is refused.
package hostupdates

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"yard/internal/jobs"
	"yard/internal/power"
	"yard/internal/sysbus"
)

// waitIdle blocks until no host job is queued or running.
func (h *harness) waitIdle() {
	h.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for h.svc.busy() {
		if time.Now().After(deadline) {
			h.t.Fatal("a host job did not finish")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestRestartNeedsTheTypedWord(t *testing.T) {
	h := newHarness(t, "immich", "paperless")
	h.runApps("immich", "paperless")
	for _, body := range []string{``, `{}`, `{"confirm":"yes"}`, `{"confirm":""}`} {
		if rec := h.call("POST", "/api/yard/host/updates/restart", h.admin, body); rec.Code != http.StatusBadRequest {
			t.Errorf("body %q = %d", body, rec.Code)
		}
	}
	if h.bus.Power() != "" || len(h.eng.log()) != 0 {
		t.Error("a refused restart touched the host")
	}
	if rec := h.call("POST", "/api/yard/host/updates/restart", "", `{"confirm":"restart"}`); rec.Code != http.StatusUnauthorized && rec.Code != http.StatusForbidden {
		t.Errorf("without a session = %d", rec.Code)
	}
}

// The restart is power's: containers stopped and reboot requested through it, and the apps come back through power's
// Resume alone. Host updates' own Resume must not start them a second time.
func TestRestartGoesThroughPowerAndOnlyPowerResumes(t *testing.T) {
	h := newHarness(t, "immich", "paperless")
	h.runApps("immich", "paperless")
	rec := h.call("POST", "/api/yard/host/updates/restart", h.admin, `{"confirm":"Restart"}`)
	h.ok(http.StatusAccepted, rec)
	h.waitIdle()

	if want := []string{"stop immich-web", "stop paperless-web"}; !reflect.DeepEqual(h.eng.log(), want) {
		t.Fatalf("engine = %v, want %v", h.eng.log(), want)
	}
	if h.bus.Power() != "reboot" {
		t.Fatalf("power = %q, want reboot", h.bus.Power())
	}
	// The job's log shows the stop order.
	restarts, _ := h.app.FindRecordsByFilter(jobs.Collection, "kind = {:k}", "", 1, 0, map[string]any{"k": KindRestart})
	if len(restarts) != 1 {
		t.Fatalf("%d restart jobs", len(restarts))
	}
	if log := h.logOf(restarts[0].Id); !strings.Contains(log, "Stopping immich-web") || !strings.Contains(log, "Stopping paperless-web") || !strings.Contains(log, "asking the host to restart") {
		t.Errorf("restart job log:\n%s", log)
	}
	audits, _ := h.app.FindRecordsByFilter("audit", "action = 'host.updates.restart'", "", 5, 0)
	if len(audits) != 1 {
		t.Errorf("%d audit records", len(audits))
	}
	if audits, _ := h.app.FindRecordsByFilter("audit", "action = 'host.power'", "", 5, 0); len(audits) != 1 {
		t.Errorf("%d power audit records", len(audits))
	}

	// After the boot Yard starts: host updates resumes nothing about restarts.
	h.svc.Resume(t.Context())
	h.waitIdle()
	if got := h.eng.log(); len(got) != 2 {
		t.Fatalf("host updates' Resume touched the apps: %v", got)
	}
	h.power.Resume(t.Context())
	want := []string{"stop immich-web", "stop paperless-web", "start paperless-web", "start immich-web"}
	if got := h.eng.log(); !reflect.DeepEqual(got, want) {
		t.Fatalf("engine = %v, want %v", got, want)
	}
	// A second Resume of either does nothing: the list is spent.
	h.power.Resume(t.Context())
	h.svc.Resume(t.Context())
	if len(h.eng.log()) != 4 {
		t.Errorf("apps were started again: %v", h.eng.log())
	}
}

func TestRestartWithAWarningWaitsAndSaysSo(t *testing.T) {
	h := newHarness(t, "immich")
	h.runApps("immich")
	start := time.Now()
	j, err := h.svc.StartRestart("user:ada", true)
	if err != nil {
		t.Fatal(err)
	}
	h.wait(j)
	if time.Since(start) < h.svc.o.WarnDelay {
		t.Error("the restart did not wait for the warning delay")
	}
	feed, _ := h.app.FindRecordsByFilter("events", "kind = 'host.restart.warning'", "", 5, 0)
	if len(feed) != 1 || !strings.Contains(feed[0].GetString("title"), "restarts in") {
		t.Errorf("activity = %v", feed)
	}
	if h.bus.Power() != "reboot" {
		t.Errorf("power = %q", h.bus.Power())
	}
}

func TestCancelDuringTheWarningCancelsTheRestart(t *testing.T) {
	h := newHarness(t, "immich")
	h.runApps("immich")
	h.svc.o.WarnDelay = time.Minute
	j, err := h.svc.StartRestart("user:ada", true)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)
	if err := h.jobs.Cancel(j.ID); err != nil {
		t.Fatal(err)
	}
	h.wait(j)
	if h.bus.Power() != "" || len(h.eng.log()) != 0 {
		t.Errorf("a cancelled restart touched the host: %q %v", h.bus.Power(), h.eng.log())
	}
	if feed, _ := h.app.FindRecordsByFilter("events", "kind = 'host.restart.cancelled'", "", 5, 0); len(feed) != 1 {
		t.Errorf("activity = %v", feed)
	}
}

// refusingBus is a bus whose logind says no.
type refusingBus struct{ sysbus.Bus }

func (refusingBus) Reboot(context.Context, string, string) error { return errors.New("polkit said no") }

func TestRefusedRebootStartsTheAppsAgain(t *testing.T) {
	h := newHarness(t, "immich", "paperless")
	h.runApps("immich", "paperless")
	h.svc.SetRestarter(power.New(h.app, power.Options{Docker: h.eng, Bus: refusingBus{h.bus}, Confirm: h.tokens, Jobs: h.jobs}))
	j, _ := h.svc.StartRestart("user:ada", false)
	rec := h.wait(j)
	if rec.GetString("status") != "failed" || h.bus.Power() != "" {
		t.Fatalf("job %s, power %q", rec.GetString("status"), h.bus.Power())
	}
	want := []string{"stop immich-web", "stop paperless-web", "start paperless-web", "start immich-web"}
	if got := h.eng.log(); !reflect.DeepEqual(got, want) {
		t.Errorf("engine = %v", got)
	}
}

func TestRestartWithoutARestarterIsRefused(t *testing.T) {
	h := newHarness(t, "immich")
	h.svc.SetRestarter(nil)
	if _, err := h.svc.StartRestart("user:ada", false); err == nil {
		t.Error("a restart started without a restarter")
	}
}
