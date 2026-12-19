# Host care

System settings, hardware, services, the journal, power, and the network as Yard sees it. Code:
`backend/internal/hostsys` and `backend/internal/power`; the host shell is in [terminal.md](terminal.md). Every endpoint
is admin only (`401` without a token, `403` for anyone but an admin). Everything that changes the host goes through
`sysbus` (typed D-Bus calls) and is audited; nothing here runs a shell command except `journalctl`, which only reads.

Errors are PocketBase's `{"status", "message", "data"}`.

## System settings

The host name, display name and time zone are the wizard's ([firstrun.md](firstrun.md)); this endpoint adds network time
and the language and is the one screen's source. `GET /api/yard/host/identity` still works and is the same code.

### GET /api/yard/host/system

```json
{
  "hostname": "orchard",
  "prettyName": "Orchard",
  "timezone": "Europe/Amsterdam",
  "timezones": ["Europe/Amsterdam", "UTC"],
  "ntp": { "available": true, "enabled": true, "synchronized": true },
  "locale": "en_US.UTF-8",
  "locales": ["C.UTF-8", "en_US.UTF-8", "nl_NL.UTF-8"]
}
```

`ntp.available` is false when no time service is installed. `locales` are the ones the host has generated: the
uncommented lines of `/etc/locale.gen` plus the directories in `/usr/lib/locale`, always including the current one.

### PUT /api/yard/host/system

Any of `hostname`, `prettyName`, `timezone`, `ntp` (boolean), `locale`; fields left out stay as they are. Answers the
same view as GET after the change. A new host name also makes avahi and Yard's `.local` name and proxy follow; if that
part fails the change stands and the view carries `"warning"`.

| Status | When |
|---|---|
| `400` | A name or time zone the host would refuse, or a `locale` the host has not generated. Nothing is changed. |
| `409` | `ntp: true` and no time service is installed. |

Audit actions (all through sysbus): `host.hostname`, `host.prettyname`, `host.timezone`, `host.ntp` (target `on` or
`off`), `host.locale`. Setting the language replaces all `LC_*` overrides with `LANG`.

## Hardware

### GET /api/yard/host/hardware

Read only, from `/proc`, `/sys`, `/dev` and the disks inventory.

```json
{
  "cpu": { "model": "Intel N100", "cores": 4, "threads": 4 },
  "memory": { "total": 16643198976, "swapTotal": 2147479552 },
  "disks": [{ "name": "nvme0n1", "path": "/dev/nvme0n1", "model": "WD Blue SN570", "serial": "…", "size": 549755813888, "kind": "NVMe" }],
  "gpus": [{ "slot": "0000:00:02.0", "vendor": "Intel", "vendorId": "0x8086", "deviceId": "0x46d1", "class": "VGA",
             "driver": "i915", "nodes": ["/dev/dri/renderD128", "/dev/dri/card0"] }],
  "sensors": { "temps": [{ "chip": "coretemp", "label": "Package id 0", "value": 48 }], "fans": [] }
}
```

`gpus` are PCI devices of display class (`0x03xxxx`). `nodes` are the `/dev/dri` entries to give an app with
`devices:` in its compose file (render node first); a GPU without nodes (no driver bound) has an empty list.
Whether apps can use an NVIDIA card is in [graphics.md](graphics.md).

## Services

### GET /api/yard/host/services

The services Yard relies on that exist on this host: `docker.service`, `smbd.service`, `nmbd.service`, `wsdd2.service`,
`tailscaled.service`, `ssh.service`, `avahi-daemon.service`. A unit that is not installed is left out.

```json
[{ "unit": "docker.service", "name": "Docker", "purpose": "Runs your apps", "description": "Docker Application Container Engine",
   "state": "active", "sub": "running", "enabled": true,
   "restartWarning": "Restarting Docker restarts every app, and Yard reconnects to it afterwards." }]
```

`state` is systemd's active state (`active`, `inactive`, `failed`, `activating`). `restartWarning` is present when the
restart must be confirmed.

### POST /api/yard/host/services/{unit}/restart

Restarts one of the units above through systemd (`RestartUnit`, audited as `unit.restart`) and answers its status.
Body `{"confirm": true}`; required only when the service has a `restartWarning` (Docker). There is no start or stop:
stopping ssh or docker from a browser can lock the person out.

| Status | When |
|---|---|
| `404` | Not one of the listed units, or not installed. |
| `409` | Docker without `confirm: true`; the message is the warning. |
| `502` | systemd refused. |

## Logs

### GET /api/yard/host/logs

