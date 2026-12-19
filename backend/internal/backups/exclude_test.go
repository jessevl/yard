// @file exclude_test.go
// @description The `yard.backup.exclude` label: container paths are mapped through the container's mounts to host paths left out of the snapshot, also after the App data move.
package backups

import (
	"context"
	"slices"
	"testing"

	"yard/internal/docker"
)

func TestExcludeLabelLeavesOutPathsInsideTheContainer(t *testing.T) {
	h := newHarness(t)
	h.addApp("harbour")
	d := h.eng.details["harbour-server"]
	d.Mounts = []docker.Mount{{Type: "bind", Source: "/mnt/data1/apps/harbour/data", Destination: "/app/pb_data"}}
	d.Config.Labels = map[string]string{LabelExclude: "/app/pb_data/mailcache, relative/path, /nowhere/else, /"}
	h.eng.details["harbour-server"] = d

	p, err := h.svc.planApp(context.Background(), "harbour", ConsistencyLive, ConsistencyLive)
	if err != nil {
		t.Fatal(err)
	}
	want := h.svc.hostPath("/mnt/data1/apps/harbour/data/mailcache")
	if !slices.Contains(p.Excludes, want) {
		t.Errorf("excludes %q, want %q in it", p.Excludes, want)
	}
	for _, e := range p.Excludes {
		if e != want {
			t.Errorf("unexpected exclude %q: only the mapped path belongs here", e)
		}
	}
}

func TestNoExcludeLabelExcludesNothing(t *testing.T) {
	h := newHarness(t)
	h.addApp("plain")
	p, err := h.svc.planApp(context.Background(), "plain", ConsistencyLive, ConsistencyLive)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Excludes) != 0 {
		t.Errorf("excludes %q", p.Excludes)
	}
}
