// @file client.go
// @description The part of Compass's HTTP API Yard uses (contract: compass docs/api.md): health, capabilities (with the loading progress), the admin token calls and the admin metrics (metrics.go). Yard reaches Compass at its address on the private network (Yard runs on the host's network, so the bridge address answers); the apps reach it by name. Tokens travel only in the Authorization header and the answer of POST /v1/tokens/{app}; nothing here logs a request or an answer.
// Used by: service.go, lifecycle.go.
package compass

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	kitcompass "github.com/jessevl/frameer/go/compass"
)

// ErrUnauthorized is Compass's 401: the token is not one it knows (or not an admin token for the admin calls).
var ErrUnauthorized = errors.New("compass does not know this token")

// Health is GET /v1/health.
type Health struct {
	Status  string `json:"status"`
	Version string `json:"version"`
}

// Loading is one model still on its way.
type Loading struct {
	Name     string  `json:"name"`
	Model    string  `json:"model"`
	Stage    string  `json:"stage"`
	Progress float64 `json:"progress"`
}

// Capabilities is the part of GET /v1/capabilities Settings shows.
type Capabilities struct {
	Version string            `json:"version"`
	Device  string            `json:"device"`
	Models  map[string]string `json:"models"`
	Tasks   []string          `json:"tasks"`
	Vision  bool              `json:"vision"`
	Faces   bool              `json:"faces"`
	Loading []Loading         `json:"loading"`
}

// TokenInfo is one entry of GET /v1/tokens: never the token itself.
type TokenInfo struct {
	App      string    `json:"app"`
	Admin    bool      `json:"admin"`
	Created  time.Time `json:"created"`
	LastUsed time.Time `json:"last_used"`
	// Fingerprint is the start of the hex SHA-256 of the token (empty from a Compass that does
	// not list it).
	Fingerprint string `json:"fingerprint,omitempty"`
}

// Fingerprint is the hex SHA-256 of a token, of which Compass lists the start.
func Fingerprint(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

// matches reports whether the listed token may be tok: always without a fingerprint, else when it starts the token's
// own (at least 8 characters, so a cut-short one never matches everything).
func (t TokenInfo) matches(tok string) bool {
	if t.Fingerprint == "" {
		return true
	}
	return len(t.Fingerprint) >= 8 && strings.HasPrefix(Fingerprint(tok), t.Fingerprint)
}

// API is Compass's HTTP API at base (http://<address>:8040). *HTTPClient implements it; the example box and tests fake it.
type API interface {
	Health(ctx context.Context, base string) (Health, error)
	Capabilities(ctx context.Context, base, token string) (Capabilities, error)
	Tokens(ctx context.Context, base, admin string) ([]TokenInfo, error)
	AddToken(ctx context.Context, base, admin, app string) (string, error)
	RevokeToken(ctx context.Context, base, admin, app string) error
	// Metrics reads GET /v1/metrics (admin); windows adds the usage of the last 1h, 24h or 7d.
	Metrics(ctx context.Context, base, admin string, windows []string) (Metrics, error)
}

// HTTPClient talks to a real Compass.
type HTTPClient struct {
	HTTP *http.Client
	t    kitcompass.Transport
}

// NewHTTPClient returns a client with short timeouts: Compass is on this box.
func NewHTTPClient() *HTTPClient { return &HTTPClient{HTTP: &http.Client{Timeout: 10 * time.Second}} }

func (c *HTTPClient) call(ctx context.Context, method, u, token string, out any) error {
	res, done, err := c.t.Do(ctx, kitcompass.Request{HTTP: c.HTTP, Path: u, Token: token, Method: method})
	defer done()
	if err != nil {
		var ce *kitcompass.Error
		var te *kitcompass.TransportError
		switch {
		case errors.As(err, &ce) && ce.Status == http.StatusUnauthorized:
			return ErrUnauthorized
		case errors.As(err, &ce):
			return fmt.Errorf("compass answered %d %s", ce.Status, ce.Code)
		case errors.As(err, &te):
			return fmt.Errorf("reach compass: %w", te.Err)
		}
		return err
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("read compass's answer: %w", err)
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("read compass's answer: %w", err)
	}
	return nil
}

// Health implements API.
func (c *HTTPClient) Health(ctx context.Context, base string) (Health, error) {
	var h Health
	return h, c.call(ctx, http.MethodGet, base+"/v1/health", "", &h)
}

// Capabilities implements API.
func (c *HTTPClient) Capabilities(ctx context.Context, base, token string) (Capabilities, error) {
	var out Capabilities
	return out, c.call(ctx, http.MethodGet, base+"/v1/capabilities", token, &out)
}

// Tokens implements API.
func (c *HTTPClient) Tokens(ctx context.Context, base, admin string) ([]TokenInfo, error) {
	var out struct {
		Tokens []TokenInfo `json:"tokens"`
	}
	return out.Tokens, c.call(ctx, http.MethodGet, base+"/v1/tokens", admin, &out)
}

// AddToken implements API.
func (c *HTTPClient) AddToken(ctx context.Context, base, admin, app string) (string, error) {
	var out struct {
		Token string `json:"token"`
	}
	if err := c.call(ctx, http.MethodPost, base+"/v1/tokens/"+url.PathEscape(app), admin, &out); err != nil {
		return "", err
	}
	if out.Token == "" {
		return "", errors.New("compass gave no token")
	}
	return out.Token, nil
}

// RevokeToken implements API. An app Compass has no token for is already revoked.
func (c *HTTPClient) RevokeToken(ctx context.Context, base, admin, app string) error {
	err := c.call(ctx, http.MethodDelete, base+"/v1/tokens/"+url.PathEscape(app), admin, nil)
	if err != nil && err.Error() == "compass answered 404 not_found" {
		return nil
	}
	return err
}
