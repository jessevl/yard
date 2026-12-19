// @file notify.go
// @description Sends alert notifications by e-mail, ntfy and webhook: a queue per channel with quiet times, retries with backoff, and a callback when the first channel delivers.
// Used by: internal/alerts (Message, Enqueue), internal/server (wiring).
//
// The queue lives in memory. Messages held for a quiet time or waiting for a retry are lost on restart; internal/alerts
// re-sends the opening message of every open alert that was never delivered when it starts, so nothing that matters
// is lost, at worst an opening is sent a second time.
package notify

import (
	"context"
	"net/http"
	"sync"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/secrets"
)

// Alert levels, as internal/alerts stores them.
const (
	LevelWatch  = "watch"
	LevelFailed = "failed"
)

// Retries: 30 s, 1, 2, 4, 8, 16 minutes, then 30-minute steps, for maxAttempts sends in all (about 1.5 hours).
const (
	firstRetry  = 30 * time.Second
	maxRetry    = 30 * time.Minute
	maxAttempts = 8
)

// Message is one notification about an alert.
type Message struct {
	// Group is the alert's id: a later message for the same alert replaces one still waiting on a channel.
	Group string
	// Resolved marks the message that the alert has cleared; otherwise the alert opened (or got worse).
	Resolved bool
	// Level is the alert's level (LevelWatch or LevelFailed); empty for a test message.
	Level  string
	Title  string
	Detail string
	// Link is the path of the screen that fixes it ("/apps/paperless"); it is made absolute with the app URL.
	Link string
	// Delivered, when set, is called once, after the first channel delivers this message.
	Delivered func(at time.Time)
}

// word is the label the subject and title start with.
func (m Message) word() string {
	switch {
	case m.Resolved:
		return "Resolved"
	case m.Level == LevelFailed:
		return "Failed"
	case m.Level == LevelWatch:
		return "Watch"
	}
	return "Test"
}

// Options configure a Service. Zero values pick the defaults.
type Options struct {
	Now        func() time.Time
	HTTPClient *http.Client
	// HostName names the box in every message; default: "Yard".
	HostName func() string
	// BaseURL makes links absolute; default: PocketBase's application URL setting.
	BaseURL func() string
	// TickEvery is how often the queue is checked for held and retried messages; default 5 s.
	TickEvery time.Duration
	// FakeMail makes e-mail "arrive" without a connection to any mail server: the example box (the fake host) has no
	// network to send from. Recipients and a mail server are still required, so the form's own checks show.
	FakeMail bool
}

// Service owns the notification settings and the delivery queue.
type Service struct {
	app        core.App
	box        *secrets.Box
	now        func() time.Time
	httpClient *http.Client
	hostName   func() string
	baseURL    func() string
	tickEvery  time.Duration
	fakeMail   bool

	mu    sync.Mutex
	queue []*delivery
	wake  chan struct{}
}

// item is a message shared by its deliveries, so Delivered fires once whichever channel gets there first.
type item struct {
	Message
	once sync.Once
}

type delivery struct {
	it       *item
	channel  string
	due      time.Time
	attempts int
	sending  bool
}

// New returns a service; call Run to send in the background, or Tick to send what is due now.
func New(app core.App, box *secrets.Box, opts Options) *Service {
	s := &Service{app: app, box: box, now: opts.Now, httpClient: opts.HTTPClient, hostName: opts.HostName, baseURL: opts.BaseURL,
		tickEvery: opts.TickEvery, fakeMail: opts.FakeMail, wake: make(chan struct{}, 1)}
	if s.now == nil {
		s.now = time.Now
	}
	if s.httpClient == nil {
		s.httpClient = &http.Client{Timeout: 20 * time.Second}
	}
	if s.hostName == nil {
		s.hostName = func() string { return "Yard" }
	}
	if s.baseURL == nil {
		s.baseURL = func() string { return app.Settings().Meta.AppURL }
	}
	if s.tickEvery <= 0 {
		s.tickEvery = 5 * time.Second
	}
	s.bindSMTPPassword()
	return s
}

// Enqueue queues m on every enabled channel, holding it through each channel's quiet time.
//
// A message replaces one for the same alert that is still waiting on a channel. A resolution that finds the
// opening still waiting drops both: the person never heard of the alert, so there is nothing to clear.
func (s *Service) Enqueue(m Message) {
	set, err := s.Load()
	if err != nil {
		s.app.Logger().Error("notify: cannot read the notification settings", "error", err)
		return
	}
	now := s.now()
	it := &item{Message: m}
	s.mu.Lock()
	for _, ch := range []struct {
		name    string
		enabled bool
		quiet   Quiet
	}{{ChannelEmail, set.Email.Enabled, set.Email.Quiet}, {ChannelNtfy, set.Ntfy.Enabled, set.Ntfy.Quiet},
		{ChannelWebhook, set.Webhook.Enabled, set.Webhook.Quiet}} {
		if !ch.enabled {
			continue
		}
		dropped := s.dropWaitingLocked(m.Group, ch.name)
		if m.Resolved && (dropped || !set.NotifyResolved) {
			continue
		}
		failed := !m.Resolved && m.Level == LevelFailed
		s.queue = append(s.queue, &delivery{it: it, channel: ch.name, due: ch.quiet.holdUntil(now, failed)})
	}
	s.mu.Unlock()
	s.poke()
}

// dropWaitingLocked removes the deliveries of group on channel that have not gone out, and reports whether any did.
func (s *Service) dropWaitingLocked(group, channel string) bool {
	if group == "" {
		return false
	}
	dropped := false
	kept := s.queue[:0]
	for _, d := range s.queue {
		if d.it.Group == group && d.channel == channel && !d.sending {
			dropped = true
			continue
		}
		kept = append(kept, d)
	}
	s.queue = kept
	return dropped
}

