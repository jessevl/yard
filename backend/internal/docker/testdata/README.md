# docker testdata

Engine API answers in the shape Docker Engine 28.4 sends them for requests pinned to API 1.44, plus the golden
files the tests compare against. All of them are **hand-written** from the Engine API reference and real `docker`
output, modelled on the example box (orchard). IDs and digests are made up. Secret environment variables carry
the marker `do-not-leak` so a test can prove they never survive decoding.

| File | Endpoint | What it covers |
|---|---|---|
| `version.json` | `GET /version` | Docker 28.4.0, API 1.51, minimum 1.24 |
| `info.json` | `GET /info` | orchard: Ubuntu 24.04.3 LTS, 4 CPUs, cgroup v2 |
| `containers.json` | `GET /containers/json?all=1` | a healthy managed app container, a restarting one, an unmanaged compose project (portainer) and a standalone container (watchtower) |
| `inspect-immich-server.json` | `GET /containers/{id}/json` | health log, device passthrough, port bindings, secret Env to be masked |
| `inspect-paperless-webserver.json` | `GET /containers/{id}/json` | restarting, OOMKilled, exit 137, restart count, memory/CPU/PID limits |
| `stats-cgroup2.json` | `GET /containers/{id}/stats?stream=0` | cgroup v2: `online_cpus`, `inactive_file`, lowercase blkio ops |
| `stats-cgroup1.json` | same | cgroup v1: `online_cpus` 0 with `percpu_usage`, `total_inactive_file`/`cache`, Read/Write/Sync/Total rows |
| `stats-stopped.json` | same | a stopped container: zero time and empty counters |
| `events.jsonl` | `GET /events` | die (exit 137), oom, start, health_status, a network event; one JSON object per line as streamed |
| `images.json` | `GET /images/json` | tagged and dangling images |
| `volumes.json` | `GET /volumes` | compose, plain and anonymous volumes |
| `networks.json` | `GET /networks` | bridge, host and a compose network |
| `system-df.json` | `GET /system/df` | sizes, shared sizes, volume usage and build cache |
| `error-404.json` | any | the engine's `{"message": …}` error body |
| `*.golden.json` | | expected output of `Summarize` and `Group`; regenerate with `go test ./internal/docker -update` and review the diff |

To replace one by a capture, run `curl --unix-socket /var/run/docker.sock http://docker/v1.44/...` in the test VM and
keep the file name.
