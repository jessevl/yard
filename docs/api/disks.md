# Disks

The disks Yard sees, their SMART health, setting up a new disk, safe eject and the self-test schedule. Code: `backend/internal/disks`; the confirmation tokens are `backend/internal/confirm`.

Every endpoint needs a signed-in admin (`Authorization: <token>`): `401` without one, `403` for anyone else. Errors are
`{ "message": "…" }` in words for the person: `400` for a request that cannot be right, `404` for an unknown disk,
`409` when it cannot be done right now (mounted, in use, already set up).

A disk is addressed by its **serial number** in the path (`/api/yard/disks/{serial}`, URL-encoded). A disk that reports
none (some USB bridges) gets `noserial-<model>-<size>`.

## How disks are found

Yard reads `lsblk` through `hostexec` every 30 seconds and when the kernel reports a block-device uevent (a netlink
socket in the host's network namespace; the poll is the fallback where that socket cannot be opened). SMART is read
every 30 minutes with `smartctl -j -a -n standby` (a disk in standby is left asleep: the report keeps its last reading with `"asleep": true`; self-tests started on purpose may wake the disk; retried with `-d sat` when smartctl does not know a USB bridge). Floppy drives, CD images and cloud-init drives that a hypervisor
attaches, eMMC boot areas, and loop, RAM and zram devices are not disks and never listed. The system disk
is recorded on first sight; every other disk is **new** until a person sets it up or chooses *Not now* (role `ignored`).

A recorded data or backup disk that Yard manages is mounted again when it is attached and not mounted (a USB backup
disk on attach), unless it was ejected and has stayed plugged in.

The service tells its listeners when a data or backup disk becomes mounted (plugged in, mounted again, or mounted at
the first look after Yard starts). It is an in-process hook, not an endpoint: backups catch up missed runs, and apps
start again what the missing disk had stopped (docs/api/apps.md, "Starting again when a disk returns").

## The disk object

```json
{
  "id": "k3v9x0q2m1b7c4d", "serial": "ZW6EXAMPLE", "name": "data2", "model": "ST4000VN006-3CW104",
  "path": "/dev/sdb", "kind": "HDD", "size": 4000787030016,
  "role": "data", "mount": "/mnt/data2", "fs": "ext4", "uuid": "9a8b7c6d-…",
  "attached": true, "mounted": true, "new": false, "hasData": true, "ejected": false, "managed": true,
  "usage": { "used": 1900000000000, "size": 4000000000000 },
  "partitions": [{ "path": "/dev/sdb1", "fs": "ext4", "label": "data2", "size": 4000785104896, "mountpoints": ["/mnt/data2"], "usable": true }],
  "lastSeen": "2026-10-29T12:00:00Z", "job": "",
  "health": "watch",
  "findings": [{ "kind": "reallocated", "level": "watch", "title": "8 sectors were remapped", "advice": "Back it up now; replace it if the number grows. …" }],
  "smartSupported": true, "temperature": 37, "powerOnHours": 47310, "wearUsed": -1, "testRunning": false, "asleep": false,
  "tests": { "short": { "enabled": true, "weekday": 0, "hour": 3 }, "long": { "enabled": true, "day": 1, "hour": 2 }, "nextShort": "2026-11-01T03:00:00+01:00", "nextLong": "2026-11-01T02:00:00+01:00" }
}
```

| Field | Meaning |
|---|---|
| `id` | The record id; empty for a disk Yard has not recorded (new). |
| `kind` | `HDD`, `SSD`, `NVMe` or `USB`. |
| `role` | `data`, `system`, `backup`, `ignored`; empty for a new disk. |
| `use` | What a `system` or `data` disk is for: `["apps"]`, `["files"]` or `["apps","files"]` (apps: databases and app state; files: media, downloads, documents). Empty for backup, ignored and new disks. A new system disk and a newly set-up data disk get both unless the setup says otherwise. |
| `suggestedUse`, `useHint` | What Yard suggests from what it sees, and one plain sentence why. `["apps"]`, `["files"]` or `["apps","files"]`, or `["backup"]` for a disk best used to receive backups (a USB disk; set it up with role `backup`). Empty for a disk that is not attached. The system disk's suggestion always includes `apps`. The first matching rule wins: USB; the only internal disk (both); a virtual disk (apps); NVMe (apps); spinning (files); SATA or SAS SSD (files when an NVMe is present, else both). Only a suggestion: the person decides. |
| `appsBound` | `true` on the one data disk that `/srv/yard/apps` comes from (a bind of `<mount>/yard-apps`, see `PUT .../use`); the apps' state is on that disk. Derived from Yard's fstab block, never stored. |
| `attached`, `mounted` | Plugged in; mounted somewhere. A recorded disk that is not attached has `path` empty and `usage` from its last use. |
| `new` | Attached, not recorded, nothing decided. The screen shows the new-disk banner. |
| `release` | `null`, or what erasing the disk releases first and what stands in the way: `{ "arrays": ["md125", "md126"], "groups": ["vg1"], "groupBytes": 8001563222016, "blocker": "" }`. `arrays` and `groups` are the RAID arrays and LVM groups on the disk (or on those arrays); `groupBytes` is what the groups hold. `blocker` is empty when the erase can go ahead, else the reason in plain words (something is in use, swap, an open encrypted mapping, a set that also uses another disk). Not sent for the system disk. |
| `hasData` | A partition table or a filesystem is on it: erasing it needs the typed word. |
| `managed` | Yard owns the disk's `/etc/fstab` line. `false` for a filesystem kept where it already was mounted. |
| `ejected` | Safely ejected; stays unmounted while plugged in. |
| `asleep` | The disk is in standby and Yard left it asleep (it never wakes a disk to read it). The SMART fields above are then the last reading. `false` for a disk with no reading. |
| `job` | The id of the setup job running on it, if any (progress on `jobs/<id>`). |
| `health` | `ok`, `watch`, `failed`, or `unknown` (no SMART data). |
| `findings` | What is wrong, with plain advice. A count above the disk's baseline is *watch*; SMART's own failing verdict and an NVMe critical warning are *failed*. Pending sectors and uncorrectable errors are never fine. |
| `wearUsed` | Percent of rated writes used (SSD, NVMe); `-1` when unknown. |
| `tests` | The disk's own self-test schedule (the same `short` and `long` slots as `schedule` below, in the server's time zone) with `nextShort` and `nextLong`, the next time each runs (`null` when switched off). `null` for a disk Yard has not recorded or ignores. Scheduled tasks lists one row per disk from this. |

