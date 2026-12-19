// @file control.go
// @description The Engine API calls that change things: start, stop, restart, remove and create containers, and exec with an attached terminal.
// Used by: internal/apps (app and container actions), internal/terminal (the container shell), internal/fakehost (the example box implements the same Controller).
//
// Yard still uses no Docker SDK. Compose projects are created and recreated by the `docker compose` CLI through
// hostexec's local runner; these calls are for what the CLI does not do: acting on one container, short-lived helper
// containers, and the interactive shell.
package docker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// Controller is the writing half of the Engine API that Yard uses.
//
// Start, Stop and Restart succeed when the container is already in the wanted state (the engine answers 304 for
// that; callers asked for an outcome, not for a transition). Missing containers match ErrNotFound.
type Controller interface {
	// StartContainer starts a container (POST /containers/{id}/start).
	StartContainer(ctx context.Context, id string) error
	// StopContainer stops a container, killing it after grace (POST /containers/{id}/stop). Zero means the engine default (10 s).
	StopContainer(ctx context.Context, id string, grace time.Duration) error
	// RestartContainer restarts a container (POST /containers/{id}/restart).
	RestartContainer(ctx context.Context, id string, grace time.Duration) error
	// RemoveContainer deletes a container (DELETE /containers/{id}).
	RemoveContainer(ctx context.Context, id string, o RemoveOptions) error
	// CreateContainer creates a container and returns its ID (POST /containers/create). It does not start it or pull its image.
	CreateContainer(ctx context.Context, c CreateSpec) (string, error)
	// CreateNetwork creates a user-defined bridge network and returns its ID (POST /networks/create). It succeeds when a
	// network of that name already exists (the existing ID is returned): the caller asked for an outcome.
	CreateNetwork(ctx context.Context, name string, labels map[string]string) (string, error)
	// ExecCreate prepares a command inside a running container and returns the exec ID (POST /containers/{id}/exec).
	ExecCreate(ctx context.Context, container string, e ExecConfig) (string, error)
	// ExecAttach starts the exec with a TTY and returns the raw terminal stream (POST /exec/{id}/start, upgraded to a
	// raw connection). Closing the stream ends the session.
	ExecAttach(ctx context.Context, execID string) (ExecStream, error)
	// ExecResize sets the terminal size of a started exec (POST /exec/{id}/resize).
	ExecResize(ctx context.Context, execID string, rows, cols uint) error
	// ExecInspect reports whether the exec still runs and how it ended (GET /exec/{id}/json).
	ExecInspect(ctx context.Context, execID string) (ExecInfo, error)
}

// RemoveOptions are the flags of a container removal.
type RemoveOptions struct {
	Force   bool // kill a running container first
	Volumes bool // also remove its anonymous volumes
}

// CreateSpec is the part of a container definition Yard sets itself (a single container, helper containers). Compose
// projects are created by the compose CLI and never through this.
type CreateSpec struct {
	Name       string            `json:"-"`
	Image      string            `json:"Image"`
	Cmd        []string          `json:"Cmd,omitempty"`
	Entrypoint []string          `json:"Entrypoint,omitempty"`
	Env        []string          `json:"Env,omitempty"`
	Labels     map[string]string `json:"Labels,omitempty"`
	User       string            `json:"User,omitempty"`
	WorkingDir string            `json:"WorkingDir,omitempty"`
	Tty        bool              `json:"Tty,omitempty"`
	OpenStdin  bool              `json:"OpenStdin,omitempty"`
	HostConfig CreateHostConfig  `json:"HostConfig"`
}

// CreateHostConfig is the host-side half of CreateSpec.
type CreateHostConfig struct {
	Binds         []string      `json:"Binds,omitempty"` // "/host/path:/path[:ro]"
	NetworkMode   string        `json:"NetworkMode,omitempty"`
	RestartPolicy RestartPolicy `json:"RestartPolicy"`
	AutoRemove    bool          `json:"AutoRemove,omitempty"`
	Memory        int64         `json:"Memory,omitempty"`
}

