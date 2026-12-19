// @file sharedfolders_test.go
// @description An app's backup leaves out the Yard folders the app only uses (Reel's media tree), keeps the files folder Yard made for the app itself (Drift's photos), and excludes a folder that lies inside a wider bind.
package backups

import (
	"context"
	"slices"
	"testing"

	"yard/internal/docker"
)

// reelLike gives the app's server container Reel's mounts: its own state and the whole media tree as /data.
func reelLike(h *harness, slug, media string) {
	d := h.eng.details[slug+"-server"]
	d.Mounts = []docker.Mount{
		{Type: "bind", Source: "/srv/yard/apps/" + slug + "/data", Destination: "/config"},
		{Type: "bind", Source: media, Destination: "/data"},
	}
	h.eng.details[slug+"-server"] = d
}

func TestAppBackupLeavesOutAFolderItOnlyUses(t *testing.T) {
	h := newHarness(t)
	h.addApp("reel")
	reelLike(h, "reel", "/mnt/files/media-stack")
	h.svc.o.Folders = folderList{{ID: "f1", Name: "Media stack", Path: "/mnt/files/media-stack"}}

	p, err := h.svc.planApp(context.Background(), "reel", ConsistencyLive, ConsistencyLive)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range p.Paths {
		if covers(path, h.svc.hostPath("/mnt/files/media-stack")) {
			t.Errorf("the media tree is in the app's backup: %q", p.Paths)
		}
	}
	if !slices.Contains(p.Paths, h.svc.hostPath("/srv/yard/apps/reel/data")) {
		t.Errorf("the app's own state is missing: %q", p.Paths)
	}
	if !slices.Equal(p.LeftOut, []string{"Media stack"}) {
		t.Errorf("left out %q, want the media folder named", p.LeftOut)
	}
}

func TestAppBackupLeavesOutABindInsideAFolder(t *testing.T) {
	h := newHarness(t)
	h.addApp("reel")
	// Reel's own library sits inside the shared tree; binding only that part changes nothing.
	reelLike(h, "reel", "/mnt/files/media-stack/media")
	h.svc.o.Folders = folderList{{ID: "f1", Name: "Media stack", Path: "/mnt/files/media-stack"}}

	p, err := h.svc.planApp(context.Background(), "reel", ConsistencyLive, ConsistencyLive)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(p.Paths, h.svc.hostPath("/mnt/files/media-stack/media")) {
		t.Errorf("a bind inside a Yard folder is in the app's backup: %q", p.Paths)
	}
}

func TestAppBackupKeepsItsOwnFilesFolder(t *testing.T) {
	h := newHarness(t)
	h.addApp("drift")
	d := h.eng.details["drift-server"]
	d.Mounts = []docker.Mount{{Type: "bind", Source: "/mnt/files/apps/drift/storage", Destination: "/app/pb_data/storage"}}
	h.eng.details["drift-server"] = d
	h.svc.o.Folders = folderList{
		{ID: "f1", Name: "Drift files", Path: "/mnt/files/apps/drift/storage"},
		// Another app's files folder is not Drift's.
		{ID: "f2", Name: "Harbour files", Path: "/mnt/files/apps/harbour/storage"},
	}

	p, err := h.svc.planApp(context.Background(), "drift", ConsistencyLive, ConsistencyLive)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(p.Paths, h.svc.hostPath("/mnt/files/apps/drift/storage")) {
		t.Errorf("the app's own files folder is missing from its backup: %q", p.Paths)
	}
	if len(p.LeftOut) != 0 || len(p.Excludes) != 0 {
		t.Errorf("left out %q, excludes %q: nothing should be", p.LeftOut, p.Excludes)
	}
}

func TestAppBackupExcludesAFolderInsideAWiderBind(t *testing.T) {
	h := newHarness(t)
	h.addApp("browser")
	d := h.eng.details["browser-server"]
	d.Mounts = []docker.Mount{{Type: "bind", Source: "/mnt/data", Destination: "/srv"}}
	h.eng.details["browser-server"] = d
	h.svc.o.Folders = folderList{{ID: "f1", Name: "Media", Path: "/mnt/data/media"}, {ID: "f2", Name: "Elsewhere", Path: "/mnt/other/docs"}}

	p, err := h.svc.planApp(context.Background(), "browser", ConsistencyLive, ConsistencyLive)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(p.Paths, h.svc.hostPath("/mnt/data")) {
		t.Errorf("the wide bind is missing: %q", p.Paths)
	}
	if !slices.Contains(p.Excludes, h.svc.hostPath("/mnt/data/media")) {
		t.Errorf("excludes %q, want the folder inside the bind", p.Excludes)
	}
	if !slices.Equal(p.LeftOut, []string{"Media"}) {
		t.Errorf("left out %q, want only the folder inside the bind", p.LeftOut)
	}
}