The journal, newest first, by `journalctl -o json` (argv: `-o json -n N --no-pager -r`, plus the options below). The
journalctl entry on the allowlist accepts read options only: no `--vacuum-*`, `--rotate`, `--flush`, `-f` or matches. `--since` and `--until` take only `YYYY-MM-DD HH:MM:SS` (optionally ` UTC`), RFC 3339, or `N hours ago` / `N days ago`; no free text.

| Query | Meaning |
|---|---|
| `unit` | A unit name such as `docker.service` (`-u`). |
| `q` | Search text (`-g`), up to 150 characters, matched literally; `regex=true` passes it as a pattern. |
| `since`, `until` | RFC 3339 or unix seconds (`--since`, `--until`). |
| `range` | How far back a search (`q`) looks when no `since` is given: `24h` (the default), `7d`, `30d` or `all` (`--since "24 hours ago"`, `"7 days ago"`, `"30 days ago"`, or none). A search scans every entry it covers, so the default keeps it fast on a big journal. Ignored without `q`. Anything else is `400`. |
| `boot` | `true` for this boot only (`-b`). |
| `limit` | 1 to 1000, default 200. |
| `cursor` | The `next` of the previous page: continues with older entries. journalctl refuses `--since` together with `--after-cursor`, so Yard turns the cursor's own time (the `t=` part) into `--until`, keeps `--since` (the 24 hour window, or the one asked for) and drops the entries up to the cursor from the answer. A cursor without a time falls back to `--after-cursor` alone, without a lower bound. |

```json
{ "entries": [{ "cursor": "s=…;i=4a2c1;…", "time": "2026-10-30T09:12:01.114532Z", "unit": "docker.service",
                "identifier": "dockerd", "pid": 912, "priority": 6, "level": "info", "message": "…", "boot": "6f1d…" }],
  "next": "s=…;i=4a2c1;…" }
```

`level` is `error` (syslog 0 to 3), `warning`, `notice`, `info` or `debug`. `next` is empty when the page was the last
one (fewer entries than `limit`). `unit` is empty for the kernel and other non-unit sources. A search without matches is
an empty list. `400` for a bad query, `502` when the journal could not be read.

### GET /api/yard/host/logs/stream

The same filters (`unit`, `q`, `regex`, `boot`; not the time range or cursor) as server-sent events, starting from now.
Yard polls `--after-cursor` every 2 seconds; there is no `journalctl -f`. The stream is bounded to 15 minutes: it sends
`event: end` and closes, and the client opens it again.

| Event | Data |
|---|---|
| `log` | One entry, as above. |
| `error` | A message string; the stream closes. |
| `end` | `{}`, when the time is up. |

Comment lines (`: ping`) keep proxies from closing a quiet stream.

## Power

### GET /api/yard/host/power

```json
{ "schedule": { "enabled": true, "time": "04:00", "days": [], "lastRun": "2026-10-29" },
  "busy": [],
  "pending": null }
```

