// @file registry.go
// @description The example box's image registry and its labels: every image says what version it is, where its source lives, and a few floating tags have moved to a newer version, so Updates shows "2.4.1 to 2.5.0" with a What's new link instead of two digests.
//
// The registry is a small in-process http.RoundTripper (no sockets, no internet): manifest, config blob and tag list for the images the box runs.
// Used by: Docker.imageList and InspectImage (labels), internal/host (Host.Registry) and internal/server/registries.go (the update checker's client on the example box).
package fakehost

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
)

// imageNote is what an image says about itself in its OCI labels. Moved is the version the tag points at now, when the
// box has not pulled it yet.
type imageNote struct {
	Version string
	Moved   string
	Source  string
	URL     string
}

// imageNotes are keyed by "repo:tag" without the registry host and without Docker's "library/" prefix. An image not
// listed says the version its tag says (without a leading "v") and, on ghcr.io, a GitHub source.
var imageNotes = map[string]imageNote{
	"jessevl/drift:2.4.1":                     {Version: "2.4.1", Moved: "2.5.0", Source: "https://github.com/jessevl/drift", URL: "https://github.com/jessevl/drift"},
	"valkey/valkey:8-bookworm":                {Version: "8.1.3", Moved: "8.1.4", Source: "https://github.com/valkey-io/valkey", URL: "https://valkey.io"},
	"postgres:16":                             {Version: "16.9", Moved: "16.10", Source: "https://github.com/docker-library/postgres", URL: "https://www.postgresql.org"},
	"redis:7.4":                               {Version: "7.4.4", Moved: "7.4.5", Source: "https://github.com/redis/redis", URL: "https://redis.io"},
	"gotenberg/gotenberg:8.20":                {Version: "8.20.0", Moved: "8.20.1", Source: "https://github.com/gotenberg/gotenberg", URL: "https://gotenberg.dev"},
	"jellyfin/jellyfin:10.11.2":               {Version: "10.11.2", Moved: "10.11.3", Source: "https://github.com/jellyfin/jellyfin", URL: "https://jellyfin.org"},
	"adguard/adguardhome:v0.107.67":           {Version: "0.107.67", Source: "https://github.com/AdguardTeam/AdGuardHome", URL: "https://adguard.com/adguard-home.html"},
	"vaultwarden/server:1.34.3":               {Version: "1.34.3", Source: "https://github.com/dani-garcia/vaultwarden"},
	"louislam/uptime-kuma:2.0.2":              {Version: "2.0.2", Source: "https://github.com/louislam/uptime-kuma"},
	"containrrr/watchtower:latest":            {Version: "1.7.1", Source: "https://github.com/containrrr/watchtower"},
	"portainer/portainer-ce:2.19.4":           {Version: "2.19.4", Source: "https://github.com/portainer/portainer"},
	"eclipse-mosquitto:2.0.22":                {Version: "2.0.22", Source: "https://github.com/eclipse-mosquitto/mosquitto"},
	"immich-app/postgres:14-vectorchord0.4.3": {Version: "14.19-vectorchord0.4.3", Source: "https://github.com/immich-app/immich"},
}

// noteKey drops the registry host and Docker's "library/" so "docker.io/library/postgres:16" and the registry's
// "library/postgres" with tag "16" meet in one key.
func noteKey(ref string) string {
	ref = strings.TrimPrefix(ref, "docker.io/")
	if head, rest, ok := strings.Cut(ref, "/"); ok && strings.ContainsAny(head, ".:") {
		ref = rest
	}
	return strings.TrimPrefix(ref, "library/")
}

func noteOf(ref string) imageNote {
	key := noteKey(ref)
	if n, ok := imageNotes[key]; ok {
		return n
	}
	_, tag, _ := strings.Cut(key, ":")
	n := imageNote{Version: strings.TrimPrefix(tag, "v")}
	if strings.HasPrefix(ref, "ghcr.io/") {
		repo, _, _ := strings.Cut(strings.TrimPrefix(ref, "ghcr.io/"), ":")
		n.Source = "https://github.com/" + repo
	}
	return n
}

// imageLabels are the OCI labels the image at ref carries on the box.
func imageLabels(ref string) map[string]string {
	n := noteOf(ref)
	out := map[string]string{}
	if n.Version != "" {
		out["org.opencontainers.image.version"] = n.Version
	}
	if n.Source != "" {
		out["org.opencontainers.image.source"] = n.Source
	}
	if n.URL != "" {
		out["org.opencontainers.image.url"] = n.URL
	}
	return out
}

