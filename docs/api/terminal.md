# Container shell

A web terminal into a running container. Code: `backend/internal/terminal`. Admin only. Sessions are
audited (who opened a shell into what, when, and how it ended), never their keystrokes. The frontend uses xterm.js on
the other end of this protocol.

## Opening a shell

Browsers cannot set an `Authorization` header on a WebSocket, so opening a shell takes two steps.

### POST /api/yard/containers/{id}/shell

Normal token auth (`401` without a token, `403` for anyone but an admin). `{id}` is a container's full ID, its first
12+ characters, or its name. Answers a one-time ticket:

```json
{
  "ticket": "Zk3…",
  "expires": "2026-10-29T11:58:30Z",
  "container": "drift-drift-1",
  "socket": "/api/yard/containers/<full id>/shell/socket"
}
```

The ticket is random, valid for 30 seconds, usable once, and bound to the account, its session and that container.

| Status | When |
|---|---|
| `404` | No such container. |
| `403` | One of Yard's own containers (label `yard.run.schema`, `yard-proxy`): they have no shell here. |
| `409` | The container is not running. |
| `429` | 256 tickets are already waiting to be used. |
| `502` | Docker did not answer. |

### GET /api/yard/containers/{id}/shell/socket?ticket=…&cols=80&rows=24

Upgrades to a WebSocket. Authorization: either a valid admin `Authorization` token (scripts, tests), or no credentials
and a valid `ticket` for this container. A missing, wrong, reused, expired or other-container ticket answers `401`;
a revoked session or an account that is no longer an admin is refused the same way. A signed-in non-admin gets `403`.
The browser's `Origin` must match the host (or `YARD_DEV` patterns `localhost:*`, `127.0.0.1:*` in development).

`cols` and `rows` (optional) set the terminal size at the start. The server runs, inside the container with a TTY and
`TERM=xterm-256color`, bash if the container has it and sh otherwise:
`/bin/sh -c 'if command -v bash …; then exec bash; else exec sh; fi'`. Nothing from the client is part of that command.

## Protocol

| Direction | Frame | Meaning |
|---|---|---|
| client to server | binary | Keystrokes and pasted text: raw bytes for the process's stdin (up to 256 KiB per frame). |
| server to client | binary | Terminal output, raw (a TTY has no stdout/stderr framing). |
| both | text | One JSON control message, below. |

Control messages are `{"type": …}`:

| Type | From | Fields | Meaning |
|---|---|---|---|
| `ready` | server | `exec`, `container` | The shell is attached; sent once, before any output. |
| `resize` | client | `cols`, `rows` (1 to 1000) | The terminal changed size. Out-of-range values are ignored. |
| `ping` | client | | Keeps proxies from closing a quiet socket. The server answers `pong`; neither counts as activity. |
| `pong` | server | | |
| `exit` | server | `code` | The shell ended with this exit code (-1 if the engine did not report one). The socket closes next with status 1000. |
| `timeout` | server | `message` | No input for the idle time; the socket closes next with status 1000. |
| `error` | server | `message` | The shell could not be attached; the socket closes with status 1011. |

Anything else from the client is ignored. A container without a shell at all (an image with no `/bin/sh`) shows up as
`exit` with code 126 or 127 and the engine's message as output.

**Idle timeout:** 30 minutes without keystrokes or resizes (output does not count, so a `tail -f` does not keep a
forgotten shell open). **Closing the browser tab** closes the socket and the exec connection; the shell gets a hangup.

## Audit

| Action | Target | Detail |
|---|---|---|
| `container.shell_open` | `container:<name>` | `exec` id. Written once the upgrade is accepted, before anything is attached. |
| `container.shell_close` | `container:<name>` | `exec`, `reason` (`exit`, `closed` by the browser, `idle`, `error`), `seconds`. |

Both carry the actor (`user:<id>`) and the client address. Opening a ticket is not audited by itself; a ticket nobody
redeems changes nothing.

## Host shell

A shell on the server itself, for admins. Same two steps and same protocol as above; only the target differs.

### POST /api/yard/host/shell

Normal token auth (`401`, `403` for anyone but an admin). Answers a ticket like the container one, with
`"container": "host"` and `"socket": "/api/yard/host/shell/socket"`. The ticket is bound to the account, its session and
the host shell, so a container ticket does not open it and the other way round.

| Status | When |
|---|---|
| `409` | The account has no Linux user on the server (no `linuxName`, it is `root`, or that user is not in `/etc/passwd`): there is no shell to open. The socket answers `409` the same way. |
| `429` | 256 tickets are already waiting. |

### GET /api/yard/host/shell/socket?ticket=…&cols=80&rows=24

Upgrades to a WebSocket with the container shell's rules (admin token or a ticket, `Origin` check, frames, `ready`,
`resize`, `ping`, `exit`, `timeout`, 30 minute idle timeout). The `ready` message carries `"container": "host"` and no
`exec`. The `exit` code is the shell's.

**What runs.** Through `hostexec`'s interactive mode, in PID 1's namespaces, under a pseudo-terminal:
`/usr/bin/login -f <linuxName>` of the signed-in admin, with `TERM=xterm-256color`. It is that person's own account,
with their groups and sudo rights, exactly what they would get over SSH; never `root`. The argument check on the
allowlist entry accepts exactly `-f <user>`: no `-c`, no command string and no extra arguments are possible, and the
entry cannot be run outside a PTY. Closing the tab hangs the terminal up (the shell gets SIGHUP).

### Audit

| Action | Target | Detail |
|---|---|---|
| `host.shell_open` | `host:<linux user>` | Written once the upgrade is accepted. On a refused start it carries `error`. |
| `host.shell_close` | `host:<linux user>` | `reason` (`exit`, `closed`, `idle`, `error`), `seconds`. |
| `host.run` | `login -f <linux user>` | hostexec's record of the run (exit code, duration). |

All carry the actor (`user:<id>`) and the client address where the request has one. Keystrokes and output are never
recorded.
