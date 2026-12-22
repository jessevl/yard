# Compass

Compass is the suite's local AI companion: a separate image (`ghcr.io/jessevl/compass`, its own repository and API contract, `docs/api.md` there) that runs small models on this server for Harbour, Drift, Lighthouse and Reel. Yard runs it as a **Yard-managed companion container**, like `yard-proxy`: it is never an app in the Apps list, it is **off until the owner switches it on** in Settings › Compass, and Yard hands each suite app its address and its own token.

Code: `internal/compass` (the container, its networks, tokens, status, endpoints), `internal/suite/compass.go` (what the apps are given), `internal/compose/networks.go` (the network edit). Screen: `frontend/src/features/host/CompassPage.tsx`.

## What an app is given

| Variable | Value |
|---|---|
| `<APP>_COMPASS_URL` | `http://compass:8040`: the network alias on the private network and Compass's port. A plain value. |
| `<APP>_COMPASS_TOKEN` | The app's own token, made by Compass's admin API (`POST /v1/tokens/<app id>`). Sealed in the app's record like the suite secret, written to `.env` (mode 600), masked in every read. |

`<APP>` is the app's prefix: `HARBOUR`, `DRIFT`, `LIGHTHOUSE`, `REEL`. The app's service also joins its **own** external network `yard-compass-<app id>` (e.g. `yard-compass-drift`: its compose file's service gets `networks: [default, yard-compass-drift]`, or the name appended to the list it has, such as Reel's `yard-media`, and the file gets `networks: yard-compass-drift: external: true`).

