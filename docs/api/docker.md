# Docker Engine API (what Yard calls)

Yard talks to the host's Docker Engine itself, over `/var/run/docker.sock`, with `net/http` and a unix-socket dialer
(`backend/internal/docker`, `Client`). There is no Docker SDK: Yard needs a dozen read endpoints, and compose work goes
through the `docker compose` CLI. Everything above the package uses the `docker.Engine` interface, which the
example box in `internal/fakehost` also implements for `YARD_HOST=fake`.

This page lists engine endpoints Yard *calls*. It is not a Yard endpoint; Yard's own `/api/yard/...` routes for apps
and the Docker pages are documented in their own files when they exist.

## Version

Every request goes to `/v1.44/...` except `GET /version`.

- **API 1.44 (Docker 25.0)** is the oldest version with everything Yard reads, and the oldest that current engines
  still accept: Docker 29 raised its minimum to 1.44. Docker 28 serves 1.24 through 1.51.
- What 1.44 provides that Yard relies on: `Content-Type` on log answers telling multiplexed from raw streams (1.42),
  `DNSNames` on endpoints (1.44), and the health, OOM and restart fields in inspect (much older).
- Health in the container *list* only arrived in 1.52, so Yard reads it from the status text
  (`Up 6 days (healthy)`) and from inspect.
