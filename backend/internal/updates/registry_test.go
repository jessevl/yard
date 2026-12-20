// @file registry_test.go
// @description The registry client against httptest servers that behave like Docker Hub and ghcr.io: token challenge, HEAD digests, platform pick, tag pagination, errors. Never the real internet.
package updates

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

const indexDigest = "sha256:aaaa111111111111111111111111111111111111111111111111111111111111"

// fakeRegistry serves one repository behind a bearer-token challenge, like Docker Hub and ghcr.io do.
type fakeRegistry struct {
	srv       *httptest.Server
	tokens    atomic.Int32
	heads     atomic.Int32
	gets      atomic.Int32
	index     []byte
	noDigest  bool
	deny      bool
	tagPages  [][]string
	mu        sync.Mutex
	lastScope string
}

func newFakeRegistry(t *testing.T) *fakeRegistry {
	t.Helper()
	f := &fakeRegistry{}
	f.index, _ = os.ReadFile("testdata/index-nginx.json")
	mux := http.NewServeMux()
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		f.tokens.Add(1)
		f.mu.Lock()
		f.lastScope = r.URL.Query().Get("scope")
		f.mu.Unlock()
		if f.deny {
			http.Error(w, "denied", http.StatusUnauthorized)
			return
		}
		fmt.Fprint(w, `{"token":"t0k","expires_in":300}`)
	})
	mux.HandleFunc("/v2/", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer t0k" {
			w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Bearer realm="%s/token",service="reg.test"`, f.srv.URL))
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/library/nginx/manifests/latest"):
			if r.Method == http.MethodHead {
				f.heads.Add(1)
			} else {
				f.gets.Add(1)
			}
			w.Header().Set("Content-Type", "application/vnd.oci.image.index.v1+json")
			if !f.noDigest {
				w.Header().Set("Docker-Content-Digest", indexDigest)
			}
			if r.Method != http.MethodHead {
				_, _ = w.Write(f.index)
			}
		case strings.Contains(r.URL.Path, "/library/nginx/tags/list"):
			page := 0
			if p := r.URL.Query().Get("page"); p != "" {
				fmt.Sscan(p, &page)
			}
			if page+1 < len(f.tagPages) {
				w.Header().Set("Link", fmt.Sprintf(`</v2/library/nginx/tags/list?n=1000&page=%d>; rel="next"`, page+1))
			}
			fmt.Fprintf(w, `{"name":"library/nginx","tags":[%s]}`, quoteAll(f.tagPages[page]))
		default:
			http.NotFound(w, r)
		}
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func quoteAll(s []string) string {
	q := make([]string, len(s))
	for i, v := range s {
		q[i] = `"` + v + `"`
	}
	return strings.Join(q, ",")
}

func (f *fakeRegistry) registry() *Registry {
	return &Registry{BaseURL: func(string) string { return f.srv.URL }, Platform: Platform{OS: "linux", Arch: "arm64"}}
}

func TestDigestAnswersTheTokenChallengeOnce(t *testing.T) {
	f := newFakeRegistry(t)
	reg := f.registry()
	ref, _ := ParseRef("nginx:latest")
	for i := 0; i < 2; i++ {
		d, err := reg.Digest(context.Background(), ref)
		if err != nil || d != indexDigest {
			t.Fatalf("Digest = %q, %v", d, err)
		}
	}
	if f.tokens.Load() != 1 {
		t.Errorf("token requests = %d, want 1 (cached)", f.tokens.Load())
	}
	f.mu.Lock()
	scope := f.lastScope
	f.mu.Unlock()
	if scope != "repository:library/nginx:pull" {
		t.Errorf("scope = %q", scope)
	}
	if f.gets.Load() != 0 {
		t.Errorf("a digest check made %d GETs, want only HEADs", f.gets.Load())
	}
}

func TestResolvePlatformPicksTheChild(t *testing.T) {
	f := newFakeRegistry(t)
	ref, _ := ParseRef("nginx")
	res, err := f.registry().ResolvePlatform(context.Background(), ref)
	if err != nil {
		t.Fatal(err)
	}
	if res.Index != indexDigest || res.Platform != "sha256:"+strings.Repeat("3", 64) {
		t.Errorf("Resolved = %+v", res)
	}
}

func TestDigestHashesTheBodyWhenThereIsNoDigestHeader(t *testing.T) {
	f := newFakeRegistry(t)
	f.noDigest = true
	ref, _ := ParseRef("nginx")
	res, err := f.registry().ResolvePlatform(context.Background(), ref)
	if err != nil || !strings.HasPrefix(res.Index, "sha256:") || res.Index == indexDigest {
		t.Fatalf("Resolved = %+v, %v", res, err)
	}
	d, err := f.registry().Digest(context.Background(), ref)
	if err != nil || d != res.Index {
		t.Errorf("Digest without a header = %q, %v; want %q", d, err, res.Index)
	}
}

func TestDeniedAndMissing(t *testing.T) {
	f := newFakeRegistry(t)
	f.deny = true
	ref, _ := ParseRef("nginx")
	if _, err := f.registry().Digest(context.Background(), ref); !errors.Is(err, ErrUnauthorized) {
		t.Errorf("denied token: %v", err)
	}
	f2 := newFakeRegistry(t)
	other, _ := ParseRef("nginx:nope")
	if _, err := f2.registry().Digest(context.Background(), other); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing tag: %v", err)
	}
}

func TestTagsFollowPagination(t *testing.T) {
	f := newFakeRegistry(t)
	f.tagPages = [][]string{{"1.0", "1.1"}, {"1.2"}, {"2.0"}}
	ref, _ := ParseRef("nginx")
	tags, err := f.registry().Tags(context.Background(), ref)
	if err != nil || strings.Join(tags, ",") != "1.0,1.1,1.2,2.0" {
		t.Errorf("Tags = %v, %v", tags, err)
	}
}

func TestRegistryHostComesFromTheReference(t *testing.T) {
	f := newFakeRegistry(t)
	var asked []string
	reg := &Registry{BaseURL: func(host string) string { asked = append(asked, host); return f.srv.URL }}
	for _, image := range []string{"nginx", "ghcr.io/org/app", "nas.lan:5000/team/app"} {
		ref, _ := ParseRef(image + ":latest")
		// The fake serves only library/nginx, so the others 404; only the host asked matters here.
		_, _ = reg.Digest(context.Background(), ref)
	}
	set := map[string]bool{}
	for _, h := range asked {
		set[h] = true
	}
	if len(set) != 3 || !set["registry-1.docker.io"] || !set["ghcr.io"] || !set["nas.lan:5000"] {
		t.Errorf("registries asked = %v", set)
	}
}

// A registry on this machine is reached over plain HTTP, as Docker does, and any other over HTTPS.
func TestBaseUsesHTTPOnlyForLoopback(t *testing.T) {
	r := &Registry{}
	for host, want := range map[string]string{
		"localhost:5000":   "http://localhost:5000",
		"127.0.0.1:5001":   "http://127.0.0.1:5001",
		"[::1]:5000":       "http://[::1]:5000",
		"ghcr.io":          "https://ghcr.io",
		"nas.lan:5000":     "https://nas.lan:5000",
		"192.168.1.5:5000": "https://192.168.1.5:5000",
	} {
		if got := r.base(host); got != want {
			t.Errorf("base(%q) = %q, want %q", host, got, want)
		}
	}
}

func TestLayersOfTheImageForThisPlatform(t *testing.T) {
	const index = `{"manifests":[{"digest":"sha256:arm","platform":{"os":"linux","architecture":"arm64"}},{"digest":"sha256:amd","platform":{"os":"linux","architecture":"amd64"}}]}`
	// The same layer twice is downloaded once.
	const manifest = `{"config":{"size":9},"layers":[{"digest":"sha256:a","size":100},{"digest":"sha256:b","size":30},{"digest":"sha256:a","size":100}]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/me/app/manifests/1", "/v2/me/app/manifests/sha256:amd":
		case "/v2/me/single/manifests/1":
			fmt.Fprint(w, manifest)
			return
		default:
			http.NotFound(w, r)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/1") {
			w.Header().Set("Content-Type", "application/vnd.oci.image.index.v1+json")
			fmt.Fprint(w, index)
			return
		}
		w.Header().Set("Content-Type", "application/vnd.oci.image.manifest.v1+json")
		fmt.Fprint(w, manifest)
	}))
	t.Cleanup(srv.Close)
	reg := &Registry{BaseURL: func(string) string { return srv.URL }, Platform: Platform{OS: "linux", Arch: "amd64"}}
	for _, image := range []string{"reg.example/me/app:1", "reg.example/me/single:1"} {
		ref, err := ParseRef(image)
		if err != nil {
			t.Fatal(err)
		}
		got, err := reg.Layers(t.Context(), ref)
		if err != nil || len(got) != 2 || got[0] != (Layer{"sha256:a", 100}) || got[1] != (Layer{"sha256:b", 30}) {
			t.Errorf("%s: %v %v", image, got, err)
		}
	}
}
