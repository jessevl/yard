// @file updates_test.go
// @description Tests the host_updates rule: a finding opens after the rule's duration (or at once when immediate), resolves when it clears, and a failed read never resolves it.
package alerts

import (
	"errors"
	"strings"
	"testing"
	"time"

	"yard/internal/docker"
)

type updatesSource struct {
	issues []UpdateIssue
	err    error
}

func (u *updatesSource) UpdateIssues() ([]UpdateIssue, error) { return u.issues, u.err }

func TestHostUpdatesRule(t *testing.T) {
	h := newHarness(t, harnessOpts{})
	src := &updatesSource{issues: []UpdateIssue{
		{Key: "host-updates:security", Level: LevelWatch, Title: "3 security updates waiting", Link: "/host"},
		{Key: "docker-update:apps", Level: LevelFailed, Title: "Apps did not come back", Detail: "paperless", Link: "/apps", Immediate: true},
	}}
	h.eng.opts.Updates = src
	h.eval(t)
	// The seeded rule waits a day for a waiting update; an app that did not come back opens at once.
	if _, ok := h.open(t, "host-updates:security"); ok {
		t.Fatal("security updates alerted at once; they install by themselves within a day")
	}
	a, ok := h.open(t, "docker-update:apps")
	if !ok || a.Level != LevelFailed || a.Rule != RuleUpdates || a.Link != "/apps" {
		t.Fatalf("immediate finding: %+v", a)
	}
	h.clock.Add(25 * time.Hour)
	h.eval(t)
	if a, ok := h.open(t, "host-updates:security"); !ok || a.Link != "/host" {
		t.Fatalf("not opened after the duration: %+v", a)
	}
	// A failed read resolves nothing.
	src.err = errors.New("state unreadable")
	src.issues = nil
	h.eval(t)
	if _, ok := h.open(t, "docker-update:apps"); !ok {
		t.Fatal("resolved by a failed read")
	}
	src.err = nil
	h.eval(t)
	if _, ok := h.open(t, "docker-update:apps"); ok {
		t.Fatal("still open after the finding cleared")
	}
	if _, ok := h.open(t, "host-updates:security"); ok {
		t.Fatal("still open after the updates were installed")
	}
}

func TestOldDockerEngineAlert(t *testing.T) {
	h := newHarness(t, harnessOpts{})
	h.eval(t)
	if _, ok := h.open(t, "docker:version"); ok {
		t.Fatal("a current engine alerted")
	}
	h.box.mu.Lock()
	h.box.version = &docker.Version{Version: "24.0.7", APIVersion: "1.43"}
	h.box.mu.Unlock()
	h.eval(t)
	a, ok := h.open(t, "docker:version")
	if !ok || a.Level != LevelFailed || a.Rule != RuleUpdates || a.Link != "/host" || !strings.Contains(a.Detail, "Docker 25 or newer") {
		t.Fatalf("old engine: %+v", a)
	}
	h.box.mu.Lock()
	h.box.version = &docker.Version{Version: "28.4.0", APIVersion: "1.51"}
	h.box.mu.Unlock()
	h.eval(t)
	if _, ok := h.open(t, "docker:version"); ok {
		t.Fatal("still open after the engine was updated")
	}
}
