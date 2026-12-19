# Alerts and notifications

The alerts engine (`backend/internal/alerts`) evaluates the built-in rules every 15 s and on Docker `health_status`
events. It opens one alert per key, changes its level when it gets better or worse, and resolves it when the condition
clears. Openings, escalations to failed, and resolutions go to the notifier (`backend/internal/notify`), which sends
them by e-mail, ntfy and webhook.

Every endpoint needs a signed-in admin (`Authorization: <token>`): `401` without one, `403` for anyone else. Changes
write an audit entry (`alerts.ack`, `alerts.rules`, `settings.notifications`, `settings.notifications.test`).

## Rules

| Key | Opens | Level | Default |
|---|---|---|---|
| `container_unhealthy` | A container is unhealthy, or restarting, for `forSeconds` | failed | 120 s |
| `disk_usage` | A filesystem is over `watchPercent` / over `failedPercent` full | watch / failed | 80 / 90 %, 0 s |
| `memory_pressure` | PSI "some" avg10 over `psiSomePercent` for `forSeconds`, or less than `availablePercent` of memory available (at once) | watch | 20 %, 5 %, 300 s |
| `smart_health` | A disk reports SMART trouble: a watched count rose above its baseline, pending sectors, SMART failing, NVMe warning (docs/api/disks.md) | watch / failed | no thresholds, 0 s |

An app that waits for a disk has its own rule, `app_waiting` ("An app waits for a disk"; migration 028 seeds it, on by
default, no thresholds, 0 s). It is listed in `/alert-rules` and can be switched off like the others; switched off, no
alert opens and an open one resolves. Its alerts: `rule` `app_waiting`, key `waiting:<slug>`, level `watch`, title
`<App> is waiting for disk <name>`, one sentence of detail (it could not start because that disk is not ready, and it
will start again by itself when the disk is back), link `/apps/<slug>`. It opens at once and resolves when the app's state is
not `waiting` any more. While it is open, the app gets no `keeps restarting` alert from `container_unhealthy`.

Backups have two rules (migration 040 seeds both, on by default, no thresholds). `backup_failed` ("A backup failed", 0 s): the
latest run of an enabled job to a destination failed; one `failed` alert per destination, key `backup-failed:<destination id>`,
title `Backups to <destination> failed`, detail the jobs and the run's plain error with what to check, link `/backups`; it
resolves when a later run succeeds. `backup_missed` ("A backup did not run on time", 6 h grace in `forSeconds`): a scheduled
moment passed with no run since; one `watch` alert per job and destination, key `backup-missed:<job id>:<destination id>`.
Both are read from `backups.Service.Issues`; a failed read evaluates nothing.

How conditions are read:

- **Containers** are polled from the Docker engine. A health-check failure or the `restarting` state starts the clock.
  A passing health check, or a stopped container, clears it at once. A container without a health check counts as
  recovered only after a minute of running, so a crash loop's short running windows don't reset the clock.
- **Disk and memory** come from the metrics collector.
- **A source that fails** (Docker unreachable, no metrics yet) resolves nothing; its rule is skipped until it answers.
- **Turning a rule off** resolves its open alerts.

Alerts link to the screen that fixes them:

- a container: `/apps/<slug>`, where the slug is the compose project, or else the container name;
- a disk: `/storage`;
- memory: `/resources`.

## The alert object

```json
{
  "id": "k3v9x0q2m1b7c4d",
  "rule": "container_unhealthy",
  "key": "container:paperless-webserver-1",
  "level": "failed",
  "title": "paperless-webserver-1 keeps restarting",
  "detail": "The container has been restarting for 2 minutes. It belongs to paperless.",
  "link": "/apps/paperless",
  "opened": "2026-10-22T14:02:00Z",
  "resolved": "",
  "notified": "2026-10-22T14:02:01Z",
  "acked": "",
  "ackedBy": ""
}
```

| Field | Meaning |
|---|---|
| `key` | What it is about. There is at most one open alert per key (`container:<name>`, `disk:<mount>`, `memory`). |
| `level` | `watch` (look soon) or `failed` (needs a person now). |
| `opened`, `resolved` | RFC 3339 in UTC. `resolved` is empty while the alert is open. |
| `notified` | When the first channel delivered the opening; empty if it was never delivered. |
| `acked`, `ackedBy` | When an admin acknowledged it, and who (`user:<id>`). If the alert gets worse, both are cleared. |

## `GET /api/yard/alerts`

The newest first. Query:

- `state`: `open` (default), `resolved` or `all`;
- `limit`: 1 to 200, default 50.