SMART's watched values are reallocated sectors, pending sectors, uncorrectable errors, interface (CRC) errors, and
SSD/NVMe wear. The **baseline** is the first reading; the daily trend (90 days) is kept with it.

## `GET /api/yard/disks`

```json
{ "disks": [ … ], "summary": { "used": 7400000000000, "size": 12500000000000, "disks": 4, "new": 1 }, "smartMissing": false, "checkedAt": "…" }
```

Order: system, data, backup, new, ignored; recorded disks that are not attached are included (ignored ones that are
gone are not). `smartMissing` is true when `smartctl` is not installed on the host.

Realtime: the topic `disks` sends `{ "disks": […], "summary": {…} }` to admins whenever the list changes.

## `GET /api/yard/disks/{serial}`

The disk object plus:

```json
{
  "smart": { "supported": true, "passed": true, "reallocated": 8, "pending": 0, "uncorrectable": 0, "crc": 0, "wearUsed": -1,
             "testRunning": false, "testRemaining": 0, "tests": [{ "type": "Short offline", "result": "Completed without error", "passed": true, "lifetimeHours": 47298 }] },
  "baseline": { "base": { "at": "…", "reallocated": 0, "pending": 0, "uncorrectable": 0, "crc": 0, "wearUsed": -1 }, "history": [ … ] },
  "schedule": { "short": { "enabled": true, "weekday": 0, "hour": 3 }, "long": { "enabled": true, "day": 1, "hour": 2 }, "lastShort": "…", "lastLong": "…" },
  "folders": [{ "id": "…", "name": "Media", "path": "/mnt/data2/Media" }],
  "apps": [{ "id": "jellyfin", "name": "Jellyfin" }], "appsKnown": true
}
```

`smart.tests` is the drive's own self-test log, newest first. `apps` are the apps with a bind mount on the disk.
`appsKnown` is false when Docker could not be asked.

## Setting up a new disk

Erasing needs two steps, so the destructive host commands (`wipefs`, `parted`, `mkfs.ext4`, `mkfs.xfs`) never run
without a typed confirmation:

1. `POST /api/yard/disks/{serial}/erase-confirmation` with `{ "typed": "erase" }`. For a disk that holds data the word
   must be `erase` (`400` otherwise); a blank disk accepts an empty `typed`. A mounted disk and the system disk are
   refused (`409`), and so is a disk with swap on it, an open encrypted (LUKS) mapping, or a RAID array or LVM group that
   also has members on another disk (the message names that disk and says to detach it or remove it from the set first;
   nothing is changed). Returns `{ "token": "…", "expiresAt": "…" }`. The token is held in memory, lives 10 minutes, is bound
   to this disk, and `hostexec` accepts a destructive command only when one of its arguments is this disk or one of its
   partitions.
