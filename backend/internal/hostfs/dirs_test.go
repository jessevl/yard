// @file dirs_test.go
// @description Tests for creating, removing and linking directories under the host root: audit records, links left alone, and refused escapes.
package hostfs

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestMkdirAllAuditsOnlyChanges(t *testing.T) {
	f, rec, root := newFS(t)
	made, err := f.MkdirAll("user:a", "/srv/data/photos/library", 0o755, nil)
	if err != nil || !made {
		t.Fatalf("MkdirAll = %v, %v", made, err)
	}
	if fi, err := os.Stat(filepath.Join(root, "srv", "data", "photos", "library")); err != nil || !fi.IsDir() {
		t.Fatalf("directory missing: %v", err)
	}
	made, err = f.MkdirAll("user:a", "/srv/data/photos/library", 0o755, nil)
	if err != nil || made {
		t.Fatalf("second MkdirAll = %v, %v; want no change", made, err)
	}
	if len(rec.recs) != 1 || rec.recs[0].Action != ActionMkdir || rec.recs[0].Path != "/srv/data/photos/library" {
		t.Fatalf("audit = %+v", rec.recs)
	}
}

func TestMkdirAllRefusesAFileAndEscapes(t *testing.T) {
	f, _, root := newFS(t)
	if err := os.WriteFile(filepath.Join(root, "srv", "data", "file"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := f.MkdirAll("a", "/srv/data/file", 0o755, nil); err == nil {
		t.Error("created a directory over a file")
	}
	if _, err := f.MkdirAll("a", "/srv/../etc/x", 0o755, nil); !errors.Is(err, ErrOutsideRoot) {
		t.Errorf("err = %v, want ErrOutsideRoot", err)
	}
}

func TestRemoveAllLeavesLinkTargetAlone(t *testing.T) {
	f, rec, root := newFS(t)
	target := filepath.Join(root, "srv", "data", "orig")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "keep.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "srv", "apps"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := f.Symlink("a", "/srv/data/orig", "/srv/apps/immich"); err != nil {
		t.Skipf("symlinks unavailable here: %v", err)
	}
	if err := f.RemoveAll("a", "/srv/apps/immich"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(root, "srv", "apps", "immich")); !os.IsNotExist(err) {
		t.Errorf("link still there: %v", err)
	}
	if _, err := os.Stat(filepath.Join(target, "keep.txt")); err != nil {
		t.Errorf("link target was touched: %v", err)
	}
	if len(rec.recs) != 2 || rec.recs[0].Action != ActionSymlink || rec.recs[1].Action != ActionRemove {
		t.Fatalf("audit = %+v", rec.recs)
	}
}

func TestRemoveAllRefusesTopLevelAndMissingIsFine(t *testing.T) {
	f, _, _ := newFS(t)
	for _, p := range []string{"/", "/srv", "/srv/data", "/srv/data/../.."} {
		if err := f.RemoveAll("a", p); err == nil {
			t.Errorf("RemoveAll(%q) accepted", p)
		}
	}
	if err := f.RemoveAll("a", "/srv/data/none/there"); err != nil {
		t.Errorf("missing path: %v", err)
	}
	if err := f.Remove("a", "/srv/data/none"); err != nil {
		t.Errorf("missing path: %v", err)
	}
}

func TestSymlinkNeedsAbsoluteTarget(t *testing.T) {
	f, _, _ := newFS(t)
	if err := f.Symlink("a", "relative", "/srv/data/l"); err == nil {
		t.Error("relative target accepted")
	}
}

func TestMoveRenamesAndNeverOverwrites(t *testing.T) {
	f, rec, root := newFS(t)
	if err := os.MkdirAll(filepath.Join(root, "home", "sam"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "home", "sam", "note"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := f.Move("user:a", "/home/sam", "/srv/data/sam"); err != nil {
		t.Fatalf("Move: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "srv", "data", "sam", "note")); err != nil {
		t.Fatalf("moved file missing: %v", err)
	}
	if len(rec.recs) != 1 || rec.recs[0].Action != ActionMove {
		t.Fatalf("audit = %+v", rec.recs)
	}
	if err := os.MkdirAll(filepath.Join(root, "home", "nina"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := f.Move("user:a", "/home/nina", "/srv/data/sam"); err == nil {
		t.Error("moved over an existing directory")
	}
	if err := f.Move("user:a", "/home", "/srv/data/home"); err == nil {
		t.Error("moved a top-level directory")
	}
	if err := f.Move("user:a", "/home/nina", "/srv/../etc/nina"); !errors.Is(err, ErrOutsideRoot) {
		t.Errorf("err = %v, want ErrOutsideRoot", err)
	}
}

func TestRemoveContentsKeepsTheDirectory(t *testing.T) {
	f, rec, root := newFS(t)
	dir := filepath.Join(root, "srv", "data", "storage")
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"a.txt", ".marker", "sub/b.txt"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.RemoveContents("a", "/srv/data/storage"); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("dir = %v, %v", entries, err)
	}
	if len(rec.recs) != 1 || rec.recs[0].Action != ActionRemove {
		t.Errorf("audit = %+v", rec.recs)
	}
	for _, p := range []string{"/", "/srv", "/srv/data", "/srv/data/../.."} {
		if err := f.RemoveContents("a", p); err == nil {
			t.Errorf("RemoveContents(%q) accepted", p)
		}
	}
	if err := f.RemoveContents("a", "/srv/data/none/there"); err != nil {
		t.Errorf("missing path: %v", err)
	}
}
