// @file notify_test.go
// @description Tests for notifications: ntfy headers and token against httptest, e-mail through the test mailer, quiet times, retries, resolutions, and the settings endpoints (masking, keep-the-token PUT, validation, test sends).
package notify

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"

	"yard/internal/auth"
	"yard/internal/secrets"
	"yard/internal/testutil"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) Set(t time.Time) {
	c.mu.Lock()
	c.t = t
	c.mu.Unlock()
}

type ntfyHit struct {
	path   string
	header http.Header
	body   string
}

type harness struct {
	srv   *testutil.Server
	app   *tests.TestApp
	svc   *Service
	clock *clock
	admin string

	ntfy     *httptest.Server
	mu       sync.Mutex
	hits     []ntfyHit
	failures atomic.Int32 // the next n ntfy requests answer 500
}

func at(hhmm string) time.Time {
	t, _ := time.Parse("2006-01-02 15:04", "2026-10-22 "+hhmm)
	return t
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{clock: &clock{t: at("14:00")}}
	h.ntfy = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		h.mu.Lock()
		h.hits = append(h.hits, ntfyHit{r.URL.Path, r.Header.Clone(), string(body)})
		h.mu.Unlock()
		if h.failures.Add(-1) >= 0 {
			http.Error(w, "try later", http.StatusInternalServerError)
			return
		}
		w.Write([]byte(`{"id":"x"}`))
	}))
	t.Cleanup(h.ntfy.Close)
	key, _ := secrets.New(make([]byte, 32))
	h.srv = testutil.NewServer(t, func(app *tests.TestApp) {
		h.app = app
		h.svc = New(app, key, Options{Now: h.clock.Now, HostName: func() string { return "orchard" }, BaseURL: func() string { return "https://yard.local" }})
		app.OnServe().BindFunc(func(se *core.ServeEvent) error {
			h.svc.Routes(se.Router)
			return se.Next()
		})
	})
	users, _ := h.app.FindCollectionByNameOrId("users")
	u := core.NewRecord(users)
	u.Set("linuxName", "jelle")
	u.Set("role", auth.RoleAdmin)
	u.SetPassword("a long password for jelle")
	if err := h.app.Save(u); err != nil {
		t.Fatal(err)
	}
	h.admin, _ = u.NewAuthToken()
	return h
}

func (h *harness) ntfyHits() []ntfyHit {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]ntfyHit(nil), h.hits...)
}

func (h *harness) settings(t *testing.T, edit func(*Settings)) {
	t.Helper()
	set, err := h.svc.Load()
	if err != nil {
		t.Fatal(err)
	}
	edit(&set)
	if _, err := h.svc.Save(set); err != nil {
		t.Fatal(err)
	}
}

func (h *harness) useNtfy(t *testing.T, token string) {
	h.settings(t, func(s *Settings) {
		s.Ntfy = Ntfy{Enabled: true, Server: h.ntfy.URL, Topic: "orchard-alerts", Token: token}
	})
}

func (h *harness) useEmail(t *testing.T, quiet Quiet) {
	t.Helper()
	s := h.app.Settings()
	s.SMTP.Enabled, s.SMTP.Host, s.SMTP.Port = true, "smtp.example.com", 587
	if err := h.app.Save(s); err != nil {
		t.Fatal(err)
	}
	h.settings(t, func(s *Settings) {
		s.Email = Email{Enabled: true, Recipients: []string{"jelle@example.com"}, Quiet: quiet}
	})
}

func (h *harness) do(method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", h.admin)
	return h.srv.Do(req)
}

var failedMsg = Message{Group: "a1", Level: LevelFailed, Title: "vaultwarden is unhealthy", Detail: "Failing for 2 minutes.", Link: "/apps/vaultwarden"}

