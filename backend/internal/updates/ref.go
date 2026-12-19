// @file ref.go
// @description Parses image references the way Docker does (registry, repository, tag, digest) and the repository part of the RepoDigests an image carries.
// Used by: registry checks (check.go) and the update flow (flow.go).
//
// The registry is whatever the reference names: Docker Hub only when it names none. Nothing here knows a specific
// registry beyond Docker Hub's two aliases and its API host, because the reference is the only source of truth.
package updates

import (
	"fmt"
	"regexp"
	"strings"
)

// DockerHub is the canonical name of Docker's default registry.
const DockerHub = "docker.io"

// Ref is a parsed image reference.
type Ref struct {
	// Registry is the host (with port) the images live on: "docker.io", "ghcr.io", "nas.lan:5000".
	Registry string
	// Repo is the repository path: "library/nginx", "immich-app/immich-server".
	Repo string
	// Tag is empty when the reference has none (Docker then means "latest").
	Tag string
	// Digest is "sha256:…" when the reference pins one.
	Digest string
}

var (
	tagRe    = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$`)
	digestRe = regexp.MustCompile(`^[a-z0-9]+:[a-fA-F0-9]{32,}$`)
	repoRe   = regexp.MustCompile(`^[a-z0-9]+(?:(?:[._]|__|-+)[a-z0-9]+)*(?:/[a-z0-9]+(?:(?:[._]|__|-+)[a-z0-9]+)*)*$`)
)

// ParseRef parses "nginx", "nginx:1.27", "ghcr.io/org/app:v1@sha256:…" and the like. An image ID ("sha256:…" with no
// repository) is an error: there is no registry to ask about it.
func ParseRef(s string) (Ref, error) {
	orig := s
	if s == "" || strings.ContainsAny(s, " \t\n") {
		return Ref{}, fmt.Errorf("image reference %q is not valid", orig)
	}
	var r Ref
	if i := strings.Index(s, "@"); i >= 0 {
		r.Digest = s[i+1:]
		s = s[:i]
		if !digestRe.MatchString(r.Digest) {
			return Ref{}, fmt.Errorf("image reference %q has a bad digest", orig)
		}
	}
	if i := strings.LastIndex(s, ":"); i >= 0 && !strings.Contains(s[i:], "/") {
		r.Tag = s[i+1:]
		s = s[:i]
		if !tagRe.MatchString(r.Tag) {
			return Ref{}, fmt.Errorf("image reference %q has a bad tag", orig)
		}
	}
	host, path := "", s
	if i := strings.Index(s, "/"); i >= 0 {
		first := s[:i]
		if strings.ContainsAny(first, ".:") || first == "localhost" {
			host, path = first, s[i+1:]
		}
	}
	switch host {
	case "", "docker.io", "index.docker.io", "registry-1.docker.io":
		host = DockerHub
		if !strings.Contains(path, "/") {
			path = "library/" + path
		}
	}
	if !repoRe.MatchString(path) {
		return Ref{}, fmt.Errorf("image reference %q has a bad repository name", orig)
	}
	if path == "library/sha256" && len(r.Tag) == 64 {
		return Ref{}, fmt.Errorf("%q is an image ID, which names no registry", orig)
	}
	r.Registry, r.Repo = host, path
	return r, nil
}

// APIHost is the host the registry's API answers on; Docker Hub's differs from its name.
func (r Ref) APIHost() string {
	if r.Registry == DockerHub {
		return "registry-1.docker.io"
	}
	return r.Registry
}

// Name is the repository with its registry: "docker.io/library/nginx".
func (r Ref) Name() string { return r.Registry + "/" + r.Repo }

// EffectiveTag is the tag Docker uses: "latest" when none is given.
func (r Ref) EffectiveTag() string {
	if r.Tag == "" {
		return "latest"
	}
	return r.Tag
}

// Pinned is true when the reference names a digest, which never changes and so is never "updated".
func (r Ref) Pinned() bool { return r.Digest != "" }

// String is the reference as people write it, with Docker Hub's defaults dropped.
func (r Ref) String() string {
	s := r.Repo
	if r.Registry != DockerHub {
		s = r.Registry + "/" + r.Repo
	} else {
		s = strings.TrimPrefix(s, "library/")
	}
	if r.Tag != "" {
		s += ":" + r.Tag
	}
	if r.Digest != "" {
		s += "@" + r.Digest
	}
	return s
}

// SameRepo reports whether two references name the same repository on the same registry.
func (r Ref) SameRepo(o Ref) bool { return r.Registry == o.Registry && r.Repo == o.Repo }
