// @file channels.go
// @description E-mail through PocketBase's mailer (its SMTP settings) and ntfy over HTTP; the webhook is in webhook.go.
//
// Neither ever logs or returns the ntfy token; errors name the channel and the server only.
package notify

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/tools/mailer"
)

// ErrNoSMTP means e-mail is on but PocketBase has no SMTP server set up; without one it would fall back to a
// sendmail binary the Yard container doesn't have.
var ErrNoSMTP = errors.New("no SMTP server is set up for Yard's e-mail")

// subject is "[host] Failed: title", so a person sees which box and how bad before opening the message.
func (s *Service) subject(m Message) string {
	return fmt.Sprintf("[%s] %s: %s", s.hostName(), m.word(), m.Title)
}

// body is the plain text shared by both channels: what happened, on which host, and the link that fixes it.
func (s *Service) body(m Message) string {
	var b strings.Builder
	b.WriteString(m.Title)
	b.WriteString("\n")
	if m.Detail != "" {
		b.WriteString("\n" + m.Detail + "\n")
	}
	fmt.Fprintf(&b, "\nHost: %s\n", s.hostName())
	if m.Level != "" {
		fmt.Fprintf(&b, "Level: %s\n", m.word())
	}
	if link := s.link(m); link != "" {
		fmt.Fprintf(&b, "Open in Yard: %s\n", link)
	}
	return b.String()
}

// link makes the message's path absolute with the app URL, when one is known.
func (s *Service) link(m Message) string {
	if m.Link == "" || strings.Contains(m.Link, "://") {
		return m.Link
	}
	base := strings.TrimRight(s.baseURL(), "/")
	if base == "" {
		return m.Link
	}
	return base + m.Link
}

func (s *Service) sendEmail(ctx context.Context, set Email, m Message) error {
	return s.sendEmailVia(ctx, nil, set, m)
}

// sendEmailVia sends through the mail server typed in the form (a test before saving), or through the saved one when
// typed is nil.
func (s *Service) sendEmailVia(_ context.Context, typed *SMTP, set Email, m Message) error {
	settings := s.app.Settings()
	if typed == nil && !settings.SMTP.Enabled {
		return ErrNoSMTP
	}
	to := make([]mail.Address, 0, len(set.Recipients))
	for _, r := range set.Recipients {
		to = append(to, mail.Address{Address: r})
	}
	if len(to) == 0 {
		return errors.New("no e-mail recipients")
	}
	from := mail.Address{Name: settings.Meta.SenderName, Address: settings.Meta.SenderAddress}
	var client mailer.Mailer
	if typed != nil {
		from = mail.Address{Name: typed.FromName, Address: typed.FromAddress}
		client = &mailer.SMTPClient{Host: typed.Host, Port: typed.Port, Username: typed.Username, Password: typed.Password, TLS: typed.TLS == TLSImplicit}
	} else {
		client = s.app.NewMailClient()
	}
	msg := &mailer.Message{
		From:    from,
		To:      to,
		Subject: s.subject(m),
		Text:    s.body(m),
	}
	if s.fakeMail {
		return nil
	}
	if err := client.Send(msg); err != nil {
		return fmt.Errorf("send e-mail: %w", err)
	}
	return nil
}

// ntfy priorities: 4 (high) for failed, 3 (default) for watch, 2 (low) for resolutions and tests.
func (m Message) ntfyPriority() string {
	switch {
	case m.Resolved || m.Level == "":
		return "2"
	case m.Level == LevelFailed:
		return "4"
	}
	return "3"
}

// ntfy turns tags it knows into emoji: rotating_light 🚨, warning ⚠️, white_check_mark ✅.
func (m Message) ntfyTags() string {
	switch {
	case m.Resolved:
		return "white_check_mark,yard"
	case m.Level == LevelFailed:
		return "rotating_light,yard"
	case m.Level == LevelWatch:
		return "warning,yard"
	}
	return "yard"
}

func (s *Service) sendNtfy(ctx context.Context, set Ntfy, m Message) error {
	if set.Server == "" || set.Topic == "" {
		return errors.New("no ntfy server or topic")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	body := m.Detail
	if body == "" {
		body = m.Title
	}
	if link := s.link(m); link != "" {
		body += "\n" + link
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(set.Server, "/")+"/"+set.Topic, strings.NewReader(body))
	if err != nil {
		return fmt.Errorf("ntfy request: %w", err)
	}
	req.Header.Set("Content-Type", "text/plain; charset=utf-8")
	// RFC 2047 keeps non-ASCII titles (app names) intact; ntfy decodes it. ASCII passes through unchanged.
	req.Header.Set("Title", mime.QEncoding.Encode("utf-8", fmt.Sprintf("[%s] %s: %s", s.hostName(), m.word(), m.Title)))
	req.Header.Set("Priority", m.ntfyPriority())
	req.Header.Set("Tags", m.ntfyTags())
	if link := s.link(m); strings.HasPrefix(link, "http") {
		req.Header.Set("Click", link)
	}
	if set.Token != "" {
		req.Header.Set("Authorization", "Bearer "+set.Token)
	}
	res, err := s.httpClient.Do(req)
	if err != nil {
		// The URL error would name the topic, which on a public server is as good as a password.
		return fmt.Errorf("ntfy %s: %w", set.Server, withoutURL(err))
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 300))
		return fmt.Errorf("ntfy %s: %s: %s", set.Server, res.Status, strings.TrimSpace(string(msg)))
	}
	return nil
}
