// @file bindfstab_test.go
// @description Golden tests for the Apps bind line in Yard's fstab block: the exact line, the block with and without it, the person's own lines untouched, and reading the bind back.
package disks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"yard/internal/hostfs"
)

func TestBindLineIsExact(t *testing.T) {
	got := BindLine(BindOf("/mnt/fast"))
	want := "/mnt/fast/yard-apps /srv/yard/apps none bind,nofail,x-systemd.requires-mounts-for=/mnt/fast 0 0"
	if got != want {
		t.Errorf("line = %q, want %q", got, want)
	}
	if BindOf("/mnt/fast/") != BindOf("/mnt/fast") {
		t.Error("a trailing slash changes the bind")
	}
}

func TestFstabBlockWithBindGolden(t *testing.T) {
	before, _ := os.ReadFile(filepath.Join("testdata", "fstab-before"))
	bind := BindOf("/mnt/data1")
	after, err := hostfs.ReplaceBlock(before, FstabBlockWith(twoDisks, &bind))
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(filepath.Join("testdata", "fstab-after-bind"))
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(want) {
		t.Fatalf("fstab:\n%s\nwant:\n%s", after, want)
	}
	if !strings.HasPrefix(string(after), string(before)) {
		t.Error("lines outside the block changed")
	}
	// Without the bind the block is the one of the disks alone, so taking the bind away removes exactly its line.
	plain, _ := hostfs.ReplaceBlock(after, FstabBlockWith(twoDisks, nil))
	wantPlain, _ := os.ReadFile(filepath.Join("testdata", "fstab-after"))
	if string(plain) != string(wantPlain) {
		t.Errorf("without the bind:\n%s", plain)
	}
}

func TestBlockBindReadsOnlyYardsBlock(t *testing.T) {
	after, _ := os.ReadFile(filepath.Join("testdata", "fstab-after-bind"))
	if b := BlockBind(after); b == nil || b.Mount != "/mnt/data1" || b.Source != "/mnt/data1/yard-apps" {
		t.Errorf("bind = %+v", b)
	}
	plain, _ := os.ReadFile(filepath.Join("testdata", "fstab-after"))
	if b := BlockBind(plain); b != nil {
		t.Errorf("no bind in the plain block: %+v", b)
	}
	// A bind of the person's own, outside the block, is not Yard's.
	own := "/data/apps /srv/yard/apps none bind 0 0\n# BEGIN yard\n# END yard\n"
	if b := BlockBind([]byte(own)); b != nil {
		t.Errorf("a line outside the block counted: %+v", b)
	}
	// BlockEntries still reads only the disks.
	if got := BlockEntries(after); len(got) != 2 {
		t.Errorf("entries with a bind line: %+v", got)
	}
}