Both variables are added, like `<APP>_SUITE_APPS` ([suite.md](suite.md#the-suite-apps-list-app_suite_apps)), as `${NAME}` lines in the app's `environment:` block:

- **at install**, when Compass is on and its token can be made then (the `suite.install` audit entry has `compass: true|false`);
- **for an installed app**, by the `suite.suite-apps` job that keeps `SUITE_APPS` current: it runs when Compass is switched on or off, when the app's switch changes, when Compass comes up, and after any suite deploy. The job's audit entry carries `compass` (wanted or not) and `compassRenew`.

They are **taken out** (both lines, both variables and the network) when Compass is switched off or removed, or the app's switch is turned off; once the app's file no longer names its network, the same job removes the network. An app without them has no AI features; an app reads capabilities to decide what to show (Compass's contract).

While Compass cannot make a token (it is starting, down, or its last start failed), an app that has none yet **counts as current**: no job is queued, no audit entry written, nothing recreated; it is connected when Compass answers. An app that has a token keeps it while Compass is down.

**Stopped apps.** A run Compass asks for (switching Compass or an app on or off, Compass coming up, the ten-minute check) leaves an app whose containers are all stopped alone, because recreating it would start it. The app is brought up to date when it runs again: by the watch loop's next ten-minute run (which also runs while Compass is off) or its next deploy. Other suite-apps runs (an app installed or its address changed, Yard's start) still recreate, and so start, a stopped app.

**A file Yard cannot edit.** When the app's compose file lists its networks in a way Yard cannot change safely (a flow-style list, an anchor) or gives the service `network_mode`, the network is left as it is and **counts as current**, so the app is not recreated again and again; the reason is logged once and shown on the page under the app (`problem`). The two lines still follow the switch.

## Networks and address

- Compass's container is `yard-compass` (compose project `yard-compass`, service `compass`). Its compose file has **no network of an app**: only the project's default network `yard-compass_default`, on which Yard itself (host network) reaches it at the address read from the engine, for the admin and status calls. It has **no published port**, is never behind Yard's proxy or Caddy and has no route. That network is not `internal` because Compass downloads its models on first start.
- **One network per app**, `yard-compass-<app id>`: a user-defined bridge made by Yard (labels `yard.system=true`, `yard.compass.app=<id>`), shared only by that app and Compass. An app therefore reaches Compass and **nothing else**: not another suite app's port or its PocketBase admin pages, which would bypass the proxy and forward auth (each app is otherwise only on its own `<project>_default` network, the proxy on the host's).
- **Compass joins each app's network without being recreated** (its models stay loaded): `docker network connect --alias compass yard-compass-<app> yard-compass`, through the local runner (`hostexec`, argv pinned in the allowlist next to `docker compose`, audited like every command). The alias makes `http://compass:8040` answer inside each app's network.
- **When.** The app's network is made, and Compass joined to it while Compass is on, just before **any compose up of a suite app whose file names it**: install, redeploy, retry, the suite-apps job's reconfigure, and the start after a restore from a backup (`PrepareUp`, called by deploy and backups). So a failed app, or one restored from a backup taken while Compass was on, still starts when Compass is off (the next suite-apps run then takes the network out of the file and removes it).
- **After a Compass recreate** (On, Update, Yard's start-up reconcile, a new card): right after `compose up` Compass is joined again to the network of every installed app whose file names one, and again whenever the watch loop sees it come up.
- **Removed** by the app's suite-apps job right after the app's file stopped naming it (Compass leaves it first: `docker network disconnect yard-compass-<app> yard-compass`, then the engine removes it). The watch loop's sweep (every ten minutes, Compass on or off) removes any `yard-compass-<app>` network no installed app's file names, e.g. a removed app's.

## Tokens

- **Admin token.** Made by Yard when Compass first answers: `compass token add yard --admin` runs inside the container through the engine's exec (no TTY; the token is read from standard output and never logged), then sealed in the settings record (`compassAdmin`). It is checked before use (`GET /v1/tokens`); when Compass no longer knows it, a new one is made the same way.
- **App tokens.** One per app, through `POST /v1/tokens/<app>`, which replaces the app's previous token. Revoked (`DELETE /v1/tokens/<app>`) when the app's switch goes off, when Compass is switched off, and with Remove.
- **Never** in a log line, a job log, an audit record or any answer of Yard's API.
- **Kept honest.** When Compass comes (back) up, and every ten minutes while it runs, Yard checks that Compass still knows its admin token and each connected app's token, reading only Compass's admin list (`GET /v1/tokens`): calling Compass with an app's token would move the app's `last_used`, and the page would show Yard's check as the app asking. An app the list does not name, or whose entry carries a `fingerprint` (the start of the hex SHA-256 of the token) that is not the start of its own token's, gets a new one (`suite.suite-apps` with `compassRenew`). A Compass that lists no fingerprint is trusted for every app it names.

## Backups

Compass's folder is `<DataRoot>/compass` (`compose.yml`, and `data/` mounted as `/data`: `models/`, `cache/`, the token store `compass.db`). Compass runs as user 10001 in its image, so every start gives `data/` to 10001:10001; Yard makes the folder as root, and Compass stops at once when it cannot write its token store there. It is **outside** the settings backup (which holds Yard's database and the apps' folders) and is in no app's backup: the models and the cache can be downloaded again, and the tokens are **made again after a restore** rather than restored. After a settings restore Compass is started again (it was on), Yard's admin token no longer matches and is made anew inside the container, and every app's token is checked and renewed. The same happens when an app is restored with an old token. This is simpler than backing up the token store and never leaves a token that does not match.

## GPU

When the server's NVIDIA card is `ready` ([graphics.md](graphics.md) says when, and how Yard sets a card up), Compass runs from the `-cuda` image with the card reserved:

```yaml
deploy:
  resources:
    reservations:
      devices:
        - driver: nvidia
          count: 1
          capabilities: [gpu]
```

and `COMPASS_DEVICE: auto`. Otherwise it runs on the processor (`COMPASS_DEVICE: cpu`). Yard looks again at every start: a card that became usable rewrites the compose file and recreates Compass. When Docker refuses the card at a start, Compass starts on the processor in the same job. A card is never required.

## Image and version

`ghcr.io/jessevl/compass:<version>` (or `<version>-cuda`). `compass.Version` is the release this Yard starts; Update moves to a newer one the last check found (`compassTag`), and a newer Yard's own version wins over an older stored one: that Yard starts it by itself, and an offer that is not newer than the release in use is not made. `YARD_COMPASS_IMAGE` (honoured only with `YARD_DEV_IMAGES=1`, and by `YARD_SUITE_REGISTRY`'s rule) replaces the image: either a bare name built on the box (`compass:dev`), which gets `pull_policy: never` and is never pulled (it would come from Docker Hub), or an image in a registry on this machine (`localhost:5000/compass:dev`, `127.0.0.1`, `::1`). A namespace without a registry (`someone/compass`) or any other registry is ignored with a warning at start. Used for the processor and the card alike, never checked for updates and never removed by Yard.

**Download.** Every start first looks whether the image is on this box and fetches it through the engine when it is not; Update always fetches. The size of every layer comes from the registry's manifest, so the total is right from the start; when the registry does not give it, the total grows as layers start. The file is written before, and `compose up` runs after, so the Compass that runs is replaced only once the new image is here.

## Endpoints

All admin only (`auth.RequireAdmin`), audited (target `compass`), and without any token in their answers.

### `GET /api/yard/compass`

```json
{
  "on": true, "installed": true, "state": "loading", "version": "0.2.0", "device": "cpu",
  "gpu": {"present": true, "name": "NVIDIA RTX A2000 12GB", "usable": false},
  "models": {"faces": "YuNet-2023mar+SFace-2021dec", "embed_text": "multilingual-e5-small"},
  "tasks": 0,
  "loading": [{"name": "text", "model": "Qwen3.5-4B", "stage": "download", "progress": 0.42}],
  "download": {"stage": "download", "done": 812000000, "total": 2010000000, "speed": 31000000, "left": 39},
  "apps": [{"id": "lighthouse", "name": "Lighthouse", "on": true, "connected": true, "lastUsed": "2026-12-14T17:20:00Z"},
           {"id": "drift", "name": "Drift", "on": true, "connected": false, "problem": "Its compose file lists its networks in a way Yard cannot change safely, so it cannot reach Compass."}],
  "disk": {"models": 1932735283, "cache": 0},
  "update": "0.2.0",
  "job": {"id": "…", "kind": "compass.on"}
}
```

`state`: `off` (switched off), `starting` (a job runs or Compass does not answer yet), `loading` (capabilities list models under `loading`), `ready`, `stopped` (on, but the container is not running and no job is). `error` (only while on): why the last start failed, in plain words (`compassError`; e.g. "Compass's image could not be downloaded: …"); while it is set Yard does not start Compass by itself, at its own start or otherwise, and the page shows it next to **Start again** (`PUT {"on": true}`, which clears it). `installed` is true when Compass's folder or compose file exists (Remove is offered). `apps` lists the installed suite apps: `on` is the app's switch, `connected` that its files carry the address, the token and the network, `lastUsed` from Compass's token list (Yard's own checks never move it), `problem` why its compose file could not be connected (see above). `download` is there only while Compass's image is on its way (a first start, an update, a card that became usable): `stage` is `download` (`done` and `total` in bytes, `speed` in bytes per second and `left` in seconds once known; `total` is 0 until the size is known) or `unpack` (`done` adds up the layers that are unpacked). A Compass that runs keeps answering meanwhile, so `state` can be `ready` with a `download`. `models`, `tasks` and `loading` come from Compass's `GET /v1/capabilities`; `disk` adds up `data/models` and `data/cache`.

