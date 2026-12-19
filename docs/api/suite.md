# The suite: Harbour, Drift, Lighthouse and Reel from Yard

The contract between Yard and the four first-party apps. Yard bundles one compose file per app and a first-run handoff: Yard deploys the app, then makes **one** call to it, and the person finishes setup through a one-time link. Yard never learns an app password and is never a superuser of an app. The apps build their side against this file; each app's own `docs/api` points here.

Code on Yard's side: `backend/internal/suite`. Accounts and sign-in are in [suite-accounts.md](suite-accounts.md).

## The four apps

| `id` | Name | Image | Container port | Env prefix |
|---|---|---|---|---|
| `harbour` | Harbour | `ghcr.io/jessevl/harbour` | 8070 | `HARBOUR` |
| `drift` | Drift | `ghcr.io/jessevl/drift` | 8090 | `DRIFT` |
| `lighthouse` | Lighthouse | `ghcr.io/jessevl/lighthouse` | 3011 | `LIGHTHOUSE` |
| `reel` | Reel | `ghcr.io/jessevl/reel` | 3014 | `REEL` |

The list is fixed and bundled with Yard. There is no remote index, no catalogue and no third-party entry.

## The compose file: `deploy/yard.yml`

Each app keeps one file at `deploy/yard.yml` in its repository. It is copied into Yard at release (`backend/internal/suite/files/<id>.yml`, with the minimum version in `versions.json`: the first release that speaks the account contract, so an app Yard installs always signs in with Yard, even when the registry cannot be asked). A new install writes the newest plain release tag its registry lists into the file instead of the bundled one; the bundled version is used only when the registry cannot be reached within 5 seconds, answers an error or lists nothing at or above the minimum. The file is an ordinary compose file that Yard's analysis (`POST /api/yard/apps/analyze`) accepts **without `latest-tag` or `no-healthcheck` warnings**. Rules:

1. **Image** pinned to a release tag (`ghcr.io/jessevl/harbour:1.4.2`), never `latest`, never `build:`. The bundled tag is the minimum; at install Yard replaces it with the newest release (only `x.y.z` tags count: no `latest`, `v` prefix, sha tags or pre-releases), so an installed app never changes by itself. Existing installs are never touched; Yard's update flow moves the tag on when the person asks.
2. **One web service**, named like the app, with `restart: unless-stopped`.
3. **Health check** written in the file (`healthcheck:` with `test`, `interval`, `timeout`, `retries`, `start_period`), plus the label `yard.health-url`. Yard deploys with `up -d --wait`, so "healthy" is what the claim waits for.
4. **Port** published on loopback only: `"127.0.0.1:<port>:<port>"`. The proxy dials from the host, and nothing else on the network may reach the app around it. The claim goes to this port.
5. **Data** as relative binds (`./data:/app/pb_data`; Lighthouse `./data:/data`; Reel `./data:/config`) so the App data move can put them on the data disk. No named volumes. Reel's one other bind is the media tree, `${MEDIA_ROOT}:/data` (below).
6. **Variables**, all as `${NAME}` with no default (Yard fills them; see below):
   - `<APP>_PUBLIC_URL`: the address the person will use, with scheme and no trailing slash.
   - `<APP>_SETUP_TOKEN`: the one-time setup token.
   - `<APP>_TRUSTED_PROXY_HEADERS`: the proxy header the app trusts for the client address.
   - Lighthouse and Reel also take `SECRET_KEY` (generated); any other secret of an app is generated the same way.
   - Reel also takes the media-stack variables below.
   - Every app also takes `<APP>_SUITE_APPS`, Yard's and the other suite apps' addresses ([below](#the-suite-apps-list-app_suite_apps)).
   - Every app also takes `<APP>_COMPASS_URL` and `<APP>_COMPASS_TOKEN` while Compass is on and the app's switch in Settings › Compass is on, and then joins its own `yard-compass-<app id>` network, shared only with Compass ([compass.md](compass.md)). Added at install and by the same job that keeps `SUITE_APPS` current; taken out (lines, variables, network) when Compass or the app's switch goes off. Without them the app has no AI features.
   - Every app also takes `<APP>_YARD_URL` and `<APP>_SUITE_SECRET` ([suite-accounts.md](suite-accounts.md)): Yard's address and a 32-byte hex secret made once. Like `<APP>_SUITE_APPS` they are not in the bundled file: Yard adds the `${NAME}` lines at install (and to an installed app that lacks them, by the job that keeps `SUITE_APPS` current, at Yard's start and when its address changes) and only while it knows its own address; without one the app stays standalone.
   - Nothing else: a variable Yard does not fill stops the install ("Give a value for …").
7. **Labels:** `yard.name`, `yard.web-port` (the container port), `yard.health-url` (a path such as `/api/health`), `yard.backup.mode=stop` (the Alpine images have no `sqlite3`, so Yard stops the app for the snapshot), and for Harbour `yard.backup.exclude=/app/pb_data/mailcache`: a comma-separated list of absolute paths inside the container that the file backup leaves out. Yard maps them through the container's mounts, so they still hold after the App data move. Harbour's mail cache is never authoritative.

Example (Harbour):

```yaml
services:
  harbour:
    image: ghcr.io/jessevl/harbour:1.4.2
    restart: unless-stopped
    ports:
      - "127.0.0.1:8070:8070"
    environment:
      HARBOUR_PUBLIC_URL: ${HARBOUR_PUBLIC_URL}
      HARBOUR_SETUP_TOKEN: ${HARBOUR_SETUP_TOKEN}
      HARBOUR_TRUSTED_PROXY_HEADERS: ${HARBOUR_TRUSTED_PROXY_HEADERS}
    volumes:
      - ./data:/app/pb_data
    healthcheck:
      test: ["CMD", "wget", "-qO-", "http://127.0.0.1:8070/api/health"]
      interval: 30s
      timeout: 5s
      retries: 3
      start_period: 20s
    labels:
      yard.name: Harbour
      yard.web-port: "8070"
      yard.health-url: /api/health
      yard.backup.mode: stop
      yard.backup.exclude: /app/pb_data/mailcache
```

## Env names

| Name | Who sets it | Meaning |
|---|---|---|
| `<APP>_SETUP_TOKEN` | Yard | 32 random bytes from `crypto/rand`, hex encoded (64 characters). Generated once at install, written to the app's `.env` (mode 600) and sealed in Yard's `apps` record like every generated secret. Never logged, never returned by any API. |
| `<APP>_PUBLIC_URL` | Yard | `https://<id>.local`, or `https://<id>.<domain>` with a home domain. When another server on the network already answers `<id>.local`, the name is `<id>-<host name>` instead ([network.md](network.md#the-names-apps-get)). |
| `<APP>_TRUSTED_PROXY_HEADERS` | Yard | Always `X-Forwarded-For`, the header Yard's proxy (Caddy) sets. The app applies it at start (PocketBase's trusted proxy setting), so clients do not all share the proxy's address. When the variable is empty or missing the app keeps its default. |

### The suite apps list (`<APP>_SUITE_APPS`)

Every suite app lists the others: every app in the app switcher of its rail. Yard hands each one its list in `<APP>_SUITE_APPS` (`HARBOUR_SUITE_APPS`, `DRIFT_SUITE_APPS`, `LIGHTHOUSE_SUITE_APPS`, and `REEL_SUITE_APPS`; `internal/suite/suiteapps.go`):

| Name | Value |
|---|---|
| `<APP>_SUITE_APPS` | `Name=address` pairs separated by commas: first `Yard=https://<host name>.local` (the address Yard's proxy serves it at, as the Network page shows it; left out when Yard cannot read its host name), then one for every other installed suite app in the suite's order (Harbour, Drift, Lighthouse, Reel), for example `Yard=https://orchard.local,Harbour=https://harbour.local,Drift=https://notes.example.org`. The name is the app's name; the address is its `<APP>_PUBLIC_URL` as written in its `.env` (the address the app itself was given at install, or since by an edit), without a trailing slash. An address that is not `http(s)://` or holds a comma or a space is left out. A plain value, not a secret. |

The app serves the list to its signed-in people at `GET /api/suite/apps` as `{"apps":[{"id","name","url"}]}`. With nothing to list the line is taken out of the app's compose file and the variable out of `.env` (Yard refuses an empty variable). The value is written at install (the `suite.install` audit entry adds `suiteApps`) and **kept current**: after every successful deploy of a suite app (an install, a retry, an edit through `PUT /api/yard/apps/{slug}/compose`, which may change its address) and after a suite app is removed, Yard works the value out again for every installed app and compares it with the app's files. When they differ it writes a `suite.suite-apps` audit entry (`{app, after: <the app that changed, or "start">, suiteApps}`) and starts a `suite.suite-apps` job (resource `app:<id>`) that goes through `deploy.Reconfigure` like the database admin switch: it works the value out once more, adds `<APP>_SUITE_APPS: ${<APP>_SUITE_APPS}` to the `environment:` block and the value to `.env` (or takes both out when there is none), then runs `up -d --wait --remove-orphans`, recreating the app. Installing or removing a suite app therefore recreates the other suite apps once. Nothing happens when the files already say the value, for a deploy of an app that is not a suite app, or while an app's last deploy failed (its own retry brings the value up to date). The same check runs for every installed app once when Yard starts, so an app whose files lack the variable gets it (and one recreate), and after Yard's host name changed. A value set by hand in an app's `.env` is put back at the next change.

`GET /api/yard/suite/apps` (any signed-in person, `401` without a session) answers Yard's own rail the same shape for the suite apps that are deployed, with their `<APP>_PUBLIC_URL`: `{"apps":[{"id":"drift","name":"Drift","url":"https://drift.home"}]}`, `{"apps":[]}` when none.

### Reel and the media stack

Reel's file mounts the media-stack tree as `/data`, runs as Yard's share account with `UMASK: "002"` and joins the external `yard-media` network, like the media apps ([media.md](media.md)). At install, before the deploy, Yard asks the media service to join it: the `yardshare` account is made if it is missing, the media-stack folder the media apps already use is taken (or made, as a media setup makes it: a folder record "Media stack" on the Files disk, `filesDisk` if given, with the tree below it; a disk that would split the tree from the one in use is refused with the media setup's sentence, `422`) and the `yard-media` network is made. "Try again" makes the network again before it deploys.

| Name | Value |
|---|---|
| `MEDIA_ROOT` | Not a variable in the installed file: Yard rewrites `- ${MEDIA_ROOT}:/data` into a long-syntax bind of the media-stack folder with `bind.create_host_path: false` (as every bind Yard writes onto a Files disk), so a missing disk stops Reel instead of filling the disk underneath, and a later media setup finds the tree from Reel's file. |
| `PUID`, `PGID` | The `yardshare` account's ids, as the media apps get them (`YARD_PUID`, `YARD_PGID` there). |
| `REEL_SABNZBD_URL` | `http://sabnzbd:8080`, SABnzbd's name and port on `yard-media`, when Yard installed SABnzbd and holds its key. |
| `REEL_SABNZBD_API_KEY` | SABnzbd's API key, opened from its seal for the deploy and written as a secret (sealed in Reel's record, masked, never logged or audited). |

Without SABnzbd the two SABnzbd lines are taken out of the compose file (Yard refuses a variable with no value), so Reel starts with them unset; when SABnzbd is set up later Yard adds the lines and the values and recreates Reel ([media.md](media.md#reel-and-sabnzbd)). The `suite.install` audit entry adds `mediaFolder` and `sabnzbd` (true or false), never the key. Reel's file carries `yard.files: /data` (a Yard-only line, like Drift's closed sign-up), so the tree counts as Reel's files; no `<App> files` folder is made for it and `placement.files` is the disk of the tree.

Without `<APP>_SETUP_TOKEN` an app has its own first run. With it:

- until the claim below has been spent (the admin has set a password), the app's first-run and sign-up endpoints answer `401` unless the request carries the header `X-Setup-Token` with the token (compared in constant time). This closes the race in which the first visitor claims an open first run;
- `POST /api/setup/claim` is available.

## `POST /api/setup/claim`

Called by Yard as soon as `up -d --wait` reports the app healthy, and again for a fresh link while the claim is open. It is served by the app, not by Yard.

**Request**

```
POST /api/setup/claim
X-Setup-Token: <the token>
Content-Type: application/json
```

```json
{
  "household": { "name": "The Bakkers", "timeZone": "Europe/Amsterdam" },
  "admin": { "name": "Jelle", "email": "jelle@example.com" },
  "publicUrl": "https://harbour.local"
}
```

| Field | Rules |
|---|---|
| `household.name` | 1 to 80 characters. Harbour uses it for the household; Drift and Lighthouse for the workspace or account group they create. |
| `household.timeZone` | An IANA name (`Europe/Amsterdam`). Comes from Yard's identity step. |
| `admin.name` | 1 to 80 characters. |
| `admin.email` | A valid address, at most 254 characters. |
| `publicUrl` | The same value as `<APP>_PUBLIC_URL`. The link in the answer is built from it. |

The body is at most 4 KiB. Unknown fields are ignored.

**What the app does.** It creates the household and the first admin **without a password**, and makes a claim link: a random secret of at least 32 bytes, stored only as its SHA-256, valid for **one hour** and for **one use** (the same shape as Harbour's invitations). The claim stays **open** until the admin has used the link (standalone: set a password through it; a managed app, `<APP>_YARD_URL` and `<APP>_SUITE_SECRET` set, sets none, see [suite-accounts.md](suite-accounts.md)); only then is the token marked **spent**, in the same transaction that stores the password.

**Refresh.** While the claim is open, another `POST /api/setup/claim` with the right token answers `200 {url, expiresAt}` with a **fresh link**, and every earlier unused link stops working (the app keeps one link per claim). The body of a repeated call must match the first one (`household` and `admin`); a different body answers `409` and changes nothing. `publicUrl` may differ, since the link is built from it. This keeps a fresh install from being stuck when the first link expires unused: it has no mail settings, so no e-mailed reset can help.

**Response `200`**

```json
{ "url": "https://harbour.local/claim/Q2xhaW1lZC1saW5r", "expiresAt": "2026-11-05T14:30:00Z" }
```

`url` is absolute: `publicUrl` plus a path of the app's choosing. `expiresAt` is RFC 3339 in UTC. Opening the link lets the person set a password and signs them in; it lands in the app's own onboarding with the household and address already filled in.

**Errors** (PocketBase's shape: `{"status", "message", "data"}`)

| Status | When |
|---|---|
| `400` | The body is not valid JSON, or a field breaks its rules (`data` names the field). Nothing was created and the token is **not** spent. |
| `401` | `X-Setup-Token` is missing or wrong. |
| `404` | The app has no `<APP>_SETUP_TOKEN` (the route behaves as if it did not exist). |
| `409` | The claim was spent (the admin has set a password), the app already has a household or an admin that this claim did not create, or a repeated call's `household` or `admin` differs from the first. A spent claim answers `409` for every later call, with the right token too. |
| `429` | After five wrong tokens the app answers `429` for a minute. The limits apply to refreshes as well. |
| `503` | The app is not ready (still migrating). Nothing was created. |

**Open until a password is set.** A failure before the transaction commits (`400`, `503`, a crash) creates nothing. A `200` that never reached Yard (a dropped connection) is not a dead end: the claim is still open, so a repeated call returns a fresh link. Once the admin has set a password every call is `409`.

## What Yard does

Yard's side is an install in four steps (`internal/suite`; the endpoints are below):

1. **Write the files.** The bundled file for the app goes through the normal deploy path: `/srv/yard/apps/<id>/{compose.yml,.env,yard.json}` through `hostfs`, secrets sealed in the `apps` record. The three variables above are filled; the token is generated here with `crypto/rand`.
2. **Deploy.** An `app.deploy` job (pull, `up -d --wait`, the route hook) as for any app.
3. **Claim.** A `suite.claim` job on the same resource (`app:<id>`), so it runs after the deploy and never beside it. If the deploy did not succeed it fails without calling anything. Otherwise it opens the sealed token and makes the call: `POST http://127.0.0.1:<published port>/api/setup/claim`.
   - The address is always loopback and the port is the one the compose file publishes on `127.0.0.1`. The host is never taken from a request, a record or the response. Redirects are not followed. No other address is ever called, and the proxy is not involved.
   - A refused connection or a `503` is retried every two seconds for up to two minutes (the container is healthy by then, so this only covers a slow listener). Any other answer is final.
   - The request has a 10 second timeout and the response is read up to 4 KiB.
4. **Keep the token, not the link.** The link from the response is held in Yard's memory only, until `expiresAt`: never written to the database, the job log, the audit log or any file. The token stays in `.env` and in the sealed record: the app needs it on restart and Yard needs it for a refresh. Yard stops using it only when a refresh answers `409` (the claim is spent), and it keeps nothing but memory of that. The body of the first call (household, admin and address, no secret) is held in memory and is also in the `suite.install` audit entry, so a refresh works after Yard restarts. The person opens the link with **Open Harbour**.

The token and the link never appear in a log line, a job message, an error or an API read other than the one below. Errors from the app are shown by status and message only.

## Testing unreleased apps

A testing aid, development only. When Yard runs with `YARD_DEV_IMAGES=1` and `YARD_SUITE_REGISTRY=localhost:5000/jessevl`, every suite app's image is `<registry>/<app>:<version>` instead of `ghcr.io/jessevl/<app>:<version>`: the release lookup asks that registry, the compose file Yard writes names its image, and the version checks read the plain tag as usual. Only a registry on this machine (`localhost`, `127.0.0.1`, `::1`, any port) is accepted; anything else, or the setting without `YARD_DEV_IMAGES`, is ignored with a warning in Yard's log. `GET /api/yard/suite` shows the overridden image. The recipe is in CONTRIBUTING.md.

## Linked folders in Drift (what a person sees)

What a person sees of linked folders; the endpoints are `GET` and `PUT /api/yard/suite/{id}/linked` below.

- In Yard, open Drift's panel on Apps or Pre-built apps. **Folders Drift can see** lists the Yard folders Drift shows, one row each with the folder, its disk and "Read-only in Drift". Add a folder (for example the media library or a share's folder) or remove one; Yard changes Drift's compose file and recreates Drift, which takes a minute.
- In Drift, a linked folder is an item at the top of Drive, named after the Yard folder. It lists the folder live from disk, opens and previews files, and can be searched by name.
- It is **read-only**: no upload, rename, move, delete, share link or versions. Nothing is copied into Drift's storage, and Drift never follows a symlink out of the folder.
- **Copy into Drive**, on a file or folder in Drift, makes ordinary Drift files of it. This is how a backup of Synology Drive comes in: copy it from the USB disk into a Yard folder with a move, link the folder, then copy it into Drive.
- **Update Drift first**: Drift reads linked folders only from a release that supports them (`since` in the answer). On an older Drift the panel says so and Yard refuses to link a folder.
- If a linked folder's disk is not mounted, the folder shows as unavailable and Drift waits for the disk like any app.

## Yard's endpoints

The suite apps are the first entries of the pre-built apps catalogue ([prebuilt.md](prebuilt.md), `GET /api/yard/prebuilt`, which adds their live state and placement). The endpoints below stay the install path for the catalogue's section `yard`: install, retry, claim, reset and database admin all go through them. `GET /api/yard/suite` stays for the install and claim state (`claim`, `dbAdmin`).

All need a signed-in admin: `401` without a session, `403` for anyone else.

### `GET /api/yard/suite`

```json
{ "apps": [
  { "id": "harbour", "name": "Harbour", "summary": "Mail, calendar and contacts for the household.",
    "version": "latest", "image": "ghcr.io/jessevl/harbour:latest", "minimum": "1.4.2", "port": 8070,
    "installed": false, "state": "", "claim": "none",
    "dbAdminAvailable": true, "dbAdmin": false, "linkedAvailable": false,
    "placement": { "state": { "serial": "…", "name": "system" }, "files": { "serial": "…", "name": "data1" } } }
] }
```

`version` and `image` are what a new install will use: `latest` means the newest release, looked up when the install starts (no registry call happens for the list). `minimum` is the bundled floor. `installed` is true when an app with that slug exists. `state` is the last deploy state (`deploying`, `deployed`, `failed`, `removing`) or empty. `claim` is `none` (nothing to show), `pending` (the claim job is queued or running), `ready` (a link can be opened), `expired` (the link is gone but the claim may be open: a fresh one can be asked for; also what a deployed app reads after Yard restarts), `failed`, or `spent` (the app said the admin has a password). `placement` (with `filesInState`, true while the files still sit inside `./data`; see [prebuilt.md](prebuilt.md)) is where the app's state and files live: `state` is the Apps disk (or `null` when none is mounted), `files` the Files disk its bulk files are on, `null` when they sit with the state in `./data`. For an installed app it is read from its `compose.yml` (a bind of a `yard.files` path outside the app directory, on the disk with the longest recorded mount that is a prefix); for one that is not installed it is where an install would put them now. `dbAdminAvailable` is true for an app that runs on PocketBase (all four) and so has the switch below; `dbAdmin` is whether it is on, read from the app's `compose.yml` (false when not installed or when there is no switch). `linkedAvailable` is true for Drift only, which can show Yard folders read-only (below).

### `POST /api/yard/suite/{id}/install`

Request: `{"household": {"name", "timeZone"}, "admin": {"name", "email"}, "publicUrl"?: "https://harbour.local", "folders"?: [..], "filesDisk"?: "<serial>", "keepFilesWithState"?: false}`. `publicUrl` defaults to the address described under `<APP>_PUBLIC_URL` above; `422` when another device uses every name Yard would give. Errors: `404` for an id that is not one of the suite apps, `409` when the app is already installed (and its last deploy did not fail), `409` with `Disk data1 is not ready. Connect it, then try again.` when a disk that holds a bind source is not mounted, `422` for fields that break the rules above or an analysis with errors.

**Where the files go (fresh installs only, an installed app is never changed).** The compose file marks bulk files with the service label `yard.files` (Drift `/app/pb_data/storage`, Harbour `/app/pb_data/mailcache`, Lighthouse `/data/books`; see [apps.md](apps.md#post-apiyardappsanalyze)). Reel's `/data` is the media tree instead ([above](#reel-and-the-media-stack)): the rest of this paragraph does not apply to it, `filesDisk` only says where a tree that does not exist yet is made, and `keepFilesWithState` is ignored. When a mounted Files disk other than the Apps disk exists (the one `Service.StoragePlaces` names, or `filesDisk`, the serial of a mounted, attached data disk with use `files`; `422` otherwise), then for each path Yard (1) records and creates a folder `<App> files` at `apps/<id>/<last path segment>` on that disk through the folders service (`hostfs.MkdirAll`, mode 0755, owner root, audited as `folder.create`; the same owner and mode `./data` gets, and the apps' entrypoints, which start as root, `chown` their data directories to the app's user, uid 10001, at every start), then (2) writes the bind mount `<disk mount>/apps/<id>/<segment>` into the compose file with `bind.create_host_path: false`, in place, before the deploy. State stays in `./data`. If any step fails the install fails with a sentence and the folder records this call made are removed (a directory is never deleted, and a folder record that was already there is kept). No second mount is written when the Files disk is the Apps disk, when no other Files disk is mounted, when the only candidate is the system disk, or with `keepFilesWithState: true` (which wins over `filesDisk`). The `202` answer gains `"placement": { "state": {serial, name} | null, "files": {serial, name} | null }`.

**Try again.** When the app exists and its last deploy failed (typically a private image pulled without a registry sign-in) and its claim is not spent, the same call deploys it again instead of answering `409`: the files written at install stay as they are, with the same setup token, and an `app.deploy` job pulls and starts them (`deploy.Retry`: never Recreate, which leaves out the route and the deployed state). The claim job is queued after it with the answers of the first install, read back from its `suite.install` audit entry, because the token belongs to them; the answers sent now are used, and must be valid, only when those are gone. The response is as below with `"retried": true` and an empty `version`. Audit: `app.retry` and `suite.retry` (the app id only). Response `202`: `{"app": {…as in apps.md…}, "jobs": {"deploy": "<id>", "claim": "<id>"}, "version": "1.4.2", "note": "", "retried": false}`. `version` is the release tag written into the compose file; `note` is empty, or says that the bundled minimum was installed because the newest release could not be found (the claim job's log carries the same sentence). The wizard installs several apps by calling this once per app, in sequence.

Audit: `suite.install` (the app id and address, never the token; also `suiteApps`) `suite.reset-password` (the app id only), `suite.db-admin` (the app id and `enabled`), `suite.office-removed` (above) and `suite.suite-apps` (when an app's list of the other apps changes, [above](#the-suite-apps-list-app_suite_apps)).

### `GET /api/yard/suite/{id}/claim`

`200` `{"url", "expiresAt"}` while a link is held, `404` when there is none (never claimed, expired, or Yard restarted). Then `POST` below asks the app for a fresh one while the claim is open; once the app says it is spent, the reset below is the way back in. The `url` is a secret: it is returned to admins only and with `Cache-Control: no-store`.

### `POST /api/yard/suite/{id}/claim`

"Get a new setup link". Runs the claim job again (resource `app:<id>`) with the sealed token and the body of the first call, and holds the fresh link as above. Response `202`: `{"job": {"id": "…"}}`. Errors: `404` for an app that is not in the suite or not installed, `409` once the app has reported the claim spent (the job that learns it fails with the app's message and `claim` reads `spent`). Audit: `suite.refresh` (the app id only).

### `POST /api/yard/suite/{id}/db-admin`

The "Database admin" switch, for apps with `dbAdminAvailable`. Request: `{"enabled": true}` (required). Response `202`: `{"job": {"id": "…"}}`. Owner only (`403` for any other admin: it hands out a credential). Errors: `400` without `enabled`, `404` for an app that is not in the suite or not installed, `422` for an app without the switch (every bundled app has one).

The `suite.db-admin` job (resource `app:<id>`) goes through `deploy.Reconfigure` like the reset: on, it adds `<PREFIX>_ALLOW_ADMIN_UI: ${<PREFIX>_ALLOW_ADMIN_UI}` to the `environment:` block of `compose.yml` and `<PREFIX>_ALLOW_ADMIN_UI=true` to `.env`, then runs `up -d --wait --remove-orphans`; off, it removes both and recreates the app. The value is a plain flag, not a secret, so it stays (unlike the reset's password). Every release Yard installs has the switch, so there is no version gate. With it on the app serves PocketBase's dashboard at `/_/`. The proxy keeps `/_/` to home and tailnet clients on every route of the app whether the switch is on or not ([network.md](network.md)). Audit: `suite.db-admin` `{app, enabled}`.

Under Yard the app's superuser is its own account, `dbadmin@<app>.yard.local`, off until the switch is on. `GET /api/yard/suite` entries carry `managed` (Yard manages the app's accounts). `POST /api/yard/suite/{id}/db-admin/login` (owner only, switch on, `409` otherwise) makes a new random password (24 random bytes, base64url), sets it through `PUT /api/suite/dbadmin` and answers `{email, password}` once with `Cache-Control: no-store`; Yard keeps neither (audit `suite.db-admin-password` `{app}` names no password; the only state kept is the compose line that says the switch is on). The page shows both with Copy buttons and the link to `/_/` ("home and Tailscale only"); *New password* makes another. Switching off, once the app is back, calls `DELETE /api/suite/dbadmin` to remove the account (a failure fails the job with a sentence; switching off again retries). In an app Yard does not manage (no suite secret) the owner is the superuser and signs in to `/_/` with their own e-mail and password.

### `GET` and `PUT /api/yard/suite/{id}/linked`

Drift's linked folders (Drift's side is `docs/api/linked.md` in its repository). Only `drift` has them: any other app answers `422`.

`GET` answers `{ "folders": [folderId, …], "linked": [{ "id", "name", "diskName", "path", "available", "link" }], "since": "0.2.0", "outdated": false }`. The list is read back from the mounts under `/linked` in Drift's `compose.yml` and matched to folder records by host path (there is no second copy). `link` is the name Drift shows. `since` is the first Drift release that reads `DRIFT_LINKED` and `outdated` says the installed release is older.

`PUT` takes `{ "folders": [folderId, …] }` (the whole list; `[]` clears it) and answers `202 { "job": { "id" } }`. The `suite.linked` job goes through `deploy.Reconfigure`: for each folder it writes a long-syntax bind into `compose.yml` (`source` the folder's host path, `target` `/linked/<name>`, `read_only: true`, `bind.create_host_path: false`), takes out the entries of folders no longer listed, sets `DRIFT_LINKED=<name>:/linked/<name>,…` (an `environment:` line and the `.env` value; both removed for an empty list) and runs `up -d --wait --remove-orphans`. `<name>` is the folder's name with every run of characters other than letters, digits, `.` and `_` turned into `-`, unique ignoring case (`media`, `media-2`). The disk guard applies as for any deploy. Answers: `400` without `folders`; `404` for an unknown or not installed app; `409` for a folder whose disk is not mounted (`disks`) and for a Drift older than `since` ("Update Drift first", only when the list is not empty); `422` for an unknown folder id or a path Yard cannot write into a compose file. Audit: `suite.linked` `{app, before, after}` with the folder ids before and after.

### `POST /api/yard/suite/{id}/reset-password`

Recovery for every suite app. No suite app e-mails a reset link under Yard (there is no mail server), so Yard sets the admin password through the app's environment at start:

| App | Password variable | Account variable | Works since |
|---|---|---|---|
| Harbour | `HARBOUR_RESET_ADMIN_PASSWORD` | `HARBOUR_RESET_ADMIN_EMAIL` | 0.1.2 |
| Drift | `DRIFT_RESET_ADMIN_PASSWORD` | `DRIFT_RESET_ADMIN_EMAIL` | 0.1.9 |
| Lighthouse | `LIGHTHOUSE_RESET_ADMIN_PASSWORD` | `LIGHTHOUSE_RESET_ADMIN_EMAIL` | 0.2.0 |
| Reel | `REEL_RESET_ADMIN_PASSWORD` | `REEL_RESET_ADMIN_EMAIL` | 0.1.0 |

The account variable is the admin's e-mail from the install (read from memory or the `suite.install` audit entry, a plain value); without it the app resets its owner. Yard first reads the tag in the app's `compose.yml` and answers `409` when it is lower than "Works since" (a tag that is not a version, such as `latest`, passes).

Request: `{"password": "…"}`, no line breaks, within the app's own rules so it is never refused at start: at least 8 characters (Harbour 10) and at most 72 bytes, bcrypt's limit (Lighthouse and Reel hash the password themselves and take all 72); Harbour and Drift 71, PocketBase's. Response `202`: `{"job": {"id": "…"}}`. Errors: `404` for an id that is not in the suite or not installed, `409` with `Update <App> to <version> or later first: older versions ignore the reset.` for an app that runs an older release, `422` for a password that breaks the rules.

The `suite.reset` job (resource `app:<id>`, so never beside a deploy) does this:

1. Adds `<NAME>: ${<NAME>}` for each variable above to the `environment:` block of the app's `compose.yml` and the values to its `.env` (mode 600; the password also to the sealed record), then runs `up -d --wait`. The app applies the value at start.
2. Takes the lines and the variables out again and runs `up -d --wait` a second time, so the container is recreated without it.

Yard removes the value itself rather than offering "Clear it now" after a sign-in. While it is set every start resets the password, and it sits in `.env` in plain text; a sign-in may never come, and a restart before it would undo a password the person has since changed. A failed first start removes it as well. The value is entered once, sealed like Yard's other secrets, masked in every compose log line, never audited (`suite.reset-password` records the app only), never returned, and the form clears it as soon as it is sent. The person signs in with the admin's e-mail and the new password.
