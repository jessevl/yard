// @file example_test.go
// @description Tests that the example backup state for `make dev` is complete and idempotent: destinations incl. "Hetzner Object Storage", jobs with history and one failing cloud copy, restore points to browse.
package backups

import (
	"context"
	"testing"
)

func TestSeedExampleBuildsTheBoardsState(t *testing.T) {
	h := newHarness(t)
	disks, _ := (&FakeDisks{}).BackupDisks(context.Background())
	h.disks.set(disks...)
	for i := 0; i < 2; i++ { // twice: the second start must change nothing
		if err := h.svc.SeedExample(h.fr); err != nil {
			t.Fatal(err)
		}
	}
	ds, _ := h.svc.ListDestinations(context.Background())
	kinds := map[string]string{}
	for _, d := range ds {
		kinds[d.Name] = d.Kind
	}
	if len(ds) != 3 || kinds["Hetzner Object Storage"] != KindS3 || kinds["Azure Blob Storage"] != KindAzure || kinds["backup-usb"] != KindUSB {
		t.Fatalf("destinations %+v", ds)
	}
	js, _ := h.svc.ListJobs()
	if len(js) != 3 || !js[0].System {
		t.Fatalf("jobs %+v", js)
	}
	failing := 0
	for _, j := range js {
		if j.Status.Status == "failed" {
			failing++
		}
		if j.System && len(j.Destinations) != 2 {
			t.Errorf("settings job destinations: %v", j.Destinations)
		}
	}
	if failing == 0 {
		t.Error("the example needs one failing backup")
	}
	for _, d := range ds {
		pts, err := h.svc.RestorePoints(context.Background(), "t", d.ID, "")
		if err != nil || len(pts) == 0 {
			t.Errorf("%s: %v %d restore points", d.Name, err, len(pts))
		}
	}
}