// ExecConfig describes a command to run inside a container with a terminal.
type ExecConfig struct {
	Cmd        []string `json:"Cmd"`
	Env        []string `json:"Env,omitempty"`
	User       string   `json:"User,omitempty"`
	WorkingDir string   `json:"WorkingDir,omitempty"`
}

// ExecInfo is the state of an exec.
type ExecInfo struct {
	ID       string `json:"ID"`
	Running  bool   `json:"Running"`
	ExitCode int    `json:"ExitCode"`
	Pid      int    `json:"Pid"`
}

// ExecStream is a started exec's terminal: bytes written go to the process's stdin, bytes read are its output (stdout
// and stderr share the terminal, so there is no framing).
type ExecStream interface {
	io.ReadWriteCloser
}

// send runs one request with an optional JSON body and returns the open response for a 2xx, 304 or 101 answer. 304 is "already
// in that state" for start and stop; callers that care look at the status themselves.
func (c *Client) send(ctx context.Context, method, path string, q url.Values, body any, hdr http.Header) (*http.Response, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("encode request: %w", err)
		}
		rd = bytes.NewReader(b)
	}
	u := "http://docker/v" + APIVersion + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range hdr {
		req.Header[k] = v
	}
	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 || resp.StatusCode == http.StatusNotModified || resp.StatusCode == http.StatusSwitchingProtocols {
		return resp, nil
	}
	defer resp.Body.Close()
	return nil, readAPIError(resp)
}

// action runs a request whose answer body is not needed, bounded by the client's timeout plus extra.
func (c *Client) action(ctx context.Context, method, path string, q url.Values, extra time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, c.timeout()+extra)
	defer cancel()
	resp, err := c.send(ctx, method, path, q, nil, nil)
	if err != nil {
		return err
	}
	resp.Body.Close()
	return nil
}

func graceQuery(grace time.Duration) url.Values {
	if grace <= 0 {
		return nil
	}
	secs := int((grace + time.Second - 1) / time.Second)
	return url.Values{"t": {strconv.Itoa(secs)}}
}

// StartContainer implements Controller.
func (c *Client) StartContainer(ctx context.Context, id string) error {
	if err := c.action(ctx, http.MethodPost, "/containers/"+url.PathEscape(id)+"/start", nil, 0); err != nil {
		return fmt.Errorf("start container %s: %w", id, err)
	}
	return nil
}

// StopContainer implements Controller. The deadline allows the grace period on top of the usual bound.
func (c *Client) StopContainer(ctx context.Context, id string, grace time.Duration) error {
	if err := c.action(ctx, http.MethodPost, "/containers/"+url.PathEscape(id)+"/stop", graceQuery(grace), grace); err != nil {
		return fmt.Errorf("stop container %s: %w", id, err)
	}
	return nil
}

// RestartContainer implements Controller.
func (c *Client) RestartContainer(ctx context.Context, id string, grace time.Duration) error {
	if err := c.action(ctx, http.MethodPost, "/containers/"+url.PathEscape(id)+"/restart", graceQuery(grace), grace); err != nil {
		return fmt.Errorf("restart container %s: %w", id, err)
	}
	return nil
}

// RemoveContainer implements Controller.
func (c *Client) RemoveContainer(ctx context.Context, id string, o RemoveOptions) error {
	q := url.Values{}
	if o.Force {
		q.Set("force", "1")
	}
	if o.Volumes {
		q.Set("v", "1")
	}
	if err := c.action(ctx, http.MethodDelete, "/containers/"+url.PathEscape(id), q, 0); err != nil {
		return fmt.Errorf("remove container %s: %w", id, err)
	}
	return nil
}

// CreateContainer implements Controller.
func (c *Client) CreateContainer(ctx context.Context, spec CreateSpec) (string, error) {
	q := url.Values{}
	if spec.Name != "" {
		q.Set("name", spec.Name)
	}
	var out struct {
		ID string `json:"Id"`
	}
	if err := c.postJSON(ctx, "/containers/create", q, spec, &out); err != nil {
		return "", fmt.Errorf("create container %s: %w", spec.Name, err)
	}
	return out.ID, nil
}

