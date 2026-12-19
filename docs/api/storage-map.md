# Storage map

One read model answers "what is on each disk and is it safe?" for the Disks page (the list and its side panel),
Overview's "Your data" card, an app's Data rows and Backups' "Not backed up" and "Skipped" lists (there is no separate map
page). Code: `backend/internal/storagemap`; `Build` is a pure function of the disks,
folders, apps' paths, shares, coverage and job states, so every screen shows the same facts.

`GET /api/yard/storage/map` needs a signed-in admin (`401` without a token, `403` for anyone else). It reads the last
measured sizes and walks nothing.

```json
{ "disks": [{
    "serial": "sda", "name": "data", "role": "data", "use": ["files"],
    "bytes": 8000000000000, "free": 5000000000000, "attached": true, "mounted": true,
    "parts": [{
      "kind": "app", "role": "data", "ref": "drift", "label": "Drift", "apps": ["Drift"],
      "path": "/mnt/data/apps/drift/storage", "bytes": 910000000000,
      "backup": { "state": "covered", "jobs": ["Daily"], "last": "2026-11-08T03:00:00Z" } }],
    "ifLost": "Drift's files come back from last night's backup." }],
  "summary": { "sentence": "Everything that matters is backed up.", "worst": "covered" } }
```

## Parts

A part sits on the disk whose mount is the longest prefix of its host path (the system disk is mounted at `/`). A disk
that is away keeps its recorded mount, so its parts stay on it.

- `kind: "share"`: a folder that a share serves; `label` is the share name (the UI adds a "shared" tag) (the first by name when several share it).
- `kind: "folder"`: any other folder; `label` is its name. `apps` lists the apps that use it. An app's bind mount inside a
  folder is not a part of its own.
- `kind: "app"`: the app's other bind mounts on this disk, one part per (app, disk, role); `role` is `files` for binds the app's `yard.files` label names (bulk files) and `data` for the rest (state, and every bind of an app without the label), so an app can have both on one disk. An app whose files path lies inside a bind instead of being its own bind (its `yard.files` label, or for a catalogue app the catalogue's files path; an app installed on the system disk keeps its files in its app data folder) gets the host subfolder as its own `files` place on that disk, and the `data` part reports the bind's size without it (never negative; `null` while either is unmeasured); `ref` is the slug and `bytes` the sum
  of the measured sizes, `null` while any of them is unmeasured. `path` is the first of the paths. Only mounts Yard
  measures count: under a data or backup disk, or `/srv/yard/apps/<app>/...` on the system disk (see folders.md).
- An app that owns only part of a files bind other apps share (the `yard.files.owned` label, [apps.md](apps.md#post-apiyardappsanalyze)) is not shown with the whole bind. Its owned folder (the host path through the bind that holds it) is the app's `files` place, and the bind itself is not counted for the app. When that folder lies inside a Yard folder (Reel's `media` and SABnzbd's `usenet` inside the folder "Media stack"), the part is kept instead of dropped and carries `inFolder: { "id", "name" }` naming the folder. Such a part is never added to the disk's accounting: its bytes are already in the folder's, so "other" subtracts the folder only, and `ifLost` and the summary name the folder, not the part again. Its `backup` is the app's, or the folder's when the app has none (files in a folder a job includes are backed up with it). Outside a Yard folder the owned path is an ordinary `files` part. An app part inside a folder without the label is still dropped.
- `kind: "other"`: on a mounted disk, used space minus the known parts (left out when nothing is left, never negative).
  `label` is "Ubuntu, Docker and other files" on the system disk and "Other files" elsewhere; `backup.state` is `none`.

`bytes` is `null` for a folder not yet measured. Then the part also has `state` (`measuring`, `pending` or `failed`) and,
when it failed, `error` (see "How a size stands" in folders.md); a measured part has neither. Reading the map starts
measuring paths that have no size yet, at most once every 30 seconds. Parts are ordered biggest first (unmeasured as 0), `other` last.
`free` is 0 for a disk without a usage reading.

An app part inside a folder in the JSON (`inFolder` is absent on every other part):

```json
{ "kind": "app", "role": "files", "ref": "reel", "label": "Reel", "apps": ["Reel"],
  "path": "/mnt/data2/media-stack/media", "bytes": 500000000000,
  "inFolder": { "id": "f9", "name": "Media stack" },
  "backup": { "state": "covered", "jobs": ["Daily"], "last": "2026-11-08T03:00:00Z" } }
```

## Backup state

`backup.jobs` are the names of the enabled jobs that include the part; `last` is the newest success among them
(`null` when none ran). `state` is, in this order:

1. `skipped`: marked "that's fine";
2. `uncovered`: in no job;
3. `failing`: any covering job's status is `failed`;
4. `stale`: the newest success is older than twice the interval (24 hours for daily and custom schedules, 7 days for weekly;
   the longest among the covering jobs), or there is none yet;
5. `covered`;
6. `none`: only for `other`.

## Sentences

`ifLost` groups parts by the time of each part's last successful backup, even when a job is stale or failing.
Parts with the same time label share a sentence, in the order they appear on the disk.
The last sentences say what is lost and what is lost by your choice. The time reads
"last night's backup" (a success in the last 18 hours that started between 22:00 and 06:00 server time), "today's backup",
"yesterday's backup" or "the backup from N days ago". Names: "Drift's files", "the Family share", a folder's name.
A disk with no parts of note says "Nothing Yard manages is on this disk."

`summary.sentence` is "Everything that matters is backed up." (plus "Media is not, by your choice." for skipped parts), or
names up to two of the worst problems: "Harbour's files and Lighthouse's files are not backed up.", "Drift's files have not
been backed up for 3 days.", "The Daily backup is failing." More than two read "A, B and 3 more". `summary.worst` is
`covered`, `stale`, `failing` or `uncovered`, in that order of seriousness.

## Not done

- No cache: the map is computed on every request. Add one with an invalidation when the inputs change if it shows up in a profile.
- An app that binds a folder's parent (not the folder) counts its bytes in its own part and in the folder's.
- Disk-level rules for growth, "next to this disk" and the move plans are not part of this model yet.
