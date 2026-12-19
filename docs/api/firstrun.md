# First-run wizard

Backend of the setup wizard. Code: `backend/internal/firstrun`; progress lives in the
`wizard` field of the settings record (migration 018). The account step is the existing `setup/start` and `setup/finish`
([auth.md](auth.md)); the other steps use the disks, network, Tailscale and apps APIs.

Every endpoint needs a signed-in admin (`Authorization: <token>`): `401` without one, `403` for anyone else.

## Host name and time zone (step 1)

### `GET /api/yard/host/identity`

```json
{ "hostname": "orchard", "prettyName": "Orchard", "timezone": "Europe/Amsterdam", "timezones": ["Europe/Amsterdam", "UTC"] }
```

`hostname` is hostnamed's static name (what `<hostname>.local` uses), `prettyName` its display name (empty when never set) and
`timezones` what timedated's `ListTimezones` offers.

### `PUT /api/yard/host/identity`

Request: `{"hostname": "orchard", "prettyName": "Orchard", "timezone": "Europe/Amsterdam"}`. A missing or empty field keeps the
host's current value. Only what differs is sent to the host: `SetHostname` (static and running name), avahi's `SetHostName` (it announces the name it started with and would not answer `<new name>.local` otherwise), `SetPrettyHostname`,
`SetTimezone`, each audited (`host.hostname`, `mdns.hostname`, `host.prettyname`, `host.timezone`).

The host name is one DNS label (letters, numbers, hyphens, at most 63 characters; lowercased). The display name is 1 to 64 characters
without control characters. The time zone has to be one `timezones` lists. All three are checked before anything is changed.

After a new host name, Yard republishes its own `.local` name over avahi and rebuilds the proxy config (the same reconcile as a route
change), so `https://<new name>.local` answers.

Response `200`: `{"identity": {…as above…}, "warning": "saved, but pear.local and the proxy were not updated: …"}`. The `warning` is
there only when the host accepted the change but the name or proxy could not follow; the next 30 s reconcile retries.

Errors: `400` for a name or zone the host would refuse (message in plain words).

## Progress

### `GET /api/yard/wizard`

```json
{ "finished": false, "steps": { "name": "done", "disks": "skipped", "bring": "todo", "reach": "todo", "backups": "todo", "app": "todo" } }
```

Step ids: `name`, `disks`, `bring` (Bring data in: copy-in moves from a disk kept with files, [moves.md](moves.md)), `reach`, `backups`, `app`. Status is `todo`, `done` or `skipped`. `finished` is true once the wizard was
finished or dismissed; the UI shows the wizard after sign-in until then, and Host > Set up Yard opens it again. A box that already had
an admin when migration 018 ran starts with `finished: true`.

### `PATCH /api/yard/wizard`

Request: `{"steps": {"disks": "skipped"}, "finished": true}`, both optional; steps not named keep their status. Response `200`: the new
state. `400` for an unknown step or status.

## Restore from a settings backup (step 5)

The Backups step offers "Restore from a Yard settings backup". It uses `POST /api/yard/backups/recover/list`, `recover/stage` and `recover/restart` of [backups.md](backups.md): the recovery key and where the backup is (a folder, S3, SFTP or Azure), the settings restore points found there, then a restart that swaps the restored settings in. The wizard's own progress is part of what is restored, so after the restart the person signs in with an account from the old server.

## The Disks step (step 3) on the disks API

The step has no endpoints of its own; `frontend/src/api/disksApi.ts` maps each choice onto [disks.md](disks.md) and [folders.md](folders.md):

| Choice | Calls |
|---|---|
| Keep my files and mount it | `POST disks/{serial}/setup` with `mode` `mount` (or `keep` when it is already mounted) and the first usable `partition`. Never erases. |
| Format it | `POST disks/{serial}/erase-confirmation` with what the person typed (`erase` when the disk holds data), then `setup` with `mode: "format"` and the token as `confirm`. |
| Use it for backups | As keep (`role: "backup"`) when the disk has a filesystem Yard can mount; a blank disk is formatted; a disk with files Yard cannot mount is refused with a message. |
| Leave it alone | `POST disks/{serial}/ignore`. |
| Where apps keep their files | No call. The pick (the Files disk with the most free space, or the one the person chooses among several) is only remembered in the browser so the apps step can offer it as the Files disk; nothing is recorded on the disk, and no folder named "App data" is made. |

Disks are named `data1`, `data2`, … (`backup1`, …) by the first free number. The step lists the system disk (for context) and the disks nobody has decided about; disks that are already set up are managed on the Storage page.

## The wizard's footer

`GET /api/health` answers `{ "status": "ok", "version": "0.1.1" }` to anyone. A request with a signed-in account also gets `"docker"` (the engine's version) and `"os"` (the distribution, for example `Ubuntu 24.04.3 LTS`), read from the engine's `/info`; they are left out when the engine does not answer. Nothing but Yard's own version is sent to a request without a session, so the wizard shows `Yard 0.1.1` before the account step and `Yard 0.1.1 · running as the yard container on Docker 28.4.0, Ubuntu 24.04.3 LTS` after it. In the steps list a finished name step shows the name and the time zone's city (`orchard · Amsterdam`) and the account step `<linux name>, with 2FA` (setup always enrols an authenticator) instead of their descriptions.

## The Apps step (step 6)

The step id stays `app`. It has no endpoints of its own: it lists the suite with `GET /api/yard/suite`, installs each chosen app with `POST /api/yard/suite/{id}/install` one after the other, and reads each one-time link with `GET /api/yard/suite/{id}/claim` (and asks for a fresh one with `POST` on it while the claim is open) ([suite.md](suite.md)). The answers are one set for all of them: the household name (starting from the host's display name), the admin's name and e-mail (from the signed-in account, asked only when it has no e-mail), and the time zone from step 1. An app that cannot be installed does not hold back the others. Finishing marks `app` as `done`; any other app is a compose file under Apps > New app, while the suite apps are also on Apps > Suite apps.
