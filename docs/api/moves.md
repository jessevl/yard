# Moves

A move copies files between disks: a copy in from a disk (a USB backup into a folder), a folder moved to another disk, or
an app's files or its state moved to another disk. It runs `rsync` on the host in a systemd unit, so a Yard restart or update does not
stop it. Every move is planned first, checked after, and never deletes its source: removing the old copy is its own
confirmed step. Code: `backend/internal/moves`. The collection is `moves`. How moves run: [architecture.md](../architecture.md#moves-between-disks).

Every endpoint needs a signed-in admin (`Authorization: <token>`): `401` without one, `403` for anyone else. Errors are
`{ "message": "…" }`: `400` invalid, `404` unknown, `409` not possible right now.

## The move object

```json
{ "id": "k3j9x0a1b2c3d4e", "kind": "copy-in", "sources": ["/mnt/usb/Photos"], "destination": "/mnt/data1/Media",
  "sourceDisk": "WD-1234", "destDisk": "ST8-5678", "app": "", "folder": "<folder id>",
  "options": { "verifyChecksum": true, "lowPriority": true },
  "plan": { "…": "see below" },
  "state": "running", "phase": "copy",
  "progress": { "bytes": 2345678901234, "rate": 149000000, "percent": 29, "files": 1234567, "etaSeconds": 15665, "updatedAt": "…", "item": 0, "inflight": true, "logOffset": 0, "done": 0 },
  "report": null, "error": "", "unit": "yard-move-k3j9x0a1b2c3d4e.service", "actor": "user:abc",
  "created": "…", "started": "…", "finished": null,
  "pairs": [{ "src": "/mnt/usb/Photos", "dst": "/mnt/data1/Media/Photos" }] }
```

- `kind`: `copy-in`, `folder`, `app-files` or `app-state`.
- `state`: `planned` (a dry run, not started), `queued` (waiting for its disks), `running`, `paused`, `verifying`,
  `switching` (an app's last pass, stop and switch), `done`, `failed`, `cancelled`.
- `phase`: `prepare`, `copy`, `copy-again`, `stop-app`, `last-pass`, `verify`, `switch`, `finish` or `done`. Copy in:
  prepare, copy, verify. Folder: prepare, copy, copy-again, verify, switch (a folder with repoints: the phases of an app move). App files and app state: prepare, copy, copy-again, stop-app,
  last-pass, verify, switch. **The check runs before the switch** for an app (the app is still stopped), so a live app's own
  writes cannot make it fail; if it fails, the app starts again on its old files.
- `pairs`: where each source lands. A folder move copies its one source's contents into `destination`; the others put each
  source in a folder of its own name under `destination`.
- `progress` is stored on the record at most every 5 seconds and published on the `moves` topic. `percent` covers all
  sources. `item`, `inflight`, `logOffset` and `done` let Yard find a pass again after it restarts.
- `report` (null until something ran): `copiedBytes`, `copiedFiles`, `verified`, `verifyMode` (`checksum` or
  `size-and-time`), `differences` (up to 1000 of `{path, flags, kind}`; `kind` is `missing`, `content`, `metadata` or
  `link`) and `differenceCount`, `warnings`, `seconds`, `averageRate`, `appStopped`, `switchedAt`, `rolledBack`,
  `repairing`, `sourceRemoved`, `removing`, `removeError`, `freedBytes`, `noOldCopy`, `sourceReused` (with `reusedBy`, `reusedAt`: a later move took this old copy back into use, see "Moving back onto a kept copy").

## The plan

```json
{ "items": [{ "source": "/mnt/usb/Photos", "dest": "/mnt/data1/Media/Photos", "files": 4501220, "bytes": 7894514327552, "conflicts": 0, "totalBytes": 7894514327552 }],
  "files": 4501220, "bytes": 7894514327552, "conflicts": 0, "totalBytes": 7894514327552,
  "disks": [{ "serial": "ST8-5678", "name": "data1", "kind": "HDD", "size": 8000000000000, "freeBefore": 7000000000000, "freeAfter": 0, "freeAfterRemoval": 0, "role": "destination", "fits": false }],
  "estimateSeconds": 52630, "appStops": [], "confirmName": "Photos", "problems": ["data1 does not have the room: …"], "reuses": [], "notes": [],
  "ok": false, "expires": "2026-11-09T12:30:00Z" }
```

The plan is `rsync --dry-run --stats` per source, run directly through `hostexec`. `files`, `bytes` and `conflicts` are what
the copy would send: new files and files that exist at the destination and differ (`conflicts` is a lower bound: rsync's
totals do not separate hardlinks). `freeAfter` is what is free once the copy is done (the source disk loses nothing yet);
`freeAfterRemoval` is what the source disk gets back once the old copy is removed. `estimateSeconds` is "about": the bytes
at a fixed rate for the slower disk's kind (HDD 150 MB/s, SSD and NVMe 400 MB/s, USB 100 MB/s). `appStops` names the apps
the move stops; `repoints` lists, for a folder move, the apps that use the folder and are pointed at the new place
(below); `useFolder` (`{id, name}`) is set when an app move is refused because the files are in a folder Yard lists: that folder's
move is the safe way. `confirmName` is the word to type to remove the old copy. `rsyncMissing` is true when the host has no rsync: `problems` then holds one plain line and no dry run ran past the first. `ok` is false while `problems` is not empty (no
room, an unreadable source, a destination that already has files for a folder or app move, files that others use too, an app
Yard cannot point at the new place).
A plan can be started for 30 minutes (`expires`); after that, plan again.

A destination folder that already has files is a problem. For an app move the words are "<path> already has files that Yard
did not put there. Move or remove them first, then plan again."; for a folder move or a copy-in, where the person picks
the place, "<path> already has files in it. Choose an empty place." The one exception is below.

### Files that others use too

An `app-files` or `app-state` plan is refused (a problem, so `ok` is false and Start answers 409) when anything other than the
moved app uses one of its source paths, meaning a path that is the same, inside it or around it (an ancestor):

- another app that mounts it, as Docker says (the host's root bind `/` of Yard itself never counts);
- a folder Yard lists (other than the app's own placement under `apps/<slug>`), with its shares and backups named;
- a backup job that lists the path itself.

The words: "Radarr, Jellyfin and 4 more use these files too. Move the folder "Media stack" instead: Yard points every app that
uses it at the new place." When a folder holds the files, `plan.useFolder` names it. If Docker cannot be asked the plan is
refused with `409` rather than guessed.

### A folder move that points apps at the new place

A `folder` plan classifies every app Docker says mounts the folder against its absolute path. An app that mounts the folder or
something inside it is **repointed**: `plan.repoints` is `[{ "app": "<slug>", "name": "Radarr", "mounts": [{ "service", "target",
"from", "to" }] }]`, `to` being the new place plus the same remainder, and `appStops` names those apps. An app that mounts
something around the folder ("Plex uses /mnt/data1, which holds this folder, so Yard can't point it at the new place.") or that
Yard does not manage is a problem. The repoints live in the plan on the record, so a move that Yard resumes has them.

With repoints the move has the phases of an app move: after `copy-again` it stops every repointed app (`stop-app`), runs the
last pass (without `--delete`: the allowlist permits that only into an app's files), checks, then switches. The switch asks
Docker again and refuses when an app that is not in the plan has started to use the folder; saves each app's compose file beside
the move's log (`compose.before.<slug>`); points the folder record at the copy; rewrites each app's mounts (read-only mounts
stay read-only), recreates each and waits for it to be healthy. If any step fails for any app, every compose file and the
folder record are put back, the apps are recreated on the old place and the move ends `failed` with `report.rolledBack`; the old
copy is untouched. A pause, cancel or failure before the switch starts the stopped apps again. Each app's switch is audited as
`move.switch` with `folder` and `app`, then the folder's.

### A files folder the app has not made yet

An app creates some files folders only when its first file arrives (a Lighthouse with no books, a Harbour with no mail). For
an app-files move (the split and the move back included) whose source is the app's known files path (a `yard.files` path, or
the catalogue's split path) inside a bind folder of the app that exists, a missing source is not an error. The plan marks the
item `missing: true`, shows 0 files and 0 bytes, runs no dry run for it and says in `plan.notes`: "<App> has no <folder> yet.
Yard makes the folder on <disk> and points <App> at it; nothing is copied." Any other missing source, and a missing parent bind
folder, is still `400` "is not a folder on this server".

The run skips the copy passes for it, makes the destination folder through hostfs (owner of the folder it would have been made
in, mode 0755), stops the app and does the last pass only if the source has appeared since (the app wrote its first file),
then checks (only a source that exists), switches, starts and waits for health as usual. When the source never appeared the
report has `noOldCopy: true`: nothing was left behind, and the removal answers `409` "Nothing was left behind."

### Moving back onto a kept copy

An app move (app-files or app-state) leaves an old copy behind until a person removes it. When the destination folder
is not empty, the plan allows it if it is exactly that kept copy: an earlier move of the same app is `done`, one of its
`sources` equals this destination folder, its report has neither `sourceRemoved` nor `removing`, and it is not `sourceReused`.
The plan then lists it in `reuses` (`{path, moveId, date, message}`; the message reads "<path> holds the copy Yard kept from
the move on <date>. Yard brings it up to date and the app uses it again.") and `ok` stays true. Every copy pass into it runs
with `--delete`, so files gone from the source do not linger; the check runs as usual.

Once the app has switched onto the copy, the earlier move's report gets `sourceReused: true`, `reusedBy` (the new move) and
`reusedAt`, and `move.reuse-source` is audited. From then on its `remove-source` and confirmation answer `409` "That copy is
in use again by <App>: it is not an old copy any more." A new move that rolls back, fails or is cancelled before the switch
does not mark anything: the app still runs from the other place and the earlier copy is still an old copy, only fresher.
The new move has an old copy of its own, with the usual typed removal.

## Endpoints

| Request | |
|---|---|
| `POST /api/yard/moves/plan` | Body below. Checks the request, runs the dry runs, records a move in `planned` and returns it with its `plan`. Audit `move.plan`. `400` for an invalid request, `409` for a disk that is not mounted. A plan with problems is still returned (`ok: false`). |
| `POST /api/yard/moves/rsync/install` | Installs `rsync` on the host with `apt-get` as a job (`move.rsync-install`), for a plan with `rsyncMissing: true`. `202 { "jobId" }`. Audit `move.rsync-install`. |
| `POST /api/yard/moves` `{ "plan": "<move id>" }` | Starts a planned move: `queued`, and it runs when its disks are free. `202` with the move. `409` when the plan expired, was started, has problems, or a disk is missing. Audit `move.start`. |
| `GET /api/yard/moves` | Every move, newest first. A plan nobody started is dropped an hour after it was made (30 minutes after it expired). |
| `GET /api/yard/moves/{id}` | One move. |
| `POST /api/yard/moves/{id}/pause` | Stops the unit (rsync keeps its partial files); the move goes to `paused`. `409` unless it is copying or checking, and while an app the move stopped is down (cancel, or wait). `202`. Audit `move.pause`. |
| `GET /api/yard/moves/browse?disk=<serial>&path=<rel>` | The child folders of `path` (default the disk's top) on a mounted, recorded disk: `{ "disk", "path", "folders": [{ "name", "entries" }], "truncated" }`. `entries` is how many files and folders are directly inside, not a size (the plan gives sizes). Sorted by name, at most 500, links and `lost+found` left out. `400` for `..`, a path that leaves the disk or an unknown disk, `404` for a missing folder, `409` for a disk that is not mounted. |
| `POST /api/yard/moves/{id}/resume` | A paused move starts its pass again in a new unit of the same name (cheap: rsync skips what is there). A failed move whose check listed differences runs a repair pass (below), then checks. `409` for anything else, or a missing disk. `202`. Audit `move.resume`. |
| `POST /api/yard/moves/{id}/cancel` | Stops the unit and ends the move as `cancelled`. The source is untouched; `report.warnings` says what was copied and where the partial copy stays. A waiting or paused move ends at once. `409` once it ended, and while an app is being switched. An app the move stopped starts again. `202`. Audit `move.cancel`. |
| `POST /api/yard/moves/{id}/remove-source/confirmation` `{ "name" }` | Checks the typed name (`confirmName`, the last segment of the first source, case sensitive) and returns `{ "token", "expires" }`. The token lives 10 minutes, works once and is bound to this move. |
| `POST /api/yard/moves/{id}/remove-source` `{ "confirm": "<token>" }` | Removes the old copy in the background: `202` with `report.removing`; then `report.sourceRemoved` and `freedBytes`, or `removeError`. Audit `move.remove-source`. |

`POST /api/yard/moves/plan` body:

```json
{ "kind": "copy-in" | "folder" | "app-files" | "app-state",
  "sources": ["/mnt/usb/Photos"],
  "destFolder": "<folder id>", "subpath": "optional/inside",
  "destDisk": "<serial>", "destPath": "Backups/Drive",
  "folder": "<folder id>", "app": "<slug>",
  "options": { "verifyChecksum": true, "lowPriority": true, "newFolder": "Drive backup" } }
```

- **copy-in:** `sources` are folders on one mounted, recorded disk. The destination is `destFolder` (a folder; the media
  tree is a folder too) with an optional `subpath`, or `destDisk` and `destPath` (relative to the disk; under `srv/` on
  the system disk). With `destDisk`, `options.newFolder` registers a folder at the destination when the move starts. The
  source is never changed.
- **folder:** `folder` and `destDisk` (and `destPath`, default the folder's own path). Copy, copy again, check, then the
  folder record points at the new place, so shares and backups follow it (`OnSwitched` rebuilds the Samba config). An app that
  mounts the folder is pointed at the new place too (see below). The destination must
  be empty or missing.
- **app-files:** `app`, `destDisk` (a data disk, or the system disk) and optionally `sources`. Only files move: the app's binds onto
  a path its `yard.files` label names. With no `sources` Yard takes every files bind that is not on the destination already
  (`400` "keeps no separate files folder" when it has none: `./data` and other state stay, Move app data moves them); for an app that
  labels its files, a state folder named in `sources` is `400`; an app without the label cannot be told apart, so the folder
  named is moved as asked. While `/srv/yard/apps` is bound from a disk, a path under it is on that disk, and a destination on
  the system disk is `409` (it would be the source). They land
  in `<mount>/apps/<slug>/<name>` (`/srv/yard/apps/<slug>/<name>` on the system disk). Files can go to any mounted disk for files
  other than the one they are on, the system disk included. **Back into the state (the reverse of the split):** for an
  app that labels its files, when `destDisk` holds the state bind that carries the files' container path (usually the
  system disk, whose `./data` then holds the files again), the destination is the folder that path maps to through the state
  bind (`/srv/yard/apps/drift/data/storage`), `plan.items[].dest` and `pairs[].dst` say so, and the switch takes the separate
  files bind out of the compose file (`compose.RemoveMount`) so a disk never has two mounts for one app. The `yard.files`
  label stays, so a later split still knows the path. That folder is usually the split's kept old copy: empty, or reused as
  described below. Rollback restores the compose file. The typed removal of this move's old copy removes the folder on the
  Files disk, never the app folder. The app runs through the first two
  passes, stops for the last pass (`--delete`), is checked, then Yard rewrites the bind source in its compose file
  (`compose.AddMounts`), recreates it and waits up to 3 minutes for health. If the app is not healthy, the old compose
  file goes back, the app is recreated on its old files and the move fails with `report.rolledBack`. The source is intact
  either way.
  **Files still inside `./data` (a split).** A suite app (Harbour, Drift, Lighthouse) can keep its files there. The
  files then have no bind of their own: the catalogue's files path (`/app/pb_data/storage`) sits inside `./data:/app/pb_data`. With
  no `sources` Yard takes the host folder that path maps to (`/srv/yard/apps/drift/data/storage`; naming it in `sources` is the
  same), and the files land in `<mount>/apps/<slug>/<last segment>` like a fresh install's. `400` "keeps no separate files
  folder" when the app is already split. At the switch Yard writes into the compose file, with the same writers a fresh install
  uses, a long-syntax bind from the new folder to the container path (`create_host_path: false`) and the `yard.files` label;
  the `./data` bind stays and Docker mounts the nested target over it. It then lists the folder `<App> files` (a failure there
  is a `report.warnings` line, not a failed move). Rollback restores the compose file. The old copy stays in `./data/<segment>`;
  the word to type to remove it is that segment (`storage`), and removal empties that folder and keeps it, because it is the
  mount point of the new bind inside the running container (`hostfs.RemoveContents`, audited). `./data` and its other contents
  are never touched. `GET /api/yard/prebuilt` says when the offer applies: `placement.filesInState` is true.

- **app-state:** `app` and `destDisk`; `sources` is optional. The same flow as app-files (same phases, stop for the last
  pass, compose rewrite, recreate, health wait, rollback), for the part of an app that is not its files. State is every bind
  folder of the app that sits below its app folder on a disk (`/srv/yard/apps/<slug>/...` or `<mount>/apps/<slug>/...`) and
  that its `yard.files` label does not name; the app's folder itself (the compose file lives there) and folders that belong
  to something else (a share, a linked folder) are never state. With no `sources`, every state folder that is not already on
  `destDisk` moves; named `sources` must be among them. `destDisk` must be mounted, a data or system disk and in use for
  apps (`use` has `apps`), else `400`. The state lands in `<mount>/apps/<slug>/<name>` (`/srv/yard/apps/<slug>/<name>` on
  the system disk), so moving it back to the system disk restores the layout of a fresh install. `400` when the state is
  already on `destDisk` or the app keeps none in a folder Yard can move. The word to type to remove the old copy is the
  folder's name (`data`).

Removing the old copy is allowed only for a `done` move of kind `folder`, `app-files` or `app-state` whose check passed, only while the
folder or the app uses the copy, only while nothing else points at, inside or around a source (no app, no folder record, share or
backup; `409` naming what still does, checked again when the removal runs, and refused when Docker cannot be asked), and only on the move's own `sources` (for a split, only the contents of the source folder). It refuses `/`, a disk's mount point, a top-level
directory and a path that holds the copy, and goes through `hostfs` (audited).

## Repair after a failed check

"Copy these again" (resume of a failed move) does not copy everything again. It runs one copy pass per source with
`--checksum --files-from=/srv/yard/moves/<id>/repair.list`: the files the check listed (`report.differences`, relative to
the source), read by content on both sides. Yard writes `repair.list` through `hostfs` before each pass; `report.repairing`
is true until the next check starts. If the check found more files than the report keeps (1000), the list is not whole, so
the pass is `--checksum` over the whole source instead. Then the check runs again. `hostexec` allows `--checksum` and
`--files-from` on copy passes only, and `--files-from` only for a move's own `repair.list`.

## One move per disk

A disk (source or destination) holds one running move at a time; a second waits in `queued` and starts in order. While a
move is queued, running, checking or switching on a disk, `POST /api/yard/disks/{serial}/eject`,
`DELETE /api/yard/disks/{serial}` and `PUT /api/yard/disks/{serial}/use` answer `409` naming the move.

## How it runs

- A pass is `systemd-run --unit=yard-move-<id> --collect [--property=Nice=10 --property=IOSchedulingClass=idle]
  --property=StandardOutput=append:/srv/yard/moves/<id>/log --property=StandardError=append:/srv/yard/moves/<id>/log --
  /usr/bin/rsync …` through `hostexec`, whose allowlist pins that shape. Copy: `-aHAX --numeric-ids --info=progress2
  --partial --no-inc-recursive --stats [--delete] <src>/ <dst>/`. Check: `-aHAX --numeric-ids [--checksum] --dry-run
  --itemize-changes --stats <src>/ <dst>/`. Plan: `-aHAX --numeric-ids --dry-run --stats <src>/ <dst>/` (run directly).
  `--stats` makes rsync end its output with a `total size is` line, the only proof in the log that the pass ran to the end.
- Yard follows the unit with `sysbus` `UnitStatus` and the log (the data directory is the same path in the container and on
  the host). A unit that is gone without that closing line is a pause, never a pass.
- When Yard starts, every move in `running`, `verifying` or `switching` gets its follower again: the unit is found by name.
  If the unit is gone and the pass did not finish, the move goes to `paused` with "Resume continues it".

## Realtime

Topic `moves`: the move object, whenever its state or phase changes and at most every 5 seconds while it runs. Admins only.

## Audit

`move.plan`, `move.rsync-install`, `move.start`, `move.pause`, `move.resume`, `move.cancel`, `move.switch` (a folder pointed at the copy, or an
app switched; with the bytes), `move.reuse-source` (an earlier move's old copy taken back into use; `by`, `app`, `path`), `move.remove-source` (with the paths and bytes). The host commands and unit stops it causes
are audited by `hostexec` and `sysbus` as usual; the files it makes and removes by `hostfs`.
