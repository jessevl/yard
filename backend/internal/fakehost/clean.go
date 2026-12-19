// @file clean.go
// @description The example box's image, network and volume inspect and removal, so the Docker pages' side panels and Clean up menu work in `make dev` and in tests.
// Used by: internal/apps handler tests, `make dev`.
//
// Removed things are remembered in Docker.gone and left out of the lists, so the pages show the result on their next read.
// The refusals match the engine's: an image or volume a container uses answers 409, as does a network with containers on it.
package fakehost

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"yard/internal/docker"
)

var _ docker.Cleaner = (*Docker)(nil)

func apiErr(status int, format string, args ...any) error {
	return &docker.APIError{Status: status, Message: fmt.Sprintf(format, args...)}
}

// imageOf finds an image by ID (full or 12+ character prefix, with or without "sha256:") or by one of its tags.
func (d *Docker) imageOf(ref string) (docker.Image, error) {
	bare := strings.TrimPrefix(ref, "sha256:")
	for _, img := range d.imageList() {
		id := strings.TrimPrefix(img.ID, "sha256:")
		if id == bare || (len(bare) >= 12 && strings.HasPrefix(id, bare)) {
			return img, nil
		}
		for _, t := range img.RepoTags {
			if t == ref {
				return img, nil
			}
		}
	}
	return docker.Image{}, apiErr(http.StatusNotFound, "No such image: %s", ref)
}

// usedBy lists the containers created from img.
func (d *Docker) usedBy(img docker.Image) []spec {
	var out []spec
	for _, s := range d.list() {
		if s.runID() == img.ID {
			out = append(out, s)
		}
	}
	return out
}

// InspectImage implements docker.Cleaner.
func (d *Docker) InspectImage(_ context.Context, ref string) (docker.ImageDetails, error) {
	img, err := d.imageOf(ref)
	if err != nil {
		return docker.ImageDetails{}, err
	}
	det := docker.ImageDetails{ID: img.ID, RepoTags: img.RepoTags, RepoDigests: img.RepoDigests, Size: img.Size,
		Created: time.Unix(img.Created, 0).UTC().Format(time.RFC3339), Architecture: "amd64", Os: "linux"}
	det.Config.Env = docker.MaskEnv([]string{"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin", "LANG=C.UTF-8"})
	det.Config.Cmd = []string{"/init"}
	det.Config.ExposedPorts = map[string]struct{}{}
	det.Config.Labels = map[string]string{}
	for _, s := range d.usedBy(img) {
		for _, p := range s.ports {
			det.Config.ExposedPorts[fmt.Sprintf("%d/%s", p.private, p.proto)] = struct{}{}
		}
	}
	if len(img.Labels) > 0 {
		det.Config.Labels = img.Labels // a pulled image says its newer version (pull.go)
	} else if len(img.RepoTags) > 0 {
		det.Config.Labels = imageLabels(img.RepoTags[0])
	}
	for i := 0; i < 5+int(img.Size/(300*mib)); i++ {
		det.RootFS.Layers = append(det.RootFS.Layers, "sha256:"+hexID("layer", fmt.Sprint(img.ID, i)))
	}
	return det, nil
}

// ImageHistory implements docker.Cleaner.
func (d *Docker) ImageHistory(_ context.Context, ref string) ([]docker.ImageLayer, error) {
	img, err := d.imageOf(ref)
	if err != nil {
		return nil, err
	}
	steps := []struct {
		by   string
		part int64 // share of the image size, in tenths
	}{
		{`CMD ["/init"]`, 0}, {"EXPOSE map[8080/tcp:{}]", 0}, {"COPY /app /app # buildkit", 4},
		{"RUN /bin/sh -c apt-get update && apt-get install -y --no-install-recommends ca-certificates # buildkit", 3},
		{"ENV LANG=C.UTF-8", 0}, {"ADD rootfs.tar.xz / # buildkit", 3},
	}
	out := make([]docker.ImageLayer, 0, len(steps))
	for i, s := range steps {
		l := docker.ImageLayer{ID: "<missing>", Created: img.Created - int64(i)*3600, CreatedBy: s.by, Size: img.Size / 10 * s.part, Tags: []string{}}
		if i == 0 {
			l.ID, l.Tags = img.ID, img.RepoTags
		}
		out = append(out, l)
	}
	return out, nil
}

