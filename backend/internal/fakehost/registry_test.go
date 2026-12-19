// @file registry_test.go
// @description Tests that the example box's images carry version labels and that a moved tag shows as "2.4.1 to 2.5.0" to the update checker's own registry client, with a link to what changed, while an unmoved tag is up to date.
package fakehost

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"yard/internal/updates"
)

func TestImagesSayWhatVersionTheyAreAndTheRegistryHasNewerOnes(t *testing.T) {
	ctx := context.Background()
	d := newDocker2()
	imgs, _ := d.Images(ctx)
	held := map[string]string{} // repo:tag → the box's digest and label
	for _, img := range imgs {
		if len(img.RepoTags) == 0 {
			continue
		}
		if img.Labels["org.opencontainers.image.version"] == "" {
			t.Errorf("%s has no version label", img.RepoTags[0])
		}
		held[img.RepoTags[0]] = img.RepoDigests[0][strings.Index(img.RepoDigests[0], "@")+1:] + " " + img.Labels["org.opencontainers.image.version"] + " " + img.Labels["org.opencontainers.image.source"]
	}
	reg := &updates.Registry{HTTP: &http.Client{Transport: d.Registry()}, BaseURL: func(string) string { return "http://registry.example" }}

	drift, err := updates.ParseRef("ghcr.io/jessevl/drift:2.4.1")
	if err != nil {
		t.Fatal(err)
	}
	have := strings.Fields(held["ghcr.io/jessevl/drift:2.4.1"])
	if have[1] != "2.4.1" || have[2] != "https://github.com/jessevl/drift" {
		t.Fatalf("drift labels = %v", have)
	}
	digest, err := reg.Digest(ctx, drift)
	if err != nil || digest == have[0] {
		t.Fatalf("a moved tag must have a new digest: %q (held %s), %v", digest, have[0], err)
	}
	if v, err := reg.Version(ctx, drift); err != nil || v != "2.5.0" {
		t.Fatalf("newest version = %q, %v", v, err)
	}

	guard, _ := updates.ParseRef("docker.io/adguard/adguardhome:v0.107.67")
	same, err := reg.Digest(ctx, guard)
	if err != nil || same != strings.Fields(held["adguard/adguardhome:v0.107.67"])[0] {
		t.Fatalf("an unmoved tag must match the box's digest: %q, %v", same, err)
	}
}