### `PUT /api/yard/compass` `{"on": true|false}`

`202 {"job": {"id"}}`. Audit `compass.on` / `compass.off`.

- **On** (job `compass.on`): saves the switch and clears `error`, writes `compose.yml`, runs `docker compose -p yard-compass -f <DataRoot>/compass/compose.yml up -d --remove-orphans`, joins Compass to the apps' networks (`docker network connect --alias compass yard-compass-<app> yard-compass` for each app whose file names one), waits (up to 3 minutes) for `GET /v1/health`, makes the admin token, then connects the apps. The models download in the background; the page follows `loading`. When any step fails the switch stays on, `error` says why, and nothing retries until Start again (the switch keeps the person's choice).
- **Off** (job `compass.off`): revokes the apps' tokens, saves the switch, disconnects the running apps (each recreated once; each app's network is removed by its job), then `docker compose … down --remove-orphans`. The models, the cache and the token store stay.

### `PUT /api/yard/compass/apps/{id}` `{"on": true|false}`

One app's switch (`200` with the status; `404` for an id that is not a suite app). Off revokes the app's token and takes the address, token and network out of the app; on gives it a new token. Audit `compass.app`. Stored as `compassAppsOff` on the settings record.

### `POST /api/yard/compass/check`

Looks for a newer release now and waits for the registry (up to 45 seconds). `200` with the insight's `update` object as it is after the check, `409` while Compass is off or runs an image built on this box. A registry that does not answer is also `200`: `problem` says so. Yard does the same check by itself once a day, and every hour after one that failed.

### `POST /api/yard/compass/update`

`202` (job `compass.update`), `409` while Compass is off. Writes the file for the release the check found (or the same image again), `docker compose … pull`, `up -d`, joins the apps' networks again, waits for health. The new release is saved (`compassTag`, and the offer cleared) **only once it answers**; when any step fails the file is written back for the release that ran and `up -d` brings it back (nothing changes when the pull failed), so the page keeps showing the running version and the offer. An image built on the box is never pulled. The models stay. Audit `{from, to}`.

### `POST /api/yard/compass/remove` `{"models": true|false}`

