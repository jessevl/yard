// @file place_test.go
// @description Tests placing files: new names only, times set, symlinks resolved inside the root, one audit record per run.
package hostfs

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestPlacerNeverReplacesAndSetsTimes(t *testing.T) {
	root := t.TempDir()
	var recs []Record
	f, err := New(Options{Root: root, Audit: func(r Record) { recs = append(recs, r) }})
	if err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(t.TempDir(), "blob")
	if err := os.WriteFile(src, []byte("bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	p := f.NewPlacer("job:1", "/mnt/restore")
	if err := p.MkdirAll("/mnt/restore"); err != nil {
		t.Fatal(err)
	}
	mt := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := p.Dir("/mnt/restore/Docs"); err != nil {
		t.Fatal(err)
	}
	if err := p.File("/mnt/restore/Docs/a b.txt", src, mt); err != nil {
		t.Fatal(err)
	}
	if err := p.File("/mnt/restore/Docs/a b.txt", src, mt); !IsExist(err) {
		t.Fatalf("second write: %v", err)
	}
	if err := p.SetTime("/mnt/restore/Docs", mt); err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Stat(filepath.Join(root, "mnt/restore/Docs/a b.txt"))
	di, _ := os.Stat(filepath.Join(root, "mnt/restore/Docs"))
	if !fi.ModTime().Equal(mt) || !di.ModTime().Equal(mt) {
		t.Fatalf("times %v %v", fi.ModTime(), di.ModTime())
	}
	if !p.Exists("/mnt/restore/Docs") || p.Exists("/mnt/restore/nope") {
		t.Fatal("Exists")
	}
	p.Done(nil)
	if len(recs) != 1 || recs[0].Action != ActionPlace || recs[0].Hash != "1 files, 1 folders" {
		t.Fatalf("audit %+v", recs)
	}
}

func TestPlacerStaysInsideTheRoot(t *testing.T) {
	root := t.TempDir()
	f, _ := New(Options{Root: root})
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "mnt"), 0o755); err != nil {
		t.Fatal(err)
	}
	// An absolute link is a host path: it must land inside the root, never in the container's own /tmp.
	if err := os.Symlink(outside, filepath.Join(root, "mnt/link")); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(t.TempDir(), "blob")
	_ = os.WriteFile(src, []byte("x"), 0o600)
	p := f.NewPlacer("job:1", "/mnt/link")
	_ = p.File("/mnt/link/x", src, time.Time{})
	if _, err := os.Stat(filepath.Join(outside, "x")); err == nil {
		t.Fatal("wrote outside the host root")
	}
	if err := p.File("/mnt/../etc/x", src, time.Time{}); err == nil {
		t.Fatal("dotdot accepted")
	}
}

func TestPlacerGivesNewThingsTheOwnerOfTheFolderAbove(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "mnt/share/old"), 0o755); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(filepath.Join(root, "mnt/share"))
	if err != nil {
		t.Fatal(err)
	}
	want, ok := fileOwner(fi)
	if !ok {
		t.Skip("this platform has no numeric owners")
	}
	f, _ := New(Options{Root: root})
	src := filepath.Join(t.TempDir(), "blob")
	_ = os.WriteFile(src, []byte("x"), 0o600)

	var got []string
	// The target does not exist yet: its nearest existing parent (mnt/share) is the one whose owner is copied.
	p := f.NewPlacer("job:1", "/mnt/share/Restored")
	p.chown = func(rel string, uid, gid int) error {
		if uid != want.UID || gid != want.GID {
			t.Fatalf("given to %d:%d, want %d:%d", uid, gid, want.UID, want.GID)
		}
		got = append(got, rel)
		return nil
	}
	for _, step := range []func() error{
		func() error { return p.MkdirAll("/mnt/share/Restored/deep/er") },
		func() error { return p.Dir("/mnt/share/Restored/Docs") },
		func() error { return p.File("/mnt/share/Restored/Docs/a.txt", src, time.Time{}) },
		func() error { return p.MkdirAll("/mnt/share/old") }, // existed before: not touched
	} {
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}
	// While the tree is being filled only the file has been given: folders stay with Yard until the end.
	if strings.Join(got, "|") != "Restored/Docs/a.txt" {
		t.Fatalf("before Done: %v", got)
	}
	p.Done(nil)
	if got[0] != "Restored/Docs/a.txt" || len(got) != 5 || got[1] != "Restored/deep/er" || got[4] != "Restored" {
		t.Fatalf("changed %v: want the file first, then folders deepest first, Restored last", got)
	}
	if i, j := slices.Index(got, "Restored/deep"), slices.Index(got, "Restored/deep/er"); i < j {
		t.Fatalf("a folder was given before what is inside it: %v", got)
	}
}

func TestPlacerHandsOverWhatItMadeEvenWhenTheRunFailed(t *testing.T) {
	root := t.TempDir()
	_ = os.MkdirAll(filepath.Join(root, "mnt"), 0o755)
	f, _ := New(Options{Root: root})
	p := f.NewPlacer("job:1", "/mnt/out")
	var got []string
	p.chown = func(rel string, _, _ int) error { got = append(got, rel); return nil }
	if err := p.MkdirAll("/mnt/out/a"); err != nil {
		t.Fatal(err)
	}
	p.Done(errors.New("boom"))
	if _, ok := fileOwner(mustStat(t, filepath.Join(root, "mnt"))); ok && strings.Join(got, "|") != "out/a|out" {
		t.Fatalf("a failed run left folders with Yard: %v", got)
	}
}

