// @file fstab_test.go
// @description Golden tests for the fstab lines and for editing Yard's block: the person's own lines stay byte for byte, and a second apply changes nothing.
package disks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"yard/internal/hostfs"
)

var twoDisks = []FstabEntry{
	{UUID: "9a8b7c6d-5e4f-4a3b-8c2d-1e0f9a8b7c6d", Mount: "/mnt/data2", FS: "ext4"},
	{UUID: "3f6b2c1e-8a4d-4c1b-9e2f-0a1b2c3d4e5f", Mount: "/mnt/data1", FS: "xfs"},
}

func TestFstabBlockGolden(t *testing.T) {
	before, err := os.ReadFile(filepath.Join("testdata", "fstab-before"))
	if err != nil {
		t.Fatal(err)
	}
	after, err := hostfs.ReplaceBlock(before, FstabBlock(twoDisks))
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(filepath.Join("testdata", "fstab-after"))
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(want) {
		t.Fatalf("fstab:\n%s\nwant:\n%s", after, want)
	}
	// Everything the person wrote is untouched, byte for byte, and applying again is a no-op.
	if !strings.HasPrefix(string(after), string(before)) {
		t.Error("lines outside the block changed")
	}
	again, err := hostfs.ReplaceBlock(after, FstabBlock(twoDisks))
	if err != nil || string(again) != string(after) {
		t.Errorf("second apply changed the file: %v", err)
	}
	// Removing the last disk leaves an empty block and the person's lines.
	empty, _ := hostfs.ReplaceBlock(after, FstabBlock(nil))
	if !strings.HasPrefix(string(empty), string(before)) || strings.Contains(string(empty), "UUID=3f6b") {
		t.Errorf("empty block:\n%s", empty)
	}
}

func TestBlockEntriesReadsOnlyYardsBlock(t *testing.T) {
	after, _ := os.ReadFile(filepath.Join("testdata", "fstab-after"))
	got := BlockEntries(after)
	if len(got) != 2 || got[0].Mount != "/mnt/data1" || got[0].FS != "xfs" || got[1].UUID != "9a8b7c6d-5e4f-4a3b-8c2d-1e0f9a8b7c6d" {
		t.Errorf("entries: %+v", got)
	}
}

func TestFstabLineOptions(t *testing.T) {
	l := FstabLine(FstabEntry{UUID: "u", Mount: "/mnt/a", FS: "ext4"})
	if !strings.Contains(l, ",nofail,") || !strings.HasSuffix(l, " 0 2") {
		t.Errorf("ext4: %s", l)
	}
	if l := FstabLine(FstabEntry{UUID: "u", Mount: "/mnt/a", FS: "xfs"}); !strings.HasSuffix(l, " 0 0") {
		t.Errorf("xfs: %s", l)
	}
}
