// @file mounts_linked_test.go
// @description Golden tests of read-only mounts and their removal (Drift's linked folders): the exact text after adding, a second run changing nothing, a changed source replacing in place, removal bringing back the original text, and the refusals.
package compose

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var updateLinked = flag.Bool("update-linked", false, "rewrite the linked .golden files")

func readDrift(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("../suite/files/drift.yml")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func linkedGolden(t *testing.T, name, got string) {
	t.Helper()
	g := filepath.Join("testdata", name)
	if *updateLinked {
		if err := os.WriteFile(g, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(g)
	if err != nil {
		t.Fatalf("%v (run with -update-linked)", err)
	}
	if got != string(want) {
		t.Errorf("differs from %s:\n%s", g, got)
	}
}

var linkedMounts = []Mount{
	{Service: "drift", Target: "/linked/Media", Source: "/mnt/data1/Media", ReadOnly: true},
	{Service: "drift", Target: "/linked/Photos", Source: "/mnt/data1/photos/2024", ReadOnly: true},
}

func TestReadOnlyMountsGolden(t *testing.T) {
	in := readDrift(t)
	out, err := AddMounts(in, linkedMounts)
	if err != nil {
		t.Fatal(err)
	}
	linkedGolden(t, "mounts-linked.golden", out)
	if a := Analyze(t.Context(), out, Options{}); !a.Valid {
		t.Fatalf("not valid: %+v", a.Errors)
	}
	if again, err := AddMounts(out, linkedMounts); err != nil || again != out {
		t.Errorf("second run changed the text (err %v):\n%s", err, again)
	}
	// A changed source is replaced in place, with the flags kept.
	moved := []Mount{{Service: "drift", Target: "/linked/Media", Source: "/mnt/data2/Media", ReadOnly: true}}
	out2, err := AddMounts(out, moved)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out2, "/mnt/data1/Media") || strings.Count(out2, "/mnt/data2/Media") != 1 || strings.Count(out2, "read_only: true") != 2 {
		t.Errorf("replace:\n%s", out2)
	}
	// A short entry for the target becomes the read-only long form.
	short := strings.Replace(in, "      - ./data:/app/pb_data\n", "      - ./data:/app/pb_data\n      - /mnt/data1/Media:/linked/Media:ro\n", 1)
	conv, err := AddMounts(short, linkedMounts[:1])
	if err != nil || strings.Contains(conv, ":ro") || !strings.Contains(conv, "read_only: true") {
		t.Errorf("short entry (err %v):\n%s", err, conv)
	}
}

func TestListAndRemoveMounts(t *testing.T) {
	in := readDrift(t)
	out, _ := AddMounts(in, linkedMounts)
	got, err := ListMounts(out, "drift", "/linked")
	if err != nil || len(got) != 2 || got[0] != linkedMounts[0] || got[1] != linkedMounts[1] {
		t.Fatalf("list %v (err %v)", got, err)
	}
	one, err := RemoveMounts(out, "drift", "/linked", []string{"/linked/Photos"})
	if err != nil {
		t.Fatal(err)
	}
	only, _ := AddMounts(in, linkedMounts[1:])
	if one != only {
		t.Errorf("removing Media:\n%s\nwant:\n%s", one, only)
	}
	none, err := RemoveMounts(out, "drift", "/linked", nil)
	if err != nil || none != in {
		t.Errorf("removing all (err %v):\n%s", err, none)
	}
	if same, err := RemoveMounts(in, "drift", "/linked", nil); err != nil || same != in {
		t.Errorf("nothing to remove changed the text (err %v)", err)
	}
	if _, err := RemoveMounts(out, "nope", "/linked", nil); err == nil {
		t.Error("unknown service should be refused")
	}
	// Mounts outside dir are never touched, and an emptied list is refused.
	only2 := "services:\n  a:\n    image: x:1\n    volumes:\n      - type: bind\n        source: /mnt/x\n        target: /linked/x\n"
	if _, err := RemoveMounts(only2, "a", "/linked", nil); err == nil {
		t.Error("emptying the volumes should be refused")
	}
}
