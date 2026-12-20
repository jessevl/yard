// @file versions_check_test.go
// @description The update check for version moves: a newer patch or minor tag makes an app updatable (also when the tag that runs was deleted from the registry), a major alone does not (except for a suite app), and "Skip this version" remembers the target tag.
package updates

import (
	"context"
	"strings"
	"testing"

	"yard/internal/docker"
	"yard/internal/testutil"
)

// pinnedApp is slug running image at a version tag whose digest the registry still serves (no new build).
func pinnedApp(t *testing.T, slug, repo, tag string, tags ...string) (*Checker, *registryDouble) {
	t.Helper()
	app := testutil.NewApp(t)
	id := "sha256:" + strings.Repeat("a", 64)
	eng := &engine{}
	eng.set([]docker.Container{ctr(slug, "web", "ghcr.io/jessevl/"+repo+":"+tag, id, "running", "healthy")},
		[]docker.Image{{ID: id, RepoTags: []string{"ghcr.io/jessevl/" + repo + ":" + tag}, RepoDigests: []string{"ghcr.io/jessevl/" + repo + "@" + digest("1")}}})
	rd := newRegistryDouble(t)
	rd.point("jessevl/"+repo+":"+tag, digest("1"))
	rd.tags["jessevl/"+repo] = append([]string{tag}, tags...)
	addAppRecord(t, app, slug)
	c := NewChecker(app, eng, rd.registry(), nil)
	c.Suite = func(slug, image string) bool {
		return slug == "drift" && strings.HasPrefix(image, "ghcr.io/jessevl/drift:")
	}
	return c, rd
}

func checkOne(t *testing.T, c *Checker, slug string) ImageStatus {
	t.Helper()
	st, err := c.CheckApp(context.Background(), slug)
	if err != nil || len(st.Images) != 1 {
		t.Fatalf("state = %+v, %v", st, err)
	}
	if st.Available != st.Images[0].Available {
		t.Errorf("app available = %v, image %v", st.Available, st.Images[0].Available)
	}
	return st.Images[0]
}

func TestNewerPatchOrMinorTagIsAnUpdate(t *testing.T) {
	c, _ := pinnedApp(t, "myapp", "myapp", "0.2.0", "0.2.2", "0.4.15", "1.0.0")
	i := checkOne(t, c, "myapp")
	if !i.Available || i.Target != "0.4.15" || i.Major != "1.0.0" || i.Newer.Patch != "0.2.2" {
		t.Errorf("image = %+v", i)
	}
	if g, _ := c.State("myapp"); !g.Available {
		t.Error("the stored state does not list the app as available")
	}
}

func TestMajorAloneIsNotAnUpdateButSuiteTakesIt(t *testing.T) {
	c, _ := pinnedApp(t, "myapp", "myapp", "0.2.0", "1.0.0")
	if i := checkOne(t, c, "myapp"); i.Available || i.Target != "" || i.Major != "1.0.0" {
		t.Errorf("non-suite image = %+v", i)
	}
	s, _ := pinnedApp(t, "drift", "drift", "0.2.0", "1.0.0")
	if i := checkOne(t, s, "drift"); !i.Available || i.Target != "1.0.0" || i.Major != "" {
		t.Errorf("suite image = %+v", i)
	}
}

func TestSkippingAVersionMoveHidesItUntilANewerOneAppears(t *testing.T) {
	c, rd := pinnedApp(t, "myapp", "myapp", "0.2.0", "0.4.15", "1.0.0")
	checkOne(t, c, "myapp")
	st, err := c.SetSkipped("myapp", true)
	if err != nil || st.Available || !st.Images[0].SkippedVersion || !st.Images[0].MajorSkipped {
		t.Fatalf("after skip = %+v, %v", st, err)
	}
	// The next check keeps hiding it.
	if i := checkOne(t, c, "myapp"); i.Available || !i.SkippedVersion || !i.MajorSkipped {
		t.Errorf("recheck = %+v", i)
	}
	// A newer version shows again.
	rd.mu.Lock()
	rd.tags["jessevl/myapp"] = append(rd.tags["jessevl/myapp"], "0.5.0", "2.0.0")
	rd.mu.Unlock()
	if i := checkOne(t, c, "myapp"); !i.Available || i.Target != "0.5.0" || i.MajorSkipped || i.Major != "2.0.0" {
		t.Errorf("after a newer tag = %+v", i)
	}
	// Undo brings the skipped target back at once.
	c.SetSkipped("myapp", true)
	st, err = c.SetSkipped("myapp", false)
	if err != nil || !st.Available || st.Images[0].Target != "0.5.0" {
		t.Errorf("after undo = %+v, %v", st, err)
	}
}

func TestANewerVersionSupersedesARebuildOfTheOldTag(t *testing.T) {
	c, rd := pinnedApp(t, "myapp", "myapp", "0.2.0", "0.2.2", "0.4.15")
	rd.point("jessevl/myapp:0.2.0", digest("9")) // the old tag was rebuilt too
	i := checkOne(t, c, "myapp")
	if !i.Available || i.Target != "0.4.15" || i.Latest != digest("9") {
		t.Errorf("image = %+v", i)
	}
	// Skipping remembers the version, not the rebuild's digest.
	st, _ := c.SetSkipped("myapp", true)
	if st.Available || !st.Images[0].SkippedVersion {
		t.Errorf("after skip = %+v", st)
	}
}

// A project that moved and published again keeps its numbers but loses the old tags: the version that runs is gone from
// the registry, and the newer ones must still be offered.
func TestNewerVersionIsAnUpdateWhenTheRunningTagIsGone(t *testing.T) {
	c, rd := pinnedApp(t, "drift", "drift", "0.9.0", "0.9.1", "latest")
	rd.mu.Lock()
	delete(rd.digests, "jessevl/drift:0.9.0")
	rd.tags["jessevl/drift"] = []string{"0.9.1", "latest"}
	rd.mu.Unlock()
	if i := checkOne(t, c, "drift"); !i.Available || i.Target != "0.9.1" || i.Error != "" {
		t.Errorf("image = %+v", i)
	}
	// Nothing newer: the row still says the tag is gone.
	c, rd = pinnedApp(t, "myapp", "myapp", "0.9.0")
	rd.mu.Lock()
	delete(rd.digests, "jessevl/myapp:0.9.0")
	rd.tags["jessevl/myapp"] = []string{"0.8.0"}
	rd.mu.Unlock()
	if i := checkOne(t, c, "myapp"); i.Available || i.Error != "The registry has no such image or tag." {
		t.Errorf("image = %+v", i)
	}
}
