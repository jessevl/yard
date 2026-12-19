// @file terminal.go
// @description The container shell: a one-time ticket endpoint and a WebSocket that bridges a browser terminal to `docker exec` with a TTY. Admin only, audited (open and close, never keystrokes), with an idle timeout.
// Used by: internal/server (wiring); docs/api/terminal.md describes the protocol.
//
// Why a ticket: browsers cannot set an Authorization header on a WebSocket. The page first POSTs for a ticket (normal
// token auth, RequireAdmin), then opens the socket with `?ticket=`. The ticket is random, single use, bound to the
// account, the session and the container, and valid for seconds, so the token never appears in a URL. The socket
// handler still starts with RequireAdmin (clients that can send the header, like tests and scripts, need no ticket);
// a request without credentials may only continue with a valid ticket, and the account and session are checked again.
package terminal

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"
	"github.com/coder/websocket"

	"yard/internal/apps"
	"yard/internal/audit"
	"yard/internal/auth"
	"yard/internal/docker"
	"yard/internal/hostexec"
)

// Defaults for Options.
const (
	DefaultIdleTimeout = 30 * time.Minute
	DefaultTicketTTL   = 30 * time.Second
	maxTickets         = 256
	maxFrame           = 256 << 10 // the largest paste in one frame
	maxDimension       = 1000
)

// ShellCommand starts bash when the container has it, sh otherwise. It runs inside the container, so the `sh -c` rule
// for host commands (AGENTS.md) does not apply; nothing a person typed is part of it.
var ShellCommand = []string{"/bin/sh", "-c", "if command -v bash >/dev/null 2>&1; then exec bash; else exec sh; fi"}

// Options configure the service.
type Options struct {
	// Docker is the engine whose containers get a shell.
	Docker docker.Engine
	// IdleTimeout ends a session without input for this long. Zero means DefaultIdleTimeout.
	IdleTimeout time.Duration
	// TicketTTL is how long a ticket can be redeemed. Zero means DefaultTicketTTL.
	TicketTTL time.Duration
	// Host starts the signed-in admin's host shell. Nil turns the host shell off.
	Host hostexec.Starter
	// HostUser says whether a Linux user exists on the server. A Yard admin whose Linux account is gone gets a clear refusal
	// instead of a shell that dies with "Authentication failure". Nil means every user is taken to exist.
	HostUser func(name string) bool
	// OriginPatterns are extra allowed Origin hosts for the upgrade (host:port globs). The request's own host is always
	// allowed; development with the Vite proxy passes "localhost:*".
	OriginPatterns []string
	// Now is the clock; nil means time.Now.
	Now func() time.Time
}

// Service serves container shells.
type Service struct {
	app  core.App
	opts Options

	mu      sync.Mutex
	tickets map[string]ticket
}

type ticket struct {
	user, session, container string
	expires                  time.Time
}

// New returns the service.
func New(app core.App, opts Options) *Service {
	if opts.IdleTimeout <= 0 {
		opts.IdleTimeout = DefaultIdleTimeout
	}
	if opts.TicketTTL <= 0 {
		opts.TicketTTL = DefaultTicketTTL
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	return &Service{app: app, opts: opts, tickets: map[string]ticket{}}
}

// Routes registers the ticket and socket endpoints.
func (s *Service) Routes(rt *router.Router[*core.RequestEvent]) {
	s.hostRoutes(
		func(p string, h func(*core.RequestEvent) error) { rt.POST(p, h) },
		func(p string, h func(*core.RequestEvent) error) { rt.GET(p, h) })
	rt.POST("/api/yard/containers/{id}/shell", s.ticketHandler)
	rt.GET("/api/yard/containers/{id}/shell/socket", s.socketHandler)
}

// Ticket is the answer to POST /api/yard/containers/{id}/shell.
type Ticket struct {
	Ticket    string    `json:"ticket"`
	Expires   time.Time `json:"expires"`
	Container string    `json:"container"` // the container's name
	Socket    string    `json:"socket"`    // path to open, without the query
}

// Control messages (text frames), in both directions. Terminal bytes travel in binary frames.
type message struct {
	Type      string `json:"type"`
	Cols      uint   `json:"cols,omitempty"`
	Rows      uint   `json:"rows,omitempty"`
	Code      int    `json:"code,omitempty"`
	Exec      string `json:"exec,omitempty"`
	Container string `json:"container,omitempty"`
	Message   string `json:"message,omitempty"`
}

// target finds a container that can have a shell: it exists, is not one of Yard's own, and runs.
func (s *Service) target(e *core.RequestEvent, ref string) (docker.Container, error) {
	cs, err := s.opts.Docker.Containers(e.Request.Context())
	if err != nil {
		return docker.Container{}, e.Error(http.StatusBadGateway, "Docker did not answer. Check that the Docker engine is running.", err)
	}
	ref = strings.TrimPrefix(ref, "/")
	for _, c := range cs {
		if c.ID != ref && c.Name() != ref && (len(ref) < 12 || !strings.HasPrefix(c.ID, ref)) {
			continue
		}
		switch {
		case apps.IsSystem(c):
			return c, e.ForbiddenError("This is one of Yard's own containers; it has no shell here.", nil)
		case c.State != "running":
			return c, e.Error(http.StatusConflict, "The container is not running, so it has no shell.", nil)
		}
		return c, nil
	}
	return docker.Container{}, e.NotFoundError("There is no such container.", nil)
}

func (s *Service) ticketHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	c, err := s.target(e, e.Request.PathValue("id"))
	if err != nil {
		return err
	}
	t, err := s.issueTicket(e, c.ID)
	if err != nil {
		return err
	}
	t.Container = c.Name()
	t.Socket = "/api/yard/containers/" + c.ID + "/shell/socket"
	return e.JSON(http.StatusOK, t)
}

