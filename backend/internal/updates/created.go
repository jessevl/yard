// @file created.go
// @description When an image tag was built and which version it says it is: the `created` time in the config blob of the tag's manifest for this platform. Needs the manifest (and the child manifest of an index) and one small blob; no pull.
// Used by: internal/media (newest release at least 14 days old) and the update check (the new version).
package updates

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Created is the build time recorded in the image's config for ref's tag. A missing or unreadable date is an error,
// never the zero time, so a caller cannot take "unknown" for "old".
func (r *Registry) Created(ctx context.Context, ref Ref) (time.Time, error) {
	var cfg struct {
		Created time.Time `json:"created"`
	}
	if err := r.imageConfig(ctx, ref, &cfg); err != nil {
		return time.Time{}, err
	}
	if cfg.Created.IsZero() || cfg.Created.Year() < 2000 {
		return time.Time{}, fmt.Errorf("%s records no build date", ref.Name())
	}
	return cfg.Created, nil
}

// Version is the version the tag's image says it is (its `org.opencontainers.image.version` label), so an update can be
// shown as "2.4.1 to 2.5.0" instead of two digests. Empty with no error when the image does not say.
func (r *Registry) Version(ctx context.Context, ref Ref) (string, error) {
	var cfg struct {
		Config struct {
			Labels map[string]string `json:"Labels"`
		} `json:"config"`
	}
	if err := r.imageConfig(ctx, ref, &cfg); err != nil {
		return "", err
	}
	return strings.TrimSpace(cfg.Config.Labels["org.opencontainers.image.version"]), nil
}

// imageConfig reads the config blob of the tag's manifest for this platform into out. It needs the manifest (and the
// child manifest of an index) and one small blob; nothing is pulled.
func (r *Registry) imageConfig(ctx context.Context, ref Ref, out any) error {
	manifest, mediaType, err := r.readManifest(ctx, ref, "/manifests/"+ref.EffectiveTag())
	if err != nil {
		return err
	}
	if isIndex(mediaType, manifest) {
		child, err := PickPlatform(manifest, r.platform())
		if err != nil {
			return fmt.Errorf("%s: %w", ref.Name(), err)
		}
		if manifest, _, err = r.readManifest(ctx, ref, "/manifests/"+child); err != nil {
			return err
		}
	}
	var m struct {
		Config struct {
			Digest string `json:"digest"`
		} `json:"config"`
	}
	if err := json.Unmarshal(manifest, &m); err != nil || m.Config.Digest == "" {
		return fmt.Errorf("%s has no image config to read", ref.Name())
	}
	resp, err := r.get(ctx, ref, http.MethodGet, "/blobs/"+m.Config.Digest, "application/json")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(out); err != nil {
		return fmt.Errorf("read config of %s: %w", ref.Name(), err)
	}
	return nil
}

func (r *Registry) readManifest(ctx context.Context, ref Ref, path string) ([]byte, string, error) {
	resp, err := r.get(ctx, ref, http.MethodGet, path, manifestAccept)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, "", fmt.Errorf("read manifest of %s: %w", ref.Name(), err)
	}
	mt, _, _ := strings.Cut(resp.Header.Get("Content-Type"), ";")
	return body, strings.TrimSpace(mt), nil
}