2. `POST /api/yard/disks/{serial}/setup`:

```json
{ "mode": "format", "name": "data3", "fs": "ext4", "role": "data", "use": ["files"], "confirm": "<token>" }
```

| Field | |
|---|---|
| `mode` | `format`: erase, one GPT partition, new filesystem. `mount`: mount the existing ext4, XFS or Btrfs filesystem as it is. `keep`: it is already mounted; record it and change nothing. |
| `name` | 1 to 12 lower-case letters, digits or dashes, starting with a letter; not a system name; unique. The disk mounts at `/mnt/<name>`. |
| `fs` | `ext4` (default) or `xfs`, for `format`. |
| `role` | `data` (default) or `backup`. |
| `use` | Optional, only with role `data`: a non-empty subset of `apps` and `files`; both when omitted. `400` for a backup disk or an unknown value. When `apps` is named (not when the use is left out) and no app is installed, the job also makes the Apps bind as `PUT .../use` does (see there); a failure is in the job log and leaves the disk set up. |
| `partition` | Which filesystem to use when the disk has several (`mount`, `keep`). |
| `confirm` | The token from step 1. Required for `format`. |

Returns `202 { "jobId": "…" }`. The job (`kind: "disk.setup"`, resource `disk:<serial>`) runs, logging each command.
When the disk holds a storage set from another system (arrays, or an LVM group Yard knows from a volume or from `pvs`), `format` first reads the disk again and releases it: `vgchange -an
<group>` for each LVM group, then `mdadm --stop /dev/mdN` for each array (the erase token covers exactly those names). A failing
step ends the job with a message saying which one, before anything is wiped. Then:
`wipefs --all <partitions>` and `<disk>`, `parted --script <disk> mklabel gpt mkpart <name> <fs> 1MiB 100%`, wait for the
partition, `mkfs.ext4 -F -L <name> <part>` or `mkfs.xfs -f -L <name> <part>`, `blkid -s UUID -o value <part>`, record
the disk, write the **`# BEGIN yard` … `# END yard` block of `/etc/fstab`** (one `UUID=… /mnt/<name> <fs>
defaults,noatime,nofail,x-systemd.device-timeout=10s 0 <pass>` line per managed disk; lines outside the block are never
touched), create `/mnt/<name>`, `mount /mnt/<name>`, and check the disk now shows as mounted there.

## Other endpoints

| Request | |
|---|---|
| `POST /api/yard/disks/refresh` | Reads the host and SMART now; returns the list. |
| `POST /api/yard/disks/{serial}/ignore` `{ "ignore": true }` | *Not now*: record the disk as ignored; `false` offers it again. `204`. |
| `POST /api/yard/disks/{serial}/mount` | Mount a known, managed disk that is not mounted (clears *ejected*). `204`. |
| `POST /api/yard/disks/{serial}/eject` | `umount` the disk so it can be unplugged. Refused (`409`) while an app has a bind mount on it, naming the apps, while a mass move holds the disk (naming the move, [moves.md](moves.md)), or when `umount` reports it busy. Sets *ejected*. `204`. |
| `POST /api/yard/disks/{serial}/test` `{ "kind": "short" \| "long" }` | Starts a SMART self-test now (`smartctl -t`). `409` when one is running or the disk gives no SMART data. `204`. |
| `PUT /api/yard/disks/{serial}/schedule` | Replaces the self-test times (`short`: weekday 0–6, hour 0–23; `long`: day 1–28, hour 0–23; each `enabled`). Server local time. Returns the schedule. |
| `PUT /api/yard/disks/{serial}/use` `{ "use": ["files"] }` | Changes what a `system` or `data` disk is for; returns the disk plus `appsBind` (`bound`, `unbound` or `pending`, absent when the change did not concern the Apps disk) and `note`, the sentence to show. `400` for another role, an empty or unknown use, or a system disk without `apps`; `404` for an unknown disk. `409` while a mass move holds the disk (naming the move). `409`, naming the apps, when taking `files` away would leave an app with a files bind mount (a bind onto a path its `yard.files` label names) under the disk's mount point: move the files first. `409`, naming the apps, when taking `apps` away would leave an app's state (any other bind mount) under the disk's mount point, or, on the disk `/srv/yard/apps` comes from, while any app is installed: move each app's state first (Move app data).

