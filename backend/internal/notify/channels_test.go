// @file channels_test.go
// @description Tests for the mail server set through Yard (PocketBase settings, sealed password handed over at send time) and the signed webhook channel.
package notify

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/mailer"
)

func TestSMTPThroughYard(t *testing.T) {
	h := newHarness(t)
	put := func(body string) int {
		t.Helper()
		rec := h.do(http.MethodPut, "/api/yard/settings/notifications", body)
		if strings.Contains(rec.Body.String(), "pw_secret") {
			t.Fatalf("the password leaked: %s", rec.Body)
		}
		return rec.Code
	}
	smtp := `"smtp":{"host":"smtp.example.com","port":465,"tls":"tls","username":"yard","password":"pw_secret","fromAddress":"yard@orchard.example","fromName":"Orchard"}`
	body := `{"email":{"enabled":true,"recipients":["jelle@example.com"]},` + smtp + `}`
	if code := put(body); code != http.StatusOK {
		t.Fatalf("put: %d", code)
	}

	pb := h.app.Settings()
	if !pb.SMTP.Enabled || pb.SMTP.Host != "smtp.example.com" || pb.SMTP.Port != 465 || !pb.SMTP.TLS || pb.SMTP.Username != "yard" ||
		pb.SMTP.Password != "" || pb.Meta.SenderAddress != "yard@orchard.example" || pb.Meta.SenderName != "Orchard" {
		t.Fatalf("PocketBase settings %+v %+v", pb.SMTP, pb.Meta)
	}
	raw, _ := h.svc.record()
	if sealed := raw.GetString("smtpPassword"); !strings.HasPrefix(sealed, "v1:") || strings.Contains(sealed, "pw_secret") {
		t.Fatalf("the password is not sealed: %q", sealed)
	}
	var v view
	rec := h.do(http.MethodGet, "/api/yard/settings/notifications", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil || v.SMTP == nil || v.SMTP.Password != Mask || v.SMTP.TLS != TLSImplicit || !v.SMTPReady {
		t.Fatalf("read: %s", rec.Body)
	}

	// The SMTP client gets the password at send time, and only then.
	password := func() string {
		c := &mailer.SMTPClient{}
		if err := h.svc.withSMTPPassword(&core.MailerEvent{Mailer: c}); err != nil {
			t.Fatal(err)
		}
		return c.Password
	}
	if password() != "pw_secret" {
		t.Fatal("the mailer did not get the password")
	}
	for _, keep := range []string{"", Mask} {
		if code := put(strings.Replace(body, "pw_secret", keep, 1)); code != http.StatusOK || password() != "pw_secret" {
			t.Fatalf("PUT with password %q: %d", keep, code)
		}
	}
	// Leaving smtp out keeps the mail server.
	if code := put(`{"email":{"enabled":true,"recipients":["jelle@example.com"]}}`); code != http.StatusOK || !h.app.Settings().SMTP.Enabled {
		t.Fatalf("PUT without smtp: %d", code)
	}

	// The test send goes through PocketBase's mailer with Yard's sender.
	var res map[string]TestResult
	rec = h.do(http.MethodPost, "/api/yard/settings/notifications/test", "")
	if json.Unmarshal(rec.Body.Bytes(), &res) != nil || !res[ChannelEmail].OK {
		t.Fatalf("test: %s", rec.Body)
	}
	if m := h.app.TestMailer.LastMessage(); m.From.Address != "yard@orchard.example" || m.From.Name != "Orchard" || m.To[0].Address != "jelle@example.com" {
		t.Fatalf("mail %+v", m)
	}

	if code := put(strings.Replace(body, `"password":"pw_secret"`, `"password":"","clearPassword":true`, 1)); code != http.StatusOK || password() != "" {
		t.Fatalf("clear: %d", code)
	}
	if code := put(`{"smtp":{"host":""}}`); code != http.StatusOK || h.app.Settings().SMTP.Enabled {
		t.Fatalf("turn off: %d", code)
	}
	for _, bad := range []string{
		`{"smtp":{"host":"smtp://x","port":587,"fromAddress":"a@b.c"}}`,
		`{"smtp":{"host":"smtp.example.com","port":0,"fromAddress":"a@b.c"}}`,
		`{"smtp":{"host":"smtp.example.com","port":587,"tls":"ssl","fromAddress":"a@b.c"}}`,
		`{"smtp":{"host":"smtp.example.com","port":587,"fromAddress":"nope"}}`,
	} {
		if code := put(bad); code != http.StatusBadRequest {
			t.Errorf("%s: %d", bad, code)
		}
	}
	var entries []*core.Record
	_ = h.app.RecordQuery("audit").AndWhere(dbx.HashExp{"action": "settings.notifications"}).All(&entries)
	for _, e := range entries {
		if d, _ := json.Marshal(e.Get("detail")); strings.Contains(string(d), "pw_secret") {
			t.Fatalf("audit leaks the password: %s", d)
		}
	}
}

func TestWebhook(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	url := h.ntfy.URL + "/hook/s3cretpath"
	h.settings(t, func(s *Settings) { s.Webhook = Webhook{Enabled: true, URL: url, Secret: "whsec"} })

	var delivered int
	m := failedMsg
	m.Delivered = func(time.Time) { delivered++ }
	h.svc.Enqueue(m)
	h.svc.Tick(ctx)
	hits := h.ntfyHits()
	if len(hits) != 1 || delivered != 1 {
		t.Fatalf("%d requests, delivered %d", len(hits), delivered)
	}
	got := hits[0]
	mac := hmac.New(sha256.New, []byte("whsec"))
	mac.Write([]byte(got.body))
	if sig := got.header.Get(SignatureHeader); sig != "sha256="+hex.EncodeToString(mac.Sum(nil)) {
		t.Fatalf("signature %q", sig)
	}
	var p webhookPayload
	if err := json.Unmarshal([]byte(got.body), &p); err != nil {
		t.Fatal(err)
	}
	if got.path != "/hook/s3cretpath" || got.header.Get("Content-Type") != "application/json" || got.header.Get("X-Yard-Event") != "opened" ||
		p.Host != "orchard" || p.Event != "opened" || p.Link != "https://yard.local/apps/vaultwarden" || p.Sent != "2026-10-22T14:00:00Z" ||
		p.Alert != (webhookAlert{ID: "a1", Level: LevelFailed, Title: failedMsg.Title, Detail: failedMsg.Detail}) {
		t.Fatalf("request %s %+v %s", got.path, got.header, got.body)
	}

	// Masked in reads, kept on an empty PUT; no secret, no signature.
	set, _ := h.svc.Load()
	if set.Masked().Webhook.Secret != Mask {
		t.Fatal("the secret is not masked")
	}
	h.settings(t, func(s *Settings) { s.Webhook.Secret = "" })
	if set, _ := h.svc.Load(); set.Webhook.Secret != "whsec" {
		t.Fatal("an empty PUT dropped the secret")
	}
	h.settings(t, func(s *Settings) { s.Webhook.ClearSecret = true })
	h.svc.Enqueue(Message{Group: "a1", Resolved: true, Level: LevelFailed, Title: failedMsg.Title})
	h.svc.Tick(ctx)
	hits = h.ntfyHits()
	if len(hits) != 2 || hits[1].header.Get(SignatureHeader) != "" || !strings.Contains(hits[1].body, `"event":"resolved"`) {
		t.Fatalf("resolution %+v", hits[len(hits)-1])
	}

	// Same retries and quiet time as the other channels.
	h.failures.Store(1)
	h.svc.Enqueue(Message{Group: "b", Level: LevelWatch, Title: "watch"})
	h.svc.Tick(ctx)
	h.clock.Set(at("14:00").Add(30 * time.Second))
	h.svc.Tick(ctx)
	if n := len(h.ntfyHits()); n != 4 || h.svc.Pending() != 0 {
		t.Fatalf("retry: %d requests, %d pending", n, h.svc.Pending())
	}
	h.settings(t, func(s *Settings) { s.Webhook.Quiet = Quiet{Enabled: true, Start: "14:00", End: "15:00"} })
	h.svc.Enqueue(Message{Group: "c", Level: LevelWatch, Title: "held"})
	h.svc.Tick(ctx)
	if n := len(h.ntfyHits()); n != 4 || h.svc.Pending() != 1 {
		t.Fatalf("quiet: %d requests, %d pending", n, h.svc.Pending())
	}

	// The test send covers the webhook, and errors never show the URL's path.
	h.settings(t, func(s *Settings) { s.Webhook.URL = "http://127.0.0.1:1/hook/s3cretpath" })
	res, err := h.svc.Test(ctx)
	if err != nil || res[ChannelWebhook].OK || strings.Contains(res[ChannelWebhook].Error, "s3cretpath") ||
		!strings.Contains(res[ChannelWebhook].Error, "http://127.0.0.1:1") {
		t.Fatalf("test %+v %v", res, err)
	}
	h.settings(t, func(s *Settings) { s.Webhook.URL = url })
	if res, _ := h.svc.Test(ctx); !res[ChannelWebhook].OK || !strings.Contains(h.ntfyHits()[4].body, `"event":"test"`) {
		t.Fatalf("test %+v", res)
	}

	if _, err := h.svc.Save(Settings{Webhook: Webhook{Enabled: true, URL: "ftp://x"}}); err == nil {
		t.Fatal("an ftp:// webhook was accepted")
	}
}

// A fresh box shows an empty sender, not PocketBase's own default ("support@example.com", "Support").
func TestFreshBoxHasNoSender(t *testing.T) {
	h := newHarness(t)
	set, err := h.svc.Load()
	if err != nil {
		t.Fatal(err)
	}
	if set.SMTP != nil && (set.SMTP.FromAddress != "" || set.SMTP.FromName != "") {
		t.Fatalf("a fresh box offers a sender: %+v", set.SMTP)
	}
}
