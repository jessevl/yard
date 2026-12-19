// @file clean_test.go
// @description Tests the example box's image, network and volume inspect and removal: the engine's refusals, and that removed things leave the lists.
package fakehost

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"yard/internal/docker"
	"yard/internal/hostexec"
)

func newDocker2() *Docker { return New(fixed, hostexec.Options{}).Docker }

func statusOf(err error) int {
	var api *docker.APIError
	if errors.As(err, &api) {
		return api.Status
	}
	return 0
}

func TestRemoveImageRefusesInUseAndRemovesUnused(t *testing.T) {
	ctx := context.Background()
	d := newDocker2()
	imgs, _ := d.Images(ctx)
	var inUse, unused docker.Image
	cs, _ := d.Containers(ctx)
	used := map[string]bool{}
	for _, c := range cs {
		used[c.ImageID] = true
	}
	for _, i := range imgs {
		if used[i.ID] && inUse.ID == "" {
			inUse = i
		}
		if !used[i.ID] && len(i.RepoTags) > 0 && unused.ID == "" {
			unused = i
		}
	}
	if err := d.RemoveImage(ctx, inUse.ID); statusOf(err) != http.StatusConflict {
		t.Errorf("in use image = %v, want 409", err)
	}
	if err := d.RemoveImage(ctx, unused.RepoTags[0]); err != nil {
		t.Fatal(err)
	}
	after, _ := d.Images(ctx)
	if len(after) != len(imgs)-1 {
		t.Errorf("%d images after removing one of %d", len(after), len(imgs))
	}
	if err := d.RemoveImage(ctx, unused.ID); statusOf(err) != http.StatusNotFound {
		t.Errorf("removing it twice = %v, want 404", err)
	}
}

func TestDanglingImageIDsSurviveOtherRemovals(t *testing.T) {
	ctx := context.Background()
	d := newDocker2()
	before, _ := d.Images(ctx)
	dangling := map[string]bool{}
	for _, i := range before {
		if i.Dangling() {
			dangling[i.ID] = true
		}
	}
	if err := d.RemoveImage(ctx, "alpine:3.20"); err != nil {
		t.Fatal(err)
	}
	after, _ := d.Images(ctx)
	n := 0
	for _, i := range after {
		if i.Dangling() {
			n++
			if !dangling[i.ID] {
				t.Errorf("dangling image %s changed its ID", i.ID)
			}
		}
	}
	if n != len(dangling) {
		t.Errorf("%d dangling images, want %d", n, len(dangling))
	}
}

func TestInspectImageAndHistory(t *testing.T) {
	ctx := context.Background()
	d := newDocker2()
	det, err := d.InspectImage(ctx, "ghcr.io/jessevl/drift:2.4.1")
	if err != nil {
		t.Fatal(err)
	}
	if len(det.RepoTags) != 1 || len(det.RootFS.Layers) < 5 || det.Config.Labels["org.opencontainers.image.source"] == "" {
		t.Errorf("details = %+v", det)
	}
	h, err := d.ImageHistory(ctx, det.ID)
	if err != nil || len(h) < 5 || h[0].ID != det.ID {
		t.Errorf("history = %+v, %v", h, err)
	}
	if _, err := d.InspectImage(ctx, "nope:1"); statusOf(err) != http.StatusNotFound {
		t.Errorf("unknown image = %v", err)
	}
}

func TestNetworksVolumesAndBuildCache(t *testing.T) {
	ctx := context.Background()
	d := newDocker2()
	if err := d.RemoveNetwork(ctx, "bridge"); statusOf(err) != http.StatusForbidden {
		t.Errorf("bridge = %v, want 403", err)
	}
	if err := d.RemoveNetwork(ctx, "immich_default"); err == nil {
		t.Error("a network with containers was removed")
	}
	det, err := d.InspectNetwork(ctx, "immich_default")
	if err != nil || len(det.Containers) != 4 {
		t.Fatalf("immich_default = %d containers, %v", len(det.Containers), err)
	}
	for _, ep := range det.Containers {
		if ep.IPv4Address == "" || ep.Name == "" {
			t.Errorf("endpoint = %+v", ep)
		}
	}
	if err := d.RemoveNetwork(ctx, strayNetwork.name); err != nil {
		t.Fatal(err)
	}
	if nets, _ := d.Networks(ctx); len(nets) != 6 {
		t.Errorf("%d networks after removing the stray one", len(nets))
	}

	if err := d.RemoveVolume(ctx, "paperless_media"); statusOf(err) != http.StatusConflict {
		t.Errorf("mounted volume = %v, want 409", err)
	}
	if err := d.RemoveVolume(ctx, "nextcloud_data"); err != nil {
		t.Fatal(err)
	}
	if err := d.RemoveVolume(ctx, "nextcloud_data"); statusOf(err) != http.StatusNotFound {
		t.Errorf("twice = %v, want 404", err)
	}
	// Removing a container frees its volumes for removal, as on an engine.
	if err := d.RemoveContainer(ctx, "uptime-kuma-uptime-kuma-1", docker.RemoveOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	if err := d.RemoveVolume(ctx, "uptime-kuma_data"); err != nil {
		t.Errorf("volume of a removed container = %v", err)
	}

	df, _ := d.DiskUsage(ctx)
	if len(df.BuildCache) != 4 {
		t.Fatalf("build cache = %d records", len(df.BuildCache))
	}
	freed, err := d.PruneBuildCache(ctx)
	if err != nil || freed != (740+12+168)<<20 {
		t.Errorf("freed = %d, %v", freed, err)
	}
	if df, _ = d.DiskUsage(ctx); len(df.BuildCache) != 1 || !df.BuildCache[0].InUse {
		t.Errorf("build cache after = %+v, want the one in use", df.BuildCache)
	}
}
