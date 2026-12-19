# Auth API: setup, sign-in, sessions, audit

Code: `backend/internal/auth` (`service.go`, `sessions.go`, `auditlog.go`).

Errors use PocketBase's shape: `{"status": 400, "message": "...", "data": {}}`. Messages are written for people and can be shown as is.

## Tokens and sessions

- Every successful sign-in (`setup/finish`, `auth/login`) creates a row in the `sessions` collection and returns a token bound to it. Send the token as `Authorization: <token>` (a `Bearer ` prefix is optional).
- A token is accepted only while its session exists, belongs to the token's user, is not revoked, has not expired, and has been used within the idle timeout. Otherwise the request is treated as anonymous on every route, so Yard's endpoints answer `401`.
- A session lasts at most **30 days** from sign-in. The idle timeout is also 30 days (`sessionIdleTimeout` in `sessions.go`). A session started on the public sign-in name is capped at **7 days** (like the forward-auth cookie) and ends after **12 hours** unused (`gateSessionLifetime`, `gateSessionIdleTimeout`); a forward-auth check counts as use. It is stored with `sessions.gate = true`. Revoking it in Sessions ends it, and so does a password change (PocketBase resets the person's token key, which ends every token they hold).
- `lastSeen` is updated at most once a minute.
- Yard's tokens are not refreshable. `POST /api/collections/users/auth-refresh` returns the same token, still bound to its session. Tokens that PocketBase mints itself carry no session and are anonymous everywhere.
- Signing in again prunes the person's revoked and expired sessions. The audit log keeps the history.

## Setup (first run)

### `GET /api/yard/setup`

No auth. Response `200`: `{"needed": true, "gate": false}`; `needed` is true while no admin exists. On the public sign-in name it is `{"needed": false, "gate": true}`: the page then shows the plain sign-in and never setup.

### `POST /api/yard/setup/start`

No auth. Rate-limited per IP (10 per minute, shared with `setup/finish`).

Request: `{"code": "<setup code from the install output or docker logs yard>"}`

Response `200`:

```json
{ "setupToken": "…", "totpSecret": "BASE32…", "otpauthUrl": "otpauth://totp/…" }
```

The `setupToken` is valid for 15 minutes.

Errors:
- `400` wrong code;
- `409` already set up;
- `429` too many attempts.

### `POST /api/yard/setup/finish`

No auth. Rate-limited as above.

Request: `{"setupToken": "…", "name": "jelle", "email": "jelle@example.com", "password": "…", "totpCode": "123456"}`

- `name` is a Linux user name (`^[a-z_][a-z0-9_-]{0,31}$`, not a reserved name). `email` is required (one valid address). The first admin is the owner and keeps a real Linux login: setup creates (or adopts) the Linux user and sets its password; Samba is not touched until they are given a share.
- `password` has at least 10 characters.

Response `200`: `{"token": "…", "record": {…user…}}`. This creates the first admin, starts a session and writes the audit entries `setup.admin_created` and `auth.login`.

Errors:
- `400` bad name, short password, expired setup step or wrong code;
- `409` already set up;
- `429` too many attempts.

## Sign-in

### `POST /api/yard/auth/login`

No auth. Rate-limited per IP (10 per minute).

Request: `{"name": "jelle", "password": "…", "code": "123456"}`. `name` is the sign-in name or the e-mail address. Admins and members can sign in. `code` is required for anyone with an authenticator (every admin); a member without one signs in with the password alone. When the password is right but the code is missing the answer is `401 {"data": {"needCode": true}}` (never before the password was checked).

Response `200`: `{"token": "…", "record": {…user…}}`. This starts a session and writes `auth.login` with `detail.session`.

Errors:
- `400` with "Name, password or code is wrong." for every failure, so a reply never reveals which part was wrong or whether the account exists. A TOTP code can't be used twice. Each failure writes `auth.login_failed` with the reason.
- `429` too many attempts from this address (10 a minute), or, after a name has been tried wrongly more than 4 times in a row, `429` "Too many tries. Wait a moment and try again." with `Retry-After`: the name waits 2 s, then 4 s, 8 s … up to a minute, whether or not the account exists, and a right password after the wait signs in (there is no lockout). Tries refused for waiting don't count.
- On the public sign-in name: a person without an authenticator gets `400` with the same generic message as a wrong password (the answer never shows that the password was right; the sign-in page carries a fixed line, "Signing in from outside needs two-step. Set it up in Yard at home."), counted and audited as a failed sign-in; the session is gate-scoped (see [network.md](network.md)). Every sign-in made from a public address is audited with the client address and `detail.outside: true` (and `detail.gate: true` on that name), for failures too.

PocketBase's own sign-in routes for `users` (`auth-with-password`, OTP, OAuth2) are switched off.

### `POST /api/yard/auth/logout`

Any signed-in person. Revokes the current session, so the token stops working at once.

Response: `204`. Writes the audit entry `auth.logout` with target `session:<id>`.

### `GET /api/yard/me`

Any signed-in person. Response `200`: `{"id", "linuxName", "name", "email", "role", "owner"}` (`role` is `admin` or `member`).

## Sessions

### `GET /api/yard/sessions`

Admin. Lists your own live sessions, most recently used first.

```json
{ "items": [
  { "id": "…", "created": "2026-10-22T10:00:00Z", "lastSeen": "2026-10-22T11:02:00Z",
    "expires": "2026-11-21T10:00:00Z", "ip": "192.168.1.20", "userAgent": "Mozilla/5.0 …", "current": true, "gate": false }
] }
```

Exactly one item has `current: true`: the session of the token that made the request. `gate: true` marks a session started on the public sign-in name ("from the internet"; the Sessions page shows it as such).

### `DELETE /api/yard/sessions/{id}`

Admin. Signs out one of your own sessions. That session's token stops working on its next request.

Response: `204`. Revoking a session that is already revoked is also `204` and writes nothing.

Writes the audit entry `auth.session_revoked` with target `session:<id>`.

Errors: `404` when the session doesn't exist or belongs to someone else. Both cases answer the same, so session ids can't be probed.

### `POST /api/yard/sessions/revoke-others`

Admin. Signs out all your sessions except the current one.

Response `200`: `{"revoked": 2}`. Writes the audit entry `auth.sessions_revoked` with `detail.kept` and `detail.count`.

## Audit log

### `GET /api/yard/audit?limit=&before=&actor=&action=&area=&target=`

Admin. Returns the audit log newest first, one page at a time.

Parameters:
- `limit`: 1–200, default 50.
- `before`: the `next` value from the previous page.
- `actor`: exact match, for example `user:<id>`, `setup` or `anonymous`.
- `action`: exact match, for example `auth.login`.
- `area`: everything whose action starts with this word and a dot, for example `disks` for `disks.setup` and `disks.erase`.
- `target`: a case-insensitive piece of the target text, for example a disk, app or share name.

Filters combine (all must match) and work with `before`.

```json
{ "items": [
  { "id": "…", "created": "2026-10-22T10:00:00Z", "actor": "user:abc", "actorName": "jelle",
    "action": "auth.login", "target": "", "ip": "192.168.1.20", "detail": {"session": "…"} }
], "next": "…" }
```

- `actorName` is the person's display name for `user:` actors. It is `null` for other actors and for removed people.
- `next` is `null` on the last page.
- The cursor is an entry id, ordered by `(created, id)`, so new entries never shift a page.

Errors: `400` for a bad `limit` or an unknown `before`.

## Authorization

Every endpoint marked "Admin" answers:
- `401` without a valid, session-bound token;
- `403` for a signed-in account that isn't an admin.
