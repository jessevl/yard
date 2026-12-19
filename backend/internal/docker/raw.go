// @file raw.go
// @description Engine API calls that move a container's whole definition as raw JSON: inspect (container and image), create from an inspected definition, rename, and pull an image.
// Used by: internal/selfupdate (recreating the Yard container with a new image).
//
// The typed ContainerDetails only holds what Yard shows. Recreating a container "with identical flags" must carry
// every field the engine knows (capabilities, pid mode, security options, log driver), so these calls pass the
// engine's own JSON through untouched and leave the editing to the caller. Fakehost does not implement Raw: the
// example box has no engine to recreate anything on.
package docker

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Raw is the part of the Engine API that moves definitions as JSON. Client implements it.
type Raw interface {
	Controller
	// InspectRaw returns GET /containers/{id}/json unparsed.
	InspectRaw(ctx context.Context, id string) ([]byte, error)
	// InspectImageRaw returns GET /images/{ref}/json unparsed. ErrNotFound means the image is not on this box.
	InspectImageRaw(ctx context.Context, ref string) ([]byte, error)
	// CreateRaw creates a container from a full create body (POST /containers/create?name=...) and returns its ID.
	CreateRaw(ctx context.Context, name string, body []byte) (string, error)
	// RenameContainer renames a container (POST /containers/{id}/rename).
	RenameContainer(ctx context.Context, id, name string) error
	// PullImage pulls name:tag (POST /images/create). auth is the registry sign-in or nil for anonymous; progress gets
	// one short line per layer status change.
	PullImage(ctx context.Context, name, tag string, auth *RegistryAuth, progress func(string)) error
	// TagImage gives the image ref (an ID or a reference) one more name, repo:tag (POST /images/{ref}/tag).
	TagImage(ctx context.Context, ref, repo, tag string) error
	// RemoveImage removes one name from an image, or the image itself when it was the last name and no container uses it
	// (DELETE /images/{ref}). Containers keep running on their image either way.
	RemoveImage(ctx context.Context, ref string) error
}

var _ Raw = (*Client)(nil)

// RegistryAuth is the sign-in the engine sends to the registry for one pull (X-Registry-Auth).
type RegistryAuth struct {
	Username      string `json:"username"`
	Password      string `json:"password"`
	ServerAddress string `json:"serveraddress"`
}

// pullTimeout bounds one pull: a release image is a few hundred megabytes over a home connection.
const pullTimeout = 30 * time.Minute

func (c *Client) getRaw(ctx context.Context, path string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout())
	defer cancel()
	resp, err := c.do(ctx, path, nil, true)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, fmt.Errorf("read answer: %w", err)
	}
	return b, nil
}

// InspectRaw implements Raw.
func (c *Client) InspectRaw(ctx context.Context, id string) ([]byte, error) {
	b, err := c.getRaw(ctx, "/containers/"+url.PathEscape(id)+"/json")
	if err != nil {
		return nil, fmt.Errorf("inspect container %s: %w", id, err)
	}
	return b, nil
}

// InspectImageRaw implements Raw. The reference goes in the path as is ("ghcr.io/jessevl/yard:0.2.0" has slashes the
// engine routes on).
func (c *Client) InspectImageRaw(ctx context.Context, ref string) ([]byte, error) {
	b, err := c.getRaw(ctx, "/images/"+ref+"/json")
	if err != nil {
		return nil, fmt.Errorf("inspect image %s: %w", ref, err)
	}
	return b, nil
}

// CreateRaw implements Raw.
func (c *Client) CreateRaw(ctx context.Context, name string, body []byte) (string, error) {
	q := url.Values{}
	if name != "" {
		q.Set("name", name)
	}
	var out struct {
		ID string `json:"Id"`
	}
	if err := c.postJSON(ctx, "/containers/create", q, json.RawMessage(body), &out); err != nil {
		return "", fmt.Errorf("create container %s: %w", name, err)
	}
	return out.ID, nil
}

// RenameContainer implements Raw.
func (c *Client) RenameContainer(ctx context.Context, id, name string) error {
	if err := c.action(ctx, http.MethodPost, "/containers/"+url.PathEscape(id)+"/rename", url.Values{"name": {name}}, 0); err != nil {
		return fmt.Errorf("rename container %s: %w", id, err)
	}
	return nil
}

// PullImage implements Raw. The engine answers 200 at once and reports a failed pull as an {"error": ...} line in the
// stream, so the stream must be read to the end.
func (c *Client) PullImage(ctx context.Context, name, tag string, auth *RegistryAuth, progress func(string)) error {
	ctx, cancel := context.WithTimeout(ctx, pullTimeout)
	defer cancel()
	hdr := http.Header{}
	if auth != nil {
		b, err := json.Marshal(auth)
		if err != nil {
			return fmt.Errorf("encode registry sign-in: %w", err)
		}
		hdr.Set("X-Registry-Auth", base64.URLEncoding.EncodeToString(b))
	}
	q := url.Values{"fromImage": {name}}
	if tag != "" {
		q.Set("tag", tag)
	}
	resp, err := c.send(ctx, http.MethodPost, "/images/create", q, nil, hdr)
	if err != nil {
		return fmt.Errorf("pull %s: %w", name, err)
	}
	defer resp.Body.Close()
	dec := json.NewDecoder(bufio.NewReader(resp.Body))
	last := map[string]string{}
	for {
		var line struct {
			ID     string `json:"id"`
			Status string `json:"status"`
			Error  string `json:"error"`
		}
		if err := dec.Decode(&line); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("pull %s: read progress: %w", name, err)
		}
		if line.Error != "" {
			return fmt.Errorf("pull %s: %s", name, line.Error)
		}
		// Layers repeat "Downloading" many times; report a layer only when its status word changes.
		word := strings.SplitN(line.Status, " ", 2)[0]
		if progress != nil && line.Status != "" && last[line.ID] != word {
			last[line.ID] = word
			if line.ID != "" {
				progress(line.ID + ": " + line.Status)
			} else {
				progress(line.Status)
			}
		}
	}
}

// TagImage implements Raw.
func (c *Client) TagImage(ctx context.Context, ref, repo, tag string) error {
	if err := c.action(ctx, http.MethodPost, "/images/"+ref+"/tag", url.Values{"repo": {repo}, "tag": {tag}}, 0); err != nil {
		return fmt.Errorf("tag image %s as %s:%s: %w", ref, repo, tag, err)
	}
	return nil
}

// RemoveImage implements Raw.
func (c *Client) RemoveImage(ctx context.Context, ref string) error {
	if err := c.action(ctx, http.MethodDelete, "/images/"+ref, url.Values{"noprune": {"1"}}, 0); err != nil {
		return fmt.Errorf("remove image %s: %w", ref, err)
	}
	return nil
}
