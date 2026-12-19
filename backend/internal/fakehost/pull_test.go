// @file pull_test.go
// @description A pull moves a moved tag to its newer image, a container keeps its old image until it is recreated, and the old image stays for a rollback.
package fakehost

import (
	"context"

	"testing"
	"yard/internal/hostexec"
)

func TestPullMovesTagButNotRunningContainer(t *testing.T) {
	d := New(fixed, hostexec.Options{}).Docker
	ctx := context.Background()
	var before, name string
	for _, s := range d.list() {
		if s.image == "docker.io/jellyfin/jellyfin:10.11.2" {
			before, name = s.runID(), s.project
		}
	}
	if before == "" {
		t.Fatal("no jellyfin in the catalog")
	}
	d.pull(name)
	for _, s := range d.list() {
		if s.project == name && s.image == "docker.io/jellyfin/jellyfin:10.11.2" && s.runID() != before {
			t.Fatal("a pull must not change a running container")
		}
	}
	if d.currentID("docker.io/jellyfin/jellyfin:10.11.2") == before {
		t.Fatal("the tag should point at a new image")
	}
	imgs, _ := d.Images(ctx)
	var oldKept, newTagged bool
	for _, im := range imgs {
		if im.ID == before && len(im.RepoTags) == 0 {
			oldKept = true
		}
		if im.ID == d.currentID("docker.io/jellyfin/jellyfin:10.11.2") && len(im.RepoTags) == 1 {
			newTagged = true
		}
	}
	if !oldKept || !newTagged {
		t.Fatalf("old kept %v, new tagged %v", oldKept, newTagged)
	}
}
