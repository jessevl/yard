# Backups

Destinations, jobs and their status, consistent app backups, coverage, integrity checks,
restore, the settings backup and the recovery key. Code: `backend/internal/backups`.

Every endpoint needs a signed-in admin (`Authorization: <token>`): `401` without one, `403` for anyone else. Errors are
`{"status": n, "message": "…"}` with a sentence a person can act on: `400` for what was sent, `404` unknown id, `409` busy
or the backup disk is not connected, `422` the storage said no (wrong password, refused credentials, unreachable, full). The sentence follows the kind of storage: an SFTP server that refuses Yard is told to check the host and port, the user, the key in `authorized_keys` and the folder path; S3 to check the access key, secret and bucket.
Long work (a run, a check, a restore) is a [job](jobs.md): the answer is `202 {"jobId"}` and the log streams from
`GET /api/yard/jobs/{id}/log`. Everything that changes something is audited (`backups.*`).

## How it works

- **One restic repository per destination**, initialised on save. restic (bundled) runs through the local runner
  against `/host/...` paths; its password and the cloud keys travel in the environment only, never in an argument, a log
  or an audit record. `--json` everywhere. Yard's own operations on one repository (a run, the monthly check, a restore) wait up to 10 minutes for each other's lock (`--retry-lock`); opening a repository to test it takes no lock (`--no-lock`) and gives up after 45 seconds.
- **The repository password is derived from the recovery key** (`HMAC(secret key, "restic-repository")`) and stored sealed
  too. A person who connects a repository made elsewhere sends its password (`repoPassword`), which is stored sealed
  instead. Without the recovery key, cloud copies cannot be read.
- **A run** writes one snapshot per source to every destination, tagged `yard`, `job:<id>` and `app:<slug>`,
  `folder:<path>` or `settings`, with host name `yard`. Retention (`forget --prune`) then keeps the job's daily, weekly and
  monthly counts per tag set. A source that fails does not stop the others; a destination that fails does not stop the
  rest. Per destination the run ends `succeeded`, `warning` (some files or a prune step failed), `failed`, `waiting`
  (the USB disk is not connected) or `cancelled` (a person stopped it).
- **What an app's snapshot holds**: its compose directory and every bind mount and volume of its containers, except the
  Yard folders it only uses. A bind that is a folder of Storage's folders collection, or lies inside one (Reel's and
  the media apps' media tree, a Documents folder bound into an app), is left out: that folder is backed up by the jobs that
  include it as a folder, and not at all otherwise. A folder inside a bind that is kept (an app that binds a whole disk)
  is passed to restic as `--exclude`. The files folders Yard made for the app itself at install (`apps/<slug>/<name>` on
  a Files disk, such as "Drift files") stay in the app's snapshot, because its database points at them, unless the job's
  app source says `"skipFiles": true`. The log names what was left out.
- **Stopping a run**: `POST /api/yard/jobs/{status.jobId}/cancel` ([jobs.md](jobs.md)). restic is stopped, apps that
  were stopped for the copy are started again, and each destination's run is saved as `cancelled` with no failure
  notification. A snapshot a destination already finished stays. A stopped run counts as that scheduled moment's run, so
  the scheduler waits for the job's next time instead of starting it again; Run now starts it at once. When Yard itself
  stops during a run (an update, a restart), the run is not `cancelled` and the job stays due.
