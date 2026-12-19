// @file client.go
// @description Client: the Engine API over the Docker socket with net/http, pinned to APIVersion.
// Used by: cmd/yard (wiring, when YARD_HOST is not fake); everything else uses it through Engine.
//
// Non-streaming calls get a deadline (Timeout) on top of the caller's context, so a stuck engine cannot hang a
// request handler. Streaming calls (stats, events, logs with follow) run until the caller cancels, which is why the
// http.Client itself has no timeout.
package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Default timeouts for calls that return one answer. System df walks every layer and volume, so it gets longer.
const (
	DefaultTimeout   = 30 * time.Second
	DiskUsageTimeout = 2 * time.Minute
)

// maxErrorBody bounds how much of an error answer is read; the engine's messages are one line.
const maxErrorBody = 64 << 10

// Client talks to one engine. Its zero value is not usable; call NewClient.
type Client struct {
	http *http.Client
	// dial opens a raw connection to the engine, for exec streams that need a half-close.
	dial func(ctx context.Context, network, addr string) (net.Conn, error)
	// Timeout bounds every non-streaming call except DiskUsage. Zero means DefaultTimeout.
	Timeout time.Duration
}

var _ Engine = (*Client)(nil)

// NewClient returns a client for the engine listening on the unix socket at path (DefaultSocket in production).
func NewClient(socket string) *Client {
	var d net.Dialer
	return newClient(func(ctx context.Context, _, _ string) (net.Conn, error) {
		return d.DialContext(ctx, "unix", socket)
	})
}

// newClient builds a client on any dialer; tests dial an httptest server over TCP through the same code path.
func newClient(dial func(ctx context.Context, network, addr string) (net.Conn, error)) *Client {
	tr := &http.Transport{
		DialContext:           dial,
		MaxIdleConns:          8,
		IdleConnTimeout:       90 * time.Second,
		ResponseHeaderTimeout: 0, // logs with follow answer headers late on some engines; contexts bound the wait
		DisableCompression:    true,
	}
	return &Client{http: &http.Client{Transport: tr}, dial: dial}
}

func (c *Client) timeout() time.Duration {
	if c.Timeout > 0 {
		return c.Timeout
	}
	return DefaultTimeout
}

// do sends one request and returns the response for a 2xx answer, or an *APIError built from the engine's
// {"message": …} body. versioned=false sends the path as is (GET /version must work on engines too old for APIVersion).
func (c *Client) do(ctx context.Context, path string, q url.Values, versioned bool) (*http.Response, error) {
	u := "http://docker"
	if versioned {
		u += "/v" + APIVersion
	}
	u += path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		// Prefer the context's error so callers can tell a cancel from a dead socket.
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return resp, nil
	}
	defer resp.Body.Close()
	return nil, readAPIError(resp)
}

func readAPIError(resp *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
	apiErr := &APIError{Status: resp.StatusCode}
	var msg struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &msg) == nil && msg.Message != "" {
		apiErr.Message = msg.Message
	} else {
		apiErr.Message = strings.TrimSpace(string(body))
	}
	return apiErr
}

// getJSON runs one bounded GET and decodes the answer into out.
func (c *Client) getJSON(ctx context.Context, timeout time.Duration, path string, q url.Values, versioned bool, out any) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	resp, err := c.do(ctx, path, q, versioned)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("decode answer: %w", err)
	}
	return nil
}

// stream runs an open-ended GET and decodes one JSON value after another into a fresh T, calling fn for each.
func stream[T any](ctx context.Context, c *Client, path string, q url.Values, fn func(T) error) error {
	resp, err := c.do(ctx, path, q, true)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	stop := context.AfterFunc(ctx, func() { resp.Body.Close() })
	defer stop()
	dec := json.NewDecoder(resp.Body)
	for {
		var v T
		if err := dec.Decode(&v); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if errors.Is(err, io.EOF) {
				return nil
			}
			return fmt.Errorf("decode stream: %w", err)
		}
		if err := fn(v); err != nil {
			return err
		}
	}
}

// Version implements Engine. It uses the unversioned path so CheckVersion can explain an engine that is too old.
func (c *Client) Version(ctx context.Context) (Version, error) {
	var v Version
	if err := c.getJSON(ctx, c.timeout(), "/version", nil, false, &v); err != nil {
		return Version{}, fmt.Errorf("docker version: %w", err)
	}
	return v, nil
}

// Info implements Engine.
func (c *Client) Info(ctx context.Context) (Info, error) {
	var v Info
	if err := c.getJSON(ctx, c.timeout(), "/info", nil, true, &v); err != nil {
		return Info{}, fmt.Errorf("docker info: %w", err)
	}
	return v, nil
}

// Containers implements Engine.
func (c *Client) Containers(ctx context.Context) ([]Container, error) {
	var v []Container
	if err := c.getJSON(ctx, c.timeout(), "/containers/json", url.Values{"all": {"1"}}, true, &v); err != nil {
		return nil, fmt.Errorf("list containers: %w", err)
	}
	return v, nil
}

// Inspect implements Engine.
func (c *Client) Inspect(ctx context.Context, id string) (ContainerDetails, error) {
	var v ContainerDetails
	if err := c.getJSON(ctx, c.timeout(), "/containers/"+url.PathEscape(id)+"/json", nil, true, &v); err != nil {
		return ContainerDetails{}, fmt.Errorf("inspect container %s: %w", id, err)
	}
	return v, nil
}

