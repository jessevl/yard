// @file host.go
// @description The host shell: the same ticket-then-WebSocket protocol as the container shell, but the program is `login -f <the admin's own Linux user>` under a PTY on the host. Admin only; opening and closing are audited (who, when, from where, how it ended), never keystrokes.
// Used by: internal/server (wiring); docs/api/terminal.md.
//
// Why `login -f <user>` and not `bash -l` or `su`: login starts a real session for the account (PAM, limits, utmp, the
// user's own shell and groups), so the shell is exactly what that person would get over SSH, with their own
// privileges, and sudo works as it does for them. root is never opened, and an admin without a Linux user gets no
// shell. The command is built here from the account's linuxName alone; the hostexec entry pins it to `-f <user>`, so
// there is no way to add `-c` or any other argument.
package terminal

import (
	"context"
	"net/http"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/coder/websocket"

	"yard/internal/audit"
	"yard/internal/auth"
	"yard/internal/hostexec"
)

// hostTarget is the key a host-shell ticket is bound to, in place of a container ID.
const hostTarget = "host:shell"

// hostRoutes registers the host shell's endpoints when a Starter is configured.
func (s *Service) hostRoutes(post, get func(path string, h func(*core.RequestEvent) error)) {
	if s.opts.Host == nil {
		return
	}
	post("/api/yard/host/shell", s.hostTicket)
	get("/api/yard/host/shell/socket", s.hostSocket)
}

// hostCommand is the login command for an admin, or false when the account has no usable Linux user.
func hostCommand(user *core.Record, actor string) (hostexec.Cmd, bool) {
	name := user.GetString("linuxName")
	if name == "" || name == "root" {
		return hostexec.Cmd{}, false
	}
	return hostexec.Cmd{Name: "login", Args: []string{"-f", name}, Actor: actor}, true
}

// hostUserOK is true when the account names a Linux user that can be logged in as.
func (s *Service) hostUserOK(user *core.Record) bool {
	if _, ok := hostCommand(user, ""); !ok {
		return false
	}
	return s.opts.HostUser == nil || s.opts.HostUser(user.GetString("linuxName"))
}

func (s *Service) hostTicket(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	if !s.hostUserOK(e.Auth) {
		return e.Error(http.StatusConflict, "This account has no Linux user on the server, so it has no host shell.", nil)
	}
	t, err := s.issueTicket(e, hostTarget)
	if err != nil {
		return err
	}
	t.Container = "host"
	t.Socket = "/api/yard/host/shell/socket"
	return e.JSON(http.StatusOK, t)
}

func (s *Service) hostSocket(e *core.RequestEvent) error {
	user := e.Auth
	if err := auth.RequireAdmin(e); err != nil {
		if e.Auth != nil {
			return err
		}
		var terr error
		if user, terr = s.redeem(e, e.Request.URL.Query().Get("ticket"), hostTarget); terr != nil {
			return terr
		}
	}
	actor := audit.UserActor(user)
	cmd, ok := hostCommand(user, actor)
	if !ok || !s.hostUserOK(user) {
		return e.Error(http.StatusConflict, "This account has no Linux user on the server, so it has no host shell.", nil)
	}
	cols, rows := parseSize(e.Request.URL.Query())
	if cols == 0 || cols > maxDimension || rows == 0 || rows > maxDimension {
		cols, rows = 80, 24
	}
	ctx := e.Request.Context()
	// Start under the request context: the shell ends with the request. The open is audited by hostexec as well
	// (host.run "login -f <user>"), and by the record below that says who and from where.
	sess, err := s.opts.Host.Start(ctx, cmd, hostexec.Size{Cols: uint16(cols), Rows: uint16(rows)})
	if err != nil {
		s.hostAudit(actor, "host.shell_open", cmd.Args[1], e.RealIP(), map[string]any{"error": err.Error()})
		return e.Error(http.StatusBadGateway, "The server did not open a shell.", err)
	}
	conn, err := websocket.Accept(e.Response, e.Request, &websocket.AcceptOptions{OriginPatterns: s.opts.OriginPatterns})
	if err != nil {
		_ = sess.Close()
		return nil
	}
	defer conn.CloseNow()
	conn.SetReadLimit(maxFrame)

	started := s.opts.Now()
	s.hostAudit(actor, "host.shell_open", cmd.Args[1], e.RealIP(), nil)
	p := process{
		stream: sess,
		resize: func(_ context.Context, cols, rows uint) error {
			return sess.Resize(hostexec.Size{Cols: uint16(cols), Rows: uint16(rows)})
		},
		exit: sess.Wait,
	}
	// No query for the bridge: Start already sized the terminal from it, and a second resize to the same size is noise.
	reason := bridge(ctx, conn, message{Type: "ready", Container: "host"}, p, s.opts.IdleTimeout, nil)
	s.hostAudit(actor, "host.shell_close", cmd.Args[1], e.RealIP(), map[string]any{
		"reason": reason, "seconds": int(s.opts.Now().Sub(started).Seconds())})
	return nil
}

func (s *Service) hostAudit(actor, action, linuxUser, ip string, detail map[string]any) {
	if err := audit.Log(s.app, audit.Entry{Actor: actor, Action: action, Target: "host:" + linuxUser, IP: ip, Detail: detail}); err != nil {
		s.app.Logger().Error("audit write failed", "action", action, "error", err)
	}
}
