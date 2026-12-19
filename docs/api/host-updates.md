# Host updates

Pending apt updates, installing them now or on a schedule, the restart they need, automatic security
updates and the Docker engine update. Code: `backend/internal/hostupdates`. Upgrades to a
new release of the operating system are not supported.

Every endpoint needs a signed-in admin (`Authorization: <token>`): `401` without one, `403` for anyone else. Errors are
`{"status": n, "message": "…"}`: `400` for what was sent, `409` when another host update job already runs or Docker is
not installed from apt. Work that takes time is a [job](jobs.md) on the lane `host:updates` (so apt never runs twice at
once): the answer is `202 {"jobId", "kind", "resource"}` and the log streams from `GET /api/yard/jobs/{id}/log`. Every
change is audited (`host.updates.*`, `host.docker.*`), as is every host command (`host.run`) and file write.

## How it works

- **Check** (`host.updates.check`). Holds any Docker package that is installed but not yet held (`apt-mark hold`), runs
  `apt-get update` and a simulated `apt-get -s dist-upgrade`, and stores the result. A package is **security** when one of its
  origins is a `-security` pocket (`Ubuntu:24.04/noble-security`, `UbuntuESM:…/noble-infra-security`) or
  `Debian-Security:12/stable-security`. A failed check keeps the previous list and stores why (`checkError`). Once a day
  automatically (first look 30 s after start, then when the list is 24 hours old), and on demand.
- **Restart needed** when `/run/reboot-required` exists on the host (the reasons come from `/run/reboot-required.pkgs`)
  or an installed `linux-image-<release>` of the running kernel's flavour is newer than the running kernel.
- **Install** (`host.updates.install`). Holds Docker as above, `apt-get update`, then
  `apt-get -y -o Dpkg::Options::=--force-confold dist-upgrade` with `DEBIAN_FRONTEND=noninteractive` in the environment, its
  output streamed line by line into the job log, then a refresh of the list. Held packages (Docker) are not touched by
  `dist-upgrade`. A person's install starts at once. A **scheduled** install first waits while any backup job is queued or
  running (it logs "Waiting for the running backup…").
- **Schedule.** `schedule.mode` is `off` (default) or `nightly` at `schedule.time` (`HH:MM` in the server's time zone,
  default `03:30`, after the default 02:00 backup). A nightly install runs once per day, up to 6 hours late if Yard was
  off; later than that it waits for the next night. A one-off install (`schedule.at`) runs once when its time has passed.
