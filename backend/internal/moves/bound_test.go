// @file bound_test.go
// @description Tests of moves while /srv/yard/apps is bound from a disk: a path under it is on that disk (the source disk, so its one-move lock and eject refusal), state moves from it to a third Apps disk, and nothing moves onto the system disk's apps folder, which would be the source.
package moves_test

import (
	"net/http"
	"strings"
	"testing"
)

// boundRig is a rig whose DATA1 is the Apps disk /srv/yard/apps comes from, with the app's state under it.
func boundRig(t *testing.T) *rig {
	t.Helper()
	r := stateRig(t)
	r.mu.Lock()
	for i := range r.views {
		if r.views[i].Serial == "DATA1" {
			r.views[i].Use = []string{"apps", "files"}
			r.views[i].AppsBound = true
		}
	}
	r.mu.Unlock()
	return r
}

func TestStateMovesFromTheBoundDiskToAThirdAppsDisk(t *testing.T) {
	r := boundRig(t)
	m, rec := r.plan(`{"kind":"app-state","app":"immich","destDisk":"DATA2"}`)
	if rec.Code != http.StatusOK || !m.Plan.OK {
		t.Fatalf("plan: %d %s", rec.Code, rec.Body)
	}
	if m.SourceDisk != "DATA1" || m.DestDisk != "DATA2" || len(m.Sources) != 1 || m.Sources[0] != "/srv/yard/apps/immich/data" {
		t.Errorf("move = %+v", m)
	}
	// The lock and the eject refusal read the move's source disk, so the bound disk is the one held, not the system disk.
	if m.SourceDisk == "SYS" {
		t.Error("the move holds the system disk, not the disk /srv/yard/apps comes from")
	}
}

func TestNothingMovesOntoTheSystemDisksAppsFolderWhileItIsBound(t *testing.T) {
	r := boundRig(t)
	_, rec := r.plan(`{"kind":"app-state","app":"immich","destDisk":"SYS"}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "/srv/yard/apps comes from data1") {
		t.Errorf("state to system: %d %s", rec.Code, rec.Body)
	}
	_, rec = r.plan(`{"kind":"app-files","app":"immich","destDisk":"SYS"}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "/srv/yard/apps comes from data1") {
		t.Errorf("files to system: %d %s", rec.Code, rec.Body)
	}
}

func TestStateAlreadyOnTheBoundDiskIsNotMovedThere(t *testing.T) {
	r := boundRig(t)
	_, rec := r.plan(`{"kind":"app-state","app":"immich","destDisk":"DATA1"}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "already on") {
		t.Errorf("state to the disk it is on: %d %s", rec.Code, rec.Body)
	}
}