func TestNtfyHeadersAndToken(t *testing.T) {
	h := newHarness(t)
	h.useNtfy(t, "tk_secret")
	var delivered int
	m := failedMsg
	m.Delivered = func(time.Time) { delivered++ }
	h.svc.Enqueue(m)
	h.svc.Tick(context.Background())

	hits := h.ntfyHits()
	if len(hits) != 1 || delivered != 1 || h.svc.Pending() != 0 {
		t.Fatalf("hits %d, delivered %d, pending %d", len(hits), delivered, h.svc.Pending())
	}
	got := hits[0]
	want := map[string]string{
		"Title": "[orchard] Failed: vaultwarden is unhealthy", "Priority": "4", "Tags": "rotating_light,yard",
		"Authorization": "Bearer tk_secret", "Click": "https://yard.local/apps/vaultwarden",
	}
	for k, v := range want {
		if got.header.Get(k) != v {
			t.Errorf("%s: %q, want %q", k, got.header.Get(k), v)
		}
	}
	if got.path != "/orchard-alerts" || got.body != "Failing for 2 minutes.\nhttps://yard.local/apps/vaultwarden" {
		t.Fatalf("request %s %q", got.path, got.body)
	}

	// Without a token, no Authorization header; a resolution is low priority with a check mark.
	h.useNtfy(t, "")
	h.settings(t, func(s *Settings) { s.Ntfy.ClearToken = true })
	h.svc.Enqueue(Message{Group: "a1", Resolved: true, Level: LevelFailed, Title: "vaultwarden is unhealthy"})
	h.svc.Tick(context.Background())
	hits = h.ntfyHits()
	if len(hits) != 2 || hits[1].header.Get("Authorization") != "" || hits[1].header.Get("Priority") != "2" ||
		hits[1].header.Get("Tags") != "white_check_mark,yard" || hits[1].header.Get("Title") != "[orchard] Resolved: vaultwarden is unhealthy" {
		t.Fatalf("resolution %+v", hits[len(hits)-1])
	}
}

func TestRetryWithBackoff(t *testing.T) {
	h := newHarness(t)
	h.useNtfy(t, "")
	ctx := context.Background()
	var delivered []time.Time
	m := failedMsg
	m.Delivered = func(at time.Time) { delivered = append(delivered, at) }
	h.failures.Store(2)
	h.svc.Enqueue(m)
	h.svc.Tick(ctx) // fails
	h.svc.Tick(ctx) // not due yet
	h.clock.Set(at("14:00").Add(29 * time.Second))
	h.svc.Tick(ctx)
	if n := len(h.ntfyHits()); n != 1 {
		t.Fatalf("%d requests before the first retry is due", n)
	}
	h.clock.Set(at("14:00").Add(30 * time.Second))
	h.svc.Tick(ctx) // fails again: next try a minute later
	h.clock.Set(at("14:00").Add(89 * time.Second))
	h.svc.Tick(ctx)
	h.clock.Set(at("14:00").Add(90 * time.Second))
	h.svc.Tick(ctx)
	if n := len(h.ntfyHits()); n != 3 || len(delivered) != 1 || !delivered[0].Equal(at("14:00").Add(90*time.Second)) || h.svc.Pending() != 0 {
		t.Fatalf("%d requests, delivered %v, pending %d", n, delivered, h.svc.Pending())
	}

	// A channel that never works is given up after maxAttempts, and the failure never escapes.
	h.failures.Store(100)
	h.svc.Enqueue(m)
	for i := 0; i < 20; i++ {
		h.svc.Tick(ctx)
		h.clock.Set(h.clock.Now().Add(maxRetry))
	}
	if n := len(h.ntfyHits()); n != 3+maxAttempts || h.svc.Pending() != 0 || len(delivered) != 1 {
		t.Fatalf("%d requests, pending %d", n, h.svc.Pending())
	}
}

func TestQuietTime(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.useEmail(t, Quiet{Enabled: true, Start: "22:00", End: "07:00"})
	watch := Message{Group: "w", Level: LevelWatch, Title: "/srv/data is 85% full"}

	// At 23:30 both a watch and a failed alert are held until 07:00.
	h.clock.Set(at("23:30"))
	h.svc.Enqueue(watch)
	h.svc.Enqueue(failedMsg)
	h.svc.Tick(ctx)
	h.clock.Set(at("06:59").AddDate(0, 0, 1))
	h.svc.Tick(ctx)
	if n := h.app.TestMailer.TotalSend(); n != 0 {
		t.Fatalf("%d e-mails during quiet time", n)
	}
	h.clock.Set(at("07:00").AddDate(0, 0, 1))
	h.svc.Tick(ctx)
	if n := h.app.TestMailer.TotalSend(); n != 2 {
		t.Fatalf("%d e-mails after quiet time", n)
	}

	// Urgent lets failed alerts through, never watch ones.
	h.app.TestMailer.Reset()
	h.useEmail(t, Quiet{Enabled: true, Start: "22:00", End: "07:00", Urgent: true})
	h.clock.Set(at("23:30"))
	h.svc.Enqueue(Message{Group: "w2", Level: LevelWatch, Title: "watch"})
	h.svc.Enqueue(Message{Group: "f2", Level: LevelFailed, Title: "failed"})
	h.svc.Tick(ctx)
	if n := h.app.TestMailer.TotalSend(); n != 1 || h.app.TestMailer.LastMessage().Subject != "[orchard] Failed: failed" {
		t.Fatalf("urgent: %d e-mails", n)
	}

	// An alert that resolves while its opening is held is never mentioned.
	h.svc.Enqueue(Message{Group: "w2", Resolved: true, Level: LevelWatch, Title: "watch"})
	if n := h.svc.Pending(); n != 0 {
		t.Fatalf("%d deliveries left after the held alert resolved", n)
	}
}

