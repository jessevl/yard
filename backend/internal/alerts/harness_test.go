// @file harness_test.go
// @description Test harness for the alerts engine: a movable clock, the example box with containers whose health a test can change, fake disk and memory sources, and a recording notifier.
package alerts

import (
	"context"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"

	"yard/internal/auth"
	"yard/internal/docker"
	"yard/internal/fakehost"
	"yard/internal/hostexec"
	"yard/internal/notify"
	"yard/internal/secrets"
	"yard/internal/testutil"
)

// clock is a time a test moves by hand.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) Add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// box is the example box with a health override per container name ("unhealthy", "healthy", "restarting").
type box struct {
	*fakehost.Docker
	mu        sync.Mutex
	overrides map[string]string
	version   *docker.Version // when set, the engine reports this version
}

func (b *box) set(name, status string) {
	b.mu.Lock()
	b.overrides[name] = status
	b.mu.Unlock()
}

func (b *box) Version(ctx context.Context) (docker.Version, error) {
	b.mu.Lock()
	v := b.version
	b.mu.Unlock()
	if v != nil {
		return *v, nil
	}
	return b.Docker.Version(ctx)
}

func (b *box) Containers(ctx context.Context) ([]docker.Container, error) {
	list, err := b.Docker.Containers(ctx)
	b.mu.Lock()
	defer b.mu.Unlock()
	for i, c := range list {
		switch b.overrides[c.Name()] {
		case "unhealthy":
			list[i].Status = strings.Replace(c.Status, "(healthy)", "(unhealthy)", 1)
		case "healthy":
			list[i].State, list[i].Status = "running", "Up 3 minutes (healthy)"
		case "restarting":
			list[i].State, list[i].Status = "restarting", "Restarting (1) 5 seconds ago"
		}
	}
	return list, err
}

type fsSource struct {
	mu  sync.Mutex
	fss []FSUsage
}

func (f *fsSource) Filesystems() []FSUsage {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]FSUsage(nil), f.fss...)
}

func (f *fsSource) setUsed(pct uint64) {
	f.mu.Lock()
	f.fss = []FSUsage{{Mount: "/srv/data", Device: "/dev/sdb1", Size: 1000 * 1000 * 1000 * 1000, Used: pct * 10 * 1000 * 1000 * 1000}}
	f.mu.Unlock()
}

type memSource struct {
	mu sync.Mutex
	m  MemSample
}

func (s *memSource) Memory() MemSample {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.m
}

func (s *memSource) set(m MemSample) {
	s.mu.Lock()
	s.m = m
	s.mu.Unlock()
}

type recorder struct {
	mu   sync.Mutex
	msgs []notify.Message
}

func (r *recorder) Enqueue(m notify.Message) {
	r.mu.Lock()
	r.msgs = append(r.msgs, m)
	r.mu.Unlock()
}

func (r *recorder) all() []notify.Message {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]notify.Message(nil), r.msgs...)
}

type harness struct {
	srv    *testutil.Server
	app    *tests.TestApp
	clock  *clock
	box    *box
	fs     *fsSource
	mem    *memSource
	health *healthSource
	eng    *Engine
	notify *notify.Service
	rec    *recorder
	admin  string
	shares string
}

// harnessOpts picks the notifier: the real notify service (e-mail through the test mailer) or a recorder.
type harnessOpts struct {
	realNotify bool
}

func newHarness(t *testing.T, o harnessOpts) *harness {
	t.Helper()
	h := &harness{clock: &clock{t: time.Date(2026, 10, 22, 14, 0, 0, 0, time.UTC)}, fs: &fsSource{}, mem: &memSource{}, health: &healthSource{}, rec: &recorder{}}
	fh := fakehost.New(h.clock.Now, hostexec.Options{})
	h.box = &box{Docker: fh.Docker, overrides: map[string]string{}}
	key, _ := secrets.New(make([]byte, 32))
	h.srv = testutil.NewServer(t, func(app *tests.TestApp) {
		h.app = app
		h.notify = notify.New(app, key, notify.Options{Now: h.clock.Now, HostName: func() string { return "orchard" },
			BaseURL: func() string { return "https://yard.local" }})
		var n Notifier = h.rec
		if o.realNotify {
			n = h.notify
		}
		h.eng = New(app, Options{Docker: h.box, Filesystems: h.fs, Memory: h.mem, Health: h.health, Notifier: n, Now: h.clock.Now})
		app.OnServe().BindFunc(func(se *core.ServeEvent) error {
			h.eng.Routes(se.Router)
			h.notify.Routes(se.Router)
			return se.Next()
		})
	})
	h.admin = h.user(t, "jelle", auth.RoleAdmin)
	h.shares = h.user(t, "sam", auth.RoleMember)
	return h
}

func (h *harness) user(t *testing.T, name, role string) string {
	t.Helper()
	users, err := h.app.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	u := core.NewRecord(users)
	u.Set("linuxName", name)
	u.Set("role", role)
	u.SetPassword("a long password for " + name)
	if err := h.app.Save(u); err != nil {
		t.Fatal(err)
	}
	token, err := u.NewAuthToken()
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func (h *harness) do(method, path, token, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", token)
	}
	return h.srv.Do(req)
}

// eval evaluates once at the current clock.
func (h *harness) eval(t *testing.T) {
	t.Helper()
	if err := h.eng.Evaluate(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// open is the open alert with key, if any.
func (h *harness) open(t *testing.T, key string) (Alert, bool) {
	t.Helper()
	recs, err := h.eng.openRecords()
	if err != nil {
		t.Fatal(err)
	}
	if rec, ok := recs[key]; ok {
		return alertOf(rec), true
	}
	return Alert{}, false
}

func (h *harness) get(t *testing.T, id string) Alert {
	t.Helper()
	rec, err := h.app.FindRecordById(Collection, id)
	if err != nil {
		t.Fatal(err)
	}
	return alertOf(rec)
}

// enableEmail turns e-mail on with an SMTP server set, which the test app's mailer intercepts.
func (h *harness) enableEmail(t *testing.T) {
	t.Helper()
	s := h.app.Settings()
	s.SMTP.Enabled, s.SMTP.Host, s.SMTP.Port = true, "smtp.example.com", 587
	s.Meta.SenderName, s.Meta.SenderAddress = "Yard", "yard@example.com"
	if err := h.app.Save(s); err != nil {
		t.Fatal(err)
	}
	set, err := h.notify.Load()
	if err != nil {
		t.Fatal(err)
	}
	set.Email.Enabled, set.Email.Recipients = true, []string{"jelle@example.com"}
	if _, err := h.notify.Save(set); err != nil {
		t.Fatal(err)
	}
}

// healthSource is the disks package's SMART findings.
type healthSource struct {
	mu     sync.Mutex
	issues []DiskIssue
	err    error
}

func (s *healthSource) DiskIssues() ([]DiskIssue, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]DiskIssue(nil), s.issues...), s.err
}

func (s *healthSource) set(err error, issues ...DiskIssue) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.issues, s.err = issues, err
}