func (s *Service) poke() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Pending is how many deliveries wait in the queue (held, retrying or due).
func (s *Service) Pending() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.queue)
}

// Run sends due messages until ctx ends: at once after Enqueue, and every TickEvery for held and retried ones.
func (s *Service) Run(ctx context.Context) {
	t := time.NewTicker(s.tickEvery)
	defer t.Stop()
	for {
		s.Tick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.wake:
		}
	}
}

// Tick sends every delivery that is due now. A failure is logged and retried with backoff; after maxAttempts the
// delivery is dropped. Failures never reach the caller: a broken channel must not stop alerting.
func (s *Service) Tick(ctx context.Context) {
	now := s.now()
	s.mu.Lock()
	var due []*delivery
	for _, d := range s.queue {
		if !d.sending && !d.due.After(now) {
			d.sending = true
			due = append(due, d)
		}
	}
	s.mu.Unlock()
	if len(due) == 0 {
		return
	}
	set, err := s.Load()
	for _, d := range due {
		sendErr := err
		if sendErr == nil {
			sendErr = s.send(ctx, set, d.channel, d.it.Message)
		}
		s.finish(d, sendErr)
	}
}

// send delivers m on one channel with the current settings, so a fixed address or token applies to retries. A channel
// turned off since the message was queued sends nothing.
func (s *Service) send(ctx context.Context, set Settings, channel string, m Message) error {
	switch channel {
	case ChannelEmail:
		if !set.Email.Enabled {
			return nil
		}
		return s.sendEmail(ctx, set.Email, m)
	case ChannelNtfy:
		if !set.Ntfy.Enabled {
			return nil
		}
		return s.sendNtfy(ctx, set.Ntfy, m)
	case ChannelWebhook:
		if !set.Webhook.Enabled {
			return nil
		}
		return s.sendWebhook(ctx, set.Webhook, m)
	}
	return nil
}

func (s *Service) finish(d *delivery, err error) {
	now := s.now()
	s.mu.Lock()
	d.sending = false
	d.attempts++
	remove := err == nil || d.attempts >= maxAttempts
	if !remove {
		d.due = now.Add(backoff(d.attempts))
	}
	if remove {
		for i, q := range s.queue {
			if q == d {
				s.queue = append(s.queue[:i], s.queue[i+1:]...)
				break
			}
		}
	}
	s.mu.Unlock()
	log := s.app.Logger()
	switch {
	case err == nil:
		if d.it.Delivered != nil {
			d.it.once.Do(func() { d.it.Delivered(now) })
		}
	case remove:
		log.Error("notify: giving up", "channel", d.channel, "title", d.it.Title, "attempts", d.attempts, "error", err)
	default:
		log.Warn("notify: send failed, will retry", "channel", d.channel, "title", d.it.Title, "attempt", d.attempts, "retryAt", d.due, "error", err)
	}
}

// backoff is the wait after the given number of failed attempts: 30 s doubling, at most 30 minutes.
func backoff(attempts int) time.Duration {
	d := firstRetry
	for i := 1; i < attempts && d < maxRetry; i++ {
		d *= 2
	}
	return min(d, maxRetry)
}

// TestResult is the outcome of a test message on one channel.
type TestResult struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

// Test sends a test message on each enabled channel now, ignoring quiet times and retries, and reports each result.
func (s *Service) Test(ctx context.Context) (map[string]TestResult, error) {
	return s.TestWith(ctx, nil)
}

// TestWith is Test with the settings as they are typed but not saved yet: draft's values replace the saved ones, and an
// empty or masked secret keeps the saved one. Nothing is stored.
func (s *Service) TestWith(ctx context.Context, draft *Settings) (map[string]TestResult, error) {
	set, err := s.Load()
	if err != nil {
		return nil, err
	}
	var smtp *SMTP
	if draft != nil {
		draft.SMTP.defaultSender()
		if err := draft.validate(); err != nil {
			return nil, err
		}
		set, smtp = overlay(set, *draft)
	}
	m := Message{Title: "Notifications from " + s.hostName() + " work",
		Detail: "This is a test from Yard. Alerts about " + s.hostName() + " will arrive like this.", Link: "/settings"}
	out := map[string]TestResult{}
	if set.Email.Enabled {
		out[ChannelEmail] = result(s.sendEmailVia(ctx, smtp, set.Email, m))
	}
	if set.Ntfy.Enabled {
		out[ChannelNtfy] = result(s.sendNtfy(ctx, set.Ntfy, m))
	}
	if set.Webhook.Enabled {
		out[ChannelWebhook] = result(s.sendWebhook(ctx, set.Webhook, m))
	}
	return out, nil
}

// overlay is saved with the typed draft on top (secrets that were left empty or masked stay as saved), and the typed
// mail server when there is one with a host.
func overlay(saved, draft Settings) (Settings, *SMTP) {
	keep := func(typed, stored string, clear bool) string {
		if clear {
			return ""
		}
		if typed == "" || typed == Mask {
			return stored
		}
		return typed
	}
	out := draft
	out.Ntfy.Token = keep(draft.Ntfy.Token, saved.Ntfy.Token, draft.Ntfy.ClearToken)
	out.Webhook.Secret = keep(draft.Webhook.Secret, saved.Webhook.Secret, draft.Webhook.ClearSecret)
	if draft.SMTP == nil || draft.SMTP.Host == "" {
		return out, nil
	}
	typed := *draft.SMTP
	if saved.SMTP != nil {
		typed.Password = keep(typed.Password, saved.SMTP.Password, typed.ClearPassword)
	}
	return out, &typed
}

func result(err error) TestResult {
	if err != nil {
		return TestResult{Error: err.Error()}
	}
	return TestResult{OK: true}
}