// knownRefs are the references of every image the box has.
func (d *Docker) knownRefs() []string {
	var refs []string
	for ref := range d.images {
		refs = append(refs, ref)
	}
	for _, s := range d.list() {
		refs = append(refs, s.image)
	}
	for _, e := range extraImages {
		if e.ref != "" {
			refs = append(refs, e.ref)
		}
	}
	return refs
}

// Registry is the box's view of the image registries, as an http.RoundTripper for updates.Registry.HTTP. Its base URL
// can be anything: the host is not looked at.
func (d *Docker) Registry() http.RoundTripper { return registryTransport{d: d} }

type registryTransport struct{ d *Docker }

func (t registryTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	rec := httptest.NewRecorder()
	t.d.serveRegistry(rec, req)
	resp := rec.Result()
	resp.Request = req
	return resp, nil
}

func digestOf(kind, ref string) string { return "sha256:" + hexID(kind, ref) }

func (d *Docker) serveRegistry(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/v2/")
	switch {
	case strings.Contains(path, "/manifests/"):
		repo, tag, _ := strings.Cut(path, "/manifests/")
		d.serveManifest(w, r, repo, tag)
	case strings.Contains(path, "/blobs/"):
		_, blob, _ := strings.Cut(path, "/blobs/")
		d.serveConfig(w, blob)
	case strings.HasSuffix(path, "/tags/list"):
		d.serveTags(w, strings.TrimSuffix(path, "/tags/list"))
	default:
		http.NotFound(w, r)
	}
}

// refFor finds the box's image for a registry repository and tag.
func (d *Docker) refFor(repo, tag string) (string, bool) {
	key := noteKey(repo + ":" + tag)
	for _, ref := range d.knownRefs() {
		if noteKey(ref) == key {
			return ref, true
		}
	}
	return "", false
}

// manifestDigest is what the tag points at: the digest the box holds, or a new one when the tag has moved.
func manifestDigest(ref string) string {
	if noteOf(ref).Moved != "" {
		return digestOf("digest-moved", ref)
	}
	return digestOf("digest", ref)
}

func (d *Docker) serveManifest(w http.ResponseWriter, r *http.Request, repo, tag string) {
	ref, ok := d.refFor(repo, tag)
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.oci.image.manifest.v1+json")
	w.Header().Set("Docker-Content-Digest", manifestDigest(ref))
	if r.Method == http.MethodHead {
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"schemaVersion": 2, "config": map[string]string{"digest": digestOf("config", ref)}})
}

// serveConfig answers the config blob the manifest names; the labels are those of the version the tag points at now.
func (d *Docker) serveConfig(w http.ResponseWriter, blob string) {
	for _, ref := range d.knownRefs() {
		if digestOf("config", ref) != blob {
			continue
		}
		labels := imageLabels(ref)
		if n := noteOf(ref); n.Moved != "" {
			labels["org.opencontainers.image.version"] = n.Moved
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"created": "2026-11-24T09:12:00Z", "config": map[string]any{"Labels": labels}})
		return
	}
	http.Error(w, "unknown blob", http.StatusNotFound)
}

// serveTags lists the tags a repository has: those the box holds and, for a versioned tag, the next patch and minor.
func (d *Docker) serveTags(w http.ResponseWriter, repo string) {
	tags := []string{}
	for _, ref := range d.knownRefs() {
		key := noteKey(ref)
		name, tag, _ := strings.Cut(key, ":")
		if name != strings.TrimPrefix(repo, "library/") {
			continue
		}
		tags = append(tags, tag)
		if next := bumpTag(tag); next != "" {
			tags = append(tags, next)
		}
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"name": repo, "tags": tags})
}

// bumpTag raises the last numeric part of a dotted tag ("2.4.1" gives "2.4.2", "v1.131.3" gives "v1.131.4"); "" for a tag with no dots.
func bumpTag(tag string) string {
	prefix := ""
	if strings.HasPrefix(tag, "v") {
		prefix, tag = "v", tag[1:]
	}
	parts := strings.Split(tag, ".")
	if len(parts) < 3 {
		return ""
	}
	n, err := strconv.Atoi(parts[len(parts)-1])
	if err != nil {
		return ""
	}
	parts[len(parts)-1] = strconv.Itoa(n + 1)
	return prefix + strings.Join(parts, ".")
}