`busy` lists what a restart now would cut off (every queued or running job except power's own, as `kind resource`).
`pending` is set while apps that a restart stopped still have to be started again (`at`, `reason`, `action`,
`containers`).

### POST /api/yard/host/power/restart and /shutdown

Body `{"confirm": "orchard"}`: the person types the server's name (the host name or the display name, any case).
Answers `202` with a job (`{"jobId", "kind": "host.restart" | "host.shutdown", "resource": "host:power"}`; follow it on
[jobs](jobs.md)). The job stops the running containers per app in reverse dependency order (Yard's own containers
stay), saves which they were, then asks the host to reboot or power off through logind. When the host comes back, Yard
starts those containers again in dependency order and writes a `host.apps_started` activity entry. If the host refuses
the reboot the apps are started again at once.

| Status | When |
|---|---|
| `400` | The typed name does not match. Nothing is stopped. |
| `409` | A backup, update or other job is running (the message names it), or a restart or shut down is already on its way: the apps it stopped are saved until the boot, and a second one would overwrite that list. |

After a shut down, the saved list stays until the next boot, however long that is. After a restart it is ignored when
it is older than 24 hours (someone may have stopped the apps on purpose).

The list is saved with a boot marker: the kernel boot id and PID 1's start time, both read from the host's `/proc` (a WSL distro restart keeps the boot id, so either changing means a new boot). At Yard's start `Resume` starts the apps of an earlier boot (the marker differs; an unreadable marker counts as unknown: the list is then used as after a new boot). If Docker never answers within the wait, the list is cleared without starting anything and the activity entry `host.apps_not_started` (watch level) says so, so Power is never left blocked by a list nobody can act on. A restart or shut down requested while a list is still saved stays refused with `409`.

### PUT /api/yard/host/power/schedule

`{"enabled": true, "time": "04:00", "days": [1, 3, 5]}`. `time` is `HH:MM` in the host's time zone; `days` are weekdays
0 (Sunday) to 6, empty meaning every day. Answers the state as GET. `400` for a bad time or day.

Every minute the scheduler checks: when the time has passed today and the day matches, it restarts cleanly unless any
job is running. A busy host is retried every minute for two hours; after that the day is skipped with a `host.restart_skipped`
activity entry. One calendar day never restarts twice (`lastRun`).

Audit: `host.restart_schedule` (a change), `host.power` (a restart or shut down: reason and number of containers
stopped), then sysbus's `host.reboot` or `host.poweroff`. Activity kinds: `host.restart_scheduled`, `host.restart_skipped`,
`host.restart_failed`, `host.apps_started`.

### For other packages: `power.Restarter`

```go
type Restarter interface {
    RestartCleanly(ctx context.Context, actor, reason string) error
}
```

`power.Service` implements it. Host updates' `POST /api/yard/host/updates/restart` and its automatic restart call it (through `hostupdates.Restarter`, wired in `internal/server`), so there is one clean-restart path and one resume after the boot. It stops apps as
above and asks the host to reboot, returning once the reboot was accepted. It does **not** check for running jobs (the
caller is usually one) and does not ask for a typed confirmation; the caller must have its own authority (an admin
pressed "install and restart", or a setting the admin made). `Service.Busy()` lists what else is running. `ShutDownCleanly`
is the same for power off.

### After the boot: health and the alert

`Resume` starts the saved containers in order and waits for each one before the next: a container without a health check
must be running, one with a check must be healthy, for at most 5 minutes each. Containers that did not start or did not
become healthy are stored (`settings.power.notBack`), the activity entry `host.apps_started` is `watch` level and names
how many, and the alert **`host-restart:apps`** (level failed, immediate, link `/apps`, title "Apps did not come back after the
restart", detail the container names) opens through the `host_updates` alert rule (power implements `alerts.UpdatesSource`
next to host updates). It resolves by itself once those containers are running and healthy again (or no longer exist), and
a new restart clears the finding. This holds for restarts from the Power screen, the schedule and host updates alike.

## Network

Read only. There is no endpoint that changes an address, and no network tool is on the allowlist.

### GET /api/yard/host/network

```json
{
  "readOnly": true,
  "interfaces": [{
    "name": "eno1", "kind": "ethernet", "state": "up", "mac": "52:54:00:12:34:56", "mtu": 1500, "speedMbps": 1000,
    "addresses": ["192.168.1.20/24"], "default": true,
    "config": { "source": "netplan", "method": "static", "file": "/etc/netplan/01-static.yaml",
                "addresses": ["192.168.1.20/24"], "gateway": "192.168.1.1", "dns": ["192.168.1.1"] }
  }],
  "dns": ["192.168.1.1", "1.1.1.1"],
  "dnsSource": "systemd-resolved",
  "defaultRoutes": [{ "family": "ipv4", "gateway": "192.168.1.1", "interface": "eno1" }]
}
```

`kind` is `ethernet`, `wifi`, `bridge`, `tailscale` or `loopback`; per-container `veth*` interfaces are left out.
`config` is how the host configures the interface (`null` for Docker's bridges and interfaces nothing names):
`source` is `netplan`, `networkmanager`, `networkd` or `ifupdown` (an interface in several takes netplan first, then
NetworkManager, networkd, ifupdown), `method` is `dhcp`, `static`, `mixed` or `unknown`. Interfaces matched by
properties instead of a name are not tied to one. Wi-Fi passwords in NetworkManager files are never read. `dns` is the
upstream servers (with systemd-resolved, its own file, not the `127.0.0.53` stub). `defaultRoutes` are ordered by metric.

### GET /api/yard/host/ports

Listening TCP sockets and bound UDP sockets, sorted by port.

```json
[{ "protocol": "tcp", "address": "0.0.0.0", "port": 445, "public": true, "pid": 900, "process": "smbd" },
 { "protocol": "tcp", "address": "127.0.0.1", "port": 5432, "public": false, "pid": 640, "process": "postgres",
   "container": "immich-db-1", "app": "immich" }]
```

`protocol` is `tcp`, `tcp6`, `udp` or `udp6` (a service listening on both families shows twice; `nmbd` shows once per interface). `public` is false for loopback-only sockets. `container` and `app` (the compose project) are set when the owning
process runs in a Docker container (from its cgroup) or the port is one a running container publishes and the owner is
`docker-proxy`. A socket whose owner cannot be found is listed without `pid` and `process`.
