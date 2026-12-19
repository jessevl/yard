/**
 * @file smtp_test.go
 * @description The mail server's sender: empty means the user name when that is an e-mail address, and an error on "Send from" when it is not.
 */
package notify

import "testing"

func TestSMTPSenderDefaultsToUserName(t *testing.T) {
	m := SMTP{Host: "smtp.example.com", Port: 587, TLS: TLSStartTLS, Username: "me@example.com"}
	m.defaultSender()
	if m.FromAddress != "me@example.com" || m.validate() != nil {
		t.Fatalf("sender = %q, err = %v", m.FromAddress, m.validate())
	}
	n := SMTP{Host: "smtp.example.com", Port: 587, TLS: TLSStartTLS, Username: "apikey"}
	n.defaultSender()
	if n.FromAddress != "" || n.validate() == nil {
		t.Fatalf("a user name that is no address must need a sender, got %q", n.FromAddress)
	}
}