func TestHoldUntil(t *testing.T) {
	night := Quiet{Enabled: true, Start: "22:00", End: "07:00"}
	day := Quiet{Enabled: true, Start: "13:00", End: "15:00"}
	cases := []struct {
		q          Quiet
		now, until time.Time
	}{
		{night, at("21:59"), at("21:59")},
		{night, at("22:00"), at("07:00").AddDate(0, 0, 1)},
		{night, at("03:00"), at("07:00")},
		{night, at("07:00"), at("07:00")},
		{day, at("14:30"), at("15:00")},
		{day, at("15:00"), at("15:00")},
		{Quiet{Start: "22:00", End: "07:00"}, at("23:00"), at("23:00")},
	}
	for _, c := range cases {
		if got := c.q.holdUntil(c.now, false); !got.Equal(c.until) {
			t.Errorf("%+v at %s: %s, want %s", c.q, c.now.Format("15:04"), got, c.until)
		}
	}
}

func TestResolutionsCanBeTurnedOff(t *testing.T) {
	h := newHarness(t)
	h.useEmail(t, Quiet{})
	h.settings(t, func(s *Settings) { s.NotifyResolved = false })
	h.svc.Enqueue(failedMsg)
	h.svc.Tick(context.Background())
	h.svc.Enqueue(Message{Group: failedMsg.Group, Resolved: true, Level: LevelFailed, Title: failedMsg.Title})
	h.svc.Tick(context.Background())
	if n := h.app.TestMailer.TotalSend(); n != 1 {
		t.Fatalf("%d e-mails", n)
	}
}

func TestSettingsMaskAndKeepToken(t *testing.T) {
	h := newHarness(t)
	put := func(body string) *httptest.ResponseRecorder {
		t.Helper()
		return h.do(http.MethodPut, "/api/yard/settings/notifications", body)
	}
	body := `{"email":{"enabled":true,"recipients":["jelle@example.com"],"quiet":{"enabled":true,"start":"22:00","end":"07:00","urgent":true}},
		"ntfy":{"enabled":true,"server":"https://ntfy.example.com/","topic":"orchard","token":"tk_secret","quiet":{}},"notifyResolved":true}`
	rec := put(body)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "tk_secret") {
		t.Fatalf("put: %d %s", rec.Code, rec.Body)
	}
	var v view
	rec = h.do(http.MethodGet, "/api/yard/settings/notifications", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("get: %d %s", rec.Code, rec.Body)
	}
	if v.Ntfy.Token != Mask || v.Ntfy.Server != "https://ntfy.example.com" || !v.Email.Quiet.Urgent || v.SMTPReady {
		t.Fatalf("read %+v", v)
	}
	raw, _ := h.svc.record()
	if sealed := raw.GetString("ntfyToken"); !strings.HasPrefix(sealed, "v1:") || strings.Contains(sealed, "tk_secret") {
		t.Fatalf("the token is not sealed: %q", sealed)
	}
	// The record API never shows the field either.
	if raw.Collection().Fields.GetByName("ntfyToken").GetHidden() != true {
		t.Fatal("ntfyToken is not hidden")
	}

	token := func() string {
		s, err := h.svc.Load()
		if err != nil {
			t.Fatal(err)
		}
		return s.Ntfy.Token
	}
	for _, keep := range []string{"", Mask} {
		if rec := put(strings.Replace(body, "tk_secret", keep, 1)); rec.Code != http.StatusOK || token() != "tk_secret" {
			t.Fatalf("PUT with token %q: %d, token now %q", keep, rec.Code, token())
		}
	}
	if rec := put(strings.Replace(body, `"token":"tk_secret"`, `"token":"","clearToken":true`, 1)); rec.Code != http.StatusOK || token() != "" {
		t.Fatalf("clear: %d %q", rec.Code, token())
	}

	var entries []*core.Record
	if err := h.app.RecordQuery("audit").AndWhere(dbx.HashExp{"action": "settings.notifications"}).All(&entries); err != nil || len(entries) != 4 {
		t.Fatalf("%d audit entries: %v", len(entries), err)
	}
	for _, e := range entries {
		if d, _ := json.Marshal(e.Get("detail")); strings.Contains(string(d), "tk_secret") || strings.Contains(string(d), "orchard") {
			t.Fatalf("audit detail leaks a secret: %s", d)
		}
	}

	for _, bad := range []string{
		`{"email":{"enabled":true,"recipients":[]}}`,
		`{"email":{"recipients":["not an address"]}}`,
		`{"ntfy":{"enabled":true,"server":"ftp://x","topic":"a"}}`,
		`{"ntfy":{"enabled":true,"server":"https://ntfy.sh","topic":"a/b"}}`,
		`{"email":{"quiet":{"enabled":true,"start":"25:00","end":"07:00"}}}`,
		`{"email":{"quiet":{"enabled":true,"start":"07:00","end":"07:00"}}}`,
		`{"unknown":1}`,
	} {
		if rec := put(bad); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", bad, rec.Code, rec.Body)
		}
	}
}