// issueTicket makes a one-time ticket for target (a container ID, or hostTarget) bound to the signed-in admin and session.
func (s *Service) issueTicket(e *core.RequestEvent, target string) (Ticket, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return Ticket{}, e.InternalServerError("Could not make a ticket.", err)
	}
	id := base64.RawURLEncoding.EncodeToString(raw)
	now := s.opts.Now()
	t := ticket{user: e.Auth.Id, session: auth.CurrentSessionID(e), container: target, expires: now.Add(s.opts.TicketTTL)}

	s.mu.Lock()
	defer s.mu.Unlock()
	for k, v := range s.tickets { // forget what nobody redeemed
		if !now.Before(v.expires) {
			delete(s.tickets, k)
		}
	}
	if len(s.tickets) >= maxTickets {
		return Ticket{}, e.Error(http.StatusTooManyRequests, "Too many shells are being opened. Try again in a moment.", nil)
	}
	s.tickets[id] = t
	return Ticket{Ticket: id, Expires: t.expires}, nil
}

// redeem consumes a ticket for container and returns the admin it was issued to.
func (s *Service) redeem(e *core.RequestEvent, id, container string) (*core.Record, error) {
	deny := func() error { return e.UnauthorizedError("Sign in first.", nil) }
	if id == "" {
		return nil, deny()
	}
	s.mu.Lock()
	t, ok := s.tickets[id]
	delete(s.tickets, id) // single use, even when it does not match
	s.mu.Unlock()
	now := s.opts.Now()
	if !ok || !now.Before(t.expires) || t.container != container {
		return nil, deny()
	}
	if t.session != "" && !auth.SessionActive(s.app, t.session, now) {
		return nil, deny()
	}
	user, err := s.app.FindRecordById("users", t.user)
	if err != nil || user.GetString("role") != auth.RoleAdmin {
		return nil, deny()
	}
	return user, nil
}

func (s *Service) socketHandler(e *core.RequestEvent) error {
	user := e.Auth
	if err := auth.RequireAdmin(e); err != nil {
		if e.Auth != nil {
			return err
		}
		// No credentials: only a ticket for this very container gets in. The ticket holds the container's full ID.
		c, terr := s.target(e, e.Request.PathValue("id"))
		if terr != nil {
			return err // report "sign in" rather than whether the container exists
		}
		user, terr = s.redeem(e, e.Request.URL.Query().Get("ticket"), c.ID)
		if terr != nil {
			return terr
		}
	}
	c, err := s.target(e, e.Request.PathValue("id"))
	if err != nil {
		return err
	}
	ctx := e.Request.Context()
	execID, err := s.opts.Docker.ExecCreate(ctx, c.ID, docker.ExecConfig{Cmd: ShellCommand, Env: []string{"TERM=xterm-256color"}})
	if err != nil {
		return e.Error(http.StatusBadGateway, "Docker could not open a shell in that container.", err)
	}

	conn, err := websocket.Accept(e.Response, e.Request, &websocket.AcceptOptions{OriginPatterns: s.opts.OriginPatterns})
	if err != nil {
		return nil // Accept has answered the client
	}
	defer conn.CloseNow()
	conn.SetReadLimit(maxFrame)

	actor := audit.UserActor(user)
	started := s.opts.Now()
	s.audit(actor, "container.shell_open", c, e.RealIP(), map[string]any{"exec": execID})
	p, perr := s.attachExec(ctx, execID)
	reason := "error"
	if perr != nil {
		sendJSON(ctx, conn, message{Type: "error", Message: "Could not attach to the shell: " + perr.Error()})
		_ = conn.Close(websocket.StatusInternalError, "attach failed")
	} else {
		reason = bridge(ctx, conn, message{Type: "ready", Exec: execID, Container: c.Name()}, p, s.opts.IdleTimeout, e.Request.URL.Query())
	}
	s.audit(actor, "container.shell_close", c, e.RealIP(), map[string]any{
		"exec": execID, "reason": reason, "seconds": int(s.opts.Now().Sub(started).Seconds())})
	return nil
}

