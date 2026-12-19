// @file terminal_test.go
// @description Tests the container shell over a real WebSocket against the example box: ticket rules, authorization, the fake shell round trip, resize, exit, idle timeout and the audit trail.
package terminal

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"
	"github.com/coder/websocket"

	"yard/internal/auth"
	"yard/internal/docker"
	"yard/internal/fakehost"
	"yard/internal/hostexec"
	"yard/internal/testutil"
)

var t0 = time.Date(2026, 10, 22, 11, 58, 0, 0, time.UTC)

const running = "drift-drift-1"

type harness struct {
	srv    *testutil.Server
	ts     *httptest.Server
	box    *fakehost.Box
	svc    *Service
	admin  string
	shares string
	now    atomic.Pointer[time.Time]
}

func newHarness(t *testing.T, idle time.Duration) *harness {
	t.Helper()
	h := &harness{box: fakehost.New(func() time.Time { return t0 }, hostexec.Options{})}
	start := t0
	h.now.Store(&start)
	h.srv = testutil.NewServer(t, func(app *tests.TestApp) {
		h.svc = New(app, Options{Docker: h.box.Docker, Host: h.box.Exec, IdleTimeout: idle, Now: func() time.Time { return *h.now.Load() }})
		app.OnServe().BindFunc(func(se *core.ServeEvent) error {
			h.svc.Routes(se.Router)
			return se.Next()
		})
	})
	h.ts = httptest.NewServer(h.srv.Handler())
	t.Cleanup(h.ts.Close)
	h.admin = newUser(t, h.srv.App, "jelle", auth.RoleAdmin)
	h.shares = newUser(t, h.srv.App, "sam", auth.RoleMember)
	return h
}

func newUser(t *testing.T, app core.App, name, role string) string {
	t.Helper()
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	u := core.NewRecord(users)
	u.Set("linuxName", name)
	u.Set("role", role)
	u.SetPassword("a long password for " + name)
	if err := app.Save(u); err != nil {
		t.Fatal(err)
	}
	token, err := u.NewAuthToken()
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func (h *harness) post(t *testing.T, path, token string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, h.ts.URL+path, nil)
	if token != "" {
		req.Header.Set("Authorization", token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { res.Body.Close() })
	return res
}

func (h *harness) ticket(t *testing.T, container string) Ticket {
	t.Helper()
	res := h.post(t, "/api/yard/containers/"+container+"/shell", h.admin)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("ticket = %d", res.StatusCode)
	}
	var tk Ticket
	if err := json.NewDecoder(res.Body).Decode(&tk); err != nil {
		t.Fatal(err)
	}
	return tk
}

func (h *harness) dial(path string, header http.Header) (*websocket.Conn, *http.Response, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return websocket.Dial(ctx, "ws"+strings.TrimPrefix(h.ts.URL, "http")+path, &websocket.DialOptions{HTTPHeader: header})
}

// session reads frames: binary output is collected as text, text frames as control messages.
type session struct {
	t    *testing.T
	conn *websocket.Conn
	out  strings.Builder
	msgs []message
}

func (s *session) until(want string) {
	s.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for !strings.Contains(s.out.String(), want) {
		typ, data, err := s.conn.Read(ctx)
		if err != nil {
			s.t.Fatalf("waiting for %q, output %q, messages %v: %v", want, s.out.String(), s.msgs, err)
		}
		s.take(typ, data)
	}
}

func (s *session) take(typ websocket.MessageType, data []byte) {
	if typ == websocket.MessageBinary {
		s.out.Write(data)
		return
	}
	var m message
	_ = json.Unmarshal(data, &m)
	s.msgs = append(s.msgs, m)
}

// drain reads until the server closes the socket.
func (s *session) drain() {
	s.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for {
		typ, data, err := s.conn.Read(ctx)
		if err != nil {
			if websocket.CloseStatus(err) != websocket.StatusNormalClosure {
				s.t.Fatalf("closed with %v", err)
			}
			return
		}
		s.take(typ, data)
	}
}

func (s *session) has(kind string) *message {
	for i := range s.msgs {
		if s.msgs[i].Type == kind {
			return &s.msgs[i]
		}
	}
	return nil
}

func (h *harness) auditRecords(t *testing.T) (actions []string, details map[string]string) {
	t.Helper()
	recs, err := h.srv.App.FindAllRecords("audit")
	if err != nil {
		t.Fatal(err)
	}
	details = map[string]string{}
	for _, r := range recs {
		key := r.GetString("action") + " " + r.GetString("target")
		actions = append(actions, key)
		details[key] = r.GetString("detail") + "|" + r.GetString("actor")
	}
	return actions, details
}

// waitAudit waits for the close record (written after the socket closes) and returns its detail and actor.
func waitAudit(t *testing.T, h *harness, want string) string {
	t.Helper()
	for range 100 {
		actions, details := h.auditRecords(t)
		if slices.Contains(actions, want) {
			return details[want]
		}
		time.Sleep(20 * time.Millisecond)
	}
	actions, _ := h.auditRecords(t)
	t.Fatalf("audit lacks %q: %v", want, actions)
	return ""
}