// RemoveImage implements docker.Cleaner.
func (d *Docker) RemoveImage(_ context.Context, ref string) error {
	img, err := d.imageOf(ref)
	if err != nil {
		return err
	}
	if used := d.usedBy(img); len(used) > 0 {
		return apiErr(http.StatusConflict, "conflict: unable to delete %s (cannot be forced) - image is being used by running container %s",
			shortID(img.ID), hexID("container", used[0].name)[:12])
	}
	d.mu.Lock()
	d.gone["image:"+img.ID] = true
	d.mu.Unlock()
	return nil
}

func shortID(id string) string { return strings.TrimPrefix(id, "sha256:")[:12] }

func (d *Docker) networkOf(id string) (docker.Network, error) {
	nets, _ := d.Networks(context.Background())
	for _, n := range nets {
		if n.ID == id || n.Name == id || (len(id) >= 12 && strings.HasPrefix(n.ID, id)) {
			return n, nil
		}
	}
	return docker.Network{}, apiErr(http.StatusNotFound, "network %s not found", id)
}

// InspectNetwork implements docker.Cleaner.
func (d *Docker) InspectNetwork(_ context.Context, id string) (docker.NetworkDetails, error) {
	n, err := d.networkOf(id)
	if err != nil {
		return docker.NetworkDetails{}, err
	}
	out := docker.NetworkDetails{Network: n, Containers: map[string]docker.NetworkEndpoint{}}
	for _, s := range d.list() {
		if s.network != n.Name || s.down() {
			continue
		}
		ep := d.endpoints(s)[s.network]
		if ep.IPAddress == "" {
			continue
		}
		out.Containers[hexID("container", s.name)] = docker.NetworkEndpoint{Name: s.name, EndpointID: ep.EndpointID,
			MacAddress: ep.MacAddress, IPv4Address: fmt.Sprintf("%s/%d", ep.IPAddress, ep.IPPrefixLen)}
	}
	return out, nil
}

// RemoveNetwork implements docker.Cleaner.
func (d *Docker) RemoveNetwork(_ context.Context, id string) error {
	n, err := d.networkOf(id)
	if err != nil {
		return err
	}
	switch n.Name {
	case "bridge", "host", "none":
		return apiErr(http.StatusForbidden, "%s is a pre-defined network and cannot be removed", n.Name)
	}
	for _, s := range d.list() {
		if s.network == n.Name {
			return apiErr(http.StatusForbidden, "error while removing network: network %s id %s has active endpoints", n.Name, n.ID)
		}
	}
	d.mu.Lock()
	d.gone["network:"+n.Name] = true
	d.mu.Unlock()
	return nil
}

// RemoveVolume implements docker.Cleaner.
func (d *Docker) RemoveVolume(_ context.Context, name string) error {
	found := false
	for _, v := range d.volumeList(false) {
		found = found || v.Name == name
	}
	if !found {
		return apiErr(http.StatusNotFound, "get %s: no such volume", name)
	}
	if n := d.mounted()[name]; n > 0 {
		return apiErr(http.StatusConflict, "remove %s: volume is in use - [%s]", name, d.mounter(name))
	}
	d.mu.Lock()
	d.gone["volume:"+name] = true
	d.mu.Unlock()
	return nil
}

// PruneBuildCache implements docker.Cleaner.
func (d *Docker) PruneBuildCache(context.Context) (int64, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.cache {
		return 0, nil
	}
	d.cache = true
	var freed int64
	for _, b := range buildCache {
		if !b.inUse {
			freed += b.mib * mib
		}
	}
	return freed, nil
}

// mounter is the ID of a container that mounts the volume, as the engine names one in its refusal.
func (d *Docker) mounter(volume string) string {
	for _, s := range d.list() {
		for _, m := range s.mounts {
			if m.src == volume {
				return hexID("container", s.name)
			}
		}
	}
	return ""
}
