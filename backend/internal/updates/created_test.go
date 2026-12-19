// @file created_test.go
// @description Registry.Created against an httptest registry: an index to a child manifest to the config blob, a plain manifest, and a config without a date.
package updates

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func createdRegistry(t *testing.T, config string, index bool) *Registry {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/v2/", func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		switch {
		case strings.HasSuffix(p, "/manifests/1.0") && index:
			w.Header().Set("Content-Type", "application/vnd.oci.image.index.v1+json")
			fmt.Fprint(w, `{"manifests":[{"digest":"sha256:amd","platform":{"os":"linux","architecture":"amd64"}},{"digest":"sha256:arm","platform":{"os":"linux","architecture":"arm64"}}]}`)
		case strings.HasSuffix(p, "/manifests/sha256:arm"), strings.HasSuffix(p, "/manifests/1.0"):
			w.Header().Set("Content-Type", "application/vnd.oci.image.manifest.v1+json")
			fmt.Fprint(w, `{"config":{"digest":"sha256:cfg"}}`)
		case strings.HasSuffix(p, "/blobs/sha256:cfg"):
			fmt.Fprint(w, config)
		default:
			http.NotFound(w, r)
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return &Registry{BaseURL: func(string) string { return srv.URL }, Platform: Platform{OS: "linux", Arch: "arm64"}}
}

func TestCreatedReadsTheConfigOfTheIndexChild(t *testing.T) {
	r := createdRegistry(t, `{"created":"2026-10-01T08:30:00.5Z","os":"linux"}`, true)
	ref, _ := ParseRef("ghcr.io/org/app:1.0")
	got, err := r.Created(context.Background(), ref)
	if err != nil || !got.Equal(time.Date(2026, 10, 1, 8, 30, 0, 500000000, time.UTC)) {
		t.Errorf("Created = %v, %v", got, err)
	}
}

func TestCreatedReadsAPlainManifest(t *testing.T) {
	r := createdRegistry(t, `{"created":"2026-09-01T00:00:00Z"}`, false)
	ref, _ := ParseRef("ghcr.io/org/app:1.0")
	if got, err := r.Created(context.Background(), ref); err != nil || got.Month() != time.September {
		t.Errorf("Created = %v, %v", got, err)
	}
}

func TestCreatedWithoutADateIsAnError(t *testing.T) {
	for _, cfg := range []string{`{}`, `{"created":"0001-01-01T00:00:00Z"}`, `not json`} {
		r := createdRegistry(t, cfg, true)
		ref, _ := ParseRef("ghcr.io/org/app:1.0")
		if got, err := r.Created(context.Background(), ref); err == nil {
			t.Errorf("config %q gave %v, want an error", cfg, got)
		}
	}
}

func TestCreatedForAMissingTag(t *testing.T) {
	r := createdRegistry(t, `{}`, true)
	ref, _ := ParseRef("ghcr.io/org/app:9.9")
	if _, err := r.Created(context.Background(), ref); err == nil {
		t.Error("want an error for an unknown tag")
	}
}

func TestVersionReadsTheImageLabel(t *testing.T) {
	r := createdRegistry(t, `{"config":{"Labels":{"org.opencontainers.image.version":" 2.5.0 "}}}`, true)
	ref, _ := ParseRef("ghcr.io/org/app:1.0")
	if got, err := r.Version(context.Background(), ref); err != nil || got != "2.5.0" {
		t.Errorf("Version = %q, %v", got, err)
	}
	r = createdRegistry(t, `{"config":{}}`, false)
	if got, err := r.Version(context.Background(), ref); err != nil || got != "" {
		t.Errorf("an image that does not say: Version = %q, %v", got, err)
	}
}
