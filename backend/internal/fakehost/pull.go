// @file pull.go
// @description The example box's `docker compose pull`: a tag whose registry entry has moved (registry.go) becomes the newer image on the box, the old one stays untagged so a rollback to it by ID works, and a container runs the newer image only once it is recreated. Without this an update on the example box would finish and still show the same version.
// Used by: local.go (the pull command), docker.go (image list, container image IDs) and compose.go (recreate on a new ID).
package fakehost

import (
	"strings"

	"yard/internal/docker"
)

// pinned is true for a reference that names an image by ID (a rollback's pin).
func pinned(ref string) bool { return strings.HasPrefix(ref, "sha256:") }

// baseID is the ID of the image at ref as the box first had it.
func baseID(ref string) string {
	if pinned(ref) {
		return ref
	}
	return "sha256:" + hexID("image", ref)
}

// currentID is the ID the tag at ref has now: the pulled image when the tag has been pulled.
func (d *Docker) currentID(ref string) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.pulled[ref] {
		return "sha256:" + hexID("image", ref+"@new")
	}
	return baseID(ref)
}

// runID is the image ID a container runs: what it was created from, not what its tag points at now.
func (s spec) runID() string {
	if s.runImage != "" {
		return s.runImage
	}
	return baseID(s.image)
}

// pull moves every moved tag of the project's services to its newer image.
func (d *Docker) pull(project string) {
	for _, s := range d.list() {
		if s.project != project || pinned(s.image) || noteOf(s.image).Moved == "" {
			continue
		}
		d.mu.Lock()
		if d.pulled == nil {
			d.pulled = map[string]bool{}
		}
		d.pulled[s.image] = true
		d.mu.Unlock()
	}
}

// pulledImage is the newer image of a tag that was pulled, next to the old one that lost its tag.
func pulledImage(base docker.Image, ref string) (newer, older docker.Image) {
	n := noteOf(ref)
	name, _, _ := strings.Cut(ref, ":")
	newer, older = base, base
	newer.ID = "sha256:" + hexID("image", ref+"@new")
	newer.RepoDigests = []string{name + "@" + digestOf("digest-moved", ref)}
	newer.Labels = imageLabels(ref)
	newer.Labels["org.opencontainers.image.version"] = n.Moved
	older.RepoTags = []string{}
	return newer, older
}

func (d *Docker) isPulled(ref string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.pulled[ref]
}
