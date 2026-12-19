// @file imagetag_test.go
// @description Golden before/after of the image-tag edit and the cases it must refuse.
package compose

import (
	"errors"
	"strings"
	"testing"
)

const tagFile = "# my stack\r\nservices:\r\n  app:\r\n    image: ghcr.io/jessevl/drift:0.2.0 # pinned on purpose\r\n    ports: [\"8090:8090\"]\r\n  db:\r\n    image: \"postgres:16\"\r\n  quoted:\r\n    image: 'ghcr.io/x/y:1.0'\r\n  bare:\r\n    image: nginx\r\n"

func TestSetImageTagChangesOnlyTheTag(t *testing.T) {
	cases := []struct{ service, tag, from, to string }{
		{"app", "0.4.15", "image: ghcr.io/jessevl/drift:0.2.0 #", "image: ghcr.io/jessevl/drift:0.4.15 #"},
		{"db", "17", `image: "postgres:16"`, `image: "postgres:17"`},
		{"quoted", "1.1", `image: 'ghcr.io/x/y:1.0'`, `image: 'ghcr.io/x/y:1.1'`},
		{"bare", "1.27", "image: nginx\r\n", "image: nginx:1.27\r\n"},
	}
	for _, c := range cases {
		got, err := SetImageTag(tagFile, c.service, c.tag)
		if err != nil {
			t.Fatalf("%s: %v", c.service, err)
		}
		if want := strings.Replace(tagFile, c.from, c.to, 1); got != want {
			t.Errorf("%s:\n got %q\nwant %q", c.service, got, want)
		}
	}
	if v, _ := ImageOf(tagFile, "app"); v != "ghcr.io/jessevl/drift:0.2.0" {
		t.Errorf("ImageOf = %q", v)
	}
}

func TestSetImageTagRefusesWhatItCannotFindForSure(t *testing.T) {
	cases := map[string]string{
		"variable":   "services:\n  app:\n    image: x:${TAG}\n",
		"digest":     "services:\n  app:\n    image: x@sha256:" + strings.Repeat("a", 64) + "\n",
		"flow":       "services:\n  app: {image: x:1, restart: always}\n",
		"merge":      "x-a: &a\n  image: x:1\nservices:\n  app:\n    <<: *a\n",
		"alias":      "x-i: &i x:1\nservices:\n  app:\n    image: *i\n",
		"twice":      "services:\n  app:\n    image: x:1\n    image: x:2\n",
		"block":      "services:\n  app:\n    image: |\n      x:1\n",
		"no image":   "services:\n  app:\n    build: .\n",
		"no service": "services:\n  other:\n    image: x:1\n",
		"broken":     "services: [\n",
	}
	for name, text := range cases {
		svc := "app"
		if _, err := SetImageTag(text, svc, "2"); !errors.Is(err, ErrImageLine) {
			t.Errorf("%s: err = %v, want ErrImageLine", name, err)
		}
	}
	if _, err := SetImageTag("services:\n  app:\n    image: x:1\n", "app", "bad tag"); err == nil {
		t.Error("a tag with a space was accepted")
	}
}