func (s *Service) audit(actor, action string, c docker.Container, ip string, detail map[string]any) {
	if err := audit.Log(s.app, audit.Entry{Actor: actor, Action: action, Target: "container:" + c.Name(), IP: ip, Detail: detail}); err != nil {
		s.app.Logger().Error("audit write failed", "action", action, "error", err)
	}
}

func sendJSON(ctx context.Context, conn *websocket.Conn, m message) {
	b, _ := json.Marshal(m) // plain fields always marshal
	wctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_ = conn.Write(wctx, websocket.MessageText, b)
}

// bridge connects the socket to the exec until one side ends and returns why: "exit", "closed" (the browser left),
// "idle", "error" or "refused". The open is audited before anything is attached, so a shell is never unrecorded.
func bridge(parent context.Context, conn *websocket.Conn, ready message, p process, idleTimeout time.Duration, q map[string][]string) string {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()

	stream := p.stream
	defer stream.Close()
	sendJSON(ctx, conn, ready)

	resize := func(cols, rows uint) {
		if cols == 0 || rows == 0 || cols > maxDimension || rows > maxDimension {
			return
		}
		rctx, rcancel := context.WithTimeout(ctx, 5*time.Second)
		defer rcancel()
		_ = p.resize(rctx, cols, rows)
	}

	type end struct{ reason string }
	done := make(chan end, 3)
	idle := time.NewTimer(idleTimeout)
	defer idle.Stop()
	var idleMu sync.Mutex
	touch := func() {
		idleMu.Lock()
		defer idleMu.Unlock()
		idle.Reset(idleTimeout)
	}

	// Process output to the browser.
	go func() {
		buf := make([]byte, 32<<10)
		for {
			n, err := stream.Read(buf)
			if n > 0 {
				if werr := conn.Write(ctx, websocket.MessageBinary, buf[:n]); werr != nil {
					done <- end{"closed"}
					return
				}
			}
			if err != nil {
				// EOF or a reset connection: either way the shell is gone.
				done <- end{"exit"}
				return
			}
		}
	}()

	// Keystrokes and control messages from the browser.
	go func() {
		for {
			typ, data, err := conn.Read(ctx)
			if err != nil {
				done <- end{"closed"}
				return
			}
			if typ == websocket.MessageBinary {
				touch()
				if _, err := stream.Write(data); err != nil {
					done <- end{"exit"}
					return
				}
				continue
			}
			var m message
			if json.Unmarshal(data, &m) != nil {
				continue
			}
			switch m.Type {
			case "resize":
				touch()
				resize(m.Cols, m.Rows)
			case "ping":
				sendJSON(ctx, conn, message{Type: "pong"})
			}
		}
	}()

	if cols, rows := parseSize(q); cols > 0 {
		resize(cols, rows)
	}

	var reason string
	select {
	case e := <-done:
		reason = e.reason
	case <-idle.C:
		reason = "idle"
		sendJSON(ctx, conn, message{Type: "timeout", Message: "The shell was closed after being idle."})
	case <-parent.Done():
		reason = "closed"
	}
	if reason == "exit" {
		sendJSON(ctx, conn, message{Type: "exit", Code: p.exit()})
	}
	_ = stream.Close()
	// Close the socket before cancelling ctx: cancelling a context that a Read is waiting on makes the websocket
	// library drop the TCP connection without a close frame, which cut the final frames off for the client.
	_ = conn.Close(websocket.StatusNormalClosure, reason)
	cancel()
	return reason
}

// exitCode asks the engine how the shell ended, giving it a moment to record it.
func (s *Service) exitCode(execID string) int {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for range 10 {
		info, err := s.opts.Docker.ExecInspect(ctx, execID)
		if err != nil {
			return -1
		}
		if !info.Running {
			return info.ExitCode
		}
		select {
		case <-ctx.Done():
			return -1
		case <-time.After(100 * time.Millisecond):
		}
	}
	return -1
}

func parseSize(q map[string][]string) (cols, rows uint) {
	get := func(k string) uint {
		var n uint
		if v := q[k]; len(v) > 0 {
			_, _ = fmt.Sscanf(v[0], "%d", &n)
		}
		return n
	}
	return get("cols"), get("rows")
}