- **Consistency per app** (`consistency`: `auto`, `dump`, `stop`, `live`; the job's `dumpMode` is the default):
  - `dump`: the database is dumped through container exec into `/srv/yard/backup-cache/staging/<slug>/`, which the
    snapshot includes, and the database's own data folders are left out. Postgres (`pg_dumpall --clean`), MySQL and MariaDB
    (`mysqldump`/`mariadb-dump --single-transaction`) are detected from the image name or the label `yard.backup.db`
    (`postgres`, `mysql`, `mariadb`, `sqlite`, `none`). A SQLite file is dumped when
    `yard.backup.sqlite=<path in the container>` is set. The label `yard.backup.mode` sets `dump`, `stop` or `live` for a
    whole app. The label `yard.backup.exclude` lists absolute paths inside the container (comma separated) that the file backup leaves out; Yard maps them through the container's mounts to host paths and passes them to restic as `--exclude`.
  - **An index of names** (`yard.backup.index`): an app that stores its files under hash names may say where it keeps
    a plain-text list of the real names. The label holds an absolute container path (`/app/pb_data/storage/index`); it is
    refused unless it is clean and has a parent below `/`. Yard maps it through the container's mounts like the exclude
    label, so it still holds after the App data move. The parent of that folder is the **storage folder**: every `blob` in
    the index is a path relative to it. Without the label, or for a restore point that holds no index file (made before
    the app wrote one), nothing changes. See "Restore by name" below.
  - **Takes files back** (`yard.backup.restore`): an app that can put chosen files straight back says so with a second
    label next to the index: the **base path** of its restore routes, `/api/suite/restore` (`<base>/plan`, `<base>/blob`,
    `<base>/apply`, the contract of Drift's `docs/api/suite-restore.md`). The value must be a clean path of one to three short
    lower-case parts below `/api/suite/`; anything else is ignored. Only a suite app Yard manages (it has the push key) can use it.
    **Where the labels are read from:** the running container; for a bundled suite app Yard manages whose container lacks a `yard.backup.*` label, from the compose file Yard ships for that app. A container's label always wins; any other app gets no fallback. The container path still maps to the host through the container's real mounts.
  - `stop`: `docker compose stop`, copy, `docker compose start`. The start is retried and runs even when the copy failed or the
    job was cancelled; failing to start is reported loudly (notification and run warning).
  - `live`: copied while it runs.
  - `auto` (default): `dump` when a dumpable database is found, otherwise `stop`. An app that is not running is copied as is.
- **Credentials of the database** are never held by Yard (container environments are masked when decoded). The dump and
  import run as a plain argv (`pg_dumpall`, `mariadb-dump`, `psql`, … : no shell) inside the database's own container.
  For one exec Yard asks the engine for just the variables the image defines (`POSTGRES_USER`, `POSTGRES_PASSWORD`,
  `MYSQL_ROOT_PASSWORD`, `MARIADB_*` and the like) and reads a `*_FILE` variable's file with `cat`. The password goes to
  the tool in the exec environment (`PGPASSWORD`, `MYSQL_PWD`), never in the argument list, and is scrubbed from error
  messages.
- **Schedules** are evaluated every minute. A job is due in a destination when its latest scheduled moment is later than
  that destination's last successful run, its last run a person stopped, or the job's creation. After a run that
  failed, the destination waits before it is tried again: 15 minutes after the first failure, then 30, 1 hour,
  doubling to at most 6 hours, until a run succeeds; a scheduled moment later than the last failure starts at once. A USB destination whose disk is absent is skipped without
  a failed run and stays due, so the run is caught up (`trigger: catch-up`) as soon as the disk is back. A run whose scheduled moment is more than 10 minutes old when it starts is labelled `catch-up`; a younger one is simply `schedule`.
- **Integrity check**: monthly per destination in use, `restic check --read-data-subset=5%`; result in `lastCheck`, a failed
  check is a notification and an activity entry.
- **Pre-update backup** (the update flow's `BackupHook`, [updates.md](updates.md)): before an app updates, a snapshot tagged
  `pre-update` and `app:<slug>` goes to the first reachable destination (destinations of jobs that cover the app first, local
  disks before remote storage); the three newest are kept. The restore point is `"<destination id>:<snapshot id>"` and is
  stored in History. No destination at all: the update goes ahead and says so in its log. A destination that is set up but
  cannot be written to stops the update before anything changes. On an automatic rollback, once the old images run again,
  the app is stopped, its files and volumes come back from that restore point, the database dump is loaded into the running
  database container, and the app starts.
- **The settings job** (`system: true`, created at start, cannot be deleted) backs up a consistent copy of Yard's database
  (PocketBase backup, staged as `pb_data.zip`), `/srv/yard/apps` (compose files and `.env`) and, when they exist, Yard's
  Samba file, `smb.conf`, Samba's password database, `/etc/passwd`, `group`, `shadow`, `gshadow`, `fstab` and
  `/etc/apt/apt.conf.d/52yard`. Never `secret.key`. It starts with the first destination created.

## Overview

`GET /api/yard/backups`

```json
{
  "destinations": [ … ], "jobs": [ … ],
  "uncovered": 2,
  "recoveryKey": {"confirmedAt": null, "cloudDestinations": 1, "warning": "Without the recovery key, …"},
  "pendingRestore": false
}
```

`GET /api/yard/backups/disks` → `{"disks": [{serial, label, model, mount, sizeBytes, freeBytes}]}`: the backup disks (role `backup`). An unplugged disk is listed with an empty `mount`.

## Destinations

`GET /api/yard/backups/destinations` → `{"destinations": [Destination]}`

```json
{
  "id": "…", "name": "Hetzner Object Storage", "kind": "s3",
  "config": {"endpoint": "https://fsn1.your-objectstorage.com", "bucket": "orchard-backup", "region": "fsn1", "prefix": "yard"},
  "hasCredentials": true, "ownPassword": false, "initialisedAt": "…",
  "lastCheck": {"at": "…", "ok": true, "errors": 0, "subset": 5},
  "usage": {"bytes": 23951630336, "snapshots": 31, "at": "…"},
  "available": true, "reason": "", "jobs": 2, "address": "https://fsn1.your-objectstorage.com/orchard-backup/yard"
}
```

Credentials are never returned. `kind` is `local`, `usb`, `s3`, `sftp` or `azure`. For `azure` the config also says which credential is saved (`auth`: `key` or `sas`; a word, never the secret).

`POST /api/yard/backups/destinations` creates one. The connection is tested and the repository initialised before anything
is stored; a failed test stores nothing and answers `422`/`409` with the reason.

| `kind` | `config` | `credentials` |
|---|---|---|
| `local` | `path` (absolute folder; not under `/srv/yard`) | none |
| `usb` | `diskSerial`, `diskLabel`, `subdir` (default `yard-backup`) | none |
| `s3` | `endpoint` (`https://…`), `bucket`, `region`, `prefix` | `accessKey`, `secretKey` |
| `sftp` | `host`, `port` (22), `user`, `remotePath` | `privateKey` (the key is written to a 0600 temporary file for each command and removed; the server's host key is remembered on first use) |
| `azure` | `account`, `container`, `folder` (optional), `endpointSuffix` (optional, another Azure cloud; empty is `core.windows.net`) | exactly one of `accountKey` and `sasToken` |

**Azure fields** are checked strictly, because they become restic's argument and environment: `account` is 3 to 24 lower-case
letters and digits; `container` 3 to 63 lower-case letters, digits and single hyphens (no leading or trailing hyphen);
`folder` a clean relative path of names made of letters, digits, `.`, `_` and `-` (no `..`, no empty part, no spaces; leading
and trailing `/` are dropped); `endpointSuffix` a domain with at least one dot and an optional `:port`; only `core.windows.net`, `core.chinacloudapi.cn` and `core.usgovcloudapi.net` are accepted as they are, any other one (Azure Stack, emulators) needs `"customEndpoint": true` in `config` and is otherwise `400` (the key or token is sent to that host);
`accountKey` base64 of 16 to 128 bytes without spaces or line breaks; `sasToken` a query string of URL-safe characters
that holds `sv=` and `sig=` (a leading `?` is dropped, a whole URL is refused). Sending both credentials, or none for a new
destination, is `400`. The repository is `azure:<container>:/<folder>`; the key or token goes to restic only in the environment
(`AZURE_ACCOUNT_NAME`, `AZURE_ACCOUNT_KEY` or `AZURE_ACCOUNT_SAS`, `AZURE_ENDPOINT_SUFFIX` when set), never in a command line or a log.
Yard never sets restic's access tier: the account's default tier is used. **The Archive tier is not supported**: restic cannot
read a blob back from it, so a lifecycle rule that moves blobs to Archive breaks restores and the monthly check.
**A SAS token needs** read, add, create, write, delete and list (`racwdl`) on the container's files (an account SAS for the Blob service with
resource types Container and Object, or a container SAS for a container that already exists); without create permission on
containers Yard cannot create a missing container. A new destination starts with `restic init`, which creates the container
when it is missing and the account may create it; saving also proves Yard may write (a lock is taken and removed), so a
read-only token is refused on save, not on the first night's backup. The answers: a refused key or an expired token, a token that may
not do this, a container that is missing and cannot be created, an account name Azure does not know, and no network each have their own sentence.
The Azure destination is tested against the Azurite emulator, not against a real Azure account.

Also `name` and optionally `repoPassword` (connect an existing repository). `PUT …/{id}` changes name, location or
credentials (empty credentials keep the stored ones; the kind cannot change) and re-tests. `DELETE …/{id}` forgets the
destination (its data stays where it is); refused with `400` while a job writes to it. `POST …/{id}/test` re-tests.
A destination has `gone: true` when a run or a test last found no repository there (deleted outside Yard, or the Azure
container removed); a later successful open clears it. `POST …/{id}/start-again` makes a new, empty repository in
the same place with the same password (`restic init`), clears `usage` and `lastCheck`, records it in Activity and
returns the destination. `400` while a repository is still there, `409` when a folder destination's disk is not mounted,
`422` when the storage cannot be reached. Audited as `backups.destination.start-again`.
`POST …/{id}/check` with `{"subset": 5}` (percent of data to read, 0 for structure only) starts an integrity check job.
`GET …/{id}/history?range=30d|1y` → `{"range", "points": [[unix seconds, bytes], …]}`: the destination's stored size over time, from `metrics.db` (scope `destination:<id>`, series `bytes`). A point is added each time Yard reads the repository's size: after a run on a local or USB destination and after an integrity check (so an SFTP or S3 destination gains about one point a month). `404` for an unknown destination, `400` for another range.

## Jobs

`GET /api/yard/backups/jobs` → `{"jobs": [BackupJob]}`, the settings job first.

```json
{
  "id": "…", "name": "Photos and family", "enabled": true, "system": false,
  "sources": {"apps": [{"slug": "immich", "consistency": "auto"}], "folders": ["/mnt/data/family"], "settings": false},
  "destinations": ["<destination id>"],
  "schedule": {"kind": "daily", "time": "02:00"},
  "retention": {"daily": 7, "weekly": 4, "monthly": 12},
  "dumpMode": "auto",
  "status": {
    "running": false, "jobId": "<jobs record of the queued or running run; absent otherwise>", "nextRun": "…", "status": "succeeded",
    "destinations": [{"destination": "…", "name": "…", "last": RunView, "lastSuccess": RunView, "waiting": false}]
  }
}
```

`schedule.kind` is `daily` (`time`), `weekly` (`time`, `weekday` 0 = Sunday) or `custom` (`cron`, five fields).
Each app source is `{"slug", "consistency", "skipFiles"}`; `skipFiles` (default false) leaves the app's own files
folders out of this job's snapshot of the app.
`status.status` is the worst last run: `succeeded`, `warning`, `failed`, `waiting`, `cancelled` (ranked with
`succeeded`: a stop is not a problem) or `never`. `status.jobId` is what Stop cancels. Retention must keep
something. A folder that is a record of Storage's folders collection is kept by id (`folderIds`) and follows its disk; reads list every folder as a path in `folders` and the ids in `folderIds`. A path that equals a folder record's place is stored as that record. Other paths are kept as given.

`POST /api/yard/backups/jobs`, `PUT …/{id}` (same body: `name`, `enabled`, `sources`, `destinations`, `schedule`,
`retention`, `dumpMode`), `DELETE …/{id}` (not the settings job). `POST …/{id}/run` with optional
`{"destinations": [ids]}` starts a run now (`202 {"jobId"}`, `409` when it already runs).

`GET …/{id}/runs?limit=30` → `{"runs": [RunView]}`, newest first:

```json
{
  "id": "…", "job": "…", "destination": "…", "status": "succeeded", "trigger": "schedule",
  "startedAt": "…", "finishedAt": "…", "changedBytes": 148897792, "totalBytes": 1873419264, "duration": 6.7,
  "restorePoints": 23, "snapshots": [{"source": "app:immich", "id": "…", "added": 1, "total": 2}],
  "error": "", "jobId": "<jobs record, for the log>"
}
```

`status` is `running`, `succeeded`, `warning`, `failed`, `waiting` or `cancelled`; `trigger` is `schedule`, `manual`, `catch-up` or
`pre-update`. `error` is plain words (and, for a warning, what was missed).

## Restore

`GET /api/yard/backups/destinations/{id}/restore-points?source=app:immich` → `{"restorePoints": [RestorePoint]}`, newest
first: `{id, shortId, time, hostname, paths, tags, bytes, added, source, job, preUpdate}`; `source` is `app:<slug>`,
`folder:<path>` or `settings`.

`GET …/restore-points/{snapshot}/files?dir=/mnt/data/family` → `{"files": [{name, type, path, size, mtime}]}`: the direct
children of `dir`, folders first. Without `dir` it lists the snapshot's top folders. Paths are as the box knows them.

**Downloads the browser saves itself.** `POST /api/yard/backups/downloads` `{destination, snapshot, path}` (or
`{destination, snapshot, names: true, workspace, path, trash}` for a download by name) finds the file or folder (a
`restic ls` of its parent folder, or the name index) and answers `{url, name, size, folder, expires}`: a one-time link
`/api/yard/backups/downloads/<ticket>` (32 random bytes), good for two minutes, kept in memory only. Audited as
`backups.download`. `400` for a path that is not safe or a page, `404` when it is not in the restore point. The page opens
the link as a plain link, so the browser saves the bytes straight to disk and shows its own progress; nothing is read
into the page. `GET /api/yard/backups/downloads/<ticket>` needs no `Authorization` header (the ticket is the credential,
issued to an admin a moment before; it is not on the gate's public list): the headers go out at once
(`Content-Disposition`, `Cache-Control: no-store`, `Referrer-Policy: no-referrer`, and `Content-Length` for a file found by
path), then restic streams it: `restic dump <snapshot>:<parent> /<name>` for a file and `dump --archive zip` for a
folder, whose entries start with the folder's name. Nothing is written to a scratch folder. A second use or a late one is
`404`. When the stream fails after the headers, the connection is cut, so the browser shows a failed download instead of
a short file.

`GET …/restore-points/{snapshot}/download?path=/mnt/data/family/a.jpg` (with the Authorization header): the same stream,
the file as it is or a folder as a zip, for API clients. The saved file's
name is sent as `Content-Disposition: attachment; filename="<ASCII fallback>"; filename*=UTF-8''<percent-encoded name>` for any
name that is not plain ASCII (`Übersicht 2024.pdf`, `写真.jpg`), the same header as the download by name; quotes and semicolons
are escaped, control characters become underscores.

`POST /api/yard/backups/restore/files` `{destination, snapshot, paths: […], target?, confirm?}` restores files (all of the
restore point when `paths` is empty). `409` with `Disk data1 is not ready. Connect it, then try again.` when the place it
would write to (the paths for a restore in place, the target folder otherwise) is on a disk that is not mounted; the job
checks again over the restore point's own paths. Without `target` the files go back **in their place**, replacing what is there,
which needs `confirm: "overwrite"`. With `target` (an absolute folder) each selected item lands **directly in it** (`/mnt/data/family/a.jpg` with target `/mnt/out` gives `/mnt/out/a.jpg`; a folder `/mnt/data/family` gives `/mnt/out/family/…`). Yard restores one item at a time from the snapshot's view of that item's parent folder (`restic restore <id>:/host/mnt/data --include /family`), so restic's `/host/…` folders do not appear. With no `paths`, each top-level source of the restore point is restored this way, by its folder name. Paths may not contain wildcards.

`POST /api/yard/backups/restore/app` `{destination, snapshot, app, confirm}` restores an app to a restore point
(`confirm` must be the app's slug): stop, put files and volumes back, start the database, load its dump, start the rest.
It locks `app:<slug>`, so it never overlaps an update. `409` with `Disk data1 is not ready. Connect it, then try again.` when a disk that holds one of the app's bind sources is not mounted: a restore would write the files into the empty mount point on the system disk. The check runs again inside the job over the restore point's own paths (a disk that went missing meanwhile fails the job with the same sentence, before anything is stopped).

`POST /api/yard/backups/restore/settings` `{destination, snapshot, confirm}` (admin) puts Yard's own settings back on a running
box. `snapshot` must be a `settings` restore point of the destination (any other source is `400`); `confirm` must be
`restore settings`. It stages the restore point exactly like `recover/stage`, with this box's own key (no recovery key is sent), and
answers `{"restartRequired": true, "canRestart": bool}`. Nothing changes until `POST /api/yard/backups/recover/restart`: at the
start Yard keeps the settings it has as `pb_data.before-restore-<time>`, swaps the staged ones in and leaves existing app folders
as they are. Audited as `backups.restore.settings`.

`POST /api/yard/backups/restore/everything` `{destination, run, parts: ["app:immich", "folder:/mnt/data/docs", "settings"], confirm}`
(admin) puts several parts of one backup run back in one job (kind `backup.restore`). `run` is a `backup_runs` id of this
destination (`404` otherwise) with status `succeeded` or `warning`; `parts` is a non-empty set of that run's `snapshots[].source`
(`400` for anything else or a repeat); `confirm` must be `restore everything`. The job puts apps back first (each exactly like
`restore/app`: stop, files, dump, start; disks are checked), then folders in place (like `restore/files` with `overwrite` and no
paths), and stages settings last. A part that fails is logged with the reason and the others go on; the job fails when any part did,
and its log ends with one line per part (`<part>: put back` or `<part>: failed: <why>`). Answers
`202 {"jobId", "restartRequired"}`; `restartRequired` is true when settings are among the parts: call `recover/restart` after the job
succeeded. The job holds the lane `backup-restore:<destination>`, so it cannot also hold each app's `app:<slug>` lane: a
request naming an app that is being updated or changed is refused (`400`, the app named), and each app is checked again just
before its turn (a busy app fails that part). A folder whose disk is not mounted fails its part instead of being written into
the empty mount point on the system disk. Audited as `backups.restore.everything`.

## Restore by name

An app whose files are stored under hash names (Drift: one blob per SHA-256, names in its database) can publish an index of
the real names next to them, and say where with the label `yard.backup.index` (above). Yard then shows such a restore point
**by file name** and lets an admin download or restore single files and folders from any restore point, without the app
running and without restoring the whole app. Nothing here is Drift-specific: Yard knows the format, not the app.

**The index ("drift index v1")** is UTF-8 with LF line ends, one file per workspace, `<workspace id>.tsv`. Lines that start
with `#` are headers (`# drift index v1` first, `# workspace:`, `# id:`, `# written:`, `# columns:`; others are ignored).
Every other line is a row of seven TAB-separated fields `state kind path blob size modified note`: `state` is `live`,
`trash` or `version`; `kind` is `file`, `dir` or `native` (a page or task list: no stored file, its content is in the app's
database); `path` is `/`-separated inside the workspace; `blob` is a path relative to the storage folder (empty for `dir`
and `native`); `size` in bytes; `modified` RFC 3339 UTC; `note` free text. In `path`, `note` and the workspace name a
backslash, TAB, LF and CR are written `\\`, `\t`, `\n` and `\r`. A version other than 1 is refused with a plain sentence
(`reason`: "…in a newer format than this version of Yard reads"). A damaged row is counted and skipped, never fatal.
Real samples and how they were made: `backend/internal/backups/testdata/names/README.md`.

**The index is untrusted input.** A `path` is used only when every part is a real name (no empty part, `.` or `..`, no
NUL, not absolute); a `blob` only when it is a clean relative path with no `..`, no NUL, no restic wildcard (`* ? [ \`)
and it is only ever joined below the storage folder. A row that fails is listed as not restorable and left out of
downloads and restores, and the job's log says so. Index file names in the repository must be `<id>.tsv` with an id of letters, digits, `_` or `-`.

**Where it is read from.** The index files are read out of the snapshot (`restic ls` of the index folder, then
`restic dump` of each `<id>.tsv`) the first time a restore point is asked for, and kept under
`/srv/yard/backup-cache/names/<destination id>/<snapshot id>/`. A snapshot never changes, so an entry never goes stale. The
cache is bounded: at most 1 GiB and 30 days; a read refreshes an entry's age and the least recently used go first (the
entry just written never does). An answer from the cache runs no command. Only apps with `source = app:<slug>` and the
label take part.

`GET /api/yard/backups/destinations/{id}/restore-points/{snapshot}/names` →
`{"available": bool, "reason"?: "<plain words>", "workspaces": [{id, name, written, files, bytes, damaged?}], "intoApp"?: {"available": bool, "reason"?: "<plain words>"}}`.
`intoApp` is present when the restore point is of a suite app Yard manages: `available` is true when the app's running
container carries `yard.backup.restore` and `GET /api/suite/info` answers `"restore": 1` or more; otherwise one plain
`reason` ("Start Drift first.", "Update Drift to use this.", "Drift is not answering just now.") and the choice is shown
unavailable. For an app that is not a suite app, or that has no names, the part is absent. It is asked fresh on every call
(a label read and one loopback request); the names themselves come from the cache.
`files` and `bytes` count the live files. `available` is false with no `reason` when the app publishes no index (or the
restore point is not an app's), and with a one-sentence `reason` when it does but this restore point has none (made before
the app wrote one) or it is in a newer format. Workspaces whose index cannot be read are left out.

`GET …/names/list?workspace=<id>&dir=<path>&trash=0|1` → `{"entries": [{name, kind, path, size, files?, modified?, note?, restorable}], "total": n, "truncated": bool}`:
the direct children of `dir` (empty for the top), folders first, then by name without regard to case. For a folder `size`
is the sum of the files under it and `files` their count; folders that only exist because a deeper path names them are
listed too. `native` entries are listed with `restorable: false`, as are files whose `blob` is unsafe. With `trash=1` the
trashed files are listed under their original paths (`note` is when they were deleted). `version` rows (older versions of a
file) are **not shown**. At most 5,000 entries are returned (`truncated`, `total` say so). One pass
over the cached file answers (about 0.1 s for a 400,000-row, 64 MB index; measured). `400` for a `dir` that is not a safe path, `404` for an unknown workspace or restore point.

`GET …/names/download?workspace=<id>&path=<path>&trash=0|1` (with the Authorization header; the page uses the link
above with `names: true`): a file is **streamed straight from the snapshot**
(`restic dump`, never held in memory or written to disk) under its real name, `Content-Disposition: attachment` with the
name encoded as RFC 6266 asks (`filename*=utf-8''…`, control characters turned into `_`); the headers are sent with the first
byte, so a file restic cannot find is still an ordinary error answer. A folder is a zip with the real tree (empty folders and
modified times included): the blobs it needs are restored into `/srv/yard/backup-cache/restore-tmp` with one
`restic restore --include-file` call per batch, streamed into the zip and removed. A batch is as big as the scratch disk
allows (free space minus 64 MiB, at most 8 GiB); a single file larger than that is refused with a plain sentence before
anything is read (`400`). A page or task list cannot be downloaded (`400`, "…come back with a full restore of the app").
A file whose stored bytes are not in the restore point is left out of the zip and named in `Could not be read back.txt`
inside it. Audited as `backups.download`.

`POST /api/yard/backups/restore/names` `{destination, snapshot, workspace, paths: […], trash?, target, appName?}` → `202 {"jobId"}`
(kind `backup.restore`, resource `backup-restore:<destination id>`). `paths` are files and folders inside the workspace
(1 to 1000); `target` is validated exactly like the target of `restore/files` (an absolute, clean folder, not `/`, no
wildcards). The files and folders are written below `target` under their real names and tree, through `internal/hostfs`
(inside the host root, one audit record for the whole run); a name that exists is never replaced or merged: it gets
" (2)", " (3)" (before the extension of a file). Modified times of files and folders come from the index. **Containment:** a run opens one `os.Root` on the nearest folder that existed before it (a `target` that is itself a link is refused) and does every create, chown and chtimes through it, relative to that folder, so a folder swapped for a link while the run goes on cannot send root's writes elsewhere; the run also refuses to create below any link it finds. **Owner:** everything the run creates (the target folder and
its missing parents, subfolders, files) is given the owner and group of the nearest folder that existed before the run (the
folder the files land in, or its nearest existing parent), so people who can open that folder over the network can open the
files; a folder or file that existed is never touched. Where the change is refused (Yard not running as root, a filesystem
without owners) the files stay as written and the run's audit record says how many. **There is no
"back in place" for names**: the files' place is inside the app's storage under hash names, and putting a file back there
needs the app. The person restores to a folder and adds the files to the app, or restores the whole app with `restore/app`.
The job's log says in plain words what it wrote ("Wrote 6 files (793.1 KiB) and 3 folders into /mnt/restored. Nothing that
was there was replaced."; singular and plural are right, "1 file", "1 folder"), and what it left out: pages and task lists ("2 pages and task lists. They come back when you restore all of Drift."), and
entries whose name or stored file could not be used safely. Files whose stored bytes are missing from the restore point are
counted, named and fail the job after the rest was written. Audited as `backups.restore.names`.

### Back into the app

`POST /api/yard/backups/restore/names/into-app` `{destination, snapshot, workspace, paths: […], trash?}` → `202 {"jobId"}`
(kind `backup.restore`, resource `backup-restore:<destination id>`; admin only). `paths` are files and folders inside the
workspace (1 to 1000), checked like the names restore's. The names are `workspace` and `trash` as in `restore/names`, not
`ws` and `state`. The job:

1. checks again that the app can take files (the same check as `intoApp`; the job fails with its reason otherwise);
2. expands the chosen folders to their **file rows** from the cached index (each file once); `dir` rows are not sent and
   `native` rows (pages, task lists, whiteboards) are only counted; entries whose name or blob is unsafe are left out and counted;
3. works in **batches of at most 1000 rows and 900 KB of request body (the app refuses over 1 MB)**: `POST <base>/plan {workspace, rows}` (the rows as the index has them:
   `state kind path blob size modified`), then for every distinct blob of a row with `need: true` a
   `PUT <base>/blob?workspace=&blob=` whose body is the file: files under 64 MB are read back **a group at a time** (at most 500 files
   and 256 MB) with one `restic restore --include-file` into the scratch folder, as restore to a folder does, and streamed from there
   (a `restic dump` per file costs one repository opening each, about 0.7 s on a local repository, which made 2,000 small files take
   half an hour); a file of 64 MB or more is `restic dump` **streamed through a pipe** (never a copy in memory or on disk), and so is
   any file of a group that could not be read back (no room in the scratch folder, restic failing). Then `POST <base>/apply` with the rows that are to be restored (rows the plan called `same` or `refused`, and rows whose
   bytes could not be sent, are not applied). The bytes are applied at once because the app collects what is not applied in 24 hours;
4. treats a failed dump, a `413` (no room), a `422` (the bytes did not hash to the blob) or any other answer of one PUT as that file
   failing, not the job; a `404` (the workspace is gone) ends the run with "This workspace is no longer in Drift. Copy the files
   to a folder instead."; an answer with the wrong number of rows ends it with "Drift answered in a way Yard cannot read".

Every call goes to `127.0.0.1:<the app's published port>` with `Authorization: Suite <push key>`; the proxy answers
`/api/suite/restore/*` `404` on public names like the other push routes. There is no overall timeout beyond the job's own; cancelling
the job cuts the request and the dump. **The log**, in plain words with right plurals: "Putting back 5 files into Drift." at the
start; at the end "Put back 4 files into Drift.", "1 file was already there and was left as it is." / "3 files were already
there and were left as they are.", a line for each file that got a new name (“Budget.xlsx” came back as “Budget (2).xlsx” because another
file has that name now.; 20 at most, then "and 6 more came back under a new name."), "Left out 3 pages and task lists. They come back
when you restore all of Drift.", entries left out as unsafe, each file the app refused (“x” was not put back: <the app's reason>; 20 then "and N more"), and each file
that could not be read or sent (“x” could not be put back: …). **Everything the app answers (names, reasons) is untrusted text**:
control and invisible characters are removed, a line is one line, a name is cut at 120 and a reason at 200 characters. The job fails
only for files Yard could not read or send (their count is the error: "2 files could not be put back"); a refusal by the app is a
note in the log. It also fails when the choice holds nothing that can be put back as a file (only pages). **Audit:** one record per run,
`backups.restore.into-app`, target the app's slug, detail the destination, snapshot, workspace, counts (`chosen`, `restored`,
`alreadyThere`, `renamed`, `notPutBack`, `failed`, `leftOut`) and the error if the run ended in one; written when the run ends.
On the example box (`YARD_HOST=fake`) an in-memory stand-in answers the contract (`FakeSuite`).

The commands run (through the local runner, argv only): `restic … ls <snapshot> <index folder>`,
`restic … dump <snapshot> <index folder>/<id>.tsv`, `restic … dump <snapshot> <storage folder>/<blob>` (a download, or a blob sent into the app),
`restic … restore <snapshot> --target <scratch>/names-<n>/files --include-file <scratch>/names-<n>/include.txt`.

## Coverage

`GET /api/yard/backups/coverage` → `{"items": [{kind, ref, name, jobs, jobIds, covered, ignored}], "uncovered": 2}`: (`jobIds` are the ids of the same jobs, in the same order) every app and
known folder, with the enabled jobs that include it (a folder inside a backed-up folder is covered). An app item also
has `files` and `uses` (`[{path, name}]`): the Yard folders that are the app's own files (in its backup unless the
job says `skipFiles`) and the other Yard folders it uses (never in its backup). A folder item that is an app's own
files has `owner` (the app's slug): it is covered by the jobs that back up that app with its files, the editor offers it
with the app and not as a folder, and it is not counted in `uncovered`.
`PUT …/coverage/ignored` `{kind: "app"|"folder", ref, ignore}` is "that's fine" (and undoing it); answers the new coverage.
"Add" is an edit of a job.

## Recovery key and new boxes

`GET /api/yard/backups/recovery-key` → `{key, confirmedAt, cloudDestinations, warning}`. The key is the secret key as 55
characters in groups of five with a checksum (typos are caught). Audited (`backups.recovery_key.view`), never cached.
`POST …/recovery-key/confirm` records that the person saved it.

On a new box (the wizard's "Restore from a Yard settings backup"), an admin:

1. `POST /api/yard/backups/recover/list` `{recoveryKey, destination: {kind, config, credentials, repoPassword?}}` →
   `{"restorePoints": […]}`, the settings restore points. Nothing is stored. A wrong key is `422`.
2. `POST …/recover/stage` `{recoveryKey, destination, snapshot}` restores the snapshot into `/srv/yard/restore-pending/`
   (not over the running system) and answers `{"restartRequired": true, "canRestart": bool}`.
3. `POST …/recover/restart` restarts Yard (`202`); at start, before the database opens, Yard swaps the staged database in,
   writes the recovery key as the new `secret.key` and restores the app directories that are not on the box yet. The old
   database and key are kept as `pb_data.before-restore-<time>` and `secret.key.before-restore-<time>`. Host files of the
   snapshot (users, Samba, fstab) stay in `restore-pending/files/` (`restored.json` marks them) until the host step has run.

**The host step** runs a few seconds after that start (`internal/server/restored.go`), once, and is audited as `settings.restore`:

- *People:* each person in the restored database whose Linux user is missing gets one (`useradd`, role, sudo, SSH keys). The Linux password comes back from that person's own line of the backed-up `/etc/shadow` (`chpasswd -e`, hash on stdin) when it is a usable hash. Samba is marked pending: an admin gets their Samba user at the next sign-in, anyone else needs a new password set on the People page. The person carries the flag "restored" until the next scan. A user that already exists is left as it is. The backup's `/etc/passwd`, `group` and `shadow` are only read, never copied over the box's.
- *Disks:* a recorded disk that is missing but whose filesystem UUID matches a present disk gets that disk's serial; Yard's fstab block is rewritten from the records (all `nofail`); present, managed disks are mounted. The others stay known and wait.
- *Shares:* the Samba config is generated from the restored shares.
- The staged files, which hold password hashes, are deleted afterwards.
- *Apps:* the app directories come back as definitions only. Yard does **not** start them: an app started now would create empty data (and an empty database) that the restore of its data would then have to replace. Each app shows as not running; restoring it from the Backups page (`restore/app`) puts its files and database back and starts it.

**A restore that fails** is tried once. If the swap fails (or a start began it and never finished), Yard undoes what it did, moves the staged folder to `restore-pending.failed-<time>` with a `failure.json` saying why, and starts normally; nothing staged is deleted. The next start adds an Activity entry (level failed, linking to `/backups`) and a notification, once.

## Realtime topic `backups`

Sent to admins only (checked when the message is sent, as for `alerts` and `activity`). Every message is
`{"kind": "run" | "job" | "destination", "id": "<record id>", "jobId": "<backup job id or empty>", "status": "<new status or empty>"}`.
It only says what changed; the page fetches the state again through the endpoints above.

- `run`: a run record is created (`status` `running`) or saved (`waiting`, `succeeded`, `warning`, `failed`, `cancelled`); `jobId` is its job.
- `job`: a job is created, changed (including its schedule, sources and the settings job) or deleted; `jobId` equals `id`, `status` is empty.
- `destination`: a destination is created, changed, measured or deleted (`status` empty); a test finishes (`status` `ok`, `unreachable` or `error`); a USB destination's disk is plugged in or removed (`available`, `unavailable`, found by the scheduler's look every minute); `jobId` is empty.

## Where it is stored

`destinations`, `backup_jobs`, `backup_runs`, `backup_ignored` and `backup_state` (migration 017). `secrets` (cloud keys, SSH
key) and `repoPassword` are sealed hidden fields. Job kinds: `backup.run`, `backup.check`, `backup.restore`.
