// @file settings.go
// @description The notification settings: e-mail recipients and the mail server, ntfy, a webhook, and a quiet time per channel, stored on Yard's one settings record (and the mail server in PocketBase's settings).
//
// Secrets (the ntfy token, the SMTP password, the webhook secret) are sealed with internal/secrets at rest and only
// ever leave this package masked.
package notify

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"net/url"
	"regexp"
	"strings"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

// SettingsCollection is the one-record collection that holds Yard's settings.
const SettingsCollection = "settings"

// Mask stands in for a stored secret in API reads. A PUT that sends it back (or an empty value) keeps the secret.
const Mask = "********"

// Channel names, as used in the API and the logs.
const (
	ChannelEmail   = "email"
	ChannelNtfy    = "ntfy"
	ChannelWebhook = "webhook"
)

// Quiet is a channel's quiet time: notifications that fall inside it are held and sent when it ends. Start and End
// are "HH:MM" in the server's time zone (TZ); a window whose end is before its start runs past midnight. Urgent lets
// failed alerts through anyway; watch alerts and resolutions are always held.
type Quiet struct {
	Enabled bool   `json:"enabled"`
	Start   string `json:"start"`
	End     string `json:"end"`
	Urgent  bool   `json:"urgent"`
}

// Email is the e-mail channel. Messages go through PocketBase's mailer with the mail server in SMTP.
type Email struct {
	Enabled    bool     `json:"enabled"`
	Recipients []string `json:"recipients"`
	Quiet      Quiet    `json:"quiet"`
}

// Ntfy is the ntfy channel: a POST to Server/Topic, with Token as a Bearer token when set.
type Ntfy struct {
	Enabled bool   `json:"enabled"`
	Server  string `json:"server"`
	Topic   string `json:"topic"`
	Token   string `json:"token"`
	// ClearToken removes the stored token in a PUT (an empty Token keeps it).
	ClearToken bool  `json:"clearToken,omitempty"`
	Quiet      Quiet `json:"quiet"`
}

// Settings are all notification settings.
type Settings struct {
	Email   Email   `json:"email"`
	Ntfy    Ntfy    `json:"ntfy"`
	Webhook Webhook `json:"webhook"`
	// SMTP is the mail server e-mail goes through. Reads always include it; a PUT that leaves it out keeps it as is.
	SMTP *SMTP `json:"smtp,omitempty"`
	// NotifyResolved also sends a message when an alert resolves.
	NotifyResolved bool `json:"notifyResolved"`
}

// Changes says which secrets a Save replaced or removed, for the audit entry (which never carries a secret).
type Changes struct {
	NtfyToken     bool
	SMTPPassword  bool
	WebhookSecret bool
}

func (s *Service) record() (*core.Record, error) {
	rec, err := s.app.FindFirstRecordByFilter(SettingsCollection, "id != ''")
	if err != nil {
		return nil, fmt.Errorf("read settings: %w", err)
	}
	return rec, nil
}

// Load reads the settings with every secret opened.
func (s *Service) Load() (Settings, error) {
	rec, err := s.record()
	if err != nil {
		return Settings{}, err
	}
	out := Settings{
		Email:          Email{Enabled: rec.GetBool("emailEnabled"), Recipients: []string{}},
		Ntfy:           Ntfy{Enabled: rec.GetBool("ntfyEnabled"), Server: rec.GetString("ntfyServer"), Topic: rec.GetString("ntfyTopic")},
		Webhook:        Webhook{Enabled: rec.GetBool("webhookEnabled"), URL: rec.GetString("webhookUrl")},
		SMTP:           s.loadSMTP(),
		NotifyResolved: rec.GetBool("notifyResolved"),
	}
	for field, dst := range map[string]any{"emailTo": &out.Email.Recipients, "emailQuiet": &out.Email.Quiet,
		"ntfyQuiet": &out.Ntfy.Quiet, "webhookQuiet": &out.Webhook.Quiet} {
		if err := unmarshalField(rec, field, dst); err != nil {
			return Settings{}, err
		}
	}
	for field, dst := range map[string]*string{"ntfyToken": &out.Ntfy.Token, "smtpPassword": &out.SMTP.Password, "webhookSecret": &out.Webhook.Secret} {
		if *dst, err = s.open(rec, field); err != nil {
			return Settings{}, err
		}
	}
	return out, nil
}

func unmarshalField(rec *core.Record, field string, v any) error {
	raw, err := json.Marshal(rec.Get(field))
	if err != nil {
		return fmt.Errorf("settings %s: %w", field, err)
	}
	if string(raw) == "null" {
		return nil
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return fmt.Errorf("settings %s: %w", field, err)
	}
	return nil
}

// open returns a sealed field opened, or "" when nothing is stored.
func (s *Service) open(rec *core.Record, field string) (string, error) {
	sealed := rec.GetString(field)
	if sealed == "" {
		return "", nil
	}
	plain, err := s.box.Open(sealed)
	if err != nil {
		return "", fmt.Errorf("open settings %s: %w", field, err)
	}
	return plain, nil
}