`200` returns an array of alert objects. `400` for a bad `state` or `limit`.

## `GET /api/yard/attention`

The attention strip: open alerts that nobody has acknowledged, `failed` first, then newest. It has no limit.
`200` returns an array of alert objects.

## `POST /api/yard/alerts/{id}/ack`

Acknowledges an open alert. The alert stays open on the Alerts page but leaves the attention strip. Acknowledging an
alert twice changes nothing.

- `200`: the alert.
- `404`: no such alert.
- `409`: the alert has already resolved.

## `GET /api/yard/alert-rules`

`200`:

```json
[
  { "key": "container_unhealthy", "name": "A container is unhealthy or keeps restarting", "enabled": true, "thresholds": {}, "forSeconds": 120 },
  { "key": "disk_usage", "name": "A disk is filling up", "enabled": true, "thresholds": { "watchPercent": 80, "failedPercent": 90 }, "forSeconds": 0 },
  { "key": "memory_pressure", "name": "Memory is under pressure", "enabled": true, "thresholds": { "psiSomePercent": 20, "availablePercent": 5 }, "forSeconds": 300 },
  { "key": "smart_health", "name": "A disk reports SMART trouble", "enabled": true, "thresholds": {}, "forSeconds": 0 },
  { "key": "host_updates", "name": "Updates or a restart are waiting", "enabled": true, "thresholds": {}, "forSeconds": 86400 },
  { "key": "app_waiting", "name": "An app waits for a disk", "enabled": true, "thresholds": {}, "forSeconds": 0 },
  { "key": "backup_failed", "name": "A backup failed", "enabled": true, "thresholds": {}, "forSeconds": 0 },
  { "key": "backup_missed", "name": "A backup did not run on time", "enabled": true, "thresholds": {}, "forSeconds": 21600 }
]
```

## `PUT /api/yard/alert-rules`

The body is an array of edits: `{ "key", "enabled"?, "thresholds"?, "forSeconds"? }`. Any field you leave out keeps its
current value, and so does any threshold you leave out.

- Every edit is checked before any is saved.
- Percentages run from 1 to 100 (`availablePercent` from 0).
- `watchPercent` must be below `failedPercent`.
- `forSeconds` runs from 0 to 86400.
- Unknown keys, thresholds or fields: `400`.

`200` returns all rules. The engine evaluates again at once.

## Notification settings

```json
{
  "email": {
    "enabled": true,
    "recipients": ["jelle@example.com"],
    "quiet": { "enabled": true, "start": "22:00", "end": "07:00", "urgent": false }
  },
  "ntfy": {
    "enabled": true,
    "server": "https://ntfy.sh",
    "topic": "orchard-alerts",
    "token": "********",
    "quiet": { "enabled": false, "start": "22:00", "end": "07:00", "urgent": false }
  },
  "webhook": {
    "enabled": true,
    "url": "https://hooks.example.com/yard",
    "secret": "********",
    "quiet": { "enabled": false, "start": "22:00", "end": "07:00", "urgent": false }
  },
  "smtp": {
    "host": "smtp.example.com",
    "port": 587,
    "tls": "starttls",
    "username": "yard@example.com",
    "password": "********",
    "fromAddress": "yard@example.com",
    "fromName": "Yard"
  },
  "notifyResolved": true,
  "smtpReady": true
}
```

**The mail server** (`smtp`) is set through Yard:

- Everything but the password is written into PocketBase's own settings (`SMTP` and `Meta.SenderAddress`/`SenderName`),
  so `app.NewMailClient()` uses it, for Yard's e-mail and PocketBase's alike.
- An empty `host` turns sending off.
- `tls` is `starttls` (upgrade a plain connection, usually port 587) or `tls` (TLS from the start, usually port 465).
  Authentication is PLAIN.
- In a `PUT`, `smtp` is optional: leave it out to keep the mail server as it is.
- **The password** is sealed on Yard's settings record and never stored in PocketBase's settings. Yard doesn't set
  PocketBase's `EncryptionEnv`, so PocketBase would keep it in plain text. A PocketBase `OnMailerSend` hook hands it to
  the SMTP client just before each send.

**E-mail** goes through that mailer.

- `smtpReady` is false while no mail server is set up. Sends then fail with that reason; they never fall back to
  sendmail.
