// @file health_test.go
// @description Tests that Resume waits for the containers it starts to be healthy, and that the alert "Apps did not come back after the restart" opens for ones that are not, names them, and closes when they are healthy again.
package power

import (
	"context"
	"strings"
	"testing"
	"time"

	"yard/internal/alerts"
)

func (h *harness) setStatus(id, status string) {
	h.docker.mu.Lock()
	defer h.docker.mu.Unlock()
	if h.docker.status == nil {
		h.docker.status = map[string]string{}
	}
	h.docker.status[id] = status
}

func (h *harness) restartAndResume(t *testing.T) {
	t.Helper()
	h.svc.opts.HealthTimeout, h.svc.opts.HealthPoll = 60*time.Millisecond, 5*time.Millisecond
	if err := h.svc.RestartCleanly(context.Background(), "system", "test"); err != nil {
		t.Fatal(err)
	}
	h.svc.Resume(context.Background())
}

func TestAllContainersHealthyRaisesNoAlert(t *testing.T) {
	h := newHarness(t, nil)
	h.setStatus("immich-app", "Up 2 seconds (healthy)")
	h.restartAndResume(t)
	if is, err := h.svc.UpdateIssues(); err != nil || len(is) != 0 {
		t.Fatalf("issues = %+v, %v", is, err)
	}
}

func TestContainerStillStartingBecomesHealthyInTime(t *testing.T) {
	h := newHarness(t, nil)
	h.setStatus("immich-db", "Up 1 second (health: starting)")
	go func() {
		time.Sleep(25 * time.Millisecond)
		h.setStatus("immich-db", "Up 2 seconds (healthy)")
	}()
	h.restartAndResume(t)
	if is, _ := h.svc.UpdateIssues(); len(is) != 0 {
		t.Fatalf("issues = %+v", is)
	}
}

func TestUnhealthyContainerRaisesTheAlertUntilItRecovers(t *testing.T) {
	h := newHarness(t, nil)
	h.setStatus("paperless-web", "Up 2 minutes (unhealthy)")
	h.restartAndResume(t)

	is, err := h.svc.UpdateIssues()
	if err != nil || len(is) != 1 {
		t.Fatalf("issues = %+v, %v", is, err)
	}
	if i := is[0]; i.Key != "host-restart:apps" || i.Level != alerts.LevelFailed || i.Link != "/apps" || !i.Immediate ||
		i.Detail != "paperless-web" || !strings.Contains(i.Title, "did not come back") {
		t.Fatalf("issue = %+v", i)
	}
	events, _ := h.srv.App.FindAllRecords("events")
	var watch bool
	for _, e := range events {
		watch = watch || strings.Contains(e.GetString("detail"), "did not come back healthy")
	}
	if !watch {
		t.Error("no activity entry for the container that did not come back")
	}

	// It is still down on the next look, then recovers: the alert resolves by itself.
	if is, _ := h.svc.UpdateIssues(); len(is) != 1 {
		t.Fatalf("issues = %+v", is)
	}
	h.setStatus("paperless-web", "Up 3 minutes (healthy)")
	if is, _ := h.svc.UpdateIssues(); len(is) != 0 {
		t.Fatalf("issues after recovery = %+v", is)
	}
}

func TestANewRestartClearsTheOldFinding(t *testing.T) {
	h := newHarness(t, nil)
	h.setStatus("standalone", "Exited")
	h.docker.mu.Lock()
	for i := range h.docker.list {
		if h.docker.list[i].ID == "standalone" {
			h.docker.list[i].State = "exited"
		}
	}
	h.docker.mu.Unlock()
	h.svc.opts.HealthTimeout, h.svc.opts.HealthPoll = 20*time.Millisecond, 5*time.Millisecond
	_, _ = h.svc.update(func(st *state) { st.NotBack = []NotBack{{ID: "standalone", Name: "standalone"}} })
	if is, _ := h.svc.UpdateIssues(); len(is) != 1 {
		t.Fatalf("issues = %+v", is)
	}
	if _, err := h.svc.stopApps(context.Background(), "restart", "again", func(string, ...any) {}); err != nil {
		t.Fatal(err)
	}
	if st, _ := h.svc.read(); len(st.NotBack) != 0 {
		t.Errorf("notBack = %+v", st.NotBack)
	}
}