func TestOwnFolder(t *testing.T) {
	for _, c := range []struct {
		path, slug string
		want       bool
	}{
		{"/mnt/files/apps/drift/storage", "drift", true},
		{"/mnt/files/apps/drift", "drift", true},
		{"/mnt/files/apps/drifter/storage", "drift", false},
		{"/mnt/files/media-stack", "reel", false},
		{"/mnt/files/drift/apps", "drift", false},
	} {
		if got := ownFolder(c.path, c.slug); got != c.want {
			t.Errorf("ownFolder(%q, %q) = %v, want %v", c.path, c.slug, got, c.want)
		}
	}
}

func TestSkipFilesLeavesTheAppsOwnFilesOut(t *testing.T) {
	h := newHarness(t)
	h.addApp("drift")
	d := h.eng.details["drift-server"]
	d.Mounts = []docker.Mount{{Type: "bind", Source: "/mnt/files/apps/drift/storage", Destination: "/app/pb_data/storage"}}
	h.eng.details["drift-server"] = d
	h.svc.o.Folders = folderList{{ID: "f1", Name: "Drift files", Path: "/mnt/files/apps/drift/storage"}}

	p, err := h.svc.plan(context.Background(), "drift", ConsistencyLive, ConsistencyLive, true)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(p.Paths, h.svc.hostPath("/mnt/files/apps/drift/storage")) || !slices.Equal(p.LeftOut, []string{"Drift files"}) {
		t.Errorf("paths %q left out %q: the files should be out and named", p.Paths, p.LeftOut)
	}
}

// Coverage tells the editor which folders are an app's own files and which it only uses, and counts an app's
// own files folder as covered by a job that backs up the app with its files.
func TestCoverageTiesAnAppsOwnFilesFolderToTheApp(t *testing.T) {
	h := newHarness(t)
	h.addApp("drift")
	h.addApp("reel")
	d := h.eng.details["drift-server"]
	d.Mounts = []docker.Mount{{Type: "bind", Source: "/mnt/files/apps/drift/storage", Destination: "/app/pb_data/storage"}}
	h.eng.details["drift-server"] = d
	reelLike(h, "reel", "/mnt/files/media-stack")
	h.svc.o.Folders = folderList{
		{ID: "f1", Name: "Drift files", Path: "/mnt/files/apps/drift/storage"},
		{ID: "f2", Name: "Media stack", Path: "/mnt/files/media-stack"},
	}
	dest := h.localDest("local", "/mnt/b")
	if _, err := h.svc.CreateJob(JobInput{Name: "Apps", Destinations: []string{dest}, Schedule: Schedule{Kind: "daily", Time: "02:00"},
		Sources: Sources{Apps: []AppSource{{Slug: "drift"}, {Slug: "reel"}}}}); err != nil {
		t.Fatal(err)
	}
	items := map[string]CoverageItem{}
	c, err := h.svc.Coverage(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range c.Items {
		items[it.Kind+":"+it.Ref] = it
	}
	drift, reel := items["app:drift"], items["app:reel"]
	if len(drift.Files) != 1 || drift.Files[0].Name != "Drift files" || len(drift.Uses) != 0 {
		t.Errorf("drift %+v", drift)
	}
	if len(reel.Uses) != 1 || reel.Uses[0].Name != "Media stack" || len(reel.Files) != 0 {
		t.Errorf("reel %+v", reel)
	}
	files, media := items["folder:/mnt/files/apps/drift/storage"], items["folder:/mnt/files/media-stack"]
	if files.Owner != "drift" || !files.Covered {
		t.Errorf("Drift files %+v: owned by drift and covered by its backup", files)
	}
	if media.Owner != "" || media.Covered {
		t.Errorf("Media stack %+v: nobody's own, and no job includes it", media)
	}

	// A job that leaves Drift's files out does not cover them.
	j, _ := h.svc.ListJobs()
	for _, v := range j {
		if v.Name != "Apps" {
			continue
		}
		if _, err := h.svc.UpdateJob(v.ID, JobInput{Name: "Apps", Destinations: []string{dest}, Schedule: Schedule{Kind: "daily", Time: "02:00"},
			Sources: Sources{Apps: []AppSource{{Slug: "drift", SkipFiles: true}}}}); err != nil {
			t.Fatal(err)
		}
	}
	c, _ = h.svc.Coverage(context.Background())
	for _, it := range c.Items {
		if it.Kind == "folder" && it.Owner == "drift" && it.Covered {
			t.Error("Drift files still covered by a job that leaves them out")
		}
	}
}
