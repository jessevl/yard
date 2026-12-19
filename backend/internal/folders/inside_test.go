// @file inside_test.go
// @description Tests of a files folder that lies inside an app's data bind (an app on the system disk): it is its own place, and the data place reports the bind's size without it, honestly when a size is not known.
package folders_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"yard/internal/folders"
)

func placeOf(u folders.UsageView, p string) folders.AppPlace {
	for _, pl := range u.Apps[0].Places {
		if pl.Path == p {
			return pl
		}
	}
	return folders.AppPlace{}
}

func TestUsageSplitsFilesInsideTheDataBind(t *testing.T) {
	data, files := "/srv/yard/apps/lh/data", "/srv/yard/apps/lh/data/books"
	sizes := map[string]uint64{data: 1000, files: 700}
	var mu sync.Mutex
	fail := map[string]string{}
	r := newRigWith(t, func(o *folders.Options) {
		o.Size = func(_ context.Context, p string) (uint64, error) {
			mu.Lock()
			defer mu.Unlock()
			if msg := fail[p]; msg != "" {
				return 0, errors.New(msg)
			}
			return sizes[p], nil
		}
	})
	r.apps = apps{{Slug: "lh", Name: "Lighthouse", Paths: []string{data}, FilesInside: []string{files}}}
	u := usageOf(t, r)
	if len(u.Apps[0].Places) != 2 || len(u.Apps[0].Paths) != 1 {
		t.Fatalf("before measuring: %+v", u.Apps[0])
	}
	if d := placeOf(u, data); d.Bytes != nil || d.State == folders.StateMeasured {
		t.Errorf("unmeasured data place shows a size: %+v", d)
	}
	r.svc.Wait()
	u = usageOf(t, r)
	d, f := placeOf(u, data), placeOf(u, files)
	if d.Files || !f.Files || d.Bytes == nil || f.Bytes == nil || *d.Bytes != 300 || *f.Bytes != 700 || u.Apps[0].Bytes != 1000 {
		t.Errorf("sizes: data %+v files %+v total %d", d, f, u.Apps[0].Bytes)
	}

	// The files folder grew past the whole between two walks: never negative.
	mu.Lock()
	sizes[files] = 1200
	mu.Unlock()
	r.svc.Measure(context.Background())
	if d := placeOf(usageOf(t, r), data); d.Bytes == nil || *d.Bytes != 0 {
		t.Errorf("data = %+v", d)
	}

	// The files folder cannot be measured: the data place says so instead of showing the whole size.
	mu.Lock()
	fail[files] = "permission denied"
	mu.Unlock()
	r.svc.Measure(context.Background())
	if d := placeOf(usageOf(t, r), data); d.Bytes != nil || d.State != folders.StateFailed {
		t.Errorf("unknown files size: data = %+v", d)
	}

	// A files folder that does not exist yet is no files, not a failure.
	mu.Lock()
	fail[files] = "lstat " + files + ": no such file or directory"
	mu.Unlock()
	r.svc.Measure(context.Background())
	u = usageOf(t, r)
	if d, f := placeOf(u, data), placeOf(u, files); d.Bytes == nil || *d.Bytes != 1000 || f.Bytes == nil || *f.Bytes != 0 {
		t.Errorf("missing folder: data %+v files %+v", d, f)
	}
}

func TestUsageFilesInsideNeedsAKeptParent(t *testing.T) {
	r := rigWith(t, newCounter(), newClock())
	// The bind is not on a data disk or in the apps directory, so nothing of it is listed, nor a folder inside it.
	r.apps = apps{{Slug: "x", Name: "X", Paths: []string{"/etc/x"}, FilesInside: []string{"/etc/x/files"}}}
	if n := len(usageOf(t, r).Apps); n != 0 {
		t.Errorf("apps = %d", n)
	}
}

func TestUsageOwnedFolderIsTheAppsWholeUseOfASharedBind(t *testing.T) {
	bind, media, usenet := "/srv/yard/apps/shared", "/srv/yard/apps/shared/media", "/srv/yard/apps/shared/usenet"
	sizes := map[string]uint64{bind: 1000, media: 600, usenet: 100}
	r := newRigWith(t, func(o *folders.Options) {
		o.Size = func(_ context.Context, p string) (uint64, error) { return sizes[p], nil }
	})
	r.apps = apps{
		{Slug: "reel", Name: "Reel", Paths: []string{bind}, Files: []string{bind}, Owned: []string{media}},
		{Slug: "sab", Name: "SABnzbd", Paths: []string{bind}, Files: []string{bind}, Owned: []string{usenet}},
	}
	u := usageOf(t, r)
	r.svc.Wait()
	u = usageOf(t, r)
	for _, a := range u.Apps {
		want, path := uint64(600), media
		if a.Slug == "sab" {
			want, path = 100, usenet
		}
		// one place (the owned folder); the shared bind is not the app's, so its 1000 bytes are never added
		if len(a.Places) != 1 || a.Places[0].Path != path || !a.Places[0].Owned || !a.Places[0].Files || a.Places[0].Bytes == nil || *a.Places[0].Bytes != want || a.Bytes != want || !a.Measured {
			t.Errorf("%s: %+v", a.Slug, a)
		}
		if len(a.Paths) != 1 || a.Paths[0] != path {
			t.Errorf("%s paths: %v", a.Slug, a.Paths)
		}
	}
	_ = u
}

func TestUsageOwnedFolderNotMadeYetIsEmptyAndNeedsAKeptBind(t *testing.T) {
	bind, media := "/srv/yard/apps/shared", "/srv/yard/apps/shared/media"
	r := newRigWith(t, func(o *folders.Options) {
		o.Size = func(_ context.Context, p string) (uint64, error) {
			if p == media {
				return 0, errors.New("lstat " + p + ": no such file or directory")
			}
			return 5, nil
		}
	})
	r.apps = apps{{Slug: "reel", Name: "Reel", Paths: []string{bind}, Files: []string{bind}, Owned: []string{media}},
		{Slug: "x", Name: "X", Paths: []string{"/etc/x"}, Owned: []string{"/etc/x/y"}}}
	usageOf(t, r)
	r.svc.Wait()
	u := usageOf(t, r)
	if len(u.Apps) != 1 || u.Apps[0].Bytes != 0 || !u.Apps[0].Measured || u.Apps[0].Places[0].Bytes == nil {
		t.Errorf("apps = %+v", u.Apps)
	}
}
