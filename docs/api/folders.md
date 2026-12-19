# Folders and usage

A folder is a named path on one disk that Yard knows about. Apps, shares and backups point at folders. The usage
view shows size per disk, folder and app, the largest folders and growth over time. Code:
`backend/internal/folders`. The collection is `folders` (`name`, `disk` relation, `path`); other features hold relations
to it.

Every endpoint needs a signed-in admin (`Authorization: <token>`): `401` without one, `403` for anyone else. Errors are
`{ "message": "…" }`: `400` invalid, `404` unknown, `409` not possible right now.

## The folder object

```json
{ "id": "…", "name": "Media", "disk": "<disk record id>", "diskName": "data2", "path": "Media", "abs": "/mnt/data2/Media",
  "available": true, "bytes": 1100000000000, "measuredAt": "2026-10-29T12:00:00Z", "apps": ["Jellyfin"] }
```

`path` is relative to the disk's mount point and never starts with a slash or climbs (`..`). `abs` is where it is on the
host. `available` is false while the disk is not mounted. `bytes` is null until measured; `state` then says why (see "How a size stands"). `apps` are the apps with a bind
mount inside the folder or containing it.

Rules: the disk must be a mounted data, backup or system disk; on the system disk folders live under `srv/`; names are
unique, up to 80 characters, without slashes; a folder cannot sit inside, or contain, another folder on the same disk
(their bytes would count twice).

## Endpoints

| Request | |
|---|---|
| `GET /api/yard/folders` | All folders, by name. |
| `POST /api/yard/folders` `{ "name", "disk", "path" }` | Makes the directory (`hostfs`, mode 0755) and the record. `201` with the folder. |
| `PUT /api/yard/folders/{id}` `{ "name" }` | Renames. The path does not change; moving data is not done here. |
| `DELETE /api/yard/folders/{id}` | Forgets the folder. **Never deletes files.** `409` while a share (`shares.folder`) or backup (`backup_jobs.folder`) still uses it. `204`. |
| `GET /api/yard/folders/{id}/history?range=30d\|1y` | `{ "range", "points": [[unix seconds, bytes], …] }` from `metrics.db` (scope `folder:<id>`, series `bytes`). |
| `GET /api/yard/storage/usage` | The usage view below. |
| `POST /api/yard/storage/usage/measure` | Starts a measurement in the background; `202 { "measuring": true }`. |

## The usage view

```json
{ "disks": [{ "id", "name", "mount", "used", "size" }],
  "folders": [ /* folder objects, largest first, unmeasured last */ ],
  "apps": [{ "slug": "jellyfin", "name": "Jellyfin", "bytes": 1100000000000, "paths": ["/mnt/data2/Media"], "places": [{ "path": "/mnt/data2/Media", "bytes": 1100000000000, "state": "measured" }], "measured": true }],
  "appsKnown": true, "measuring": false }
```

`apps` counts each app's bind mounts that are on data or backup disks, or under Yard's apps directory
(`/srv/yard/apps/<app>/...`) on the system disk; other binds such as `/var/run/docker.sock` are not app data. `places`
lists the same paths with their own sizes (`null` until measured) and `state`. (A path inside another of the same app's is
counted once; named volumes live under Docker's directory on the system disk and are listed on the Docker pages).
An app whose label `yard.files.owned` names folders inside a shared files bind ([apps.md](apps.md#post-apiyardappsanalyze)) lists those folders as its places (`"owned": true`, `files: true`; a folder not made yet counts as 0 bytes) and neither the bind in `paths` nor a place for it: `bytes` is the sum of its owned folders, so the shared tree is never added to the app twice. The owned folders are measured like any path (`measuring`, `pending`, `failed`).

## Measuring

A background pass walks every folder and app path (45 seconds after start, then every 6 hours, and on request), adding
up the files' apparent sizes (a file with several hard links under the path counts once, as `du` counts it), and records each folder's size in `metrics.db` (kept like other series: raw for two days,
then rolled up; 30 days at fine steps, a year at daily steps). Walking a large library wakes sleeping disks and takes
a while, so it never runs while a request waits.

A path that appears after a pass (a new disk, an app, a folder, files moved in) is measured soon, not at the next pass:
`MeasureMissing` measures only the paths with no size yet. It starts, at most once every 30 seconds, when the usage view
or the storage map is read and finds an unmeasured path, when a disk becomes ready, when a deploy or a removal ends and
when a move finishes. It never runs beside a full pass (a full pass waits for it). A path whose measurement failed is
tried again by it at most once an hour.

Files written into a path that is already measured (uploads into an app, downloads into a folder) would otherwise count
as the disk's "other files" until the next pass, because the disk's used space is read live. So each disk keeps a mark:
its used space when its paths were last measured. When the usage view or the storage map is read and a disk's used
space has moved from its mark by 1 GiB or more (half a percent of the disk's size on a disk over 200 GiB), the paths
on that disk, and only those, are measured again in the background, at most once every 30 minutes per disk. Their old
sizes stay visible meanwhile. A full pass sets every disk's mark; a disk first seen gets its mark on that read.

## How a size stands

Every folder (while its disk is mounted) and every app place carries `state`, and `error` when it failed. The
storage map's parts carry them too, only while `bytes` is `null`.

| `state` | Meaning | The screens say |
| --- | --- | --- |
| `measured` | `bytes` is set. | the size |
| `measuring` | A pass that includes the path is running or queued. | Measuring |
| `pending` | Not measured, and nothing running will reach it yet; the read that saw it started a measurement. | Not measured yet |
| `failed` | The last measurement failed; `error` says why in plain words. | Could not measure (the error as the hover text) |

A folder whose disk is not mounted has no `state`; its size is `null` and the screens say "Not measured yet". For an app
part that sums several paths, `measuring` wins over `pending`, which wins over `failed`.
