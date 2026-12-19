// @file hardlink_test.go
// @description The default size walk counts a file with several hard links once, as du does (the media stack hardlinks
// downloads into the library).
package folders_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"yard/internal/folders"
)

func TestWalkCountsAHardlinkedFileOnce(t *testing.T) {
	r := newRigWith(t, func(o *folders.Options) { o.Size = nil })
	root, err := r.fs.Resolve("/mnt/data1/media-stack")
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"downloads", "library"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	film := filepath.Join(root, "downloads", "film.mkv")
	if err := os.WriteFile(film, make([]byte, 1000), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(film, filepath.Join(root, "library", "film.mkv")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "library", "poster.jpg"), make([]byte, 10), 0o644); err != nil {
		t.Fatal(err)
	}
	if rec := r.create("Media", r.data1, "media-stack"); rec.Code != 201 && rec.Code != 200 {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	r.svc.Measure(context.Background())
	u := usageOf(t, r)
	if len(u.Folders) != 1 || u.Folders[0].Bytes == nil || *u.Folders[0].Bytes != 1010 {
		t.Fatalf("size = %+v, want 1010 (the hardlinked film once)", u.Folders)
	}
}