- `GET /version` is sent unversioned so an engine older than Docker 25 still answers; `docker.CheckVersion` then
  refuses it with "Yard needs API 1.44 (Docker 25 or newer)". The alerts engine runs the check on every evaluation and opens the `docker:version` alert (see [host-updates.md](host-updates.md#alerts)); Yard keeps running.

## Endpoints

| Engine method | Endpoint | Query Yard sends | Timeout |
|---|---|---|---|
| `Version` | `GET /version` | none | 30 s |
| `Info` | `GET /v1.44/info` | none | 30 s |
| `Containers` | `GET /v1.44/containers/json` | `all=1` | 30 s |
| `Inspect` | `GET /v1.44/containers/{id}/json` | none | 30 s |
| `Stats` | `GET /v1.44/containers/{id}/stats` | `stream=0` (the engine waits for a second sample, so `precpu_stats` is filled) | 30 s |
| `StatsNow` | `GET /v1.44/containers/{id}/stats` | `stream=0&one-shot=1` (answers at once without `precpu_stats`; Yard measures CPU against its own previous reading) | 30 s |
| `StreamStats` | `GET /v1.44/containers/{id}/stats` | `stream=1`, one JSON object about every second | until cancelled |
| `Events` | `GET /v1.44/events` | `filters={"type":[…],"event":[…],"container":[…],"label":[…]}`, `since=<sec>.<nsec>` | until cancelled |
| `Logs` | `GET /v1.44/containers/{id}/logs` | `stdout=1&stderr=1`, optional `tail`, `since=<sec>.<nsec>`, `timestamps=1`, `follow=1` | until the log ends or is cancelled |
| `Images` | `GET /v1.44/images/json` | none | 30 s |
| `Volumes` | `GET /v1.44/volumes` | none | 30 s |
| `Networks` | `GET /v1.44/networks` | none | 30 s |
| `DiskUsage` | `GET /v1.44/system/df` | none | 2 min (it walks every layer and volume) |

Writing calls (`docker.Controller` in `control.go`, and `docker.Cleaner` in `clean.go`, both part of `Engine`). Yard never uses the engine's own prune for containers, images, volumes or networks (it would take what belongs to Yard's apps); it removes chosen items one at a time. `RemoveContainer` is called without `force` and without `v` from the Docker pages. Start, stop and restart treat the engine's
`304 Not Modified` ("already in that state") as success.

| Method | Engine call | Query / body | Timeout |
|---|---|---|---|
| `StartContainer` | `POST /v1.44/containers/{id}/start` | none | 30 s |
| `StopContainer` | `POST /v1.44/containers/{id}/stop` | `t=<seconds>` when a grace period is given | 30 s + grace |
| `RestartContainer` | `POST /v1.44/containers/{id}/restart` | `t=<seconds>` | 30 s + grace |
| `RemoveContainer` | `DELETE /v1.44/containers/{id}` | `force=1` and `v=1` only when asked (the Docker pages ask for neither) | 30 s |
| `CreateContainer` | `POST /v1.44/containers/create` | `name=…`; JSON `Image`, `Cmd`, `Env`, `Labels`, `HostConfig{Binds, NetworkMode, RestartPolicy, AutoRemove, Memory}` | 30 s |
| `ExecCreate` | `POST /v1.44/containers/{id}/exec` | JSON `Cmd`, `Env`, `User`, `WorkingDir`; `Tty`, `AttachStdin/Stdout/Stderr` always true | 30 s |
| `ExecAttach` | `POST /v1.44/exec/{id}/start` with `Connection: Upgrade`, `Upgrade: tcp` | JSON `{"Detach": false, "Tty": true}` | the stream lives until closed or the context ends |
| `ExecResize` | `POST /v1.44/exec/{id}/resize` | `h=<rows>&w=<cols>` | 30 s |
| `ExecInspect` | `GET /v1.44/exec/{id}/json` | none | 30 s |
| `InspectImage` / `ImageHistory` | `GET /v1.44/images/{ref}/json`, `GET /v1.44/images/{ref}/history` | none | 30 s |
| `RemoveImage` | `DELETE /v1.44/images/{ref}` | `noprune=1`; never `force` | 30 s |
| `InspectNetwork` | `GET /v1.44/networks/{id}` | none | 30 s |
| `RemoveNetwork` | `DELETE /v1.44/networks/{id}` | none | 30 s |
| `RemoveVolume` | `DELETE /v1.44/volumes/{name}` | `force=0` | 30 s |
| `PruneBuildCache` | `POST /v1.44/build/prune` | `all=1` | 10 min |

`ExecAttach` returns the raw connection (`101 Switching Protocols`): with a TTY there is no stdout/stderr framing, so
bytes read are terminal output and bytes written are keystrokes. Cancelling the context passed to it closes the
connection, so it must live as long as the session.

## Behaviour

- **Errors.** A non-2xx answer becomes `*docker.APIError{Status, Message}`, with the message taken from the engine's
  `{"message": "…"}` body (or the plain text body). `errors.Is(err, docker.ErrNotFound)` matches a 404.
- **Cancellation.** Every call takes a context. Streaming calls close the connection when it is cancelled and return
  an error that matches `ctx.Err()`.
- **Logs.** `application/vnd.docker.multiplexed-stream` (no TTY) is split into 8-byte-header frames by stream;
  `application/vnd.docker.raw-stream` (TTY) is read as one stdout stream. Without either header Yard inspects the
  container and checks `Config.Tty`. Lines are reassembled per stream; a line over 64 KiB is cut into pieces.
- **Secrets.** `Config.Env` decodes into `docker.Env`, which masks while decoding: a variable whose name contains
  KEY, SECRET, TOKEN or PASS (any case) loses its value, and a URL value with a password has the password replaced by
  `xxxxx`. Both are flagged `masked`. No Yard type ever holds the secret, so it cannot leak into logs or answers.

## Derived numbers

The helpers in `stats.go` match `docker stats`:

- **CPU %** = Δcontainer CPU ÷ Δsystem CPU × online CPUs × 100 (100 = one core). `online_cpus` falls back to the
  number of `percpu_usage` entries when the engine sends 0. `SharePercent` divides by the CPU count, giving the share
  of the whole machine that the Overview and Apps screens show.
- **Memory** = usage − `total_inactive_file` (cgroup v1), or − `cache` on old v1 kernels, or − `inactive_file`
  (cgroup v2).
- **Block I/O** sums only Read and Write rows (v1 also has Sync, Async and Total for the same bytes); **network I/O**
  sums every interface.

## Compose grouping

`docker.Group` sorts containers by their `com.docker.compose.project` label. A project is **managed** (one of Yard's
apps) when `com.docker.compose.project.working_dir` is exactly `/srv/yard/apps/<slug>` (`Project.Managed`). `internal/apps` and
`internal/updates` widen this with the `apps` collection: a project with a record (matched by `project`) is managed from any
directory, which is how a project adopted by link stays managed. Any other compose project, and any container without
compose labels (standalone), is unmanaged and offered for adoption.
