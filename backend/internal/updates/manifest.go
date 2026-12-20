// @file manifest.go
// @description Pure parsing for the registry client: WWW-Authenticate challenges and manifest lists (picking the child for a platform), and the layers of a manifest.
// Used by: registry.go.
package updates

import (
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"strings"
)

// Challenge is a parsed WWW-Authenticate header.
type Challenge struct {
	Scheme string
	Params map[string]string
}

// ParseChallenge reads a header like `Bearer realm="https://auth.example/token",service="registry"`.
// Values may be quoted (with backslash escapes) or bare; keys are lowercased.
func ParseChallenge(h string) (Challenge, error) {
	h = strings.TrimSpace(h)
	scheme, rest, _ := strings.Cut(h, " ")
	if scheme == "" {
		return Challenge{}, errors.New("the registry sent no authentication challenge")
	}
	c := Challenge{Scheme: scheme, Params: map[string]string{}}
	rest = strings.TrimSpace(rest)
	for rest != "" {
		eq := strings.Index(rest, "=")
		if eq < 0 {
			break
		}
		key := strings.ToLower(strings.TrimSpace(rest[:eq]))
		rest = rest[eq+1:]
		var val string
		if strings.HasPrefix(rest, `"`) {
			var b strings.Builder
			i := 1
			for ; i < len(rest) && rest[i] != '"'; i++ {
				if rest[i] == '\\' && i+1 < len(rest) {
					i++
				}
				b.WriteByte(rest[i])
			}
			val = b.String()
			if i < len(rest) {
				i++
			}
			rest = rest[i:]
		} else {
			end := strings.Index(rest, ",")
			if end < 0 {
				end = len(rest)
			}
			val = strings.TrimSpace(rest[:end])
			rest = rest[end:]
		}
		c.Params[key] = val
		rest = strings.TrimLeft(rest, ", \t")
	}
	return c, nil
}

func isIndex(mediaType string, body []byte) bool {
	switch mediaType {
	case "application/vnd.oci.image.index.v1+json", "application/vnd.docker.distribution.manifest.list.v2+json":
		return true
	}
	// A registry that sends a generic content type: look inside.
	var probe struct {
		Manifests []json.RawMessage `json:"manifests"`
	}
	return json.Unmarshal(body, &probe) == nil && len(probe.Manifests) > 0
}

func (r *Registry) platform() Platform {
	p := r.Platform
	if p.OS == "" {
		p.OS = "linux"
	}
	if p.Arch == "" {
		p.Arch = runtime.GOARCH
	}
	return p
}

// PickPlatform returns the digest of the manifest for p in an OCI index or Docker manifest list. When p names no
// variant, an entry without one wins, then any (arm64 images are often "v8"). Attestation entries
// (architecture "unknown") never match.
func PickPlatform(index []byte, p Platform) (string, error) {
	var doc struct {
		Manifests []struct {
			Digest   string `json:"digest"`
			Platform struct {
				OS           string `json:"os"`
				Architecture string `json:"architecture"`
				Variant      string `json:"variant"`
			} `json:"platform"`
		} `json:"manifests"`
	}
	if err := json.Unmarshal(index, &doc); err != nil {
		return "", fmt.Errorf("read manifest list: %w", err)
	}
	fallback := ""
	for _, m := range doc.Manifests {
		if m.Platform.OS != p.OS || m.Platform.Architecture != p.Arch {
			continue
		}
		if p.Variant != "" {
			if m.Platform.Variant == p.Variant {
				return m.Digest, nil
			}
			continue
		}
		if m.Platform.Variant == "" {
			return m.Digest, nil
		}
		if fallback == "" {
			fallback = m.Digest
		}
	}
	if fallback != "" {
		return fallback, nil
	}
	return "", fmt.Errorf("no image for %s/%s", p.OS, p.Arch)
}

// Layer is one layer of an image: its digest and the bytes it takes to download.
type Layer struct {
	Digest string `json:"digest"`
	Size   int64  `json:"size"`
}

// ParseLayers reads an image manifest's layers. A layer an image holds twice (an empty one often is) is downloaded
// once, so it is listed once.
func ParseLayers(manifest []byte) ([]Layer, error) {
	var doc struct {
		Layers []Layer `json:"layers"`
	}
	if err := json.Unmarshal(manifest, &doc); err != nil {
		return nil, fmt.Errorf("read manifest: %w", err)
	}
	seen := map[string]bool{}
	out := []Layer{}
	for _, l := range doc.Layers {
		if !seen[l.Digest] {
			seen[l.Digest] = true
			out = append(out, l)
		}
	}
	return out, nil
}
