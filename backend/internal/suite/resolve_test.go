// @file resolve_test.go
// @description Tests of the release a new install starts on: the newest plain release at or above the bundled minimum, the fallback to the minimum (with a note) when the registry fails or has nothing newer, and the tag that ends up in the installed compose file. A fake registry on httptest, never the internet.
package suite

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"yard/internal/updates"
)

// fakeRegistry serves one tag list for every repository, or an error status.
func fakeRegistry(t *testing.T, status int, tags ...string) *updates.Registry {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/tags/list") {
			http.NotFound(w, r)
			return
		}
		if status != 0 {
			http.Error(w, "nope", status)
			return
		}
		quoted := make([]string, len(tags))
		for i, tg := range tags {
			quoted[i] = fmt.Sprintf("%q", tg)
		}
		fmt.Fprintf(w, `{"name":"x","tags":[%s]}`, strings.Join(quoted, ","))
	}))
	t.Cleanup(srv.Close)
	return &updates.Registry{BaseURL: func(string) string { return srv.URL }}
}

func TestResolvePicksTheHighestPlainReleaseAtOrAboveTheMinimum(t *testing.T) {
	noisy := []string{"latest", "0.1.0", "0.3.19", "0.3.20", "v0.5.0", "0.4.0-rc1", "0.4.0-beta.2", "sha-1a2b3c4", "0.3", "main", "0.3.12", "0.0.9"}
	h := newHarnessWith(t, nil, fakeRegistry(t, 0, noisy...))
	a, _ := Find("harbour")
	tag, note, err := h.svc.Resolve(context.Background(), a)
	if err != nil || tag != "0.3.20" || note != "" {
		t.Errorf("tag %q note %q err %v, want 0.3.20", tag, note, err)
	}
}

func TestResolveFallsBackToTheMinimum(t *testing.T) {
	a, _ := Find("harbour")
	min, _ := a.Version()
	for name, reg := range map[string]*updates.Registry{
		"error":       fakeRegistry(t, http.StatusInternalServerError),
		"older":       fakeRegistry(t, 0, "0.0.5", "latest", "v9.0.0"),
		"no tags":     fakeRegistry(t, 0),
		"no registry": nil,
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarnessWith(t, nil, reg)
			tag, note, err := h.svc.Resolve(context.Background(), a)
			if err != nil || tag != min {
				t.Fatalf("tag %q err %v, want %s", tag, err, min)
			}
			if !strings.Contains(note, min) {
				t.Errorf("note %q does not say which version was installed", note)
			}
		})
	}
}

func TestInstallWritesTheResolvedTagIntoTheCompose(t *testing.T) {
	app := newFakeApp(t, okAnswer)
	h := newHarnessWith(t, map[string]int{"harbour": app.port()}, fakeRegistry(t, 0, "0.1.0", "0.7.3", "latest"))
	h.installApp(t, "harbour")
	b, err := os.ReadFile(filepath.Join(h.root, "srv", "yard", "apps", "harbour", "compose.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "image: ghcr.io/jessevl/harbour:0.7.3\n") || strings.Contains(string(b), ":latest") {
		t.Errorf("compose does not carry the resolved tag:\n%s", b)
	}
}

func TestInstallFallsBackAndSaysSo(t *testing.T) {
	app := newFakeApp(t, okAnswer)
	h := newHarnessWith(t, map[string]int{"harbour": app.port()}, fakeRegistry(t, http.StatusBadGateway))
	a, _ := Find("harbour")
	bundledVersion, err := a.Version()
	if err != nil {
		t.Fatal(err)
	}
	res := h.do("POST", "/api/yard/suite/harbour/install", h.admin, installBody())
	if res.Code != http.StatusAccepted || !strings.Contains(res.Body.String(), `"version":"`+bundledVersion+`"`) || !strings.Contains(res.Body.String(), "Could not find the newest Harbour release") {
		t.Fatalf("install = %d: %s", res.Code, res.Body)
	}
}

// A local suite registry: the tag lookup asks it, under the overridden namespace, and the compose file Yard
// writes names its image.
func TestSuiteRegistryOverridesTheRepository(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		fmt.Fprint(w, `{"name":"x","tags":["0.1.0","0.9.1","latest"]}`)
	}))
	t.Cleanup(srv.Close)
	reg := &updates.Registry{BaseURL: func(string) string { return srv.URL }}
	app := newFakeApp(t, okAnswer)
	h := newHarnessWith(t, map[string]int{"harbour": app.port()}, reg)
	h.svc.opts.RepoPrefix = "localhost:5000/jessevl"
	a, _ := Find("harbour")
	if tag, _, err := h.svc.Resolve(context.Background(), a); err != nil || tag != "0.9.1" {
		t.Fatalf("tag %q err %v", tag, err)
	}
	if len(paths) != 1 || paths[0] != "/v2/jessevl/harbour/tags/list" {
		t.Errorf("registry asked %v, want /v2/jessevl/harbour/tags/list", paths)
	}
	h.installApp(t, "harbour")
	b, err := os.ReadFile(filepath.Join(h.root, "srv", "yard", "apps", "harbour", "compose.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "image: localhost:5000/jessevl/harbour:0.9.1\n") || strings.Contains(string(b), "ghcr.io") {
		t.Errorf("compose does not carry the local image:\n%s", b)
	}
	if got := h.svc.repo(a); got != "localhost:5000/jessevl/harbour" {
		t.Errorf("repo = %q", got)
	}
}
