// @file own_test.go
// @description Tests for giving share folders to an account: where it is allowed, top level versus tree, links left alone, modes only widened, one audit record per run.
package hostfs

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
)

// chowns records the lchown calls instead of making them: a test is not root.
type chowns struct{ paths []string }

func (c *chowns) fn(p string, _, _ int) error {
	c.paths = append(c.paths, p)
	return nil
}

func ownFS(t *testing.T) (*FS, *recorder, *chowns, string) {
	t.Helper()
	f, rec, root := newFS(t)
	c := &chowns{}
	f.lchown = c.fn
	if err := os.MkdirAll(filepath.Join(root, "mnt", "data1", "Media", "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	return f, rec, c, root
}

func TestOwnOnlyOnFoldersOnDataDisksAndSrv(t *testing.T) {
	f, _, c, root := ownFS(t)
	if err := os.MkdirAll(filepath.Join(root, "srv", "yard", "apps"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"/", "/etc", "/etc/samba", "/mnt", "/mnt/data1", "/media/usb", "/srv", "/srv/yard", "/srv/yard/apps", "/home/sam", "/usr/bin", "/mnt/data1/../../etc"} {
		if _, err := f.Own("a", p, Owner{UID: 1, GID: 1}, 0o770); err == nil {
			t.Errorf("Own(%q) accepted", p)
		}
		if _, err := f.OwnTree(context.Background(), "a", p, Owner{UID: 1, GID: 1}, 0o770, 0o660); err == nil {
			t.Errorf("OwnTree(%q) accepted", p)
		}
	}
	if len(c.paths) != 0 {
		t.Errorf("something was chowned: %v", c.paths)
	}
}

func TestOwnTopLevelOnlyAndAudited(t *testing.T) {
	f, rec, c, root := ownFS(t)
	if err := os.WriteFile(filepath.Join(root, "mnt", "data1", "Media", "a.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	changed, err := f.Own("user:a", "/mnt/data1/Media", Owner{UID: 990, GID: 990}, 0o770)
	if err != nil || !changed {
		t.Fatalf("Own = %v, %v", changed, err)
	}
	if len(c.paths) != 1 || c.paths[0] != filepath.Join(root, "mnt", "data1", "Media") {
		t.Errorf("chowned %v: only the folder itself, not what is inside", c.paths)
	}
	if len(rec.recs) != 1 || rec.recs[0].Action != ActionOwn || rec.recs[0].Path != "/mnt/data1/Media" || rec.recs[0].Actor != "user:a" {
		t.Errorf("audit %+v", rec.recs)
	}
	if runtime.GOOS != "windows" {
		fi, _ := os.Stat(filepath.Join(root, "mnt", "data1", "Media"))
		if fi.Mode().Perm() != 0o775 {
			t.Errorf("mode %v, want 0775 (group write added, nothing removed)", fi.Mode().Perm())
		}
	}
}

func TestOwnTreeCoversEverythingButLinksAndAuditsOnce(t *testing.T) {
	f, rec, c, root := ownFS(t)
	media := filepath.Join(root, "mnt", "data1", "Media")
	for _, name := range []string{"a.txt", "sub/b.txt"} {
		if err := os.WriteFile(filepath.Join(media, filepath.FromSlash(name)), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	outside := filepath.Join(root, "etc", "samba")
	symlink(t, outside, filepath.Join(media, "link"))

	res, err := f.OwnTree(context.Background(), "user:a", "/mnt/data1/Media", Owner{UID: 990, GID: 990}, 0o770, 0o660)
	if err != nil {
		t.Fatal(err)
	}
	got := append([]string(nil), c.paths...)
	sort.Strings(got)
	want := []string{media, filepath.Join(media, "a.txt"), filepath.Join(media, "sub"), filepath.Join(media, "sub", "b.txt")}
	sort.Strings(want)
	if len(got) != len(want) {
		t.Fatalf("chowned %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("chowned %v, want %v", got, want)
			break
		}
	}
	if res.Files != 2 || res.Dirs != 2 || res.Links != 1 {
		t.Errorf("result %+v", res)
	}
	if len(rec.recs) != 1 || rec.recs[0].Action != ActionOwnTree {
		t.Errorf("audit %+v: want one record for the run", rec.recs)
	}
	if runtime.GOOS != "windows" {
		fi, _ := os.Stat(filepath.Join(media, "a.txt"))
		if fi.Mode().Perm() != 0o664 {
			t.Errorf("file mode %v, want 0664", fi.Mode().Perm())
		}
	}
}

func TestOwnTreeStopsWhenCancelled(t *testing.T) {
	f, rec, c, _ := ownFS(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := f.OwnTree(ctx, "a", "/mnt/data1/Media", Owner{UID: 990, GID: 990}, 0o770, 0o660)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	if len(c.paths) != 0 || len(rec.recs) != 1 || rec.recs[0].Err == "" {
		t.Errorf("chowned %v, audit %+v", c.paths, rec.recs)
	}
}

func TestOwnerOfMissingIsNotAnError(t *testing.T) {
	f, _, _, _ := ownFS(t)
	if _, ok, err := f.OwnerOf("/mnt/data1/Nope"); ok || err != nil {
		t.Errorf("ok=%v err=%v", ok, err)
	}
}

// A disk mounted inside the share keeps its owners, like find -xdev.
func TestOwnTreeDoesNotCrossIntoAnotherFilesystem(t *testing.T) {
	f, _, c, root := ownFS(t)
	media := filepath.Join(root, "mnt", "data1", "Media")
	mounted := filepath.Join(media, "usb")
	if err := os.MkdirAll(mounted, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Join(media, "a.txt"), filepath.Join(mounted, "deep.txt")} {
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// Every path under usb reports another st_dev, as a mount would.
	prev := deviceOf
	t.Cleanup(func() { deviceOf = prev })
	deviceOf = func(fi fs.FileInfo) (uint64, bool) {
		if fi.Name() == "usb" || fi.Name() == "deep.txt" {
			return 2, true
		}
		return 1, true
	}
	res, err := f.OwnTree(context.Background(), "a", "/mnt/data1/Media", Owner{UID: 990, GID: 990}, 0o770, 0o660)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range c.paths {
		if strings.HasPrefix(p, mounted) {
			t.Errorf("chowned %s on another filesystem", p)
		}
	}
	if res.OtherFS != 1 || res.Files != 1 {
		t.Errorf("result %+v", res)
	}
}