// postJSON sends a JSON body and decodes the JSON answer.
func (c *Client) postJSON(ctx context.Context, path string, q url.Values, body, out any) error {
	ctx, cancel := context.WithTimeout(ctx, c.timeout())
	defer cancel()
	resp, err := c.send(ctx, http.MethodPost, path, q, body, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("decode answer: %w", err)
	}
	return nil
}

// ExecCreate implements Controller. Input and output are attached and the terminal is on: Yard only runs shells.
func (c *Client) ExecCreate(ctx context.Context, container string, e ExecConfig) (string, error) {
	body := struct {
		ExecConfig
		AttachStdin  bool `json:"AttachStdin"`
		AttachStdout bool `json:"AttachStdout"`
		AttachStderr bool `json:"AttachStderr"`
		Tty          bool `json:"Tty"`
	}{e, true, true, true, true}
	var out struct {
		ID string `json:"Id"`
	}
	if err := c.postJSON(ctx, "/containers/"+url.PathEscape(container)+"/exec", nil, body, &out); err != nil {
		return "", fmt.Errorf("exec in container %s: %w", container, err)
	}
	return out.ID, nil
}

// ExecAttach implements Controller. The engine switches the connection to a raw stream (101) when asked to upgrade;
// net/http hands that connection back as the response body. Cancelling ctx closes the connection, so ctx must live as
// long as the session; it is not a handshake timeout.
func (c *Client) ExecAttach(ctx context.Context, execID string) (ExecStream, error) {
	hdr := http.Header{"Connection": {"Upgrade"}, "Upgrade": {"tcp"}}
	resp, err := c.send(ctx, http.MethodPost, "/exec/"+url.PathEscape(execID)+"/start", nil,
		map[string]any{"Detach": false, "Tty": true}, hdr)
	if err != nil {
		return nil, fmt.Errorf("attach exec %s: %w", execID, err)
	}
	rw, ok := resp.Body.(io.ReadWriteCloser)
	if resp.StatusCode != http.StatusSwitchingProtocols || !ok {
		resp.Body.Close()
		return nil, errors.New("attach exec: the engine did not switch to a raw stream")
	}
	return rw, nil
}

// ExecResize implements Controller.
func (c *Client) ExecResize(ctx context.Context, execID string, rows, cols uint) error {
	q := url.Values{"h": {strconv.FormatUint(uint64(rows), 10)}, "w": {strconv.FormatUint(uint64(cols), 10)}}
	if err := c.action(ctx, http.MethodPost, "/exec/"+url.PathEscape(execID)+"/resize", q, 0); err != nil {
		return fmt.Errorf("resize exec %s: %w", execID, err)
	}
	return nil
}

// ExecInspect implements Controller.
func (c *Client) ExecInspect(ctx context.Context, execID string) (ExecInfo, error) {
	var v ExecInfo
	if err := c.getJSON(ctx, c.timeout(), "/exec/"+url.PathEscape(execID)+"/json", nil, true, &v); err != nil {
		return ExecInfo{}, fmt.Errorf("inspect exec %s: %w", execID, err)
	}
	return v, nil
}

// CreateNetwork implements Controller. A name that is taken (409) is looked up in the network list, so asking twice is safe.
func (c *Client) CreateNetwork(ctx context.Context, name string, labels map[string]string) (string, error) {
	body := struct {
		Name           string            `json:"Name"`
		Driver         string            `json:"Driver"`
		CheckDuplicate bool              `json:"CheckDuplicate"`
		Labels         map[string]string `json:"Labels,omitempty"`
	}{Name: name, Driver: "bridge", CheckDuplicate: true, Labels: labels}
	var out struct {
		ID string `json:"Id"`
	}
	err := c.postJSON(ctx, "/networks/create", nil, body, &out)
	var ae *APIError
	if errors.As(err, &ae) && ae.Status == http.StatusConflict {
		nets, lerr := c.Networks(ctx)
		if lerr != nil {
			return "", lerr
		}
		for _, n := range nets {
			if n.Name == name {
				return n.ID, nil
			}
		}
	}
	if err != nil {
		return "", fmt.Errorf("create network %s: %w", name, err)
	}
	return out.ID, nil
}
