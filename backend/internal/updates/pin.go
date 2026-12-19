// @file pin.go
// @description Image snapshots of an app and the Yard-owned compose override that pins services to the images they ran before (the rollback mechanism).
// Used by: flow.go.
//
// A rollback never rewrites the user's compose.yml for the pin: it writes <app>/yard.rollback.yml, a second compose file that sets
// `image:` for the services to go back to, and runs `docker compose -f <the app's files> -f yard.rollback.yml up`.
// The pin names the image by its ID, because an image whose tag has moved on is untagged but still present, and its
// ID is the one name that keeps resolving locally; the repo digest is kept for display.
package updates

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"yard/internal/compose"
	"yard/internal/docker"
)

// PinFile is the name of the override file, inside the app's directory.
const PinFile = compose.PinFile

// ImageRef is what one service ran: the reference its compose file spells, the image ID and the repo digest.
type ImageRef struct {
	Service string `json:"service"`
	Image   string `json:"image"`
	ImageID string `json:"imageId"`
	// Digest is the repo digest of the image ("sha256:…"), empty for an image built on the box.
	Digest string `json:"digest,omitempty"`
}

var serviceRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`)
var imageIDRe = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)

// pinTarget is what a service is pinned to: its image ID, else its repo digest.
func (r ImageRef) pinTarget() (string, error) {
	if imageIDRe.MatchString(r.ImageID) {
		return r.ImageID, nil
	}
	if ref, err := ParseRef(r.Image); err == nil && digestRe.MatchString(r.Digest) {
		return ref.Name() + "@" + r.Digest, nil
	}
	return "", fmt.Errorf("service %s has no image Yard can pin", r.Service)
}

// PinYAML renders the override for images, services sorted so the file is stable.
func PinYAML(images []ImageRef) (string, error) {
	sorted := append([]ImageRef(nil), images...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Service < sorted[j].Service })
	var b strings.Builder
	b.WriteString("# Written by Yard. It pins the images this app ran before its last update or rollback.\n")
	b.WriteString("# Delete it to follow the tags in compose.yml again; Yard removes it on the next update.\n")
	b.WriteString("services:\n")
	n := 0
	for _, r := range sorted {
		if !serviceRe.MatchString(r.Service) {
			return "", fmt.Errorf("service name %q cannot be pinned", r.Service)
		}
		target, err := r.pinTarget()
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "  %s:\n    image: %s\n", strconv.Quote(r.Service), strconv.Quote(target))
		// The pin runs the image by ID; the label keeps the tag it had, for the version and the update check.
		if ref := r.Image; ref != "" && imageIDRe.MatchString(target) && !imageIDRe.MatchString(ref) {
			fmt.Fprintf(&b, "    labels:\n      %s: %s\n", strconv.Quote(docker.LabelImageRef), strconv.Quote(ref))
		}
		n++
	}
	if n == 0 {
		return "", fmt.Errorf("nothing to pin")
	}
	return b.String(), nil
}

// writePin writes the override atomically into dir and returns its path.
func writePin(dir string, images []ImageRef) (string, error) {
	body, err := PinYAML(images)
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, PinFile)
	tmp, err := os.CreateTemp(dir, ".yard-pin-*")
	if err != nil {
		return "", fmt.Errorf("write %s: %w", path, err)
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.WriteString(body); err != nil {
		tmp.Close()
		return "", fmt.Errorf("write %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		return "", fmt.Errorf("write %s: %w", path, err)
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return "", fmt.Errorf("write %s: %w", path, err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return "", fmt.Errorf("write %s: %w", path, err)
	}
	return path, nil
}

// clearPin removes the override; a missing file is fine.
func clearPin(dir string) error {
	if err := os.Remove(filepath.Join(dir, PinFile)); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove %s: %w", PinFile, err)
	}
	return nil
}
