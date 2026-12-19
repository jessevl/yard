// @file clean.go
// @description The Engine API calls behind the Docker pages' details and clean-up: image and network inspect, image history, removing images, networks and volumes, and clearing the build cache.
// Used by: internal/apps (the Docker pages' side panels and the Clean up menu), internal/fakehost (the example box implements the same Cleaner).
//
// Nothing here uses the engine's own `prune` endpoints except for the build cache, which has no per-item delete worth
// the name: the engine's prune for containers, volumes and networks would also take what belongs to Yard's apps, so
// internal/apps picks what may go and removes it one item at a time through these calls. No call forces anything: an
// image or volume that is in use, and a network with containers on it, is refused by the engine (409) and that answer
// reaches the person in words.
package docker

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// Cleaner is the part of the Engine that inspects and removes images, networks and volumes. Engine embeds it.
//
// Removing something that is gone matches ErrNotFound; removing something in use is an *APIError with status 409.
type Cleaner interface {
	// InspectImage returns one image's config and layers (GET /images/{ref}/json). ref is an ID or a reference.
	InspectImage(ctx context.Context, ref string) (ImageDetails, error)
	// ImageHistory lists an image's layers, newest first (GET /images/{ref}/history).
	ImageHistory(ctx context.Context, ref string) ([]ImageLayer, error)
	// RemoveImage removes an image, or one of its names when ref is a reference (DELETE /images/{ref}, never forced).
	RemoveImage(ctx context.Context, ref string) error
	// InspectNetwork returns one network with the containers on it (GET /networks/{id}).
	InspectNetwork(ctx context.Context, id string) (NetworkDetails, error)
	// RemoveNetwork removes a network (DELETE /networks/{id}).
	RemoveNetwork(ctx context.Context, id string) error
	// RemoveVolume removes a volume (DELETE /volumes/{name}, never forced).
	RemoveVolume(ctx context.Context, name string) error
	// PruneBuildCache removes all unused build cache and reports the bytes freed (POST /build/prune?all=1).
	PruneBuildCache(ctx context.Context) (int64, error)
}

// ImageConfig is the part of an image's config Yard shows. Env is masked while decoding like a container's.
type ImageConfig struct {
	Env          Env                 `json:"Env"`
	Cmd          []string            `json:"Cmd"`
	Entrypoint   []string            `json:"Entrypoint"`
	ExposedPorts map[string]struct{} `json:"ExposedPorts"`
	WorkingDir   string              `json:"WorkingDir"`
	User         string              `json:"User"`
	Labels       map[string]string   `json:"Labels"`
}

// ImageDetails is GET /images/{ref}/json, trimmed.
type ImageDetails struct {
	ID           string      `json:"Id"`
	RepoTags     []string    `json:"RepoTags"`
	RepoDigests  []string    `json:"RepoDigests"`
	Created      string      `json:"Created"` // RFC 3339
	Architecture string      `json:"Architecture"`
	Os           string      `json:"Os"`
	Author       string      `json:"Author"`
	Size         int64       `json:"Size"`
	Config       ImageConfig `json:"Config"`
	RootFS       struct {
		Layers []string `json:"Layers"`
	} `json:"RootFS"`
}

// ImageLayer is one line of GET /images/{ref}/history.
type ImageLayer struct {
	ID        string   `json:"Id"`
	Created   int64    `json:"Created"` // unix seconds
	CreatedBy string   `json:"CreatedBy"`
	Tags      []string `json:"Tags"`
	Size      int64    `json:"Size"`
	Comment   string   `json:"Comment"`
}

// NetworkEndpoint is one container on a network, as GET /networks/{id} lists it.
type NetworkEndpoint struct {
	Name        string `json:"Name"`
	EndpointID  string `json:"EndpointID"`
	MacAddress  string `json:"MacAddress"`
	IPv4Address string `json:"IPv4Address"` // with prefix length: "172.19.0.2/16"
	IPv6Address string `json:"IPv6Address"`
}

// NetworkDetails is GET /networks/{id}: the list entry plus the containers on the network, keyed by container ID.
type NetworkDetails struct {
	Network
	Containers map[string]NetworkEndpoint `json:"Containers"`
}

var _ Cleaner = (*Client)(nil)

// InspectImage implements Cleaner.
func (c *Client) InspectImage(ctx context.Context, ref string) (ImageDetails, error) {
	var v ImageDetails
	if err := c.getJSON(ctx, c.timeout(), "/images/"+ref+"/json", nil, true, &v); err != nil {
		return ImageDetails{}, fmt.Errorf("inspect image %s: %w", ref, err)
	}
	return v, nil
}

// ImageHistory implements Cleaner.
func (c *Client) ImageHistory(ctx context.Context, ref string) ([]ImageLayer, error) {
	var v []ImageLayer
	if err := c.getJSON(ctx, c.timeout(), "/images/"+ref+"/history", nil, true, &v); err != nil {
		return nil, fmt.Errorf("history of image %s: %w", ref, err)
	}
	return v, nil
}

// InspectNetwork implements Cleaner.
func (c *Client) InspectNetwork(ctx context.Context, id string) (NetworkDetails, error) {
	var v NetworkDetails
	if err := c.getJSON(ctx, c.timeout(), "/networks/"+url.PathEscape(id), nil, true, &v); err != nil {
		return NetworkDetails{}, fmt.Errorf("inspect network %s: %w", id, err)
	}
	return v, nil
}

// RemoveNetwork implements Cleaner.
func (c *Client) RemoveNetwork(ctx context.Context, id string) error {
	if err := c.action(ctx, http.MethodDelete, "/networks/"+url.PathEscape(id), nil, 0); err != nil {
		return fmt.Errorf("remove network %s: %w", id, err)
	}
	return nil
}

// RemoveVolume implements Cleaner. force=0 is sent explicitly: Yard never removes a volume a container still uses.
func (c *Client) RemoveVolume(ctx context.Context, name string) error {
	if err := c.action(ctx, http.MethodDelete, "/volumes/"+url.PathEscape(name), url.Values{"force": {"0"}}, 0); err != nil {
		return fmt.Errorf("remove volume %s: %w", name, err)
	}
	return nil
}

// buildPruneTimeout bounds a build cache prune, which deletes many layers on a spinning disk.
const buildPruneTimeout = 10 * time.Minute

// PruneBuildCache implements Cleaner.
func (c *Client) PruneBuildCache(ctx context.Context) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, buildPruneTimeout)
	defer cancel()
	resp, err := c.send(ctx, http.MethodPost, "/build/prune", url.Values{"all": {"1"}}, nil, nil)
	if err != nil {
		return 0, fmt.Errorf("prune build cache: %w", err)
	}
	defer resp.Body.Close()
	var out struct {
		SpaceReclaimed int64 `json:"SpaceReclaimed"`
	}
	if err := decodeBody(resp.Body, &out); err != nil {
		return 0, fmt.Errorf("prune build cache: %w", err)
	}
	return out.SpaceReclaimed, nil
}

func decodeBody(r io.Reader, out any) error {
	if err := json.NewDecoder(r).Decode(out); err != nil {
		return fmt.Errorf("decode answer: %w", err)
	}
	return nil
}