// seal stores value sealed in field: an empty or masked value keeps what is stored, clear removes it. It reports
// whether the field changed.
func (s *Service) seal(rec *core.Record, field, value string, clear bool) (bool, error) {
	switch {
	case clear:
		changed := rec.GetString(field) != ""
		rec.Set(field, "")
		return changed, nil
	case value == "" || value == Mask:
		return false, nil
	}
	sealed, err := s.box.Seal(value)
	if err != nil {
		return false, fmt.Errorf("seal settings %s: %w", field, err)
	}
	rec.Set(field, sealed)
	return true, nil
}

// Masked is s with every secret replaced by Mask (or empty when none is stored), for API reads.
func (s Settings) Masked() Settings {
	mask := func(v string) string {
		if v == "" {
			return ""
		}
		return Mask
	}
	s.Ntfy.Token, s.Ntfy.ClearToken = mask(s.Ntfy.Token), false
	s.Webhook.Secret, s.Webhook.ClearSecret = mask(s.Webhook.Secret), false
	if s.SMTP != nil {
		smtp := *s.SMTP
		smtp.Password, smtp.ClearPassword = mask(smtp.Password), false
		s.SMTP = &smtp
	}
	return s
}

// Save validates in and stores it, in one transaction: the channels on Yard's settings record, and the mail server in
// PocketBase's settings, all but its password, which stays sealed on Yard's record. For every secret, an empty or
// masked value keeps the stored one and the matching Clear flag removes it.
func (s *Service) Save(in Settings) (Changes, error) {
	var ch Changes
	in.SMTP.defaultSender()
	if err := in.validate(); err != nil {
		return ch, err
	}
	rec, err := s.record()
	if err != nil {
		return ch, err
	}
	if ch.NtfyToken, err = s.seal(rec, "ntfyToken", in.Ntfy.Token, in.Ntfy.ClearToken); err != nil {
		return ch, err
	}
	if ch.WebhookSecret, err = s.seal(rec, "webhookSecret", in.Webhook.Secret, in.Webhook.ClearSecret); err != nil {
		return ch, err
	}
	var pb *core.Settings
	if in.SMTP != nil {
		if ch.SMTPPassword, err = s.seal(rec, "smtpPassword", in.SMTP.Password, in.SMTP.ClearPassword); err != nil {
			return ch, err
		}
		if pb, err = s.smtpSettings(*in.SMTP); err != nil {
			return ch, err
		}
	}
	if in.Email.Recipients == nil {
		in.Email.Recipients = []string{}
	}
	rec.Set("emailEnabled", in.Email.Enabled)
	rec.Set("emailTo", in.Email.Recipients)
	rec.Set("emailQuiet", in.Email.Quiet)
	rec.Set("ntfyEnabled", in.Ntfy.Enabled)
	rec.Set("ntfyServer", strings.TrimRight(in.Ntfy.Server, "/"))
	rec.Set("ntfyTopic", in.Ntfy.Topic)
	rec.Set("ntfyQuiet", in.Ntfy.Quiet)
	rec.Set("webhookEnabled", in.Webhook.Enabled)
	rec.Set("webhookUrl", in.Webhook.URL)
	rec.Set("webhookQuiet", in.Webhook.Quiet)
	rec.Set("notifyResolved", in.NotifyResolved)
	err = s.app.RunInTransaction(func(tx core.App) error {
		if err := tx.Save(rec); err != nil {
			return err
		}
		if pb != nil {
			return tx.Save(pb)
		}
		return nil
	})
	if err != nil {
		return Changes{}, fmt.Errorf("save settings: %w", err)
	}
	return ch, nil
}

// ErrInvalid wraps every validation error, so handlers can answer 400 with its message.
var ErrInvalid = errors.New("invalid notification settings")

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, args...))
}

// ntfy topics are part of a URL path; ntfy itself allows these characters, up to 64 of them.
var topicPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// httpURL reports whether s is an absolute http:// or https:// URL without a fragment or user info.
func httpURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && u.Fragment == "" && u.User == nil
}

func (s Settings) validate() error {
	if len(s.Email.Recipients) > 20 {
		return invalid("At most 20 e-mail recipients.")
	}
	for _, r := range s.Email.Recipients {
		if a, err := mail.ParseAddress(r); err != nil || a.Address != r {
			return invalid("%q is not an e-mail address.", r)
		}
	}
	if s.Email.Enabled && len(s.Email.Recipients) == 0 {
		return invalid("Add at least one e-mail recipient.")
	}
	if s.Ntfy.Server != "" || s.Ntfy.Enabled {
		if !httpURL(s.Ntfy.Server) || strings.Contains(s.Ntfy.Server, "?") {
			return invalid("The ntfy server must be an http:// or https:// address.")
		}
	}
	if s.Ntfy.Topic != "" || s.Ntfy.Enabled {
		if !topicPattern.MatchString(s.Ntfy.Topic) {
			return invalid("The ntfy topic is 1 to 64 letters, digits, - or _.")
		}
	}
	if len(s.Ntfy.Token) > 500 {
		return invalid("The ntfy token is too long.")
	}
	if err := s.Webhook.validate(); err != nil {
		return err
	}
	if s.SMTP != nil {
		if err := s.SMTP.validate(); err != nil {
			return err
		}
	}
	for name, q := range map[string]Quiet{ChannelEmail: s.Email.Quiet, ChannelNtfy: s.Ntfy.Quiet, ChannelWebhook: s.Webhook.Quiet} {
		if err := q.validate(); err != nil {
			return invalid("%s quiet time: %v", name, err)
		}
	}
	return nil
}
