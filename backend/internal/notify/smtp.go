// @file smtp.go
// @description The mail server for e-mail notifications, set through Yard: written into PocketBase's SMTP and sender settings so app.NewMailClient uses it, with the password sealed on Yard's own record.
//
// Yard doesn't set PocketBase's EncryptionEnv, so PocketBase would keep an SMTP password in plain text. Instead the
// password never enters PocketBase's settings: an OnMailerSend hook hands it to the SMTP client just before it sends.
package notify

import (
	"fmt"
	"net/mail"
	"strings"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/hook"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/mailer"
)

// TLS modes.
const (
	// TLSStartTLS upgrades a plain connection (usually port 587); PocketBase's TLS=false.
	TLSStartTLS = "starttls"
	// TLSImplicit connects over TLS from the start (usually port 465); PocketBase's TLS=true.
	TLSImplicit = "tls"
)

// SMTP is the mail server. An empty Host turns e-mail sending off.
type SMTP struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	TLS      string `json:"tls"`
	Username string `json:"username"`
	Password string `json:"password"`
	// ClearPassword removes the stored password in a PUT (an empty Password keeps it).
	ClearPassword bool   `json:"clearPassword,omitempty"`
	FromAddress   string `json:"fromAddress"`
	FromName      string `json:"fromName"`
}

// loadSMTP reads the mail server from PocketBase's settings; the password is filled in by Load.
func (s *Service) loadSMTP() *SMTP {
	set := s.app.Settings()
	out := &SMTP{TLS: TLSStartTLS}
	// Until a mail server is saved, the sender is PocketBase's own default ("support@example.com", "Support"), not
	// something the person typed, so it is not offered back as if it were theirs.
	if !set.SMTP.Enabled {
		return out
	}
	out.FromAddress, out.FromName = set.Meta.SenderAddress, set.Meta.SenderName
	out.Host, out.Port, out.Username = set.SMTP.Host, set.SMTP.Port, set.SMTP.Username
	if set.SMTP.TLS {
		out.TLS = TLSImplicit
	}
	return out
}

// defaultSender sends from the account's own address when none is given and the user name is one (Gmail, Fastmail and
// most providers sign in with it), so the field can stay empty. A user name that is not an address needs a sender.
func (m *SMTP) defaultSender() {
	if m == nil || m.Host == "" || m.FromAddress != "" {
		return
	}
	if a, err := mail.ParseAddress(m.Username); err == nil && a.Address == m.Username {
		m.FromAddress = m.Username
	}
}

func (m SMTP) validate() error {
	if m.Host == "" {
		return nil
	}
	if len(m.Host) > 253 || strings.ContainsAny(m.Host, " /:@?#") {
		return invalid("The mail server is a host name such as smtp.example.com.")
	}
	if m.Port < 1 || m.Port > 65535 {
		return invalid("The mail server port is 1 to 65535.")
	}
	if m.TLS != "" && m.TLS != TLSStartTLS && m.TLS != TLSImplicit {
		return invalid("The mail server's TLS is %q or %q.", TLSStartTLS, TLSImplicit)
	}
	if m.FromAddress == "" {
		return invalid("Add the \"Send from\" address: your user name is not an e-mail address.")
	}
	if a, err := mail.ParseAddress(m.FromAddress); err != nil || a.Address != m.FromAddress {
		return invalid("The sender %q is not an e-mail address.", m.FromAddress)
	}
	if len(m.FromName) > 255 || len(m.Username) > 255 || len(m.Password) > 500 {
		return invalid("The sender name, user name or password is too long.")
	}
	return nil
}

// smtpSettings is PocketBase's settings with m applied, for Save to store. The password is never put there, and one
// set by hand in the PocketBase dashboard (dev only) is removed, since Yard's sealed copy now applies.
func (s *Service) smtpSettings(m SMTP) (*core.Settings, error) {
	pb, err := s.app.Settings().Clone()
	if err != nil {
		return nil, fmt.Errorf("copy settings: %w", err)
	}
	pb.SMTP.Password = ""
	if m.Host == "" {
		pb.SMTP.Enabled = false
		return pb, nil
	}
	pb.SMTP.Enabled = true
	pb.SMTP.Host, pb.SMTP.Port, pb.SMTP.Username = m.Host, m.Port, m.Username
	pb.SMTP.TLS = m.TLS == TLSImplicit
	pb.SMTP.AuthMethod = mailer.SMTPAuthPlain
	pb.Meta.SenderAddress = m.FromAddress
	pb.Meta.SenderName = m.FromName
	if pb.Meta.SenderName == "" {
		pb.Meta.SenderName = "Yard"
	}
	return pb, nil
}

// bindSMTPPassword gives every SMTP client the sealed password just before it sends, so app.NewMailClient works for
// Yard and PocketBase alike without the password ever being stored in PocketBase's settings.
func (s *Service) bindSMTPPassword() {
	s.app.OnMailerSend().Bind(&hook.Handler[*core.MailerEvent]{Id: "yardSMTPPassword", Func: s.withSMTPPassword})
}

func (s *Service) withSMTPPassword(e *core.MailerEvent) error {
	if c, ok := e.Mailer.(*mailer.SMTPClient); ok {
		rec, err := s.record()
		if err != nil {
			return err
		}
		pw, err := s.open(rec, "smtpPassword")
		if err != nil {
			return err
		}
		if pw != "" {
			c.Password = pw
		}
	}
	return e.Next()
}