// A subfolder the run made is swapped for a link to a folder outside the target while the run goes on: root must not follow it.
func TestPlacerRefusesASubfolderSwappedForALink(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(root, "etc/cron.d")
	_ = os.MkdirAll(outside, 0o755)
	_ = os.MkdirAll(filepath.Join(root, "mnt/share"), 0o755)
	f, _ := New(Options{Root: root})
	src := filepath.Join(t.TempDir(), "blob")
	_ = os.WriteFile(src, []byte("x"), 0o600)
	p := f.NewPlacer("job:1", "/mnt/share/Restored")
	if err := p.MkdirAll("/mnt/share/Restored/Docs"); err != nil {
		t.Fatal(err)
	}
	if err := p.File("/mnt/share/Restored/Docs/a", src, time.Time{}); err != nil {
		t.Fatal(err)
	}
	// The swap: Docs becomes a link whose target is outside the picked folder.
	docs := filepath.Join(root, "mnt/share/Restored/Docs")
	if err := os.RemoveAll(docs); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../../../etc/cron.d", docs); err != nil {
		t.Fatal(err)
	}
	for name, err := range map[string]error{
		"File":     p.File("/mnt/share/Restored/Docs/evil", src, time.Time{}),
		"MkdirAll": p.MkdirAll("/mnt/share/Restored/Docs/sub"),
		"Dir":      p.Dir("/mnt/share/Restored/Docs/sub2"),
	} {
		if err == nil {
			t.Errorf("%s followed the swapped link", name)
		}
	}
	ents, _ := os.ReadDir(outside)
	if len(ents) != 0 {
		t.Fatalf("something was created outside: %v", ents)
	}
	p.Done(nil)
	ents, _ = os.ReadDir(outside)
	if len(ents) != 0 {
		t.Fatalf("the hand-over reached outside: %v", ents)
	}
}

// The target itself is a link to somewhere outside the picked folder: refused.
func TestPlacerRefusesATargetThatIsALinkOutside(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(root, "etc/cron.d")
	_ = os.MkdirAll(outside, 0o755)
	_ = os.MkdirAll(filepath.Join(root, "mnt/share"), 0o755)
	if err := os.Symlink("../../etc/cron.d", filepath.Join(root, "mnt/share/Restored")); err != nil {
		t.Fatal(err)
	}
	f, _ := New(Options{Root: root})
	src := filepath.Join(t.TempDir(), "blob")
	_ = os.WriteFile(src, []byte("x"), 0o600)
	p := f.NewPlacer("job:1", "/mnt/share/Restored")
	if err := p.MkdirAll("/mnt/share/Restored"); err == nil {
		t.Error("MkdirAll accepted a target that is a link")
	}
	if err := p.File("/mnt/share/Restored/evil", src, time.Time{}); err == nil {
		t.Error("File wrote through a target that is a link")
	}
	p.Done(nil)
	if ents, _ := os.ReadDir(outside); len(ents) != 0 {
		t.Fatalf("something was created outside: %v", ents)
	}
}

// A link that stays inside the run's folder: a level of a path the run creates below that is a link is refused (documented
// choice: the Placer never creates through a link it finds in a path).
func TestPlacerRefusesALinkInsideAsALevelOfWhatItCreates(t *testing.T) {
	root := t.TempDir()
	_ = os.MkdirAll(filepath.Join(root, "mnt/share/real"), 0o755)
	f, _ := New(Options{Root: root})
	p := f.NewPlacer("job:1", "/mnt/share/Restored")
	if err := p.MkdirAll("/mnt/share/Restored/a"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../real", filepath.Join(root, "mnt/share/Restored/a/in")); err != nil {
		t.Fatal(err)
	}
	if err := p.MkdirAll("/mnt/share/Restored/a/in/deeper"); err == nil {
		t.Error("MkdirAll created through an inside link")
	}
	if _, err := os.Stat(filepath.Join(root, "mnt/share/real/deeper")); err == nil {
		t.Error("something was created through the link")
	}
	p.Done(nil)
}

func TestPlacerKeepsFilesWhenTheOwnerCannotBeChanged(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "mnt"), 0o755); err != nil {
		t.Fatal(err)
	}
	var recs []Record
	f, _ := New(Options{Root: root, Audit: func(r Record) { recs = append(recs, r) }})
	src := filepath.Join(t.TempDir(), "blob")
	_ = os.WriteFile(src, []byte("x"), 0o600)
	p := f.NewPlacer("job:1", "/mnt/out")
	p.chown = func(string, int, int) error { return os.ErrPermission }
	if err := p.MkdirAll("/mnt/out"); err != nil {
		t.Fatal(err)
	}
	if err := p.File("/mnt/out/a", src, time.Time{}); err != nil {
		t.Fatalf("a refused chown must not fail the run: %v", err)
	}
	p.Done(nil)
	if _, ok := fileOwner(mustStat(t, filepath.Join(root, "mnt"))); ok && !strings.Contains(recs[0].Hash, "2 left") {
		t.Fatalf("audit says %q", recs[0].Hash)
	}
	if _, err := os.Stat(filepath.Join(root, "mnt/out/a")); err != nil {
		t.Fatal(err)
	}
}

func mustStat(t *testing.T, p string) os.FileInfo {
	t.Helper()
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	return fi
}