// Stats implements Engine. Without one-shot the engine waits for a second sample, so PreCPU is filled in.
func (c *Client) Stats(ctx context.Context, id string) (Stats, error) {
	var v Stats
	q := url.Values{"stream": {"0"}}
	if err := c.getJSON(ctx, c.timeout(), "/containers/"+url.PathEscape(id)+"/stats", q, true, &v); err != nil {
		return Stats{}, fmt.Errorf("stats of container %s: %w", id, err)
	}
	return v, nil
}

// StatsNow implements Engine.
func (c *Client) StatsNow(ctx context.Context, id string) (Stats, error) {
	var v Stats
	q := url.Values{"stream": {"0"}, "one-shot": {"1"}}
	if err := c.getJSON(ctx, c.timeout(), "/containers/"+url.PathEscape(id)+"/stats", q, true, &v); err != nil {
		return Stats{}, fmt.Errorf("stats of container %s: %w", id, err)
	}
	return v, nil
}

// StreamStats implements Engine.
func (c *Client) StreamStats(ctx context.Context, id string, fn func(Stats) error) error {
	q := url.Values{"stream": {"1"}}
	if err := stream(ctx, c, "/containers/"+url.PathEscape(id)+"/stats", q, fn); err != nil {
		return fmt.Errorf("stats stream of container %s: %w", id, err)
	}
	return nil
}

// Events implements Engine.
func (c *Client) Events(ctx context.Context, f EventFilter, fn func(Event) error) error {
	q := url.Values{}
	if filters := f.query(); filters != "" {
		q.Set("filters", filters)
	}
	if !f.Since.IsZero() {
		q.Set("since", unixNano(f.Since))
	}
	if err := stream(ctx, c, "/events", q, fn); err != nil {
		return fmt.Errorf("event stream: %w", err)
	}
	return nil
}

// Content types the engine sets on log answers since API 1.42; they say whether frames need demuxing.
const (
	multiplexedStream = "application/vnd.docker.multiplexed-stream"
	rawStream         = "application/vnd.docker.raw-stream"
)

// Logs implements Engine.
func (c *Client) Logs(ctx context.Context, id string, o LogOptions, fn func(LogLine) error) error {
	resp, err := c.do(ctx, "/containers/"+url.PathEscape(id)+"/logs", o.query(), true)
	if err != nil {
		return fmt.Errorf("logs of container %s: %w", id, err)
	}
	defer resp.Body.Close()
	stop := context.AfterFunc(ctx, func() { resp.Body.Close() })
	defer stop()

	var multiplexed bool
	switch ct := resp.Header.Get("Content-Type"); {
	case strings.HasPrefix(ct, multiplexedStream):
		multiplexed = true
	case strings.HasPrefix(ct, rawStream):
		multiplexed = false
	default:
		// An engine (or proxy) that drops the header: ask whether the container has a TTY.
		d, err := c.Inspect(ctx, id)
		if err != nil {
			return fmt.Errorf("logs of container %s: %w", id, err)
		}
		multiplexed = !d.Config.Tty
	}
	if err := ReadLogs(resp.Body, multiplexed, o.Timestamps, fn); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("logs of container %s: %w", id, err)
	}
	return nil
}

// Images implements Engine.
func (c *Client) Images(ctx context.Context) ([]Image, error) {
	var v []Image
	if err := c.getJSON(ctx, c.timeout(), "/images/json", nil, true, &v); err != nil {
		return nil, fmt.Errorf("list images: %w", err)
	}
	return v, nil
}

// Volumes implements Engine.
func (c *Client) Volumes(ctx context.Context) ([]Volume, error) {
	var v struct {
		Volumes []Volume `json:"Volumes"`
	}
	if err := c.getJSON(ctx, c.timeout(), "/volumes", nil, true, &v); err != nil {
		return nil, fmt.Errorf("list volumes: %w", err)
	}
	return v.Volumes, nil
}

// Networks implements Engine.
func (c *Client) Networks(ctx context.Context) ([]Network, error) {
	var v []Network
	if err := c.getJSON(ctx, c.timeout(), "/networks", nil, true, &v); err != nil {
		return nil, fmt.Errorf("list networks: %w", err)
	}
	return v, nil
}

// DiskUsage implements Engine.
func (c *Client) DiskUsage(ctx context.Context) (DiskUsage, error) {
	var v DiskUsage
	if err := c.getJSON(ctx, DiskUsageTimeout, "/system/df", nil, true, &v); err != nil {
		return DiskUsage{}, fmt.Errorf("system df: %w", err)
	}
	return v, nil
}

// query is the engine's filters JSON for an event filter, or "" when nothing is filtered.
func (f EventFilter) query() string {
	m := map[string][]string{}
	add := func(key string, vals []string) {
		if len(vals) > 0 {
			m[key] = vals
		}
	}
	add("type", f.Types)
	add("event", f.Actions)
	add("container", f.Containers)
	add("label", f.Labels)
	if len(m) == 0 {
		return ""
	}
	b, _ := json.Marshal(m) // a map of string slices always marshals
	return string(b)
}

// query is the engine's query string for log options. stdout and stderr are always on.
func (o LogOptions) query() url.Values {
	q := url.Values{"stdout": {"1"}, "stderr": {"1"}}
	if o.Tail > 0 {
		q.Set("tail", strconv.Itoa(o.Tail))
	}
	if !o.Since.IsZero() {
		q.Set("since", unixNano(o.Since))
	}
	if o.Timestamps {
		q.Set("timestamps", "1")
	}
	if o.Follow {
		q.Set("follow", "1")
	}
	return q
}

// unixNano formats a time the way the engine's since parameters accept it: seconds.nanoseconds.
func unixNano(t time.Time) string {
	return fmt.Sprintf("%d.%09d", t.Unix(), t.Nanosecond())
}
