# API contracts

Yard's REST API lives under `/api/yard/...`, registered on PocketBase's router. These files are the contracts. The code named at the top of each file is the truth for what exists. Read [architecture.md](../architecture.md) for how the pieces fit.

## Files

- [auth.md](auth.md): first-run setup, sign-in, sessions and the audit log.
- [firstrun.md](firstrun.md): the first-run wizard: the server name and time zone (hostnamed, timedated) and the wizard progress.
- [jobs.md](jobs.md): long-running jobs: list, read, log (plain or followed) and cancel.
- [activity.md](activity.md): the activity feed: list, paging, the `activity` realtime topic and the kinds written.
- [year.md](year.md): the box's year: days up, restarts, updates, backups and apps counted for a calendar year (read only).
- [alerts.md](alerts.md): alerts, the attention strip, alert rules, notification settings (mail server, e-mail, ntfy, webhook, quiet time) and the `alerts` realtime topic.
- [metrics.md](metrics.md): host summary, live and historical host and container metrics, storage usage and its estimate.
- [docker.md](docker.md): the Docker Engine API endpoints Yard calls over the socket (internal, not a Yard endpoint).
- [apps.md](apps.md): apps derived from Docker, deploy, edit, adopt and remove, start/stop/restart/recreate, logs (plain and streamed), container inspect, the `apps/<slug>` topic and the Docker pages.
- [docker-pages.md](docker-pages.md): the Docker pages' side panels and Clean up: image, volume and network details, removing a container, image, volume or network, pruning, and the volume confirm token.
- [updates.md](updates.md): app update checks, the update policy, the update flow with health wait and rollback, History and manual rollback.
- [registries.md](registries.md): private registry sign-ins: list, add, test and remove.
- [network.md](network.md): routes and their ways in, the proxy status, ACME settings, the certificates of public routes, the router steps for public routes, the local CA download, the home domain (wildcard certificate, address record, tailnet route), the switch for `.local` names, forward auth and Tailscale.
- [disks.md](disks.md): disks, SMART and health findings, the typed erase confirmation and setup of a new disk, mount, safe eject, ignore, self-tests and their schedule, and the `disks` topic.
- [folders.md](folders.md): folders on disks, and the usage view (size per disk, folder and app, growth).
- [moves.md](moves.md): mass data moves between disks (copy in, move a folder, move an app's files): plan, start, pause, resume, cancel, verify, and removing the old copy; the `moves` topic.
- [storage-map.md](storage-map.md): the storage map read model: what sits on each disk, its size and backup state, and the "if this disk failed" and summary sentences.
- [shares.md](shares.md): SMB shares: list, options, create, update, delete and apply, the generated Samba config, discovery and upkeep.
- [people.md](people.md): people: the one-account model, list and scan, add and adopt, SSH keys and sudo, passwords, removal, and the own-password endpoint.
- [backups.md](backups.md): backup destinations (local, USB, S3-compatible, SFTP, Azure Blob Storage), jobs and their status, consistent app backups, coverage, integrity checks, restore points and restore, the settings backup, the recovery key and restoring onto a new box, and the `backups` topic.
- [terminal.md](terminal.md): the container shell and the admin host shell: the ticket endpoints and the WebSocket protocol.
- [host.md](host.md): host care: system settings (name, time zone, NTP, language), hardware, services, the journal, power (restart, shut down, schedule) and the read-only network and ports.
- [graphics.md](graphics.md): the NVIDIA graphics card: its state, what a setup would install, and the job that installs the driver and the container toolkit.
- [host-updates.md](host-updates.md): pending apt updates, install now or scheduled, restart handling, automatic security updates (52yard), and the resumable Docker engine update.
- [selfupdate.md](selfupdate.md): Yard's own update: the daily and on-demand release check (with a "can't check" state when GitHub refuses), the sealed GitHub token, update now with health wait and rollback, and the last outcome.
- [media.md](media.md): the media stack: setup, passwords and keys of SABnzbd.
- [prebuilt.md](prebuilt.md): the pre-built apps catalogue: its entries, sections and the list with state, version and placement (the suite endpoints are its install path for Yard apps).
- [suite-accounts.md](suite-accounts.md): people and roles pushed from Yard to suite apps, and sign-in with Yard.
- [compass.md](compass.md): Compass, the suite's local AI companion: on and off, the apps' `<APP>_COMPASS_URL` and `<APP>_COMPASS_TOKEN`, the private network, tokens, GPU, update and remove; its resource insight and sampled history.
- [suite.md](suite.md): the suite section (Harbour, Drift, Lighthouse, Reel): the bundled `deploy/yard.yml` each app ships, the setup token and trusted-proxy env, `POST /api/setup/claim`, and Yard's install and claim jobs.

## Conventions

**Authorization.** Every `/api/yard/...` endpoint needs a signed-in admin and sends `Authorization: <token>` (a `Bearer ` prefix is optional): `401` without a valid session, `403` for anyone who is not an admin. Tokens are bound to a session ([auth.md](auth.md)). Two groups are exceptions. Any signed-in person may use the suite app list, `/api/yard/me`, `/api/yard/account` and below (only their own record), `POST /api/yard/oidc/authorize` and `POST /api/yard/auth/forward/grant` (only for an app they have). No session is needed for the setup and sign-in endpoints, `POST /api/yard/me/password` (the current password is the proof, from the home network only), forward auth's `verify` and `callback` (they only answer allow or deny), a restore download by its one-time link, and the local CA root certificate, which is served to private and tailnet addresses only. PocketBase's own sign-in routes are off, and so is its `/_/` dashboard unless `YARD_DEV` or `YARD_ALLOW_ADMIN_UI` is set.

**Errors.** PocketBase's shape: `{"status": 400, "message": "...", "data": {}}`. Messages are written for people and can be shown as is. Statuses used throughout: `400` a malformed or invalid request, `401` and `403` as above, `404` not found, `409` the thing is busy or in the wrong state (another job on the same resource, setup already done), `422` a problem the person can fix (the compose editor adds an `analysis`), `429` rate limited.

**Destructive actions.** The UI asks for a typed confirmation first; the server then issues a confirmation token for it (disks, removing a person, power) or takes `confirm: true`. The host gateway refuses a destructive command without a valid token. Secrets are never returned: reads show `...Set` booleans or masked values.

**Jobs.** Anything slower than a request returns `202` with a job object ([jobs.md](jobs.md)): a record with `kind`, `resource` (the lock), `status` (`queued`, `running`, `succeeded`, `failed`, `cancelled`), `progress` and `message`, a log, and live updates on `jobs/<id>`. Jobs on the same resource run one at a time. A job a restart interrupted is marked failed; work that must continue after Yard restarts is resumable (see architecture.md).

**Audit.** Every change writes an audit record (who, what, when, from where); the actions each file writes are listed in it.

**Paths.** Endpoint paths in these files are relative to the server root, as written (`/api/yard/...`).

## Realtime topics

Subscribe through PocketBase's realtime API (`/api/realtime`). Messages go to admins only, and the UI subscribes only to what is on screen.

| Topic | Payload and rate | Contract |
|---|---|---|
| `metrics/host` | The newest host sample: every 10 s, and every 2 s while someone is subscribed (live readings, not stored) | [metrics.md](metrics.md) |
| `metrics/apps` | Container readings: every 30 s, and every 2 s while someone is subscribed | [metrics.md](metrics.md) |
| `apps/<slug>` | A fresh summary of one app when its containers change state or health | [apps.md](apps.md) |
| `jobs/<id>` | The job object, at most once a second while it runs, and at every change of state | [jobs.md](jobs.md) |
| `disks` | `{disks, summary}` whenever the disk list changes | [disks.md](disks.md) |
| `alerts` | An alert opened, changed or resolved | [alerts.md](alerts.md) |
| `activity` | Each new activity entry, and each entry a repeat merges into | [activity.md](activity.md) |
| `moves` | A move, whenever its state changes and at most every 5 s while it runs | [moves.md](moves.md) |
| `backups` | `{kind: run, job or destination, id, jobId, status}`: what changed, not the state | [backups.md](backups.md) |

Streams that are not topics: job logs and app logs are server-sent events (`?follow=1`, read with `fetch`, because the token goes in a header); the host journal has a poll-forward stream ([host.md](host.md)); the terminals are WebSockets opened with a one-time ticket ([terminal.md](terminal.md)).

## Job kinds

Every kind `internal/jobs` can show, with the lock (`resource`) it takes.

| Kind | What | Resource | Contract |
|---|---|---|---|
| `compass.on`, `compass.off`, `compass.update`, `compass.remove` | Compass switched on or off (also started again at Yard's start), updated, removed | `compass` | [compass.md](compass.md) |
| `app.deploy`, `app.redeploy`, `app.remove` | Create, edit and remove an app | `app:<slug>` | [apps.md](apps.md) |
| `app.repair` | Start-up: finishing an app recreate Yard was stopped in; no endpoint, shows in the jobs list | `app:<slug>` | [architecture](../architecture.md) |
| `app.start`, `app.stop`, `app.restart`, `app.recreate` | An app-wide action | `app:<slug>` | [apps.md](apps.md) |
| `container.recreate` | Recreate one service's container | `app:<slug>` | [apps.md](apps.md) |
| `app.update`, `app.rollback` | Update an app (backup, recreate, health wait, automatic rollback) and roll it back | `app:<slug>` | [updates.md](updates.md) |
| `disk.setup` | Format and mount a disk | `disk:<serial>` | [disks.md](disks.md) |
| `disk.smart-install` | Install smartmontools | `host:apt` | [disks.md](disks.md) |
| `samba.setup`, `avahi.setup`, `tailscale.install` | Install a host service on first use | `host:apt` | [shares.md](shares.md), [network.md](network.md) |
| `share.permissions` | Make a share's folder writable for its people | `share:<id>` | [shares.md](shares.md) |
| `backup.run` | A backup job | `backup:<job id>` | [backups.md](backups.md) |
| `backup.check` | An integrity check of a destination | `backup-dest:<destination id>` | [backups.md](backups.md) |
| `backup.restore` | Restore an app or files | `app:<slug>` or `backup-restore:<destination id>` | [backups.md](backups.md) |
| `host.updates.check`, `host.updates.install`, `host.updates.unattended` | List and install updates, apply the automatic-updates setting | `host:updates` | [host-updates.md](host-updates.md) |
| `host.docker.update` | The resumable Docker engine update | `host:updates` | [host-updates.md](host-updates.md) |
| `host.restart`, `host.shutdown` | Restart or shut down with apps stopped first and started again | `host:power` | [host.md](host.md) |
| `self-update` | Yard's own update | `yard-self-update` | [selfupdate.md](selfupdate.md) |

If a kind in the code is missing here, add it in the same change that adds the job.
