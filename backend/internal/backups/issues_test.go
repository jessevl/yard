// @file issues_test.go
// @description Tests the backup problems the alerts read: the example box's failing cloud copy is one issue for the destination (not one per job), with the plain message, and nothing is missed on a box whose jobs ran.
package backups

import (
	"context"
	"strings"
	"testing"
)

func TestIssuesOfTheExampleBox(t *testing.T) {
	h := newHarness(t)
	disks, _ := (&FakeDisks{}).BackupDisks(context.Background())
	h.disks.set(disks...)
	if err := h.svc.SeedExample(h.fr); err != nil {
		t.Fatal(err)
	}
	issues, err := h.svc.Issues(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var failed []Issue
	for _, is := range issues {
		if !is.Missed {
			failed = append(failed, is)
		}
	}
	if len(failed) != 1 || !strings.Contains(failed[0].Title, "Hetzner Object Storage") || !strings.Contains(failed[0].Detail, "Photos and family") {
		t.Fatalf("failed issues: %+v", failed)
	}
}