- From: `fromName <fromAddress>`.
- Subject: `[<host>] Failed: <title>`. The other subjects start with `Watch:`, `Resolved:` or `Test:`.
- The plain body names the alert, the host and the absolute link (PocketBase's application URL followed by `link`).

**ntfy** is a `POST <server>/<topic>` whose body is the detail and the link. Headers:

- `Title`: as the e-mail subject, RFC 2047-encoded when it isn't ASCII;
- `Priority`: `4` failed, `3` watch, `2` resolved or test;
- `Tags`: `rotating_light`, `warning` or `white_check_mark`, each followed by `,yard`;
- `Click`: the link;
- `Authorization: Bearer <token>`, when a token is set.

**The webhook** is a `POST <url>` with a JSON body:

```json
{
  "host": "orchard",
  "event": "opened",
  "alert": { "id": "k3v9x0q2m1b7c4d", "level": "failed", "title": "…", "detail": "…" },
  "link": "https://yard.local/apps/paperless",
  "sent": "2026-10-22T14:02:01Z"
}
```

- `event` is `opened`, `resolved` or `test`. It is also sent in the `X-Yard-Event` header.
- When a secret is set, `X-Yard-Signature: sha256=<hex>` carries the HMAC-SHA256 of the raw body, keyed with the
  secret. `sent` is inside the signed body, so a receiver can refuse old replays.
- Any `2xx` answer counts as delivered.
- The webhook follows the same quiet time and retry rules as the other channels.

**Secrets** (the ntfy token, the SMTP password, the webhook secret) are sealed at rest with `internal/secrets` and never
logged or audited.

- Reads return each as `********`, or `""` when none is stored.
- In a `PUT`, `""` or `********` keeps the stored value. `clearToken`, `clearPassword` or `clearSecret` set to `true`
  removes it.
- Audit entries say only whether each secret changed. They also leave out two values that act as secrets: the ntfy topic,
  because on a public ntfy server the topic name is as good as a password, and the webhook's path (only its
  `scheme://host` is kept), because Slack-style URLs carry a secret there.
- Errors from ntfy and the webhook never include the full URL.

**Quiet time** is set per channel. `start` and `end` are `HH:MM` in the server's time zone (`TZ`), and a window may run
past midnight.

- Messages that fall inside it are held and sent when it ends.
- Failed alerts are held too, unless the channel's `urgent` is on, which lets failed openings through
  at once. Watch alerts and resolutions are always held. Most failures on a home server can
  wait until morning. `urgent` is the opt-in for people who want to be woken.
- If an alert resolves while its opening is still held, both messages are dropped: the person never heard of it, so
  there is nothing to clear.

**Delivery** uses an in-memory queue that is checked every 5 s.

- A failed send is logged and retried after 30 s, then 1, 2, 4, 8 and 16 minutes, then every 30 minutes. After 8
  attempts it is given up and logged as an error. Failures never stop alerting.
- `notified` is set on the alert when the first channel delivers the opening.
- On start, Yard queues again the opening of every open alert that was never delivered, because held messages don't
  survive a restart.
- `notifyResolved: false` stops resolution messages.

### `GET /api/yard/settings/notifications`

`200`: the settings above, with every secret masked.

### `PUT /api/yard/settings/notifications`

The body has the same shape (`smtpReady` is ignored), and unknown fields are refused. `400` comes with a message for:

- an e-mail channel that is on with no recipients, or more than 20 recipients;
- an address that isn't one;
- an ntfy server or webhook URL that isn't `http(s)://`;
- a topic that isn't 1 to 64 of `A-Z a-z 0-9 _ -`;
- a mail server that isn't a bare host name, a port outside 1 to 65535, a `tls` other than `starttls` or `tls`, or a
  sender that isn't an e-mail address;
- a quiet time that isn't `HH:MM`, or whose start and end are equal.

`200` returns the saved settings, masked.

### `POST /api/yard/settings/notifications/test`

Sends a test message on each enabled channel at once, ignoring quiet time and retries. `200` returns the result per
channel; a channel that is off is left out:

```json
{ "email": { "ok": true }, "ntfy": { "ok": true }, "webhook": { "ok": false, "error": "webhook https://hooks.example.com: 404 Not Found: …" } }
```

The e-mail test goes through `app.NewMailClient()` with the stored mail server and password, so it checks the whole
path. With a JSON body in the shape of `PUT /api/yard/settings/notifications` the form as typed is tested and nothing is
saved: its values replace the stored ones, and an empty or masked secret keeps the stored one; the typed mail server is
used directly. A body that does not validate answers `400`. On the example box e-mail "arrives" without a connection.

## Realtime

Topic `alerts`, sent to admins only (the check happens when the message is sent, since custom topics have no rules):

```json
{ "action": "opened", "alert": { "…": "the alert object" } }
```

`action` is one of:

- `opened`;
- `updated`: the level changed, or `notified` was set;
- `resolved`;
- `acked`.
