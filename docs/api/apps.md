# Apps and Docker

Apps as Yard sees them: the list and detail below are **read-only and derived from Docker** on every
request; an app is a compose project. The endpoints that create, edit, remove and adopt apps are
under [Deploying apps](#deploying-apps) and keep their own records in the `apps` collection. Code:
`backend/internal/apps` (reading) and `backend/internal/deploy` (deploying).

Every endpoint needs a signed-in admin (`Authorization: <token>`): `401` without one, `403` for anyone else. When the
Docker engine does not answer, endpoints return `502`.

## How containers become apps

- Containers are grouped by `com.docker.compose.project`. A project whose working directory
  (`com.docker.compose.project.working_dir`) is `/srv/yard/apps/<slug>` is **managed** (one of Yard's apps, slug =
  directory name). Every other project, and every container without compose labels, is **unmanaged**: its slug is the
  project or container name (made unique with `-2`, `-3` if two collide).
- **Records join in.** An app with a record in the `apps` collection (written by deploy, see below) is managed whatever directory its containers run from, so a project adopted by link stays managed (`workingDir` remains the original directory, `adoptable` is false). The record gives `source`, `pinned`, `deployState`, `icon.image`, and its `name` wins over a `yard.name` label. Its `webPort` is a container port: the app shows the host port that publishes it, else the guess below. A record whose project has no containers yet (first deploy running, or failed) still lists, with `containers: []` and a state from its last deploy: `deploying`, `failed`, or `stopped` when it deployed but nothing runs.
- **Yard's own containers** (the label `yard.run.schema`, or the name `yard-proxy`) are never apps
  and never offered for adoption. They are listed under `system`.
- **Name:** a `yard.name` label on any of the app's containers wins; otherwise the project (or container) name,
  prettified: `uptime-kuma` → `Uptime Kuma`.
- **Main container:** the service named like the project, else the first with a published port, else the first whose
  image is named like the project, else the first. It gives the app its `image` and `version` (the image tag without a
  leading `v`; `latest` when untagged).
- **Web port:** the first published TCP port, main container first, that is not a well-known non-web port (DNS, SSH,
  SMB, mail, databases, MQTT…). `0`/absent when there is none.
- **Icon:** two letters (`Home Assistant` → `HA`, `Immich` → `Im`) and a hue from Drift's named hues, picked from the
  slug so it stays put.

### State

Each container gets a `condition`, and the app shows its worst one, in this order:

| State | Container condition |
|---|---|
| `failed` | `dead`, or `exited` out of memory or with a code other than 0, 130, 137 or 143 (the codes of a requested stop) |
| `unhealthy` | running with a failing health check |
| `restarting` | the engine is restarting it |
| `updating` | an update job holds the app (see [updates.md](updates.md): a queued or running `app.update` or `app.rollback` job on `app:<slug>`; it outranks `running` and `stopped`, not the three worse states) |
| `deploying` | no containers yet and the first deploy is running (from the record; with containers the container states win) |
| `waiting` | no container runs because a bind source lies on a recorded data or backup disk that is not mounted (the disk guard): a container that crashed, is restarting or was never started, with a bind mount on a missing disk. Not a failure. It outranks `failed`, `unhealthy`, `restarting`, `running` and `stopped`, but not an update job that holds the app. A container that exited normally (stopped by a person) never makes an app wait. The app view carries `waitingFor`, the disk names, e.g. `["data1"]`; absent in every other state. Yard starts the containers again by itself when the disk is mounted again (see below) |
| `removing` | no containers and the app is being removed |
| `running` | running (healthy, starting or without a check) |
| `stopped` | exited normally, created or paused |

An app with one container running and another exited normally (a finished one-off) is `running`. Health only counts
while a container runs: a restarting container's health is from before it died.

### Starting again when a disk returns

When a data or backup disk becomes mounted (docs/api/disks.md), Yard starts, for each app with bind mounts on it, only the
containers whose last start failed because a bind source was missing: Docker's `State.Error` says `bind source path
does not exist: <path>` (create, `compose up`) or `failed to fulfil mount request: open <path>: no such file or directory`
(a start of an existing container, which is also what Docker's restart at boot leaves behind), and `<path>` is one of the
container's bind sources on that disk. A container a person stopped, one that crashed for another reason, one that runs
and one on another disk are left alone. While another disk of the same app is still away, nothing is started. The start
is a container start (as `POST /containers/{id}/start`) in an `app.start` job on `app:<slug>`, audited as `app.start`
by actor `system` with `detail.reason` `"disk returned"`, and it appears in the activity feed.

## The app object

```json
{
  "slug": "paperless",
  "name": "Paperless-ngx",
  "managed": true,
  "kind": "compose",
  "project": "paperless",
  "workingDir": "/srv/yard/apps/paperless",
  "configFiles": ["/srv/yard/apps/paperless/compose.yml"],
  "adoptable": false,
  "state": "restarting",
  "healthy": 3,
  "usage": { "cpuPercent": 0.4, "memBytes": 413138944 },
  "webPort": 8000,
  "version": "2.18.4",
  "image": "ghcr.io/paperless-ngx/paperless-ngx:2.18.4",
  "hostNetwork": false,
  "gpu": false,
  "icon": { "initials": "Pa", "hue": "green" },
  "containers": [
    {
      "id": "3f9c…",
      "name": "paperless-webserver-1",
      "service": "webserver",
      "image": "ghcr.io/paperless-ngx/paperless-ngx:2.18.4",
      "condition": "restarting",
      "state": "restarting",
      "status": "Restarting (137) 10 minutes ago",
      "health": "",
      "exitCode": 137,
      "oomKilled": true,
      "restartCount": 3,
      "created": "2026-08-25T09:52:00Z",
      "startedAt": "2026-10-22T13:28:12Z",
      "finishedAt": "2026-10-22T13:48:00Z",
      "ports": [{ "private": 8000, "proto": "tcp" }],
      "memLimit": 2147483648,
      "usage": null
    }
  ]
}
```

| Field | Meaning |
|---|---|
| `kind` | What Docker found: `compose`, or `container` for an unmanaged container started with `docker run`. Not the same as `source` below, which says how Yard got an app it manages. |
| `source` | From the record: `compose`, `single` or `adopted`; absent for an app only Docker knows. |
| `pinned` | From the record. |
| `updateAvailable` | The latest registry check ([updates.md](updates.md)) found a newer image. Counts in `counts.updates`. |
| `rolledBack` | Present and true while a rollback holds the app on older images. The pin runs them by image ID and labels each container `yard.image` with the tag it had, so `version`, `image` and the update check keep using that tag. |
| `deployState` | From the record: the last deploy, `deploying`, `deployed`, `failed` or `removing`. Absent without a record. |
| `icon.glyph` | A Lucide icon name the person chose in Settings (`apps.iconGlyph`); the UI draws it in the tile's `hue` instead of the letters. Absent: the monogram. |
| `icon.image` | The record's icon (a URL), when it has one; `initials` and `hue` are the fallback tile. |
| `adoptable` | An unmanaged compose project with a working directory: Yard can adopt it (`POST /api/yard/apps/adopt`). |
| `ignored` | An unmanaged app the person chose to leave alone (`POST /api/yard/apps/{slug}/ignore`). Present only when true. The list still carries it, and `counts.unmanaged` still counts it; the Apps page tucks it away. |
| `healthy` | Containers running without a failing or starting check ("4 of 4 healthy"). |
| `usage` | Sums of the containers' latest samples: CPU as a **share of the whole machine** (0–100) and memory without page cache, as `docker stats` shows it. `null` when no container has a sample (nothing runs). |
| `containers[].ports` | Merged across addresses; `public` is absent when the port is only exposed. `loopback: true` when it is published on 127.0.0.1 or ::1 only, so the UI offers no `<host>:<port>` address for it. |
| `containers[].memLimit` | Bytes; absent when there is no limit. |
| `containers[].usage` | `null` for a container that is not running. |

## GET /api/yard/apps

```json
{
  "apps": [ /* Yard's apps by name, then unmanaged ones by name */ ],
  "system": [ /* Yard's own containers, as container objects */ ],
  "counts": { "all": 9, "running": 7, "attention": 1, "stopped": 1, "updates": 0, "unmanaged": 2 },
  "totals": { "containers": 18, "cpuPercent": 16.3, "memBytes": 5399269410 }
}
```

`counts` drives the filters: `all`, `running`, `attention` (failed, unhealthy, restarting or waiting), `stopped` and
`updates` count Yard's apps only (`updates` is the apps with `updateAvailable`, see [updates.md](updates.md)); `unmanaged` counts the unmanaged entries. `totals` is the
header line over Yard's apps.

## GET /api/yard/apps/{slug}

One app, as above, with two more fields per container: `mounts` (`type`, `name`, `source`, `destination`, `rw`) and
`networks` (names). `404` for an unknown slug.

## PUT /api/yard/apps/{slug}/icon

Body `{"glyph": "Camera", "hue": "teal"}`: the picture of an app, chosen in its Settings (Yard ships no third-party logos). `glyph` is a Lucide name (PascalCase) from Frameer's catalogue, `hue` one of `blue, purple, teal, green, yellow, pink, orange, gray`; `hue` replaces the generated one. Both empty put the monogram back. Answers with the app. `400` for a name or hue that is not allowed, `409` when Yard has no record of the app. Stored in `apps.iconGlyph` and `apps.iconHue` (migration 041). Audited as `app.icon`. The suite's apps keep their own pictures whatever is chosen.

## GET /api/yard/apps/{slug}/logs

The recent log of one service or of the whole app, merged by time, oldest first.

| Param | Default | Meaning |
|---|---|---|
| `service` | all | A compose service (or container name). `404` if the app has none by that name. |
| `tail` | 200 | 1–5000. Read per container, then the newest `tail` lines overall are kept. |
| `since` | | RFC 3339 time or unix seconds: only lines from then on. |

```json
[
  { "time": "2026-10-22T13:57:39.112Z", "stream": "stdout", "text": "…", "container": "immich-immich-server-1", "service": "immich-server" }
]
```

`stream` is `stdout` or `stderr`. `400` for a bad `tail` or `since`.

## GET /api/yard/apps/{slug}/logs/stream

New lines as server-sent events, until the client disconnects. Params: `service` as above, and `since` (default: now)
to start from an earlier time, so a client can close the gap after reading `/logs`.

```
: following

event: log
data: {"time":"…","stream":"stdout","text":"…","container":"immich-immich-server-1","service":"immich-server"}

: ping
```

A comment line (`: ping`) is sent every 15 s. When a container's stream ends (it stopped or restarted), it is followed
again from its last line after 2 s, so a crash loop stays in view.

## GET /api/yard/containers/{id}

A container's inspect, trimmed to what the inspect view shows. `{id}` is an ID, an ID prefix of 12+ characters,
or a name. `404` for an unknown container.

Fields: `id`, `name`, `app` (slug, if any), `service`, `system`, `created`, `image`, `imageId`, `platform`, `command`,
`entrypoint`, `workingDir`, `user`, `tty`, `state` (the engine's State block, with `Health`), `restartCount`,
`restartPolicy`, `env`, `labels`, `healthcheck`, `mounts`, `ports` (the engine's bindings by `port/proto`),
`networkMode`, `networks` (`name`, `ip`, `gateway`, `aliases`), `privileged`, `devices`, and `limits` (`memBytes`,
`cpus`, `pids`, `cpuShares`; 0 = none).

**Secrets are masked.** `env` is a list of `{ "name", "value", "masked" }`. A variable whose name contains `KEY`,
`SECRET`, `TOKEN` or `PASS` (any case, so also `PASSWORD`) has an empty `value` and `"masked": true`; a value that is a
URL with a password keeps the URL with the password replaced by `xxxxx`. The mask is applied while Yard decodes the
engine's answer (`docker.Env`), so the secret never reaches any Yard type.

## Ignoring an unmanaged app

`POST /api/yard/apps/{slug}/ignore` leaves an app Yard did not start alone; `DELETE /api/yard/apps/{slug}/ignore` brings it back. Admin only. The choice is a row in `ignored_apps` (migration 025: `slug` unique, `actor`, `created`) and changes nothing on the host: the list marks the app `ignored` and nothing else about it changes. Audited as `app.ignore` and `app.unignore` (target `app:<slug>`), before the change; a failed audit write means no change (`500`).

| Status | When |
|---|---|
| `200` | `{ "slug", "ignored": true }` (ignoring twice is fine) or `{ "slug", "ignored": false }`. |
| `404` | `POST`: no such app. `DELETE`: the app is not ignored. |
| `409` | `POST` for an app Yard manages. |

## Realtime: `apps/<slug>`

When the Docker events watcher sees a container of an app change (create, start, die, stop, kill, oom, restart, health,
pause, unpause, destroy), it sends the app's fresh object on `apps/<slug>`, to admins only. When the app's last
container is gone, the message is `{ "slug": "…", "removed": true }`. Nothing is read from the engine when nobody is
subscribed. The same events feed the activity log (`activity.md`).

## The Docker pages

Lists for the Docker pages. Each answers `{ "<kind>": [rows], "counts": {…} }`; `apps` lists the
slugs (managed or not) of the containers using a thing.

### GET /api/yard/docker/containers

Every container, Yard's own included, by name. Row: `id`, `name`, `image`, `state`, `status`, `health`, `created`,
`ports`, `app`, `managed`, `system`. Counts: `total`, `running`, `restarting`, `stopped` (everything else).

### GET /api/yard/docker/images

Newest first. Row: `id`, `tags` (without `<none>:<none>`), `size`, `created`, `containers` (count, running or not),
`apps`, `inUse`, `dangling` (untagged). Counts: `total`, `inUse`, `unused`, `dangling`, `size`, `reclaimable` (size of
unused images).

### GET /api/yard/docker/volumes

By name. Sizes come from the engine's `system df`, which can take a few seconds on a big box. Row: `name`, `driver`,
`mountpoint`, `created`, `size` (bytes, `-1` when not computed), `containers` (names), `apps`, `inUse`, `anonymous`.
Counts: `total`, `inUse`, `unused`, `size`, `reclaimable` (size of unused volumes).

### GET /api/yard/docker/networks

By name. Row: `id`, `name`, `driver`, `scope`, `subnet`, `gateway`, `internal`, `builtin` (`bridge`, `host`, `none`),
`containers` (names), `apps`, `inUse`. Counts: `total`, `inUse`, `unused` (not counting built-in networks).

Rows also carry `removable` and `blocked` (why not), image rows `rollbackFor`. Details of one image, volume or network, removing things and the Clean up menu are in [docker-pages.md](docker-pages.md).

### GET /api/yard/docker/df

Disk use as `docker system df` reports it:

```json
{
  "images":     { "count": 41, "active": 19, "size": 41203826688, "reclaimable": 25165824000 },
  "containers": { "count": 20, "active": 18, "size": 251658240, "reclaimable": 12582912 },
  "volumes":    { "count": 18, "active": 18, "size": 25526534144, "reclaimable": 0 },
  "buildCache": { "count": 0, "active": 0, "size": 0, "reclaimable": 0 },
  "total": 66982019072
}
```

Image `size` counts shared layers once; `reclaimable` is what removing everything unused would free. `buildCache` is cleared by `POST /docker/builder/prune`.

## Actions: start, stop, restart, recreate

```
POST /api/yard/apps/{slug}/start | stop | restart | recreate
POST /api/yard/containers/{id}/start | stop | restart | recreate
```

No request body. `{id}` is a container's full ID, its first 12+ characters, or its name. Admin only (`401`, `403`).
Every action is written to the audit log first (`app.<action>` with target `app:<slug>`, or `container.<action>` with
target `container:<name>`); if that write fails nothing is changed (`500`).

| Endpoint | How it runs | Answer |
|---|---|---|
| `POST /apps/{slug}/start`, `stop`, `restart` | **Job** `app.<action>` on the lock `app:<slug>` (a deploy or update of the same app queues behind it). Goes through the Engine API, one container at a time: start in `depends_on` order, stop in the reverse order. A failing container is logged and the rest still run; the job then fails with all errors. Works for unmanaged apps too. | `202` |
| `POST /apps/{slug}/recreate` | **Job** `app.recreate`: `docker compose -p <project> --project-directory <dir> [-f file…] up -d --force-recreate` through the local runner, with the project name and directory the app runs from (an app adopted by link keeps its own); the rollback pin is added as a `-f` file when one exists. Compose output is the job log. | `202` |
| `POST /containers/{id}/start`, `stop`, `restart` | Engine API, before the response. Already in the wanted state is success. | `200` |
| `POST /containers/{id}/recreate` | **Job** `container.recreate`: the same compose command with the container's service name appended. | `202` |

A `202` answer is `{ "jobId": "…", "kind": "app.stop", "resource": "app:immich" }`; follow it on `/api/yard/jobs/{id}`
and the `jobs/<id>` topic. A `200` answer is `{ "id": "…", "name": "immich-redis-1", "action": "stop" }`.

| Status | When |
|---|---|
| `404` | No such app or container (also a container removed while the request ran). |
| `403` | The container is one of Yard's own (label `yard.run.schema`, or `yard-proxy`). Yard never starts, stops or recreates itself or its helpers from here. System containers are not apps, so `/apps/…` answers `404` for them. |
| `409` | Recreate on an app Yard does not manage (no `apps` record and not under `/srv/yard/apps/<slug>`, standalone containers included): adopt it first. Recreate of an app with a bind source (in its compose files or its containers) on a disk that is not mounted: `Disk data1 is not ready. Connect it, then try again.` Start, stop and restart are not checked: Docker's own `create_host_path: false` refuses a start. |
| `502` | The engine refused or did not answer; the message carries the engine's reason. |

Activity: a finished app-wide action adds an entry (`app.stop` and so on: "Immich stopped", or a `failed` one with the
error), with the actor. Single containers are reported by the Docker events watcher like any other start or stop.
## Deploying apps

Code: `backend/internal/compose` (analysis, pure) and `backend/internal/deploy` (endpoints and jobs). All endpoints need
a signed-in admin. Errors a person can fix are `422` with `{ "status", "message", "analysis"? }`, so the editor can
mark lines; a name or project already taken is `409`.

### `source` and `kind`

The `apps` collection (migration 009) records how Yard got an app, in `source`:

| `source` | Meaning |
|---|---|
| `compose` | created from pasted, uploaded or blank compose text |
| `single` | created from the single-container form; Yard wrote the compose file |
| `adopted` | an unmanaged compose project taken over |

The apps list's `kind` (`compose`, `container`) is unrelated: it says what Docker found. The
deploy endpoints return an app as:

```json
{ "slug": "drift", "name": "Drift", "source": "compose", "state": "deployed", "project": "drift",
  "dir": "/srv/yard/apps/drift", "webPort": 8090, "icon": "", "pinned": false, "updatePolicy": "ask",
  "lastJob": "f9zu0d99gn12vr4", "secrets": ["DRIFT_ENCRYPTION_KEY"] }
```

`state` is the **last deploy**: `deploying`, `deployed`, `failed` or `removing`; whether containers run now comes from
Docker. `project` is the compose project name (`-p`): the slug for apps Yard created, the original name for adopted
ones. `dir` is where compose runs: `/srv/yard/apps/<slug>`, or the original directory for a project adopted by link.
`secrets` lists names only; values are never returned.

### On disk

`/srv/yard/apps/<slug>/compose.yml`, `.env` (mode 600) and `yard.json` (Yard's notes: name, source, project, icon). Yard
writes them through `hostfs`, and folders it creates for bind mounts go through `hostfs.MkdirAll`. Every change is
audited (`app.create`, `app.edit`, `app.remove`, `app.adopt`, plus hostfs's `dir.create`, `file.write`, `file.remove`,
`file.link`).

### POST /api/yard/apps/analyze

Body: `{ "compose": "…", "env": [EnvEntry], "slug": "drift", "name"?, "container": {…} }`. `container` is the single-container
form and replaces `compose`. `slug` is optional: it sets the app's directory for relative paths and, for an existing
app, leaves its own ports out of the conflict warnings and fills in its stored values. For a new app, `name` (what the person typed) gives the directory its slug would get. Answers `200` (a file with
errors is still `200`; read `analysis.valid`):

```json
{ "compose": "…the text analyzed (for the form: the file Yard made)…", "analysis": {
  "valid": true,
  "services": [{ "name": "immich-server", "image": "…:release", "tag": "release", "role": "web", "healthcheck": false, "restart": "always", "files": ["/data/library"], "line": 13 }],
  "ports": [{ "service": "immich-server", "container": 2283, "published": 2283, "proto": "tcp", "line": 26 }],
  "webPort": { "service": "immich-server", "container": 2283, "published": 2283, "source": "guess" },
  "folders": [{ "path": "/mnt/data/immich/library", "services": ["immich-server"], "targets": ["/data"], "kind": "folder", "exists": false, "create": true, "line": 21 }],
  "volumes": ["model-cache"],
  "variables": [{ "name": "DB_PASSWORD", "services": ["database"], "status": "missing", "secret": true, "generate": true }],
  "labels": { "name": "Drift", "webPort": 8090, "network": "host" },
  "warnings": [{ "code": "latest-tag", "service": "proxy", "message": "…", "line": 3 }],
  "errors": [{ "code": "invalid", "message": "services.web.prots is not a setting compose knows.", "line": 4 }] } }
```

- **Roles:** `web` (has a published web-like port), `database` (the `yard.db` label, else the image name: postgres,
  mariadb, mysql, mongo, redis or valkey…; `database` holds the kind), `worker`.
- **Web port:** the `yard.web-port` label (`source: "label"`), else the first published TCP port not in a list of
  well-known non-web ports, else the first exposed one (`source: "guess"`). Never from a database.
- **Files (`yard.files`):** a service label naming the container paths that hold bulk files, comma-separated
  (`yard.files: /app/pb_data/storage`). Each path must be absolute (it is cleaned with `path.Clean`), listed once, and sit
  inside one of the same service's volume targets (a bind or a named volume); otherwise the file has an error with code
  `files-label`, naming the path and the service. `services[].files` lists the cleaned paths. At a fresh suite install with
  a Files disk other than the Apps disk, Yard puts each path on that disk ([suite.md](suite.md#post-apiyardsuiteidinstall));
  for any other app the label only documents intent and changes nothing. The writer (`compose.AddMounts`) adds
  `type: bind`, `source`, `target` and `bind.create_host_path: false` for a path, in place, and replaces the source of an
  entry with the same target instead of adding a second one.
- **Owned part of shared files (`yard.files.owned`):** a service label naming the container paths that are this service's
  own part of a `yard.files` path that other apps use too (Reel's library `/data/media` inside the media tree it shares with
  SABnzbd, whose label is `/data/usenet`). Comma-separated, absolute, cleaned, listed once, and each must sit inside one of
  the same service's `yard.files` paths; otherwise the file has an error with code `files-owned-label`. `services[].owned`
  lists the cleaned paths. The label changes nothing on the host: it only tells the storage views which folder of a shared
  bind is the app's ([storage-map.md](storage-map.md)).
- **Folders:** bind mounts, relative ones resolved against the app's directory. `kind` is `folder`, `file` (both sides
  have an extension) or `system` (`/etc`, `/proc`, `/sys`, `/dev`, `/run`, the Docker socket…; never created).
  `create` is true for a missing folder Yard may create; `inApp` marks one inside the app's own directory. A folder
  whose path comes from a variable with no value yet is left out until the variable has one.
- **Variables** (`${NAME}` in the file): `status` is `set`, `default` or `missing`. `secret` is true for names containing
  KEY, SECRET, TOKEN, PASS or SALT (not `_FILE`, `_PATH`, `_DIR`, `_URL`, `_NAME`, `_USER`, `_ENABLED`). `generate` is
  true when Yard offers a random value because a secret is missing or still a placeholder (`changeme`, `postgres`,
  `password`, `your_…`, empty). A secret's value is never echoed; other values are in `value` and `default`.
- **Network (`yard.network`):** a service label saying the service runs on the host network on purpose; `host` is
  the only value and `labels.network` carries it. It changes nothing by itself (`network_mode: host` is what does); a
  `host` label without `network_mode: host` is warned about (`network-label`).
- **Warnings** (`code`): `latest-tag` (no tag or `latest`), `privileged`, `host-network`, `docker-socket`,
  `port-reserved` (80, 443, 445, 53, 7080, 7443), `port-in-use` (another running app publishes it), `port-duplicate`,
  `no-healthcheck` (web services only), `build` (built locally, so no update checks), `network-label` (`yard.network`
  with a value other than `host`, or on a service without `network_mode: host`). For a host-network service the web
  port is checked as well (`port-reserved`, `port-in-use`): it listens on the host directly, so nothing is published.
- **Errors:** YAML syntax errors carry the parser's line; schema errors carry the line of the key they name; `line` is
  absent when Yard cannot tell.

`EnvEntry`: `{ "name", "value", "secret", "generate", "masked" }`. `generate: true` asks Yard to make a 32-character
random value (analysis treats it as unset; create makes it). `masked: true` (or a secret with an empty value) keeps the
value Yard already has, so an untouched secret round-trips without ever leaving the server.

### POST /api/yard/apps

Creates an app and deploys it. Body: `{ "name", "slug"?, "compose" | "container", "env": [EnvEntry], "folders": ["/abs/path"], "icon"? }`.

- Without `name` and `slug`, the `yard.name` label names the app. The slug is made from the name.
- `container` (single-container form: `name`, `image`, `ports` `{host,container,proto}`, `folders` `{path,target,readOnly}`,
  `env` `{name,value,secret,generate}`, `restart`, `memLimit`, `cpus`, `gpu`, `devices`) makes `source: "single"`. Secret
  variables go to `.env` and the compose file refers to them as `${NAME}`.
- `folders` are folders from the analysis that Yard should create; any other path is a `422`. Missing folders not listed
  are left for Docker to create when it starts the app.
- Refused with `422` (nothing written): errors in the file, a variable still without a value, a bad name or folder.
- Refused with `409` (nothing written, no folder made): a disk that holds a bind source of the file is not mounted. The answer is `{ "status": 409, "message": "Disk data1 is not ready. Connect it, then try again.", "disks": ["data1"] }`; with several disks the message reads `Disks data1 and usb1 are not ready. Connect them, then try again.` A disk is found by the mount path Yard recorded for it (the longest recorded mount that is a prefix of the source), because an unmounted disk leaves its mount point behind as an empty folder on the system disk. Retry and reconfigure (the suite's password reset and database admin jobs) run the same check; they fail their job with the same sentence.

Answers `202` with `{ "app", "job": { "id" }, "analysis", "generated": ["NAME"…] }`. The job (`kind: app.deploy`, locks
`app:<slug>`; see `jobs.md`) runs `docker compose -p <slug> --project-directory /srv/yard/apps/<slug> pull`, then
`… up -d --wait`, then tells the route hook (a failed hook is logged on the job; the deploy still succeeds). On failure
the files stay; the job's `error` is compose's own message with ` (compose.yml, line N)` when it points at a line.
Secret values are masked in the job log and error.
When `up` fails because a published host port is taken (Docker's `Bind for 0.0.0.0:8080 failed: port is already allocated`, `listen tcp4 …: bind: address already in use`, or the 29.x `failed to bind host port … address already in use`), the job's `error` is instead "Port 8080 is in use by <owner>. Change this app's port, or stop what holds it, and try again." The owner is a Yard app's name, another compose project or a container, found from the Engine API's running containers and their published ports (never the app's own project), or "another program" when no container holds the port. Docker's own message stays in the job log. Applies to deploy, retry and reconfigure.

### GET /api/yard/apps/{slug}/compose

`{ "app", "compose": "…", "env": [{ "name", "value", "secret", "masked" }], "analysis" }`. A secret has an empty `value`
and `masked: true`.

### PUT /api/yard/apps/{slug}/compose

Body: `{ "compose", "env": [EnvEntry], "folders": [] }`: the whole file and the whole variable list. Validates as create
does (`422` changes nothing), writes the files, then a job (`kind: app.redeploy`) runs `… up -d --wait --remove-orphans`.
Answers `202` as create. `409` while the app is being removed, or when a disk that holds a bind source of the file is not mounted (`Disk data1 is not ready. Connect it, then try again.`; nothing is written).

### DELETE /api/yard/apps/{slug}

Body (optional): `{ "deleteData": false, "confirm": "" }`. Answers `202` with `{ "job": { "id" } }` (`kind: app.remove`).
The job runs `… down --remove-orphans`, then removes Yard's files and the record.

- Without `deleteData`: containers go, and `compose.yml`, `.env` and `yard.json` are deleted; folders and named volumes
  stay, and so does the app directory if it still holds data.
- With `deleteData: true` the person must type the app's slug in `confirm` (`422` otherwise). The job runs
  `down … --volumes` and deletes the app's directory with everything in it. Folders elsewhere on the machine are never
  deleted.
- An app adopted by link keeps its original directory in every case; only Yard's link is removed.

If `down` fails, the app and its files stay and the job fails.

### POST /api/yard/apps/adopt

Adopts an unmanaged compose project (`adoptable: true` in the apps list). Body: `{ "project", "mode"?, "name"?, "slug"? }`.
**Nothing is restarted** and no compose command runs: the project keeps its name and containers, and later deploys use
`-p <project>`. Answers `201` with `{ "app", "analysis" }`, `404` for an unknown project, `409` when Yard already manages
it, `422` otherwise.

| `mode` | What happens | Refused when |
|---|---|---|
| `copy` (default) | The compose file is copied to `/srv/yard/apps/<slug>/compose.yml` and `.env` to `.env` (mode 600); `yard.json` is written. The original stays. | the file uses `env_file`, `build` or `extends` files, or folders next to it (`./data`): the data would be left behind. Use `link`. |
| `link` | `/srv/yard/apps/<slug>` becomes a link to the project's directory; compose keeps running there and edits go to the original files. | the directory is not readable at the same path inside Yard's container (the bundled compose reads the files there): in practice only directories under `/srv/yard`. Use `copy`. |

Also `422`: more than one compose file, no working directory, a file with errors, a project that is part of Yard itself.
Values of secret-looking variables in `.env` are sealed like any other secret.

### POST /api/yard/apps/settings

The Settings tab in two verbs of one pure endpoint. Body: `{ "compose": "…", "changes": [Change] }`. It parses the compose text, applies the changes and answers `200`:

```json
{ "compose": "…the text after the changes (the same text when there are none)…",
  "services": [{ "name": "web", "image": "…", "restart": "always", "memLimit": "512m", "cpus": "1.5",
    "ports": [{ "ip": "", "host": "8080", "container": "80", "proto": "tcp" }],
    "folders": [{ "source": "./data", "target": "/data", "readOnly": false, "kind": "bind" }],
    "devices": ["/dev/dri:/dev/dri"], "labels": [{ "key": "yard.name", "value": "Photos" }],
    "env": [{ "name": "API_TOKEN", "value": "", "secret": true, "masked": true, "ref": "API_TOKEN" }],
    "gpu": false, "locked": 1 }],
  "variables": [{ "name": "API_TOKEN", "value": "typed by the person", "generate": false }],
  "reformatted": false }
```

- **Nothing is written or run.** The editor puts `compose` in its draft and `variables` in the draft's variable answers; saving goes through `PUT /apps/{slug}/compose`, which validates, writes `compose.yml` and `.env` and redeploys. Admin only.
- **Change:** `{ "service", "restart"?, "memLimit"?, "cpus"?, "ports"?, "folders"?, "devices"?, "labels"?, "env"? }`. A field that is left out stays; a string or list that is empty removes the setting; a list replaces the whole list. `restart` is `no`, `always`, `unless-stopped` or `on-failure[:N]`; `memLimit` a size like `512m` or `2g`; `cpus` a positive number; ports are `[ip:]host:container[/tcp|udp]` with numbers 1-65535; folders `source:target[:ro]` with an absolute target and no colon in either side; devices `/dev/…` paths; labels only `yard.*`; environment names are `[A-Za-z_][A-Za-z0-9_]*`. Anything else is `422 { "message" }` in words and the text is unchanged.
- **Only the short forms are edited.** Long-form ports and volumes (mappings) are kept exactly as they are and counted in `locked`. Environment and labels work in the mapping and the list form. Only the services that change are written back, indented like the rest of the file; every other byte (other services, top-level keys, blank lines, comments, CRLF or LF line endings) stays as it was. When a changed service cannot be edited in place (flow style `{…}`, anchors or aliases that the change reaches, `---` or `...` markers) the whole file is written again with two-space indents and without blank lines between blocks, comments and anchors kept, and the answer says `"reformatted": true`. A GPU reservation (`deploy.resources.reservations.devices`) is reported as `gpu` and left alone.
- **Secrets.** A variable whose name looks like a secret (the rule of the analysis: KEY, SECRET, TOKEN, PASS, SALT) comes back with `masked: true` and an empty `value`, whatever the file holds; a `${NAME}` reference is named in `ref`. In `env` a change entry is `{ "name", "keep"?, "value"?, "generate"? }`: `keep` leaves the file's entry, a `value` or `generate` for a secret writes `${NAME}` in the file (the name of the variable it already points at, else the entry's own name, else the name with the service appended when `${NAME}` is already in use) and returns that name in `variables` with the typed value or `generate: true`. An entry of the service that is not listed is removed.

### Route hook

After a successful deploy, redeploy or adoption, and after removal, the deploy service calls a small interface
(`deploy.RouteHook`: `AppDeployed(ctx, AppInfo)` and `AppRemoved(ctx, actor, slug)`). `AppInfo` carries slug, name, project, the actor who started the deploy,
source, the web service and port, and the host port it is published on. The server connects it to the network side: an app with a web port gets its `<slug>.local` home route (`network.EnsureAppRoute`) pointing at the container found by its compose labels (so `container_name` is honoured), and removal deletes the app's routes. A name that is already taken is logged on the job and the deploy still succeeds. Tests that do not need routes keep the do-nothing default.
