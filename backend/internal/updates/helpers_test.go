// @file helpers_test.go
// @description Test doubles shared by the updates tests: a Docker engine with a few containers and images, and a registry that serves digests and tags for any repository.
package updates

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/docker"
)

// engine is a docker.Engine with just the calls the updates package makes.
type engine struct {
	docker.Engine
	mu         sync.Mutex
	containers []docker.Container
	images     []docker.Image
}

func (e *engine) Containers(context.Context) ([]docker.Container, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]docker.Container(nil), e.containers...), nil
}

func (e *engine) Images(context.Context) ([]docker.Image, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]docker.Image(nil), e.images...), nil
}

func (e *engine) set(cs []docker.Container, imgs []docker.Image) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.containers, e.images = cs, imgs
}

// ctr makes a container of a managed app.
func ctr(slug, service, image, imageID, state, health string) docker.Container {
	status := "Up 2 hours"
	if health != "" {
		status += " (" + health + ")"
	}
	return docker.Container{
		ID: slug + "-" + service + "-1", Names: []string{"/" + slug + "-" + service + "-1"}, Image: image, ImageID: imageID,
		State: state, Status: status,
		Labels: map[string]string{
			docker.LabelProject: slug, docker.LabelService: service, docker.LabelWorkingDir: docker.AppsDir + "/" + slug,
			docker.LabelConfigFiles: docker.AppsDir + "/" + slug + "/compose.yml",
		},
	}
}

func digest(c string) string { return "sha256:" + strings.Repeat(c, 64) }

// registryDouble serves digests and tags for any repository, behind the usual anonymous token challenge.
type registryDouble struct {
	srv *httptest.Server
	mu  sync.Mutex
	// digests maps "repo:tag" (repo as in the registry path, "library/postgres") to the digest the tag points at.
	digests map[string]string
	tags    map[string][]string
	heads   int
}

func newRegistryDouble(t *testing.T) *registryDouble {
	t.Helper()
	r := &registryDouble{digests: map[string]string{}, tags: map[string][]string{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/token", func(w http.ResponseWriter, req *http.Request) { fmt.Fprint(w, `{"token":"t0k"}`) })
	mux.HandleFunc("/v2/", func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("Authorization") != "Bearer t0k" {
			w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Bearer realm="%s/token",service="double"`, r.srv.URL))
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		path := strings.TrimPrefix(req.URL.Path, "/v2/")
		r.mu.Lock()
		defer r.mu.Unlock()
		if repo, tag, ok := strings.Cut(path, "/manifests/"); ok {
			d, found := r.digests[repo+":"+tag]
			if !found {
				http.NotFound(w, req)
				return
			}
			if req.Method == http.MethodHead {
				r.heads++
			}
			w.Header().Set("Content-Type", "application/vnd.oci.image.manifest.v1+json")
			w.Header().Set("Docker-Content-Digest", d)
			if req.Method != http.MethodHead {
				fmt.Fprint(w, `{"schemaVersion":2}`)
			}
			return
		}
		if repo, _, ok := strings.Cut(path, "/tags/list"); ok {
			tags := r.tags[repo]
			q := make([]string, len(tags))
			for i, v := range tags {
				q[i] = `"` + v + `"`
			}
			fmt.Fprintf(w, `{"name":%q,"tags":[%s]}`, repo, strings.Join(q, ","))
			return
		}
		http.NotFound(w, req)
	})
	r.srv = httptest.NewServer(mux)
	t.Cleanup(r.srv.Close)
	return r
}

func (r *registryDouble) point(repoTag, d string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.digests[repoTag] = d
}

func (r *registryDouble) registry() *Registry {
	return &Registry{BaseURL: func(string) string { return r.srv.URL }, Platform: Platform{OS: "linux", Arch: "amd64"}}
}

// addAppRecord gives an app the record deploy would have written, which is where its update policy lives.
func addAppRecord(t *testing.T, app core.App, slug string) {
	t.Helper()
	col, err := app.FindCachedCollectionByNameOrId(AppsCollection)
	if err != nil {
		t.Fatal(err)
	}
	r := core.NewRecord(col)
	r.Set("name", slug)
	r.Set("slug", slug)
	r.Set("source", "compose")
	r.Set("state", "deployed")
	r.Set("project", slug)
	if err := app.Save(r); err != nil {
		t.Fatal(err)
	}
}
