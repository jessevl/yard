// @file host_test.go
// @description Tests the host shell: ticket and authorization rules, that the command is exactly `login -f <the admin's Linux user>`, the output and keystroke round trip, resize, audit of open and close without keystrokes.
package terminal

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func (h *harness) hostTicket(t *testing.T) Ticket {
	t.Helper()
	res := h.post(t, "/api/yard/host/shell", h.admin)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("host ticket = %d", res.StatusCode)
	}
	var tk Ticket
	if err := json.NewDecoder(res.Body).Decode(&tk); err != nil {
		t.Fatal(err)
	}
	return tk
}

func TestHostShellIsAdminOnly(t *testing.T) {
	h := newHarness(t, time.Minute)
	if res := h.post(t, "/api/yard/host/shell", ""); res.StatusCode != http.StatusUnauthorized {
		t.Errorf("no token: %d", res.StatusCode)
	}
	if res := h.post(t, "/api/yard/host/shell", h.shares); res.StatusCode != http.StatusForbidden {
		t.Errorf("shares-only: %d", res.StatusCode)
	}
	for _, hdr := range []http.Header{nil, {"Authorization": {h.shares}}} {
		_, res, err := h.dial("/api/yard/host/shell/socket", hdr)
		if err == nil || res == nil || (res.StatusCode != 401 && res.StatusCode != 403) {
			t.Errorf("socket opened without admin rights: %v %v", res, err)
		}
	}
	// A ticket is for the host shell only: a container ticket does not open it, and the other way round.
	ct := h.ticket(t, running)
	if _, res, err := h.dial("/api/yard/host/shell/socket?ticket="+ct.Ticket, nil); err == nil || res.StatusCode != 401 {
		t.Errorf("container ticket opened the host shell: %v %v", res, err)
	}
	ht := h.hostTicket(t)
	if _, res, err := h.dial(ct.Socket+"?ticket="+ht.Ticket, nil); err == nil || res.StatusCode != 401 {
		t.Errorf("host ticket opened a container shell: %v %v", res, err)
	}
	if n := len(h.box.Exec.Sessions()); n != 0 {
		t.Fatalf("%d shells were started by refused requests", n)
	}
}

func TestHostShellRunsLoginAsTheAdmin(t *testing.T) {
	h := newHarness(t, time.Minute)
	tk := h.hostTicket(t)
	if tk.Socket != "/api/yard/host/shell/socket" || tk.Container != "host" {
		t.Fatalf("ticket %+v", tk)
	}
	conn, _, err := h.dial(tk.Socket+"?cols=120&rows=40&ticket="+tk.Ticket, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	sess := &session{t: t, conn: conn}

	var s interface {
		Print(string)
		End(int)
		Typed() []byte
	}
	for range 100 {
		if ss := h.box.Exec.Sessions(); len(ss) == 1 {
			s = ss[0]
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if s == nil {
		t.Fatal("no session started")
	}
	calls := h.box.Exec.Calls()
	last := calls[len(calls)-1]
	if last.Name != "login" || strings.Join(last.Args, " ") != "-f jelle" || !strings.HasPrefix(last.Actor, "user:") {
		t.Fatalf("command %+v", last)
	}
	if sz := h.box.Exec.Sessions()[0].Sizes(); len(sz) != 1 || sz[0].Cols != 120 || sz[0].Rows != 40 {
		t.Fatalf("size %v", sz)
	}

	s.Print("jelle@orchard:~$ ")
	sess.until("jelle@orchard:~$ ")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := conn.Write(ctx, websocket.MessageBinary, []byte("hunter2-secret\n")); err != nil {
		t.Fatal(err)
	}
	if err := conn.Write(ctx, websocket.MessageText, []byte(`{"type":"resize","cols":100,"rows":30}`)); err != nil {
		t.Fatal(err)
	}
	for range 100 {
		if len(s.Typed()) > 0 && len(h.box.Exec.Sessions()[0].Sizes()) == 2 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if string(s.Typed()) != "hunter2-secret\n" {
		t.Fatalf("typed %q", s.Typed())
	}
	s.End(0)
	sess.drain()
	if m := sess.has("exit"); m == nil || m.Code != 0 {
		t.Fatalf("messages %+v", sess.msgs)
	}
	if sess.has("ready") == nil {
		t.Fatal("no ready message")
	}

	detail := waitAudit(t, h, "host.shell_close host:jelle")
	if !strings.Contains(detail, `"reason":"exit"`) || !strings.Contains(detail, "user:") {
		t.Fatalf("close audit %q", detail)
	}
	actions, details := h.auditRecords(t)
	if !strings.Contains(strings.Join(actions, "\n"), "host.shell_open host:jelle") {
		t.Fatalf("actions %v", actions)
	}
	for k, v := range details {
		if strings.Contains(k+v, "hunter2") {
			t.Fatalf("keystrokes reached the audit log: %s %s", k, v)
		}
	}
}

func TestHostShellClosedByTheBrowserIsAudited(t *testing.T) {
	h := newHarness(t, time.Minute)
	tk := h.hostTicket(t)
	conn, _, err := h.dial(tk.Socket+"?ticket="+tk.Ticket, nil)
	if err != nil {
		t.Fatal(err)
	}
	for range 100 {
		if len(h.box.Exec.Sessions()) == 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	_ = conn.Close(websocket.StatusNormalClosure, "bye")
	detail := waitAudit(t, h, "host.shell_close host:jelle")
	if !strings.Contains(detail, `"reason":"closed"`) {
		t.Fatalf("close audit %q", detail)
	}
	// The hang-up reached the program.
	if code := h.box.Exec.Sessions()[0].Wait(); code != 129 {
		t.Fatalf("exit code %d", code)
	}
}

func TestHostShellNeedsALinuxUser(t *testing.T) {
	h := newHarness(t, time.Minute)
	root := newUser(t, h.srv.App, "root", "admin")
	req, _ := http.NewRequest(http.MethodPost, h.ts.URL+"/api/yard/host/shell", nil)
	req.Header.Set("Authorization", root)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusConflict {
		t.Fatalf("root admin got %d", res.StatusCode)
	}
}

// A Yard admin can have a Linux name without a Linux user. The shell would open only to die with "Authentication failure", so
// the ticket says why instead.
func TestHostShellRefusesAnAdminWhoseLinuxUserIsGone(t *testing.T) {
	h := newHarness(t, time.Minute)
	h.svc.opts.HostUser = func(name string) bool { return name != "jelle" }
	if res := h.post(t, "/api/yard/host/shell", h.admin); res.StatusCode != http.StatusConflict {
		t.Fatalf("ticket for a missing Linux user = %d", res.StatusCode)
	}
	if _, res, err := h.dial("/api/yard/host/shell/socket", http.Header{"Authorization": {h.admin}}); err == nil || res == nil || res.StatusCode != http.StatusConflict {
		t.Fatalf("socket for a missing Linux user: %v %v", res, err)
	}
	if n := len(h.box.Exec.Sessions()); n != 0 {
		t.Fatalf("%d shells were started", n)
	}
	h.svc.opts.HostUser = func(string) bool { return true }
	if res := h.post(t, "/api/yard/host/shell", h.admin); res.StatusCode != http.StatusOK {
		t.Fatalf("ticket for an existing user = %d", res.StatusCode)
	}
}