func TestTestEndpoint(t *testing.T) {
	h := newHarness(t)
	h.useNtfy(t, "tk_secret")
	h.settings(t, func(s *Settings) { s.Email = Email{Enabled: true, Recipients: []string{"jelle@example.com"}} })

	results := func() map[string]TestResult {
		t.Helper()
		rec := h.do(http.MethodPost, "/api/yard/settings/notifications/test", "")
		var out map[string]TestResult
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
			t.Fatalf("test: %d %s", rec.Code, rec.Body)
		}
		return out
	}
	// No SMTP server yet: e-mail reports why, ntfy still goes out.
	got := results()
	if got[ChannelEmail].OK || !strings.Contains(got[ChannelEmail].Error, "SMTP") || !got[ChannelNtfy].OK {
		t.Fatalf("results %+v", got)
	}
	h.useEmail(t, Quiet{Enabled: true, Start: "00:00", End: "23:59"}) // quiet time doesn't hold tests
	h.failures.Store(1)
	got = results()
	if !got[ChannelEmail].OK || got[ChannelNtfy].OK || !strings.Contains(got[ChannelNtfy].Error, "500") || strings.Contains(got[ChannelNtfy].Error, "tk_secret") {
		t.Fatalf("results %+v", got)
	}
	if s := h.app.TestMailer.LastMessage().Subject; s != "[orchard] Test: Notifications from orchard work" {
		t.Fatalf("subject %q", s)
	}
}

// A test with the form as typed uses those values and saves nothing.
func TestTestEndpointWithTypedSettings(t *testing.T) {
	h := newHarness(t)
	h.svc.fakeMail = true
	body := `{"email":{"enabled":true,"recipients":["jelle@example.com"],"quiet":{}},"ntfy":{"enabled":false,"server":"","topic":"","token":"","quiet":{}},"webhook":{"enabled":false,"url":"","secret":"","quiet":{}},` +
		`"smtp":{"host":"smtp.gmail.com","port":587,"tls":"starttls","username":"me@gmail.com","password":"typed","fromAddress":"me@gmail.com","fromName":"Orchard"},"notifyResolved":false}`
	rec := h.do(http.MethodPost, "/api/yard/settings/notifications/test", body)
	var out map[string]TestResult
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil || !out[ChannelEmail].OK {
		t.Fatalf("typed test: %d %s", rec.Code, rec.Body)
	}
	if h.app.Settings().SMTP.Enabled {
		t.Fatal("the test saved the mail server")
	}
	bad := strings.Replace(body, `"port":587`, `"port":0`, 1)
	if rec := h.do(http.MethodPost, "/api/yard/settings/notifications/test", bad); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad port: %d %s", rec.Code, rec.Body)
	}
}

func TestOverlayKeepsSavedSecretsWhenLeftEmpty(t *testing.T) {
	saved := Settings{Ntfy: Ntfy{Token: "tk"}, Webhook: Webhook{Secret: "ws"}, SMTP: &SMTP{Password: "pw"}}
	got, smtp := overlay(saved, Settings{Ntfy: Ntfy{Token: Mask}, Webhook: Webhook{ClearSecret: true}, SMTP: &SMTP{Host: "h", Password: ""}})
	if got.Ntfy.Token != "tk" || got.Webhook.Secret != "" || smtp == nil || smtp.Password != "pw" {
		t.Fatalf("overlay: %+v %+v", got, smtp)
	}
}
