// @file claim.go
// @description The one call Yard makes to a freshly deployed suite app: POST /api/setup/claim on 127.0.0.1:<port>, with the sealed setup token. The address is built from a bundled port only, the dialer refuses anything but 127.0.0.1, redirects and proxies are off, and nothing here logs the token or the link (docs/api/suite.md).
// Used by: install.go.
package suite

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

const (
	claimTimeout = 10 * time.Second
	maxResponse  = 4 << 10
)

// claimRequest is the body of POST /api/setup/claim.
type claimRequest struct {
	Household struct {
		Name     string `json:"name"`
		TimeZone string `json:"timeZone"`
	} `json:"household"`
	Admin struct {
		Name  string `json:"name"`
		Email string `json:"email"`
	} `json:"admin"`
	PublicURL string `json:"publicUrl"`
}

// Claim is the link an app answers with.
type Claim struct {
	URL       string    `json:"url"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// claimURL is the only address a claim goes to.
func claimURL(port int) string { return fmt.Sprintf("http://127.0.0.1:%d/api/setup/claim", port) }

// errRefused marks a failure to connect: the app was not reached, so asking again is safe.
var errRefused = errors.New("the app did not answer yet")

// loopbackClient never leaves the machine: no proxy from the environment, no redirects, and a dialer that refuses
// every address but 127.0.0.1.
func loopbackClient() *http.Client {
	var d net.Dialer
	return &http.Client{
		Timeout: claimTimeout,
		Transport: &http.Transport{
			Proxy: nil,
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				host, _, err := net.SplitHostPort(addr)
				if err != nil || host != "127.0.0.1" {
					return nil, fmt.Errorf("refusing to dial %q: setup claims go to 127.0.0.1 only", addr)
				}
				return d.DialContext(ctx, "tcp4", addr)
			},
			DisableKeepAlives: true,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// statusError is an answer from the app other than 200. Its message is the app's own, trimmed and masked.
type statusError struct {
	Status  int
	Message string
}

func (e *statusError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("The app answered %d.", e.Status)
	}
	return fmt.Sprintf("The app answered %d: %s", e.Status, e.Message)
}

// postClaim makes one attempt. A connection that was refused returns errRefused; a 503 returns a statusError with
// Status 503 (the caller retries both); any other failure after the request left is final.
func postClaim(ctx context.Context, c *http.Client, port int, token string, body claimRequest) (Claim, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return Claim{}, fmt.Errorf("encode claim: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, claimURL(port), bytes.NewReader(payload))
	if err != nil {
		return Claim{}, fmt.Errorf("build claim request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Setup-Token", token)
	res, err := c.Do(req)
	if err != nil {
		var op *net.OpError
		if errors.As(err, &op) && op.Op == "dial" {
			return Claim{}, errRefused
		}
		// Never wrap the transport error as is: it carries the URL, and nothing may carry the token.
		return Claim{}, errors.New("Yard sent the claim but did not hear back")
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, maxResponse))
	if res.StatusCode != http.StatusOK {
		var e struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(raw, &e)
		msg := strings.ReplaceAll(strings.TrimSpace(e.Message), token, "••••••••")
		if len(msg) > 200 {
			msg = msg[:200]
		}
		return Claim{}, &statusError{Status: res.StatusCode, Message: msg}
	}
	var cl Claim
	if err := json.Unmarshal(raw, &cl); err != nil || cl.URL == "" || cl.ExpiresAt.IsZero() {
		return Claim{}, errors.New("The app was set up, but Yard did not hear back")
	}
	return cl, nil
}
