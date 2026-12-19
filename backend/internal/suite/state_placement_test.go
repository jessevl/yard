// @file state_placement_test.go
// @description Where an installed app's state is read from its compose file: on another Apps disk after a state move, nowhere special while it sits in ./data, and never a read-only linked folder.
package suite

import (
	"context"
	"strings"
	"testing"

	"yard/internal/compose"
)

func TestSplitsOfFindsFilesStillInsideData(t *testing.T) {
	// Drift with its files inside ./data: no label, no second mount.
	pre := "services:\n  drift:\n    image: ghcr.io/jessevl/drift:0.1.5\n    volumes:\n      - ./data:/app/pb_data\n"
	got := SplitsOf(pre, "drift")
	if len(got) != 1 || got[0].Service != "drift" || got[0].Target != "/app/pb_data/storage" || got[0].Source != "/srv/yard/apps/drift/data/storage" {
		t.Fatalf("Drift with one folder: %+v", got)
	}
	// Files that have their own bind, an unknown app and a file Yard cannot read offer nothing.
	split, err := compose.SplitFiles(pre, []compose.Mount{{Service: "drift", Target: "/app/pb_data/storage", Source: "/mnt/data1/apps/drift/storage"}})
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"split": split, "empty": ""} {
		if got := SplitsOf(text, "drift"); len(got) != 0 {
			t.Errorf("%s: %+v", name, got)
		}
	}
	if got := SplitsOf(pre, "nothing"); len(got) != 0 {
		t.Errorf("unknown app: %+v", got)
	}
	// Installed on one disk from the bundled file (label present, files together) can be split too.
	a, _ := Find("drift")
	bundled, _ := a.Compose()
	if got := SplitsOf(bundled, "drift"); len(got) != 1 {
		t.Errorf("bundled: %+v", got)
	}
}

func TestDisksOfComposeFindsStateAfterAMoveToAnotherAppsDisk(t *testing.T) {
	text := "services:\n  drift:\n    image: x:1\n    labels:\n      yard.files: /app/pb_data/storage\n    volumes:\n      - type: bind\n        source: /mnt/fast/apps/drift/data\n        target: /app/pb_data\n        bind:\n          create_host_path: false\n      - type: bind\n        source: /mnt/data1/apps/drift/storage\n        target: /app/pb_data/storage\n      - type: bind\n        source: /mnt/data1/Photos\n        target: /linked/Photos\n        read_only: true\n"
	an := compose.Analyze(context.Background(), text, compose.Options{Slug: "drift"})
	byMount := func(p string) *Disk {
		switch {
		case strings.HasPrefix(p, "/mnt/fast/"):
			return &Disk{Serial: "FAST", Name: "fast"}
		case strings.HasPrefix(p, "/mnt/data1/"):
			return &Disk{Serial: "DATA1", Name: "data1"}
		}
		return nil
	}
	state, files := disksOfCompose(an, "drift", byMount)
	if state == nil || state.Serial != "FAST" || files == nil || files.Serial != "DATA1" {
		t.Errorf("state %+v files %+v", state, files)
	}
	// State in ./data (inside the app's folder) says nothing: it is where Yard keeps apps.
	an = compose.Analyze(context.Background(), "services:\n  drift:\n    image: x:1\n    volumes:\n      - ./data:/app/pb_data\n", compose.Options{Slug: "drift"})
	if state, files := disksOfCompose(an, "drift", byMount); state != nil || files != nil {
		t.Errorf("state %+v files %+v", state, files)
	}
}