`202` (job `compass.remove`). Off as above, then the compose file, Yard's admin token and the token store (`compass.db*`) go, the published image is removed, and with `models: true` the whole folder, models and cache included (the screen asks first; the box starts unticked). With `models: false` only the cache goes. The apps' networks go with the apps' jobs and the sweep, as for Off. Audit `{models}`.

### `GET /api/yard/compass/insight?window=1h|24h|7d|start`

What Compass uses and does now, read from Compass's admin `GET /v1/metrics` (contract in Compass's `docs/api.md`) with Yard's admin token. `window` (default `24h`; anything else is `400`) picks the window of the per-function and per-app lines: Compass keeps 10-minute slots for 8 days, `start` is since Compass last started (and adds `priorities`). A component with `asleep` is not running because nothing uses it, and starts when needed (the voices). While Compass is off or does not answer: `{"available": false, …}` with empty lists, never an error.

```json
{
  "available": true, "time": "2026-12-16T10:40:00Z", "version": "0.2.0", "device": "cpu", "cpus": 16,
  "uptime": 7200, "started": "…", "ready": true, "config": {"ctx": 8192, "threads": 8},
  "cpu": 12.5,
  "components": [{"name": "chat", "role": "Writing", "models": ["text"], "running": true, "ready": true, "restarts": 0,
                  "uptime": 7000, "cpu": 10.1, "threads": 8, "rss": 3000000000, "weights": 2600000000, "working": 400000000, "vram": null}],
  "memory": {"rss": 3500000000, "weights": 2900000000, "working": 600000000, "container": 3600000000, "limit": 0},
  "gpu": {"present": false, "devices": []},
  "window": "24h",
  "totals": {"name": "all", "requests": 120, "…": "…"},
  "functions": [{"name": "text/summary", "requests": 80, "ok": 78, "errors": 2, "cancelled": 0, "rejected": 0, "cached": 20,
                 "cacheHitRate": 0.25, "items": 0, "tokensIn": 40000, "tokensOut": 6000, "tokensPerSecond": 11.2,
                 "computeSeconds": 540, "computeShare": 0.7, "p50": 900, "p95": 2400, "p99": 3100,
                 "firstP50": 300, "firstP95": 800, "waitP95": 40, "inFlight": 0}],
  "apps": [{"name": "lighthouse", "label": "Lighthouse", "requests": 100, "…": "…"}],
  "priorities": [],
  "queues": [{"name": "chat", "slots": 1, "busy": 1, "now": 0, "later": 2}],
  "nowActive": false,
  "models": [{"id": "text", "title": "Qwen3.5-4B", "component": "chat", "state": "download", "size": 2700000000,
              "on_disk": 1350000000, "location": "data", "memory": 0,
              "transfer": {"stage": "download", "bytes": 1350000000, "total": 2700000000, "speed": 25000000, "eta_s": 54}}],
  "disk": {"size": 500000000000, "free": 120000000000, "models": 1390000000, "models_shared": 40000000,
           "cache": 15000000, "audio": 4000000, "usage": 200000, "tokens": 10000},
  "update": {"current": "0.2.0", "latest": "0.3.0", "checkedAt": "…", "notes": "https://github.com/jessevl/compass/releases/tag/v0.3.0", "local": false}
}
```

- **cpu** (whole container and per component) is percent of the whole machine between this read and the previous one (Yard's own sample, or the page's previous read); `null` until there are two.
- **Memory:** `rss` per process, split into `weights` (the models' mapped files, at most their size) and `working` (the rest: context, buffers, Python); `container` is the cgroup's, `limit` 0 when unlimited. A model's `memory` is its component's weights shared among its ready models by size.
- **Times** are milliseconds from fixed-bucket histograms (15 bounds, 10 ms to 5 min), interpolated within a bucket, so a p95 is accurate to its bucket; `null` when nothing was measured. `firstP50`/`firstP95` is the time to the first written words (streams, speech); `waitP95` the queue wait. `computeShare` is the function's (or app's) part of all compute seconds in the window.
- **Apps** are labelled by their suite name; Yard's own token is `Yard`, an unknown one title-cased. Each app's line holds only counts, never text.
- **GPU** (`devices`, raw snake_case from `nvidia-smi`): `util`, `mem_util` %, `vram_used`/`vram_total` bytes, `power`/`power_limit` W, `temp` °C, `sm_clock`/`mem_clock`/`max_sm_clock` MHz, `fan` %, `pstate`; any reading the card does not give is `null`. `present: false` on the processor.
- **Models:** `state` is `waiting`, `download`, `verify`, `load`, `ready`, `failed` (with `error`, `error_at`, `failed_attempts`; Compass retries with backoff) or `off` (not used by this configuration); `location` `data` (downloaded) or `shared` (a read-only model folder); `transfer.speed` bytes/s (smoothed), `eta_s` seconds.
- **Disk** is Compass's data volume (`size`, `free`) and its parts: downloaded and shared models, the answer cache, the speech cache, the usage slots and the token store.
- **Update:** `latest` and `checkedAt` from the last tag check the registry answered (daily, or Check now); `problem` why a later one failed, in plain words, until one works (kept in memory: a Yard restart checks again when due); `notes` the GitHub release page of `latest` (of `current` when up to date); `local` for an image built on the box (never checked).

