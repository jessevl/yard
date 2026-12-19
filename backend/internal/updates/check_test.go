// @file check_test.go
// @description The update check against a fake engine and a registry double: update available or not, skipped images, newer tags, policy storage and the activity entry.
package updates

import (
	"context"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/activity"
	"yard/internal/docker"
	"yard/internal/testutil"
)

// immichBox is an app with three services: a server on a version tag, a floating database tag, and a local build.
func immichBox(serverID, dbID string) ([]docker.Container, []docker.Image) {
	cs := []docker.Container{
		ctr("immich", "server", "ghcr.io/immich-app/immich-server:v1.131.3", serverID, "running", "healthy"),
		ctr("immich", "database", "postgres:16", dbID, "running", "healthy"),
		ctr("immich", "tool", "yard-local/tool:dev", "sha256:"+"cc"+digest("c")[9:], "running", ""),
		ctr("other", "web", "nginx:latest", "sha256:"+"dd"+digest("d")[9:], "running", ""),
	}
	imgs := []docker.Image{
		{ID: serverID, RepoTags: []string{"ghcr.io/immich-app/immich-server:v1.131.3"},
			RepoDigests: []string{"ghcr.io/immich-app/immich-server@" + digest("1")},
			Labels:      map[string]string{"org.opencontainers.image.source": "https://github.com/immich-app/immich.git"}},
		{ID: dbID, RepoTags: []string{"postgres:16"}, RepoDigests: []string{"postgres@" + digest("2")}},
		{ID: "sha256:" + "cc" + digest("c")[9:], RepoTags: []string{"yard-local/tool:dev"}},
		{ID: "sha256:" + "dd" + digest("d")[9:], RepoTags: []string{"nginx:latest"}, RepoDigests: []string{"nginx@" + digest("e")}},
	}
	return cs, imgs
}

func TestCheckAppFindsUpdates(t *testing.T) {
	app := testutil.NewApp(t)
	eng := &engine{}
	eng.set(immichBox("sha256:"+"aa"+digest("a")[9:], "sha256:"+"bb"+digest("b")[9:]))
	rd := newRegistryDouble(t)
	rd.point("immich-app/immich-server:v1.131.3", digest("9")) // the tag moved
	rd.point("library/postgres:16", digest("2"))               // the same
	rd.tags["immich-app/immich-server"] = []string{"v1.131.3", "v1.131.4", "v1.132.0", "v2.0.0", "release"}
	rd.tags["library/postgres"] = []string{"15", "16", "17"}
	now := time.Date(2026, 10, 28, 12, 0, 0, 0, time.UTC)
	c := NewChecker(app, eng, rd.registry(), func() time.Time { return now })

	st, err := c.CheckApp(context.Background(), "immich")
	if err != nil {
		t.Fatal(err)
	}
	if !st.Available || st.Policy != PolicyAsk || st.CheckedAt == nil || !st.CheckedAt.Equal(now) {
		t.Fatalf("state = %+v", st)
	}
	by := map[string]ImageStatus{}
	for _, i := range st.Images {
		by[i.Service] = i
	}
	srv := by["server"]
	if !srv.Available || srv.Current != digest("1") || srv.Latest != digest("9") {
		t.Errorf("server = %+v", srv)
	}
	if srv.Newer.Patch != "v1.131.4" || srv.Newer.Minor != "v1.132.0" || srv.Newer.Major != "v2.0.0" {
		t.Errorf("server newer = %+v", srv.Newer)
	}
	if srv.Notes != "https://github.com/immich-app/immich/releases" {
		t.Errorf("notes = %q", srv.Notes)
	}
	if db := by["database"]; db.Available || db.Current != digest("2") || db.Error != "" || db.Newer.Major != "17" {
		t.Errorf("database = %+v", db)
	}
	if tool := by["tool"]; tool.Available || tool.Skipped != "built on this machine" {
		t.Errorf("tool = %+v", tool)
	}

	// The result is stored and read back, and only that app was checked.
	back, err := c.State("immich")
	if err != nil || !back.Available || len(back.Images) != 3 {
		t.Errorf("stored = %+v, %v", back, err)
	}
	if other, _ := c.State("other"); other.CheckedAt != nil {
		t.Errorf("other app was checked: %+v", other)
	}
}

func TestCheckAppUpToDateAndUnknown(t *testing.T) {
	app := testutil.NewApp(t)
	eng := &engine{}
	eng.set(immichBox("sha256:"+"aa"+digest("a")[9:], "sha256:"+"bb"+digest("b")[9:]))
	rd := newRegistryDouble(t)
	rd.point("immich-app/immich-server:v1.131.3", digest("1"))
	rd.point("library/postgres:16", digest("2"))
	c := NewChecker(app, eng, rd.registry(), nil)
	st, err := c.CheckApp(context.Background(), "immich")
	if err != nil || st.Available {
		t.Fatalf("state = %+v, %v", st, err)
	}
	if _, err := c.CheckApp(context.Background(), "nothing"); err != ErrNoApp {
		t.Errorf("unknown app: %v", err)
	}
}

func TestRegistryErrorsLandOnTheRow(t *testing.T) {
	app := testutil.NewApp(t)
	eng := &engine{}
	eng.set(immichBox("sha256:"+"aa"+digest("a")[9:], "sha256:"+"bb"+digest("b")[9:]))
	rd := newRegistryDouble(t) // knows no tags: every manifest is a 404
	c := NewChecker(app, eng, rd.registry(), nil)
	st, err := c.CheckApp(context.Background(), "immich")
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range st.Images {
		if i.Skipped == "" && (i.Error == "" || i.Available) {
			t.Errorf("%s: error %q available %v", i.Service, i.Error, i.Available)
		}
	}
}

