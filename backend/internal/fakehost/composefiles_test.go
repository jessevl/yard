// @file composefiles_test.go
// @description The example box's compose files: every managed app has one that parses as compose with its services and images, secrets become variables with a value in .env, and the History image of the seeded update is an image the box still has.
package fakehost

import (
	"context"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"
)

func TestEveryManagedAppHasAComposeFile(t *testing.T) {
	files := ExampleFiles()
	if len(files) != 9 {
		t.Fatalf("files = %d, want the nine managed apps", len(files))
	}
	for _, f := range files {
		var doc struct {
			Services map[string]struct {
				Image string `yaml:"image"`
			} `yaml:"services"`
		}
		if err := yaml.Unmarshal([]byte(f.Compose), &doc); err != nil || len(doc.Services) == 0 {
			t.Errorf("%s: %v\n%s", f.Slug, err, f.Compose)
		}
		for name, s := range doc.Services {
			if s.Image == "" {
				t.Errorf("%s/%s has no image", f.Slug, name)
			}
		}
	}
	for _, f := range files {
		if f.Slug == "immich" && (!strings.Contains(f.Compose, "DB_PASSWORD: ${DB_PASSWORD}") || !strings.Contains(f.Env, "DB_PASSWORD=")) {
			t.Errorf("immich secrets are not variables:\n%s\n%s", f.Compose, f.Env)
		}
	}
}

func TestTheOlderDriftImageExists(t *testing.T) {
	d := newDocker(time.Now)
	imgs, _ := d.Images(context.Background())
	want := ImageID("ghcr.io/jessevl/drift:2.4.0")
	for _, i := range imgs {
		if i.ID == want {
			return
		}
	}
	t.Error("drift 2.4.0 is not among the box's images")
}
