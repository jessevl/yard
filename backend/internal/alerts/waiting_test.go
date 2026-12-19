// @file waiting_test.go
// @description Tests the waiting-app alert: it opens at once at Watch level with a plain sentence and a link to the app, replaces "keeps restarting" for the same app, resolves when the app is not waiting, and a failed read never resolves it.
package alerts

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type waitingSource struct {
	apps []WaitingApp
	err  error
}

func (w *waitingSource) WaitingApps(context.Context) ([]WaitingApp, error) { return w.apps, w.err }

func TestWaitingAppAlert(t *testing.T) {
	h := newHarness(t, harnessOpts{})
	src := &waitingSource{apps: []WaitingApp{{Slug: "immich", Name: "Immich", Disks: []string{"data1"}}}}
	h.eng.opts.Waiting = src
	h.eval(t)
	a, ok := h.open(t, "waiting:immich")
	if !ok {
		t.Fatal("no alert for the waiting app")
	}
	if a.Level != LevelWatch || a.Rule != RuleWaiting || a.Link != "/apps/immich" || a.Title != "Immich is waiting for disk data1" {
		t.Errorf("alert: %+v", a)
	}
	if !strings.Contains(a.Detail, "start again by itself") {
		t.Errorf("detail: %q", a.Detail)
	}
	// A failed read resolves nothing.
	src.err = errors.New("docker did not answer")
	src.apps = nil
	h.eval(t)
	if _, ok := h.open(t, "waiting:immich"); !ok {
		t.Fatal("resolved by a failed read")
	}
	src.err = nil
	h.eval(t)
	if _, ok := h.open(t, "waiting:immich"); ok {
		t.Fatal("still open after the app stopped waiting")
	}
}

func TestWaitingAppsNamesSeveralDisks(t *testing.T) {
	c := waitingCandidates([]WaitingApp{{Slug: "x", Name: "X", Disks: []string{"a", "b"}}})
	if len(c) != 1 || c[0].title != "X is waiting for disk a and b" {
		t.Errorf("%+v", c)
	}
}

func TestWaitingAppReplacesRestartingAlert(t *testing.T) {
	h := newHarness(t, harnessOpts{})
	h.eng.opts.Waiting = &waitingSource{apps: []WaitingApp{{Slug: "paperless", Name: "Paperless", Disks: []string{"data1"}}}}
	h.box.set("paperless-webserver-1", "restarting")
	h.eval(t)
	h.clock.Add(10 * time.Minute)
	h.eval(t)
	if _, ok := h.open(t, "waiting:paperless"); !ok {
		t.Fatal("no waiting alert")
	}
	if _, ok := h.open(t, "container:paperless-webserver-1"); ok {
		t.Fatal("a waiting app also got a keeps-restarting alert")
	}
}

func TestWaitingAppAlertCanBeSwitchedOff(t *testing.T) {
	h := newHarness(t, harnessOpts{})
	h.eng.opts.Waiting = &waitingSource{apps: []WaitingApp{{Slug: "immich", Name: "Immich", Disks: []string{"data1"}}}}
	r, err := loadRules(h.app)
	if err != nil || !r[RuleWaiting].Enabled {
		t.Fatalf("rule row: %+v %v", r[RuleWaiting], err)
	}
	h.eval(t)
	if _, ok := h.open(t, "waiting:immich"); !ok {
		t.Fatal("no alert while the rule is on")
	}
	off := r[RuleWaiting]
	off.Enabled = false
	if err := saveRule(h.app, off); err != nil {
		t.Fatal(err)
	}
	h.eval(t)
	if _, ok := h.open(t, "waiting:immich"); ok {
		t.Fatal("alert still open with the rule off")
	}
	rules, err := h.eng.rules()
	if err != nil || rules[5].Key != RuleWaiting || rules[5].Name != "An app waits for a disk" {
		t.Errorf("settings list: %+v %v", rules, err)
	}
}

type backupSource struct {
	issues []BackupIssue
	err    error
}

func (b *backupSource) BackupIssues(context.Context) ([]BackupIssue, error) { return b.issues, b.err }

func TestBackupAlerts(t *testing.T) {
	h := newHarness(t, harnessOpts{})
	slot := h.clock.Now().Add(-2 * time.Hour)
	src := &backupSource{issues: []BackupIssue{
		{Key: "backup-failed:j:d", Title: "The backup \"Photos\" to Hetzner failed", Detail: "No access."},
		{Key: "backup-missed:j:d", Title: "The backup \"Photos\" did not run", Missed: true, Slot: slot},
	}}
	h.eng.opts.Backups = src
	h.eval(t)
	a, ok := h.open(t, "backup-failed:j:d")
	if !ok || a.Level != LevelFailed || a.Rule != RuleBackupFailed || a.Link != "/backups" {
		t.Fatalf("failed backup: %+v", a)
	}
	if _, ok := h.open(t, "backup-missed:j:d"); ok {
		t.Fatal("missed alert opened inside the grace period")
	}
	h.clock.Add(5 * time.Hour)
	h.eval(t)
	if a, ok := h.open(t, "backup-missed:j:d"); !ok || a.Level != LevelWatch || a.Rule != RuleBackupMissed {
		t.Fatalf("missed backup: %+v", a)
	}
	src.err = errors.New("unreadable")
	src.issues = nil
	h.eval(t)
	if _, ok := h.open(t, "backup-failed:j:d"); !ok {
		t.Fatal("resolved by a failed read")
	}
	src.err = nil
	h.eval(t)
	if _, ok := h.open(t, "backup-failed:j:d"); ok {
		t.Fatal("still open after the backup ran")
	}
}
