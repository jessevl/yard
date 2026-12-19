// @file webhook.go
// @description The webhook channel: a JSON POST per notification, signed with HMAC-SHA256 when a secret is set.
//
// Webhook URLs often carry their own secret in the path (Slack, Discord, Home Assistant), so errors and audit
// entries name only the URL's scheme and host.
package notify

import (
	"bytes"
	"context"
	"crypto/hmac"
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
)

// SignatureHeader carries "sha256=" + the hex HMAC-SHA256 of the request body, keyed with the webhook secret.
const SignatureHeader = "X-Yard-Signature"

// Webhook is the webhook channel.
type Webhook struct {
	Enabled bool   `json:"enabled"`
	URL     string `json:"url"`
	Secret  string `json:"secret"`
	// ClearSecret removes the stored secret in a PUT (an empty Secret keeps it).
	ClearSecret bool  `json:"clearSecret,omitempty"`
	Quiet       Quiet `json:"quiet"`
}

func (w Webhook) validate() error {
	if (w.URL != "" || w.Enabled) && (!httpURL(w.URL) || len(w.URL) > 2000) {
		return invalid("The webhook must be an http:// or https:// address.")
	}
	if len(w.Secret) > 500 {
		return invalid("The webhook secret is too long.")
	}
	return nil
}

// Origin is the scheme and host of a URL, the only part of a webhook URL that is safe to log.
func Origin(raw string) string {
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "the webhook"
	}
	return u.Scheme + "://" + u.Host
}

// webhookAlert is the alert in a webhook payload.
type webhookAlert struct {
	ID     string `json:"id"`
	Level  string `json:"level"`
	Title  string `json:"title"`
	Detail string `json:"detail"`
}

// webhookPayload is the JSON body; "sent" is inside the signed body so receivers can refuse old replays.
type webhookPayload struct {
	Host  string       `json:"host"`
	Event string       `json:"event"` // opened, resolved or test
	Alert webhookAlert `json:"alert"`
	Link  string       `json:"link"`
	Sent  string       `json:"sent"`
}

func (s *Service) sendWebhook(ctx context.Context, set Webhook, m Message) error {
	if set.URL == "" {
		return errors.New("no webhook address")
	}
	event := "opened"
	switch {
	case m.Resolved:
		event = "resolved"
	case m.Level == "":
		event = "test"
	}
	body, err := json.Marshal(webhookPayload{
		Host: s.hostName(), Event: event, Link: s.link(m), Sent: s.now().UTC().Format(time.RFC3339),
		Alert: webhookAlert{ID: m.Group, Level: m.Level, Title: m.Title, Detail: m.Detail},
	})
	if err != nil {
		return fmt.Errorf("webhook payload: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	origin := Origin(set.URL)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, set.URL, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("webhook %s: bad address", origin)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Yard")
	req.Header.Set("X-Yard-Event", event)
	if set.Secret != "" {
		mac := hmac.New(sha256.New, []byte(set.Secret))
		mac.Write(body)
		req.Header.Set(SignatureHeader, "sha256="+hex.EncodeToString(mac.Sum(nil)))
	}
	res, err := s.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("webhook %s: %w", origin, withoutURL(err))
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 300))
		return fmt.Errorf("webhook %s: %s: %s", origin, res.Status, strings.TrimSpace(string(msg)))
	}
	return nil
}

// withoutURL drops the full URL the HTTP client puts in its errors, which may carry a secret path or topic.
func withoutURL(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}
