// @file admin.go
// @description Client for Caddy's admin API on 127.0.0.1:2019, and a fake for tests and `YARD_HOST=fake`.
// Used by: Service (reconcile pushes the config; the CA download reads the root certificate).
//
// The proxy shares the host's network namespace, so its admin endpoint is the host's loopback, which Yard (also on the
// host network) reaches directly. Only loopback is accepted as a base URL: the admin API can rewrite the whole proxy.
package network

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"
)

// Admin is what Yard asks of Caddy.
type Admin interface {
	// Load replaces the running config with cfg (POST /load); Caddy keeps the old one when the new one is invalid.
	Load(ctx context.Context, cfg []byte) error
	// Ready reports whether the admin API answers.
	Ready(ctx context.Context) bool
	// RootCertificate returns the PEM of the local CA's root (GET /pki/ca/local).
	RootCertificate(ctx context.Context) ([]byte, error)
}

// ErrProxyDown means Caddy's admin API did not answer.
var ErrProxyDown = errors.New("the proxy is not answering")

// HTTPAdmin talks to a real Caddy.
type HTTPAdmin struct {
	base   string
	client *http.Client
}

// NewHTTPAdmin returns a client for the admin API at base ("http://127.0.0.1:2019"). A base that is not on loopback
// is refused. A nil client gets a 10 s timeout.
func NewHTTPAdmin(base string, client *http.Client) (*HTTPAdmin, error) {
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "http" {
		return nil, fmt.Errorf("admin url %q: want http://127.0.0.1:2019", base)
	}
	host, _, err := net.SplitHostPort(u.Host)
	if err != nil {
		return nil, fmt.Errorf("admin url %q: %w", base, err)
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		return nil, fmt.Errorf("admin url %q: the admin API must be on loopback", base)
	}
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	return &HTTPAdmin{base: u.String(), client: client}, nil
}

// DefaultAdminURL is Caddy's admin API as Yard reaches it.
const DefaultAdminURL = "http://" + AdminListen

func (a *HTTPAdmin) do(ctx context.Context, method, path string, body []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, a.base+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := a.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s %s: %w: %v", method, path, ErrProxyDown, err)
	}
	defer res.Body.Close()
	out, _ := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if res.StatusCode/100 != 2 {
		return out, fmt.Errorf("%s %s: caddy answered %d: %s", method, path, res.StatusCode, bytes.TrimSpace(out))
	}
	return out, nil
}

// Load implements Admin.
func (a *HTTPAdmin) Load(ctx context.Context, cfg []byte) error {
	_, err := a.do(ctx, http.MethodPost, "/load", cfg)
	return err
}

// Ready implements Admin.
func (a *HTTPAdmin) Ready(ctx context.Context) bool {
	_, err := a.do(ctx, http.MethodGet, "/config/", nil)
	return err == nil
}

// RootCertificate implements Admin.
func (a *HTTPAdmin) RootCertificate(ctx context.Context) ([]byte, error) {
	out, err := a.do(ctx, http.MethodGet, "/pki/ca/local", nil)
	if err != nil {
		return nil, err
	}
	var ca struct {
		RootCertificate string `json:"root_certificate"`
	}
	if err := json.Unmarshal(out, &ca); err != nil || ca.RootCertificate == "" {
		return nil, fmt.Errorf("caddy returned no root certificate")
	}
	return []byte(ca.RootCertificate), nil
}

// FakeAdmin is an in-memory Admin that records every config it was given.
type FakeAdmin struct {
	mu      sync.Mutex
	loads   [][]byte
	down    bool
	failing error
	// Root is the PEM RootCertificate returns.
	Root []byte
}

// NewFakeAdmin returns a fake that is up and has no root certificate.
func NewFakeAdmin() *FakeAdmin { return &FakeAdmin{} }

// SetDown makes the fake behave like a proxy that is not running.
func (f *FakeAdmin) SetDown(down bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.down = down
}

// FailWith makes Load return err (a config Caddy refuses), until called with nil.
func (f *FakeAdmin) FailWith(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failing = err
}

// Loads returns the configs pushed so far, oldest first.
func (f *FakeAdmin) Loads() [][]byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([][]byte(nil), f.loads...)
}

// Load implements Admin.
func (f *FakeAdmin) Load(_ context.Context, cfg []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return ErrProxyDown
	}
	if f.failing != nil {
		return f.failing
	}
	f.loads = append(f.loads, append([]byte(nil), cfg...))
	return nil
}

// Ready implements Admin.
func (f *FakeAdmin) Ready(context.Context) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return !f.down
}

// RootCertificate implements Admin.
func (f *FakeAdmin) RootCertificate(context.Context) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return nil, ErrProxyDown
	}
	if len(f.Root) == 0 {
		return nil, fmt.Errorf("caddy returned no root certificate")
	}
	return f.Root, nil
}