func TestAnnouncesEachNewDigestOnce(t *testing.T) {
	app := testutil.NewApp(t)
	eng := &engine{}
	eng.set(immichBox("sha256:"+"aa"+digest("a")[9:], "sha256:"+"bb"+digest("b")[9:]))
	rd := newRegistryDouble(t)
	rd.point("immich-app/immich-server:v1.131.3", digest("9"))
	rd.point("library/postgres:16", digest("2"))
	c := NewChecker(app, eng, rd.registry(), nil)
	for i := 0; i < 3; i++ {
		if _, err := c.CheckApp(context.Background(), "immich"); err != nil {
			t.Fatal(err)
		}
	}
	if n := activityCount(t, app, "app.update_available"); n != 1 {
		t.Errorf("entries = %d, want 1", n)
	}
	// A newer digest on the same tag is news again.
	rd.point("immich-app/immich-server:v1.131.3", digest("8"))
	if _, err := c.CheckApp(context.Background(), "immich"); err != nil {
		t.Fatal(err)
	}
	if n := activityCount(t, app, "app.update_available"); n != 1 {
		// Within the merge window it merges into the same entry, bumping its count.
		t.Errorf("entries after a second update = %d, want merged into 1", n)
	}
	rec, _ := app.FindFirstRecordByData(activity.Collection, "kind", "app.update_available")
	if rec.GetInt("count") != 2 {
		t.Errorf("count = %d, want 2", rec.GetInt("count"))
	}
}

func activityCount(t *testing.T, app core.App, kind string) int {
	t.Helper()
	recs, err := app.FindAllRecords(activity.Collection)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, r := range recs {
		if r.GetString("kind") == kind {
			n++
		}
	}
	return n
}

func TestCheckAllRespectsPolicyAndCutoff(t *testing.T) {
	app := testutil.NewApp(t)
	eng := &engine{}
	eng.set(immichBox("sha256:"+"aa"+digest("a")[9:], "sha256:"+"bb"+digest("b")[9:]))
	rd := newRegistryDouble(t)
	rd.point("immich-app/immich-server:v1.131.3", digest("1"))
	rd.point("library/postgres:16", digest("2"))
	rd.point("library/nginx:latest", digest("e"))
	now := time.Date(2026, 10, 28, 12, 0, 0, 0, time.UTC)
	c := NewChecker(app, eng, rd.registry(), func() time.Time { return now })

	addAppRecord(t, app, "immich")
	if err := c.SetPolicy("immich", PolicyOff); err != nil {
		t.Fatal(err)
	}
	if err := c.SetPolicy("immich", "sometimes"); err == nil {
		t.Error("an unknown policy should be refused")
	}
	if err := c.CheckAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s, _ := c.State("immich"); s.CheckedAt != nil || s.Policy != PolicyOff {
		t.Errorf("an app set to off was checked: %+v", s)
	}
	if s, _ := c.State("other"); s.CheckedAt == nil {
		t.Error("other was not checked")
	}

	// Checked a minute ago: not due. Due again once the cutoff passes it.
	rd.mu.Lock()
	before := rd.heads
	rd.mu.Unlock()
	if err := c.CheckDue(context.Background(), now.Add(-24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	rd.mu.Lock()
	after := rd.heads
	rd.mu.Unlock()
	if after != before {
		t.Errorf("registry asked %d more times for an app checked moments ago", after-before)
	}
	now = now.Add(25 * time.Hour)
	if err := c.CheckDue(context.Background(), now.Add(-24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	rd.mu.Lock()
	after = rd.heads
	rd.mu.Unlock()
	if after == before {
		t.Error("an app checked 25 hours ago was not checked again")
	}
}

func TestNotesURLFallbacks(t *testing.T) {
	cases := []struct {
		name   string
		labels map[string]string
		ref    string
		want   string
	}{
		{"source label wins", map[string]string{"org.opencontainers.image.source": "https://github.com/a/b.git", "org.opencontainers.image.url": "https://example.org"}, "ghcr.io/a/b:1", "https://github.com/a/b/releases"},
		{"url label when no source", map[string]string{"org.opencontainers.image.url": "https://example.org/app"}, "ghcr.io/a/b:1", "https://example.org/app"},
		{"not a web link", map[string]string{"org.opencontainers.image.source": "git@github.com:a/b.git", "org.opencontainers.image.url": "javascript:alert(1)"}, "nas.lan:5000/a/b:1", ""},
		{"linuxserver without labels", nil, "lscr.io/linuxserver/sonarr:latest", "https://github.com/linuxserver/docker-sonarr/releases"},
		{"ghcr repository is its GitHub releases", nil, "ghcr.io/a/b:1", "https://github.com/a/b/releases"},
		{"docker hub official image", nil, "nginx:1.27", "https://hub.docker.com/_/nginx"},
		{"docker hub user image", nil, "someone/tool:2", "https://hub.docker.com/r/someone/tool"},
		{"private registry", nil, "nas.lan:5000/a/b:1", ""},
	}
	for _, c := range cases {
		ref, err := ParseRef(c.ref)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := notesURL(c.labels, ref); got != c.want {
			t.Errorf("%s: notesURL = %q, want %q", c.name, got, c.want)
		}
	}
}
