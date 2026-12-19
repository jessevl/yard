# Yard: architecture

For people changing Yard's code. What Yard does is in [product.md](product.md), the rules every change follows are in [AGENTS.md](../AGENTS.md), and endpoint contracts are in [api/](api/README.md). This document is the map: components, data, the main flows, the security model, and why things are built this way.

## The container and the host

Yard is one privileged container on the box it manages: `--privileged --pid=host --network=host`, with these mounts.

| Mount | Why |
|---|---|
| `/:/host` (`rslave`) | The host's files. New mounts on the host appear under `/host`. |
| `/srv/yard:/srv/yard` (`rslave`) | Yard's state, at the same path as on the host, so a relative bind mount in a compose file means the same to the compose CLI in Yard and to the host's Docker daemon. |
| `/var/run/docker.sock`, `/run/dbus/system_bus_socket` | The Docker Engine and the host's system D-Bus. |

```
 host
 ├─ systemd, logind, hostnamed, timedated, avahi ───── D-Bus ───┐
 ├─ apt, mount, useradd, smbpasswd, journalctl, login ─ nsenter ┤
 ├─ samba, tailscaled, sshd, avahi-daemon (run on the host)     │
 ├─ docker engine ─── docker.sock ──────────────────────────────┤
 │   "yard": Go + PocketBase, UI embedded; docker + compose, restic
 │   "yard-proxy": Caddy on 80/443, config pushed by Yard
 │   "yard-updater": one-shot, replaces "yard" on a self-update
 │   "yard-compass": optional local AI companion
 │   apps: compose projects under /srv/yard/apps/*
```