- **Restart** (`host.restart`). Never automatic unless `autoRestart` is on; then Yard restarts only when an update needs
  it, inside the 3 hours after the install time, and not while a backup runs. Procedure: optional warning (below), then
  `power.Restarter.RestartCleanly` ([host.md](host.md)): it saves the running containers, stops them per compose project in
  the reverse of their dependency order, and reboots through logind with a confirmation token. The endpoint checks the typed
  word `restart` (or the `autoRestart` setting is the person's say-so); power issues the token. Docker leaves a container that was stopped by hand
  stopped after a boot, so **after the boot power's `Resume` starts the saved containers again**, in dependency order. This is the
  only restart and resume path: host updates keeps no plan of its own. If logind refuses the reboot, the apps are started
  again and the job fails. Power waits for each container it starts (running; and healthy when it has a health check, up to 5 minutes each); the ones that do not come back raise the alert `host-restart:apps` below.
- **Warning.** With `warnShares` the restart waits 10 minutes after an entry in the activity feed ("The server
  restarts in 10 minutes", visible to admins). Nothing reaches the people connected to the shares: Samba has no message to
  clients (`smbcontrol` cannot send one) and Windows and macOS ignore the old popups. Cancelling the job during the wait
  cancels the restart.
- **Automatic security updates**. On by default. Yard installs `unattended-upgrades` when it is missing and writes its
  own `/etc/apt/apt.conf.d/52yard`: periodic update and upgrade on, `Unattended-Upgrade::Automatic-Reboot "false"`, the
  distribution's allowed origins cleared (`#clear`; on Debian that list is `Origins-Pattern`, on Ubuntu `Allowed-Origins`) and only the security pocket allowed, the Docker packages blacklisted.
  Off writes `APT::Periodic::Unattended-Upgrade "0";` instead, which wins over `20auto-upgrades`. Yard never reads or writes
  the person's `50unattended-upgrades`. The file is checked at start and every minute; a mismatch starts the job `host.updates.unattended`.
- **Docker update** (`host.docker.update`). The Docker packages (`docker-ce`, `docker-ce-cli`, `containerd.io`,
  `docker-buildx-plugin`, `docker-compose-plugin`; those installed) are held, so nothing else upgrades them. The steps, each
  recorded in `docker_updates.step` when finished, are `planned` (apps that run are saved, in start order), `apps-stopped`,
  `unheld`, `upgraded` (`apt-get update`, then two runs of the host transient unit `yard-docker-upgrade`, below: `apt-get -y -o Dpkg::Options::=--force-confold -f install` to finish a dpkg run that
  was cut off, then `apt-get -y -o Dpkg::Options::=--force-confold install --only-upgrade <packages>`), `held`, `engine-up`
  (waits up to 5 minutes for the engine), `apps-started`, `verified` (each app up to 3 minutes to become healthy); when the run ends, the list of pending updates is checked again, so the update is no longer offered.
  The engine restarting stops Yard's own container, so **at start Yard continues a run that is `running` from the step after
  the last finished one**; every step is safe to run twice. The run is started at most three times; the fourth start ends it
  `failed` ("Yard restarted 3 times during the update and stopped trying") with the packages held and the apps started.
  The job ignores cancel. A failed step holds the packages again, starts the apps and ends `failed`. An app that is not
  healthy at the end makes the run `failed` with `results[].ok` false for it; nothing retries it.

  **The package step survives the engine stopping Yard.** Both apt commands of `upgraded` run as
  `systemd-run --unit=yard-docker-upgrade --collect --wait --pipe --quiet --setenv=DEBIAN_FRONTEND=noninteractive -- /usr/bin/apt-get -y -o Dpkg::Options::=--force-confold (-f install | install --only-upgrade <packages>)`,
  a transient unit of the host's systemd; the allowlist accepts no other `systemd-run` argv. If Yard's container stops while
  `--wait --pipe` follows it, the unit keeps running. On resume the step first reads `yard-docker-upgrade.service` over the system
  bus and, while it is active, waits (up to 30 minutes) instead of starting apt again; then it repeats both commands, which do
  nothing on a system that is already upgraded. A unit still running after 30 minutes fails the run.

## Alerts

The built-in rule `host_updates` (alert rules, default for-duration 24 hours) opens, with links to `/host`:

| Key | Level | When |
|---|---|---|
| `host-updates:security` | watch | security updates still waiting after the duration |
| `host-updates:restart` | watch | a restart is needed for longer than the duration |
| `docker-update:apps` | failed | apps did not come back healthy after the Docker update (clears when they are healthy) |
| `docker-update:failed` | watch | the last Docker update failed (clears with the next successful run) |
| `docker:version` | failed | the Docker engine speaks an API older than 1.44 (Docker 25), so Yard refuses it (`docker.CheckVersion`; checked with every evaluation, clears once the engine is updated) |

The failed levels open at once, ignoring the duration.

## Endpoints

### `GET /api/yard/host/updates`

Reads the stored state; it runs nothing.

```json
{
  "checkedAt": "2026-11-02 03:30:12.000Z",
  "checkError": "",
  "packages": [
    { "name": "libc6", "old": "2.39-0ubuntu8.2", "new": "2.39-0ubuntu8.3", "security": true,
      "origins": ["Ubuntu:24.04/noble-updates", "Ubuntu:24.04/noble-security"], "arch": "amd64" }
  ],
  "removals": ["linux-image-6.1.0-23-amd64"],
  "counts": { "total": 9, "security": 7, "regular": 2 },
  "restart": { "required": true, "reasons": ["libc6"], "kernel": { "running": "6.1.0-25-amd64", "newest": "6.1.0-27-amd64" } },
  "settings": { "autoRestart": false, "unattended": true, "schedule": { "mode": "off", "time": "03:30", "at": null } },
  "unattended": { "enabled": true, "installed": true, "confCurrent": true },
  "docker": { "installed": true, "version": "5:27.3.1-1~debian.12~bookworm", "pending": [], "available": false, "last": null },
  "busy": false
}
```

`checkedAt` is `null` before the first check. `packages` is security first, then by name; `old` is empty for a package that is new
(a newer kernel installs beside the old one). `removals` are packages `dist-upgrade` would remove; show them. `busy` is true while a
host update job runs (use the jobs topic for details).

### `POST /api/yard/host/updates/check`

Starts a check job. `202` job; `409` busy.

### `POST /api/yard/host/updates/install`

Installs the pending updates now. `202` job; `409` busy.

### `POST /api/yard/host/updates/schedule`

`{"at": "2026-11-03T03:30:00+01:00"}` schedules one install; `{"at": null}` clears it. `400` for a time in the past or not RFC 3339.
Answers with the settings.

### `GET /api/yard/host/updates/settings` and `PUT …/settings`

The settings object (`autoRestart`, `unattended`, `schedule`). `PUT` takes any of `autoRestart`, `unattended`,
`schedule.mode` (`off` or `nightly`) and `schedule.time` (`HH:MM`); missing fields keep their value; `400` for an invalid one. Answers
`{"settings": {…}, "jobId": "…"}`; `jobId` is there when turning `unattended` on or off started the job that installs the
package and writes `52yard`.

### `POST /api/yard/host/updates/restart`

`{"confirm": "restart", "warnShares": false}`. `confirm` must be the word `restart` (any case); the UI makes the person type it.
`202` job `host.restart`; `400` without the word; `409` busy. The job ends when the reboot is requested; Yard goes down
with the server and starts the saved apps after the boot.

### `GET /api/yard/host/updates/docker`

```json
{
  "installed": true,
  "version": "5:27.3.1-1~debian.12~bookworm",
  "pending": [{ "name": "docker-ce", "old": "5:27.3.1-…", "new": "5:27.4.0-…", "security": false, "origins": ["Docker:bookworm/stable"], "arch": "amd64" }],
  "available": true,
  "last": {
    "id": "…", "status": "succeeded", "step": "verified", "fromVersion": "5:27.3.1-…", "toVersion": "5:27.4.0-…", "error": "",
    "apps": ["immich", "paperless"], "results": [{ "slug": "immich", "ok": true }, { "slug": "paperless", "ok": true }],
    "attempts": 1, "startedAt": "…", "finishedAt": "…"
  }
}
```

`pending` is filled by the last check. `last.status` is `running`, `succeeded` or `failed`; while it is `running` the page shows `step`
(and follows the job; after a Yard restart the job id changes, so read `last` again).

### `POST /api/yard/host/updates/docker/update`

Starts the procedure. `202` job `host.docker.update`; `409` when Docker is not installed from apt, a run is `running`, or another host job runs.