**The Apps disk.** Giving a data disk `apps` while no app is installed (no record in the `apps` collection and nothing in `/srv/yard/apps`) binds `/srv/yard/apps` from the disk: Yard makes `<mount>/yard-apps` (hostfs), writes `<mount>/yard-apps /srv/yard/apps none bind,nofail,x-systemd.requires-mounts-for=<mount> 0 0` into its fstab block, runs `mount /srv/yard/apps`, and audits `disk.apps-bind` (`change`: `bound`). Answer: `appsBind: "bound"`. A second Apps disk replaces the first one's bind while no app is installed. Taking `apps` away from the bound disk while none is installed runs `umount /srv/yard/apps`, stops its mount unit, removes the line and audits `disk.apps-bind` (`unbound`). With apps installed the use is accepted and **nothing is rebound** (the bind would hide their folders): the answer is `appsBind: "pending"` and `note` says new apps go to that disk only once moved, pointing to Move app data in the app's Storage settings. Yard's own database stays in `/srv/yard/pb_data`. `409` when the disk is not mounted, or while Yard's own mount of `/srv/yard` is private ("Yard's container cannot see a disk bound under /srv/yard yet. Update Yard first, then choose the Apps disk again."; nothing is written). Ejecting the bound disk takes the bind down first (and refuses while an app has a folder under `/srv/yard/apps`); mounting the disk again mounts the bind again; forgetting it is refused while its line is in the block. |
| *(Go only)* `Service.StoragePlaces()` | Where new app data goes (suite and media placement; there is no HTTP route): `{ "apps": {"serial","name","free"} | null, "files": {…} | null, "reason": "…" }`. `apps` is the disk `/srv/yard/apps` comes from when it is bound (null with a `reason` while that disk is away), else the system disk when it has `apps`, else the mounted `apps` disk with the most free space. `files` is the mounted, not ejected `files` disk with the most free space, a disk other than the system disk first. `free` is in bytes. `reason` says in plain words why one is `null`; empty otherwise. |
| *(Go only)* `Service.Missing(paths)` | The names of the recorded data and backup disks that hold any of the host paths and are not mounted now. While the Apps bind is configured, a path under `/srv/yard/apps` is looked up on the bound disk (`<mount>/yard-apps/…`), and when `/srv/yard/apps` is not a mount point (in the host's table and in Yard's own container) that disk is named too (name prefixed `unseen:`, which `diskguard` turns into `409` "Disk fast is mounted, but Yard cannot see its apps folder. Restart Yard."; a disk that is away is "Disk fast is not ready"): never a write onto the system disk. Deploy, recreate, update and restore also check the app's own folder, so an app with no folders is stopped as well. A path belongs to the disk with the longest recorded mount that is a prefix of the cleaned path (`/mnt/data1` does not hold `/mnt/data10/x`; a disk mounted inside another is not blamed for the outer one's files). The recorded mount is used, not the host's mount table, because an unmounted disk's mount point stays behind as an empty folder on the system disk. Not an endpoint: deploy, apps, updates and backups take it as a `diskguard.Func` and answer `409` (see apps.md, updates.md, backups.md). |
| `DELETE /api/yard/disks/{serial}` | Forget a recorded disk that is not attached and has no folders. `409` while a move holds it. `204`. |
| `POST /api/yard/disks/smart/install` | Installs `smartmontools` with `apt-get` as a job (`disk.smart-install`). `202 { "jobId" }`. |

Scheduled tests: every minute Yard starts the short test (weekly) or the long test (monthly, wins when both are due) of
each attached disk whose slot has passed since it last ran; a box that was off runs it when it is next up. A new disk
waits for its first slot.

## Alerts

The built-in rule `smart_health` (alert rules, enabled by default) opens one alert per finding per disk with the key
`smart:<serial>:<kind>`, at the finding's level (*watch* or *failed*), the title `<name>: <finding>`, the advice as the
detail and the link `/storage`. It resolves when the finding clears. A failed SMART read never counts as all clear.

## Audit

Every command goes through `hostexec` (audited as `host.run`), the fstab edit through `hostfs` (`host.block`), and each
endpoint writes its own record: `disk.erase.confirmed`, `disk.setup`, `disk.ignore`, `disk.forget`, `disk.mount`,
`disk.eject`, `disk.test`, `disk.schedule`, `disk.use` (detail: `before`, `after`, `appsBind`), `disk.apps-bind` (the bind was made or removed; detail: `change`, `target`; the fstab write and the mount are audited as `file.edit` and `exec` as well), `disk.smart-install`. `disk.setup` also records the `use` it asked for.

## Not done

Power-off of a USB drive after eject (udisks2 over D-Bus; `umount` has flushed the data, so the disk is safe to unplug),
spin-down settings, mergerfs, SnapRAID and ZFS.