### `GET /api/yard/compass/history?series=…&range=1h|24h|7d|30d|1y`

Compass's sampled history, read like the host's (`GET /api/yard/metrics/history`, [metrics.md](metrics.md): same `range`, at most 40 series, same answer shape and resolutions), from scope `compass` of `metrics.db`. Default series `cpu,mem`. `503` where Yard keeps no metrics history.

**Sampling.** While Compass is on and answers, the 30-second watch loop also reads `/v1/metrics` and writes one raw point per series (series names use `:` for a function's `/`, e.g. `req.text:summary`); the usual rollups keep 5-minute points for 30 days and hourly ones for a year. Counters become rates between two reads; a read after a gap over 90 s or after Compass restarted (a counter went down) only sets the baseline. Interval percentiles come from the histograms' bucket differences.

| Series | Unit | What |
|---|---|---|
| `cpu`, `cpu.<component>` | % of the machine | Compass in all, and gateway, chat, embed, worker |
| `mem`, `mem.<component>`, `mem_weights`, `mem_working`, `mem_container` | bytes | Memory in all, per process, weights vs working, the cgroup's |
| `gpu_util`, `gpu_vram`, `gpu_vram_total`, `gpu_power`, `gpu_power_limit`, `gpu_temp`, `gpu_clock`, `vram.<component>` | %, bytes, W, °C, MHz | The first card (only with one) |
| `req`, `req.<function>`, `err`, `rejected`, `cached` | per minute | Requests, by function, failed, refused, from the cache |
| `lat_p50`, `lat_p95`, `lat_p50.<function>`, `lat_p95.<function>`, `first_p50`, `first_p95`, `wait_p95` | ms | Latency over the interval |
| `tok_out` | tokens/s | Writing speed |
| `compute` | s per minute | Compute time spent |
| `queue_now`, `queue_later`, `busy` | count | Waiting work and busy slots |

## Job kinds

| Kind | What | Resource |
|---|---|---|
| `compass.on`, `compass.off` | Switch Compass on or off (also `compass.on` by `system` at start when Compass is on but not running as Yard would write it, unless its last start failed) | `compass` |
| `compass.update`, `compass.remove` | Update and Remove | `compass` |

## Testing

`go test ./internal/compass/ ./internal/suite/ ./internal/compose/ ./internal/hostexec/ ./internal/config/` covers the compose file, the lifecycle on the example box's Compass behind the fake runner (exact argv: up, network connect and disconnect, pull and the update's way back), a failed start and Start again, the move to a card that became usable, a card Docker refuses, the token check that reads only the list, the network sweep, the endpoints, the apps' variables and network (a refused file, a stopped app, the network made before a start), the allowlist's pinned network argv and the image rule. `YARD_COMPASS_REAL=compass:dev go test -run TestRealDocker ./internal/compass/` runs the lifecycle against the machine's Docker, including a real `docker network connect` to an app network (it creates and removes `yard-compass` and `yard-compass-lighthouse`; never where a Yard runs Compass).

`TestPoints`, `TestSamplerAndEndpoints` and `TestFakeCardAndBackfill` cover the series from two reads (rates, interval percentiles, a restart, a gap), the insight and history endpoints (admin only, windows, no token in the answer) and the example box. On the example box (`YARD_HOST=fake`) Compass is a fake on the processor with a year of backfilled history; `YARD_FAKE_GRAPHICS=ready` makes the example box's RTX A2000 usable ([graphics.md](graphics.md#on-the-example-box)), so the fake runs on the card and reports its readings, and `YARD_FAKE_COMPASS_URL=http://127.0.0.1:<port>` with `YARD_FAKE_COMPASS_TOKEN=<admin token>` makes the example box read a real Compass on this machine instead (loopback `http` only; the history is then sampled, not backfilled).