- **Host tools run as the host.** Anything that acts on the host (apt, useradd, mount, journalctl) runs through `nsenter` in PID 1's namespaces, so the host's own binaries are used and versions always match. Only docker with compose and restic are bundled in the image. `/proc`, `/sys` and the network interfaces are the host's already.
- **Ports.** `yard-proxy` holds 80 and 443 and serves Yard at `https://<host>.local`. Yard listens on `127.0.0.1:7080` for the proxy, and on `:7443` with its own self-signed certificate (`internal/tlsserve`) for first run and recovery.
- **The proxy is a container of its own** so that routes keep working while Yard restarts. It is Yard's own build of Caddy (`proxy/Dockerfile`), because DNS-01 certificates need the DNS provider modules.
- **Samba, avahi and Tailscale run on the host**, so share users are real system users and Tailscale's SSH and subnet routing keep working.
- **No Docker SDK and no gopsutil.** A small Engine API client and pure parsers of `/proc` and `/sys` keep dependencies few and everything testable with golden files.
- **The binary** (`backend/cmd/yard`) has three entry points: `serve`, `healthcheck` and `self-update` (the updater's mode). The last two never open the database.

## The three gateways

Every change to the host goes through exactly one of these. Nothing else calls `nsenter`, runs a host binary, talks to the host's D-Bus or writes under `/host`.

**`internal/hostexec`: commands.** Runs an argv slice, never a shell, against an allowlist of absolute binary paths (`allowlist.go`). An entry can be `Destructive`, carry a `Check` that pins its arguments, or be `Interactive`. Every run writes an audit record.

| Mode | Used for |
|---|---|
| Host (`Nsenter`) | Host binaries in PID 1's namespaces |
| Local (`LocalDefault`) | The binaries in the image: docker with compose, restic. Own allowlist, same audit |
| Interactive (`Starter`) | The admin's host shell under a PTY, pinned to `login -f <user>`. Opening and closing are audited, keystrokes never |

Destructive commands (`mkfs.*`, `wipefs`, `parted`, `userdel`, `mdadm --stop`, `vgchange -an`) also need a token from `internal/confirm`, which the UI obtains only after the person typed the confirmation. A command token is bound to one exact command line and works once. A disk token covers the erase steps of one disk, and the arrays and volume groups found on it, until it expires. Tokens live in memory. The steps for adding a command are in [CONTRIBUTING.md](../CONTRIBUTING.md#adding-a-host-command).

**`internal/sysbus`: the host's D-Bus.** Typed calls to hostnamed, timedated, localed, logind, systemd units and avahi. There is deliberately no generic "call this method".

**`internal/hostfs`: files under `/host`.** Writes Yard's own files atomically and edits `# BEGIN yard` … `# END yard` blocks in shared files (`/etc/fstab`, `/etc/samba/smb.conf`). It never rewrites a file that belongs to the user.

All three have fakes that record calls, so tests assert the exact argv.

## The data

All state is under `/srv/yard`.

- **PocketBase** (`pb_data/`): people, apps, routes, disks, folders, shares, backups, alerts, the audit log, sessions, jobs and one `settings` record. Migrations in `backend/migrations` are numbered, append-only and idempotent. Hidden fields never leave the API.
- **`metrics.db`**: a second SQLite file, so heavy writes never lock the main database. Raw samples for 48 hours, 5-minute averages for 30 days, hourly for a year.
- **`secret.key`** (mode 600): the key that seals secrets with XChaCha20-Poly1305 (`internal/secrets`). The recovery key is its copy for the admin.
- **`apps/<slug>/`**: `compose.yml`, `.env` and `yard.json`. These files are the source of truth for an app, so apps keep working without Yard.
- The rest: `jobs/` (logs), `proxy/` (Caddy's data and the local CA), `compass/`, `tls/`, `backup-cache/`, `selfupdate/` and `restore-pending/` (a staged settings restore).

The main collections:

| Collection | Holds |
|---|---|
| `users` | A person: role (admin, member), e-mail, sign-in name, `owner`, the optional Linux login, the Samba user of their shares, the sealed TOTP secret, and baselines to detect changes made outside Yard |
| `person_apps` | The access matrix: person, app, role (owner, admin, member) |
| `apps`, `app_updates`, `app_versions`, `ignored_apps`, `registry_credentials` | An app's record and sealed secrets, the latest registry check, update and rollback history, projects left alone, registry sign-ins |
| `recreate_intents` | The note of an unfinished recreate (see below) |
| `routes` | A name, its target and who can reach it |
| `disks`, `folders`, `shares`, `share_access`, `moves` | Storage. A disk is recognised by its serial number |
| `destinations`, `backup_jobs`, `backup_runs`, `backup_ignored`, `backup_state` | Backups |
| `alert_rules`, `alerts`, `events`, `audit`, `sessions`, `jobs`, `docker_updates`, `settings` | Monitoring, history and Yard itself |

## Inside the backend

Packages live in `backend/internal/<area>/`. Each file starts with a header that says what it owns. `main.go` only wires.

| Area | Packages |
|---|---|
| Gateways and safety | `hostexec`, `sysbus`, `hostfs`, `confirm`, `secrets`, `audit`, `host` (opens the real host or the fake one, in one place) |
| Server | `server` (PocketBase wiring, routes, middleware, the code that connects packages), `config` (`YARD_*`), `tlsserve`, `web` (the embedded frontend), `auth`, `gate`, `clientip` (which addresses count as home) |
| Jobs and live data | `jobs`, `activity`, `metrics`, `alerts`, `notify` |
| Apps | `docker` (Engine API client), `apps`, `compose` (analysis of compose files), `deploy`, `recreate`, `catalogue`, `suite`, `media`, `compass`, `updates`, `registries` |
| Network | `network` (routes, proxy, home domain, forward auth), `mdns`, `remote` (Tailscale, public routes) |
| Storage and people | `disks`, `diskguard`, `folders`, `moves`, `storagemap`, `shares`, `accounts`, `firstrun`, `yearly` |
| Backups | `backups` |
| Host care | `hostupdates`, `hostsys`, `graphics` (the NVIDIA card's state and setup), `power`, `terminal`, `selfupdate` |
| Testing | `testutil`, `fakehost` |

**Frameer's Go kit.** `backend/go.mod` replaces `github.com/jessevl/frameer/go` with the submodule's copy, so the kit is the version the Frameer pointer pins. Yard uses its sign-in token package (the same one the apps verify with), the static cache policy, parts of the middleware, the test router and the Compass client transport.

### Jobs

Anything a person waits on is a job (`internal/jobs`): a record, a log file and a goroutine. Jobs on the same `resource` (`app:<slug>`, `disk:<serial>`) run one at a time in order. Kinds and locks are listed in [api/README.md](api/README.md#job-kinds).

Jobs live in memory, so at start any job left running is marked failed. Work that must survive Yard's own restart is **resumable**: it keeps its progress in its own record, every step is safe to run twice, and a hook at start continues it.

- The Docker engine update records each finished step, because it stops Yard itself. Its package step runs in a systemd unit on the host.
- A restart of the box saves the list of running containers, and starts them again after boot.
- Moves run in a systemd unit on the host (see below).
- A self-update's outcome is written by the helper and read by the Yard that starts afterwards.

**An interrupted recreate.** If Yard is stopped while `docker compose up` recreates an app, the app can be left stopped with a half-made container. Before every such step `internal/recreate` therefore writes a note and strikes it out when the step ends. At start, Yard repairs only the apps with a note left: it removes the half-made containers, brings an app that was running up again, and falls back to the images before an update when that fails. An app that was stopped stays stopped. Without a note nothing happens: the person may have stopped the app on purpose, and an app that crashes by itself must not be restarted in a loop. The note is deleted before the attempt, so a repair never repeats.

### Realtime

Live data uses PocketBase's realtime broker with custom topics, sent to admins only ([topics](api/README.md#realtime-topics)). Logs stream as server-sent events. Terminals are WebSockets opened with a one-time ticket, because a browser cannot send an `Authorization` header with a WebSocket.

## The frontend

`frontend/` is React 19, Vite, strict TypeScript, TanStack Router, Zustand and Tailwind v4, embedded in the binary. The design system is **Frameer**, a git submodule at `frontend/frameer` that the suite apps share, imported as `@frameer/...` and never copied.

| Folder | What lives there |
|---|---|
| `src/api` | The only way to the server: one client per area, realtime and log helpers, error types |
| `src/features/<screen>` | One folder per screen or group of screens. Feature folders never import each other |
| `src/stores` | Zustand stores, one per concern |
| `src/shell` | The app shell on Frameer's `AppFrame`, the list of sections and pages (`sections.ts`), the settings pages model and the command palette |
| `src/ui`, `src/lib`, `src/icons` | Parts Yard adds to Frameer, helpers (`useTopic`, `useJob`, formatting), the mark and the icon names |
| `src/pictures` | The clay pictures ([design/pictures.md](design/pictures.md)) |
| `src/routes` | File routes; `routeTree.gen.ts` is generated |

## Storage

**Disks.** `internal/disks` reads `lsblk` every 30 seconds and on kernel uevents, and SMART every 30 minutes without waking a sleeping disk. A disk's role is `system`, `data`, `backup` or `ignored`. A system or data disk also has a use: App data, Files or both. `disks.SuggestUse` is a pure function that proposes one. Mounts go to `/etc/fstab` by UUID with `nofail`, so a missing disk never stops boot.

**Erasing a disk** first releases what the kernel assembled on it. Ubuntu assembles a used NAS disk at once, and the wipe would then fail with "device busy". Yard reads arrays from `lsblk` and volume groups from `pvs` (which also shows a group without volumes), then runs `vgchange -an`, `mdadm --stop` and the wipe. It refuses, changing nothing, when something on the disk is mounted, is active swap or is an open encrypted mapping, or when an array or group also has a member on another disk.

**Where an app's data lives.** The `yard.files` label in a compose file names an app's bulk files. Everything else is app data. At a fresh install app data goes to `/srv/yard/apps/<id>/` and the labelled paths to a Files disk. An installed app is never changed unless the person moves it.

**A missing disk never fills the system disk.** Every bind that Yard writes onto a Files disk has `create_host_path: false`, so Docker refuses to start the container instead of creating an empty folder on the disk underneath. `internal/diskguard` refuses deploy, update and restore with `409` while a disk is not mounted, and starts the stopped containers again when it returns.

**The Apps disk.** While no app is installed, a data disk can become the place for all app data: Yard bind-mounts a folder of it on `/srv/yard/apps`. With apps present it does not, because the bind would hide their folders.

**Shares** are generated into `/etc/samba/yard.conf`, checked with `testparm` and then loaded. Every share is served as the system account `yardshare` (`force user`), so files written from a computer and by an app have one owner. Samba's lists stay the access control. A person's share account `yp-<name>` has no login.

**The storage map** (`internal/storagemap`) is one read model of what is on each disk, whether it is backed up and what would be lost. All screens read it, so they never disagree.

### Moves between disks

A move ([api/moves.md](api/moves.md)) runs `rsync` on the host in a systemd transient unit, so it outlives a restart or update of Yard, which finds the unit again by name. Every move is planned first (a dry run with a space check) and verified after. An app move copies while the app runs, then stops it for a last pass, rewrites the mount, starts it and puts the mount back if the app is not healthy. A folder move does the same for every app that uses the folder. The source is removed only as a separate step with a typed confirmation, and never while something still uses it. One move per disk at a time.

## Apps from the catalogue

The pre-built apps are a fixed list inside Yard (`internal/catalogue`): no remote index and no way to add entries, so nothing outside a Yard release decides what it offers.

**The suite apps**, Drift, Harbour, Lighthouse and Reel (`internal/suite`, [api/suite.md](api/suite.md)), install from compose files shipped in Yard, at the newest plain release in the registry with the bundled version as the floor. Yard deploys the app with a setup token and makes one call that answers a one-time link. Yard never learns an app password.

**One account per person.** Yard pushes people and roles to the suite apps over loopback and signs people in to them with a short-lived token under a secret per app ([api/suite-accounts.md](api/suite-accounts.md)). An app's PocketBase superuser is a separate account, off until the owner switches it on, and reachable from home and the tailnet only.

**The media stack** (`internal/media`, [api/media.md](api/media.md)) is SABnzbd and Reel on one `/data` tree on one Files disk, so an import is a hardlink or an instant move. Yard refuses a layout that splits them.

**Compass** (`internal/compass`, [api/compass.md](api/compass.md)) is run like the proxy, not as an app. Each suite app shares a private network with Compass and with nothing else. On one shared network, a fault in one app could reach another app's port directly, past the proxy and its sign-in. Compass joins these networks with `docker network connect`, so connecting an app never restarts it. Its models and tokens are in no backup: models are downloaded again and tokens made again. Yard samples its metrics into `metrics.db`, so history survives an update or removal of Compass.

## Network

**The proxy.** Yard builds Caddy's JSON config from the `routes` records with a pure function and posts it to Caddy's admin API on loopback: at start, after every change and every 30 seconds.

**Access by client address.** Home is the private and loopback ranges and the on-link IPv6 prefixes of the LAN interface that carries the default route, because a browser at home that prefers IPv6 arrives from a global address. Tailnet is Tailscale's range. Public is everyone. Yard judges the last `X-Forwarded-For` entry when the loopback proxy forwards, and otherwise the connecting peer itself, so a public client on `:7443` is refused too. A tunnel or a proxy on another machine would make internet traffic look local and must not be used.

**Names.** `.local` names are published through avahi and published again when avahi restarts. A **home domain** adds `<app>.<domain>` with one wildcard certificate over DNS-01: Yard points `*.<domain>` at the box's LAN address through the provider and, with Tailscale, advertises that address to the tailnet. These names are never public.

**Public routes** go straight from the router to `yard-proxy`. No relay or third-party service sits in the path, so nothing on the box depends on one. For a name that the DNS token can edit, Yard keeps the `A` record current and uses DNS-01, so only port 443 is forwarded. It changes only records it wrote itself. Other names use the person's own record and HTTP-01, which needs port 80.

**Forward auth.** A route with Yard's sign-in makes Caddy ask `/api/yard/auth/verify` on every request. Without a cookie the browser goes to the sign-in page and back through `/.yard/auth/callback` on the app's own name, which sets an opaque cookie for that name only. A state cookie ties the one-time code to the browser that began the sign-in, so a planted link does nothing.

**The gate** (`internal/gate`) puts the sign-in page on a public name of its own. That name serves a fixed allowlist of paths, checked in the proxy and again in Yard. A session started there carries a signed claim and can do nothing else in Yard. While the gate is off no suite app can be public, and other public routes with Yard's sign-in stay closed. Details: [sign-in.md](sign-in.md) and [api/network.md](api/network.md).

## Backups

`internal/backups` uses one restic repository per destination. Repository passwords derive from the recovery key, so a new box can open a repository with the key and the destination's details alone.

- **Consistency.** Databases are dumped with `docker exec` into a staging folder that the snapshot includes. An app without a known database can be paused briefly.
- **What belongs to an app.** A snapshot takes the app's binds and volumes, except Yard folders that the app only uses. Otherwise every media app would copy the whole library.
- **Retries.** A failed scheduled run waits 15 minutes, then longer, up to 6 hours, so a broken destination does not stop apps again and again. A run that a person stops is not started again before its next time.
- **Settings backup.** The default job holds a copy of the database, the app folders and the host files Yard manages, with secrets still sealed and never `secret.key`. A settings restore is staged and applied at the next start, before the database opens. It is tried once and undone on failure.
- **Restore by name.** An app that stores files under hash names can publish an index of the real names (`yard.backup.index`). The index comes out of a backup and is untrusted: every path and blob name is checked before use. Files go to a folder and never replace anything.
- **Back into the app.** A suite app that declares `yard.backup.restore` takes chosen files back through its own API, because only the app can add them to its database. Yard streams each file from restic without a scratch copy.
- **Downloads** are plain links with a one-time ticket, so the browser saves a large file to disk with its own progress instead of holding it in memory.
- **Azure** uses restic's own backend, so every restore path works unchanged. Saving a destination proves that Yard may write to it, because a read-only token would otherwise fail on the first night. A missing container is created by `restic init`.
- **Start again.** When a repository is gone, Yard says so and never makes a new one by itself: the place may only look empty, for example a server whose disk is not mounted.

## Install and updates

- **Install** (`install/install.sh`) stores the container's run configuration in its labels (`yard.run.*`), so a repair or a self-update recreates it exactly.
- **Self-update** ([api/selfupdate.md](api/selfupdate.md)): the one-shot `yard-updater`, started from the new image, replaces the container, waits for health and puts the old one back if needed. Only `ghcr.io/jessevl/yard` images are accepted unless `YARD_DEV_IMAGES=1`.
- **App updates** ([api/updates.md](api/updates.md)) change one thing in the person's compose file, the `image:` tag line, and put it back on a rollback together with the old images. A new major version can need a data migration, so it is never part of a bulk or automatic update. The suite apps are exempt, because they are released together with Yard.
- **Deploying** ([api/apps.md](api/apps.md)) writes the files, runs `docker compose pull` and `up -d --wait`, then the route and suite hooks.

## Security model

Yard is root on the host, so:

- **Never public, except its sign-in page.** Yard refuses every request from a public client address. The one exception is the gate's sign-in name.
- **Admin sign-in** requires TOTP and is rate-limited, and sessions can be listed and revoked. A name with failed sign-ins from outside waits longer each time but is never locked out. PocketBase's dashboard is blocked unless `YARD_DEV` or `YARD_ALLOW_ADMIN_UI` is set.
- **Host changes** go through the three gateways, with an allowlist, argv slices, confirmation tokens and an audit record.
- **Secrets** are sealed in Yard's database, never logged and masked in API reads. [SECURITY.md](../SECURITY.md) lists the plain copies that other programs need.
- **Azure and similar endpoints** that receive a credential are checked: an unknown Azure endpoint needs an explicit confirmation.
- **Supply chain.** Images are built in CI and signed with cosign. Dependencies are pinned and at least two weeks old, security fixes excepted.

## Testing

| Layer | What |
|---|---|
| Parsers and generators | Pure functions with golden files from real output under `testdata/` |
| Handlers | Every endpoint against a temporary PocketBase app (`internal/testutil`), including who may call it |
| Host actions | Every action against the fakes: exact argv, the audit record, and that a destructive command without a token is refused |
| Frontend | Typecheck, ESLint, knip and Vitest |
| Host integration | Real users, disks on loop devices, Samba, apt, compose, restic and a settings restore, in a disposable VM (`make vm-test`) |

**The fake host.** `YARD_HOST=fake` serves an example box named `orchard` from `internal/fakehost`, derived from a clock. `make dev`, the handler tests and the frontend use it. Nothing of it touches the real `/srv/yard`.

**`make check`** is the gate for every commit. How to run the VM suite is in [CONTRIBUTING.md](../CONTRIBUTING.md#the-host-suite). Loop devices are not real disks: SATA and USB disks, SMART and booting with a missing disk need a physical box.