func TestTicketNeedsAnAdminAndARunningUserContainer(t *testing.T) {
	h := newHarness(t, 0)
	p := "/api/yard/containers/" + running + "/shell"
	if res := h.post(t, p, ""); res.StatusCode != http.StatusUnauthorized {
		t.Errorf("anonymous = %d", res.StatusCode)
	}
	if res := h.post(t, p, h.shares); res.StatusCode != http.StatusForbidden {
		t.Errorf("shares = %d", res.StatusCode)
	}
	if res := h.post(t, "/api/yard/containers/nope/shell", h.admin); res.StatusCode != http.StatusNotFound {
		t.Errorf("missing = %d", res.StatusCode)
	}
	if res := h.post(t, "/api/yard/containers/speedtest-speedtest-tracker-1/shell", h.admin); res.StatusCode != http.StatusConflict {
		t.Errorf("stopped container = %d", res.StatusCode)
	}
	ctx := context.Background()
	_, _ = h.box.Docker.CreateContainer(ctx, docker.CreateSpec{Name: "yard-proxy", Image: "caddy:2"})
	_ = h.box.Docker.StartContainer(ctx, "yard-proxy")
	if res := h.post(t, "/api/yard/containers/yard-proxy/shell", h.admin); res.StatusCode != http.StatusForbidden {
		t.Errorf("system container = %d", res.StatusCode)
	}
}

func waitSize(t *testing.T, h *harness, exec string, rows, cols uint) {
	t.Helper()
	for range 100 {
		if r, c, _ := h.box.Docker.ExecSize(exec); r == rows && c == cols {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	r, c, _ := h.box.Docker.ExecSize(exec)
	t.Fatalf("size = %d x %d, want %d x %d", r, c, rows, cols)
}

func TestShellRoundTripWithTicket(t *testing.T) {
	h := newHarness(t, 0)
	tk := h.ticket(t, running)
	conn, _, err := h.dial(tk.Socket+"?ticket="+tk.Ticket+"&cols=100&rows=30", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	s := &session{t: t, conn: conn}
	s.until("/ # ")
	ready := s.has("ready")
	if ready == nil || ready.Container != running {
		t.Fatalf("ready = %v", s.msgs)
	}
	waitSize(t, h, ready.Exec, 30, 100) // the initial size came from the query

	ctx := context.Background()
	if err := conn.Write(ctx, websocket.MessageBinary, []byte("echo hello\r")); err != nil {
		t.Fatal(err)
	}
	s.until("hello\r\n/ # ")

	msg, _ := json.Marshal(message{Type: "resize", Cols: 120, Rows: 40})
	if err := conn.Write(ctx, websocket.MessageText, msg); err != nil {
		t.Fatal(err)
	}
	waitSize(t, h, ready.Exec, 40, 120)

	if err := conn.Write(ctx, websocket.MessageBinary, []byte("exit\r")); err != nil {
		t.Fatal(err)
	}
	s.drain()
	if m := s.has("exit"); m == nil || m.Code != 0 {
		t.Fatalf("exit message = %v", s.msgs)
	}
	waitAudit(t, h, "container.shell_open container:"+running)
	closed := waitAudit(t, h, "container.shell_close container:"+running)
	if !strings.Contains(closed, `"reason":"exit"`) || !strings.Contains(closed, "|user:") {
		t.Errorf("close record = %s", closed)
	}
}

func TestSocketWithoutCredentialsOrTicketIsRefused(t *testing.T) {
	h := newHarness(t, 0)
	tk := h.ticket(t, running)
	cases := []struct {
		name, path string
		header     http.Header
		want       int
	}{
		{"no ticket", tk.Socket, nil, http.StatusUnauthorized},
		{"wrong ticket", tk.Socket + "?ticket=nope", nil, http.StatusUnauthorized},
		{"shares token", tk.Socket, http.Header{"Authorization": {h.shares}}, http.StatusForbidden},
	}
	for _, c := range cases {
		_, res, err := h.dial(c.path, c.header)
		if err == nil || res == nil || res.StatusCode != c.want {
			t.Errorf("%s: err=%v res=%v, want %d", c.name, err, res, c.want)
		}
	}
	if actions, _ := h.auditRecords(t); slices.Contains(actions, "container.shell_open container:"+running) {
		t.Error("a refused socket was audited as opened")
	}
}

func TestTicketIsSingleUseAndBoundToItsContainer(t *testing.T) {
	h := newHarness(t, 0)
	tk := h.ticket(t, running)
	conn, _, err := h.dial(tk.Socket+"?ticket="+tk.Ticket, nil)
	if err != nil {
		t.Fatal(err)
	}
	conn.CloseNow()
	if _, res, err := h.dial(tk.Socket+"?ticket="+tk.Ticket, nil); err == nil || res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("second use: err=%v", err)
	}

	other := h.ticket(t, "immich-redis-1")
	if _, res, err := h.dial(tk.Socket+"?ticket="+other.Ticket, nil); err == nil || res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("ticket for another container: err=%v", err)
	}
}

func TestTicketExpires(t *testing.T) {
	h := newHarness(t, 0)
	tk := h.ticket(t, running)
	later := t0.Add(DefaultTicketTTL + time.Second)
	h.now.Store(&later)
	if _, res, err := h.dial(tk.Socket+"?ticket="+tk.Ticket, nil); err == nil || res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expired ticket: err=%v", err)
	}
}

func TestAdminTokenHeaderNeedsNoTicket(t *testing.T) {
	h := newHarness(t, 0)
	conn, _, err := h.dial("/api/yard/containers/"+running+"/shell/socket", http.Header{"Authorization": {h.admin}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	(&session{t: t, conn: conn}).until("/ # ")
}

func TestIdleSessionIsClosedAndAudited(t *testing.T) {
	h := newHarness(t, 150*time.Millisecond)
	tk := h.ticket(t, running)
	conn, _, err := h.dial(tk.Socket+"?ticket="+tk.Ticket, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	s := &session{t: t, conn: conn}
	s.until("/ # ")
	s.drain()
	if s.has("timeout") == nil {
		t.Fatalf("messages = %v", s.msgs)
	}
	if closed := waitAudit(t, h, "container.shell_close container:"+running); !strings.Contains(closed, `"reason":"idle"`) {
		t.Errorf("close record = %s", closed)
	}
}
