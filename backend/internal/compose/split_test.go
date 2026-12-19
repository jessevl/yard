// @file split_test.go
// @description FindSplits finds an app's files inside ./data and nothing else; SplitFiles gives a golden compose file equal to a fresh install's.
package compose

import (
	"flag"
	"os"
	"strings"
	"testing"
)

var updateSplit = flag.Bool("update-split", false, "rewrite the split .golden file")

var driftFiles = []Mount{{Service: "drift", Target: "/app/pb_data/storage"}}

func analyseAt(t *testing.T, text string) Analysis {
	t.Helper()
	return Analyze(t.Context(), text, Options{Slug: "drift", AppsDir: "/srv/yard/apps"})
}

func TestFindSplits(t *testing.T) {
	before, _ := os.ReadFile("testdata/split-drift-before.yml")
	got := FindSplits(analyseAt(t, string(before)), driftFiles)
	if len(got) != 1 || got[0] != (FilesSplit{Service: "drift", Target: "/app/pb_data/storage", Source: "/srv/yard/apps/drift/data/storage"}) {
		t.Fatalf("older app: %+v", got)
	}
	// A fresh install on one disk (label, no second mount) is the same shape and can be split too.
	fresh, _ := os.ReadFile("../suite/files/drift.yml")
	if got := FindSplits(analyseAt(t, string(fresh)), driftFiles); len(got) != 1 {
		t.Errorf("labelled, files together: %+v", got)
	}
	// Already split: nothing.
	split, _ := os.ReadFile("testdata/mounts-drift.golden")
	if got := FindSplits(analyseAt(t, string(split)), driftFiles); len(got) != 0 {
		t.Errorf("already split: %+v", got)
	}
	// No bind holding the path, or a read-only one: nothing.
	for name, text := range map[string]string{
		"no volume": "services:\n  drift:\n    image: x:1\n",
		"read only": "services:\n  drift:\n    image: x:1\n    volumes:\n      - ./data:/app/pb_data:ro\n",
		"other":     "services:\n  drift:\n    image: x:1\n    volumes:\n      - ./data:/elsewhere\n",
	} {
		if got := FindSplits(analyseAt(t, text), driftFiles); len(got) != 0 {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestSplitFilesGolden(t *testing.T) {
	before, _ := os.ReadFile("testdata/split-drift-before.yml")
	m := []Mount{{Service: "drift", Target: "/app/pb_data/storage", Source: "/mnt/data/apps/drift/storage"}}
	out, err := SplitFiles(string(before), m)
	if err != nil {
		t.Fatal(err)
	}
	if *updateSplit {
		_ = os.WriteFile("testdata/split-drift-after.golden", []byte(out), 0o644)
	}
	want, err := os.ReadFile("testdata/split-drift-after.golden")
	if err != nil || out != string(want) {
		t.Fatalf("differs from the golden file (%v):\n%s", err, out)
	}
	again, err := SplitFiles(out, m)
	if err != nil || again != out {
		t.Errorf("second run changed the text (%v)", err)
	}
	if a := Analyze(t.Context(), out, Options{Slug: "drift"}); !a.Valid || !strings.Contains(strings.Join(a.Services[0].Files, ","), "/app/pb_data/storage") {
		t.Errorf("result: %+v", a)
	}
}

func TestRemoveMountIsTheReverseOfTheSplit(t *testing.T) {
	before, _ := os.ReadFile("testdata/split-drift-before.yml")
	m := []Mount{{Service: "drift", Target: "/app/pb_data/storage", Source: "/mnt/data/apps/drift/storage"}}
	split, err := SplitFiles(string(before), m)
	if err != nil {
		t.Fatal(err)
	}
	out, err := RemoveMount(split, "drift", "/app/pb_data/storage")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "/mnt/data/apps/drift/storage") || !strings.Contains(out, "yard.files: /app/pb_data/storage") || !strings.Contains(out, "./data:/app/pb_data") {
		t.Errorf("result:\n%s", out)
	}
	if again, err := RemoveMount(out, "drift", "/app/pb_data/storage"); err != nil || again != out {
		t.Errorf("second run changed the text (%v)", err)
	}
	if a := Analyze(t.Context(), out, Options{Slug: "drift"}); !a.Valid {
		t.Errorf("result: %+v", a)
	}
}
