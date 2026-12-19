// @file restored_test.go
// @description Tests for the host step after a settings restore: it does nothing without a restore, passes the backup's shadow to people, tries every part even when one fails, audits the outcome and removes the staged files.
package server

import (
	"context"
	"errors"
	"testing"

	"yard/internal/accounts"
	"yard/internal/disks"
	"yard/internal/testutil"
)

type fakeRestored struct {
	pending    bool
	files      map[string][]byte
	finished   bool
	shadow     []byte
	order      []string
	failPeople error
}

func (f *fakeRestored) RestoredHostPending() bool { return f.pending }
func (f *fakeRestored) RestoredHostFile(p string) ([]byte, error) {
	if b, ok := f.files[p]; ok {
		return b, nil
	}
	return nil, errors.New("not there")
}
func (f *fakeRestored) FinishRestoredHost() error { f.finished = true; return nil }
func (f *fakeRestored) RestorePeople(_ context.Context, _ string, shadow []byte) ([]accounts.RestoredPerson, error) {
	f.shadow = shadow
	f.order = append(f.order, "people")
	return []accounts.RestoredPerson{{LinuxName: "ann", Outcome: accounts.RestoredCreated}}, f.failPeople
}
func (f *fakeRestored) RestoreRecords(context.Context, string) (disks.RestoredDisks, error) {
	f.order = append(f.order, "disks")
	return disks.RestoredDisks{Waiting: []string{"old"}}, nil
}
func (f *fakeRestored) Reconcile(context.Context, string) error {
	f.order = append(f.order, "shares")
	return nil
}

func TestRestoredHostStepRunsOnceAfterARestoreAndAuditsIt(t *testing.T) {
	app := testutil.NewApp(t)
	f := &fakeRestored{files: map[string][]byte{"/etc/shadow": []byte("ann:$6$x$y:1:::\n")}}
	step := restoredHost{App: app, Source: f, People: f, Disks: f, Shares: f}

	if err := step.run(context.Background()); err != nil || len(f.order) != 0 || f.finished {
		t.Fatalf("without a restore nothing may happen: %v %v %v", err, f.order, f.finished)
	}
	f.pending = true
	f.failPeople = errors.New("useradd failed")
	if err := step.run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := f.order; len(got) != 3 || got[0] != "people" || got[1] != "disks" || got[2] != "shares" {
		t.Errorf("every part must run, in this order, even after a failure: %v", got)
	}
	if string(f.shadow) != "ann:$6$x$y:1:::\n" || !f.finished {
		t.Errorf("shadow %q finished %v", f.shadow, f.finished)
	}
	recs, err := app.FindRecordsByFilter("audit", "action = 'settings.restore'", "", 5, 0)
	if err != nil || len(recs) != 1 {
		t.Fatalf("audit: %v %d", err, len(recs))
	}
}
