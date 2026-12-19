# Shares: SMB shares, access, discovery

A share opens one of Yard's folders from Windows, macOS and Linux computers. Yard keeps the
shares and who may open them in PocketBase, generates `/etc/samba/yard.conf` from them and makes Samba match. Code:
`backend/internal/shares` (config generator, service, endpoints), `backend/internal/sysbus/avahi_services.go` (DNS-SD
announcements), migration `016_shares.go`.

Every endpoint needs a signed-in admin (`Authorization: <token>`): `401` without one, `403` for anyone else.

## The share object

```json
{
  "id": "k3v9x0q2m1b7c4d",
  "name": "Media",
  "folder": "q7w1…",
  "folderName": "Media",
  "folderPath": "/mnt/data/Media",
  "guests": false,
  "recycleDays": 30,
  "browseable": true,
  "timeMachine": false,
  "tmQuotaGB": 0,
  "access": [
    { "user": "a1b2…", "linuxName": "jelle", "level": "write", "samba": "ok" },
    { "user": "c3d4…", "linuxName": "sam", "level": "read", "samba": "pending" }
  ],
  "paths": { "windows": "\\\\orchard\\Media", "mac": "smb://orchard.local/Media" },
  "sizeBytes": 1840000000000,
  "flags": ["recycle"],
  "problem": "",
  "permissions": "ok"
}
```

| Field | Meaning |
|---|---|
| `name` | What people see. Letters, digits, spaces, dots, dashes and underscores, up to 80, not ending in a space or dot; unique ignoring case; not a name Samba keeps (`global`, `homes`, `printers`…). |
| `folder` | The id of one of the folders from `GET /api/yard/shares/options`. A share never points at a typed path. |
| `folderName`, `folderPath` | The folder's name and its path on the host. |
| `access[].samba` | The state of that person's Samba user, from the people feature: `ok`, `changed` (set outside Yard, still works), `pending` (waits for their next password), `missing`, `off`. Only `ok` and `changed` people are put in `valid users`, `read list` and `write list`; the access stays saved for the others and applies once their Samba user works. If the people cannot be read, the apply fails and the Samba settings stay as they were. |
| `guests` | Anyone on the network may read it without a password. Off by default. Guests can never write. |
| `recycleDays` | Deleted files wait this many days in a hidden `.recycle/<person>` folder inside the share, and Yard empties it daily. `0` means no recycle bin. |
| `browseable` | Visible in the network browser. |
| `timeMachine`, `tmQuotaGB` | Offered to Macs as a Time Machine destination; `tmQuotaGB` is its size limit in GB (`0` for none). A Time Machine share has no guests and no recycle bin. |
| `access` | Per person (a `users` id) `read` or `write`. Someone not listed has no access. A share with nobody listed and no guests cannot be opened. |
| `paths` | The connection paths to show and copy. Empty when the host name is unknown. |
| `sizeBytes` | The folder's size, measured in the background every ten minutes; `null` until the first measurement. |
| `flags` | `guests`, `recycle`, `timeMachine`, `hidden` (not browseable), for the list. |
| `problem` | Why the share is not served (its folder is gone), `""` while it is. |
| `permissions` | `ok` when the share folder belongs to the share account, `needsFix` when someone else owns it and a person has Read and write (the editor then offers *Make it writable for the share*), `""` when it does not matter (nobody can write, the folder is missing, or it is still root's and the next apply hands it over). |

## GET /api/yard/shares

```json
{
  "shares": [ { "…": "share objects, by name" } ],
  "status": {
    "setup": { "state": "", "error": "", "job": "" },
    "host": "orchard",
    "error": "",
    "discoveryError": "",
    "applied": "2026-10-29T12:00:00Z",
    "interfaces": ["enp3s0", "lo"]
  }
}
```

`setup.state` is `""` until the first share needed Samba, then `settingUp` (the `samba.setup` job `job` is running),
`ready` or `failed` (`error` says why; Yard retries after ten minutes). `error` is why the last attempt to apply the
shares failed (Samba rejected the settings, a reload failed), `""` when it worked. `discoveryError` is why Macs
cannot find the shares by name; the shares themselves still work. `interfaces` are the network interfaces Samba is
bound to.

## GET /api/yard/shares/options

```json
{
  "folders": [ { "id": "q7w1…", "name": "Media", "disk": "/mnt/data", "path": "/mnt/data/Media" } ],
  "people": [ { "id": "a1b2…", "linuxName": "jelle", "role": "admin", "samba": "ok" } ]
}
```

The folders a share can point at, and the accounts (admins and members) that can be given access. Without
folders (none made yet) `folders` is empty and the screen asks for a folder first.

## POST /api/yard/shares, PATCH /api/yard/shares/{id}

Body: a share without its read-only fields: `name`, `folder`, `guests`, `recycleDays`, `browseable`, `timeMachine`,
`tmQuotaGB` and `access` as `[{ "user": "<id>", "level": "read" | "write" }]`. `PATCH` replaces the whole share and its
access list.

Answer `201` (create) or `200` (update): `{ "share": { … }, "warning": "…" }`. The share is saved even when Samba could
not be updated (not installed yet, a failed check); `warning` then says why and Yard applies it again every minute.

Errors: `400` for a rule broken (the message says which: bad name, unknown folder or person, a person twice, Time
Machine with guests or a recycle bin, numbers out of range), `404` for an unknown id on `PATCH`, `409` for a name
another share already has.

## DELETE /api/yard/shares/{id}

Stops sharing; the folder and its files are untouched. `204`, or `200` with `{ "warning": "…" }` when Samba could not
be updated. `404` for an unknown id.

## POST /api/yard/shares/apply

Makes Samba match the shares now. `200` with `{ "status": { … } }`, plus `"warning"` when it could not.

## POST /api/yard/shares/{id}/make-writable

Gives the share's whole folder to the share account (see *File ownership* below) as a job (`share.permissions`, resource
`share:<id>`): every file and folder under it, links skipped, group read and write added and nothing narrowed. This is the
person's explicit choice, shown in the editor when the share's `permissions` is `needsFix`. `202 { "jobId": "…" }`; `404`
for an unknown id, `409` while the share's folder is gone. Audit: `share.make-writable`, then one `tree.own` record from
`hostfs` with the counts.

## What Yard does on the host

- **First share:** a job `samba.setup` (resource `host:apt`) runs `apt-get update`, then `apt-get install -y
  --no-install-recommends samba`, then `samba-vfs-modules` (the recycle bin and Time Machine modules, which the Samba package only recommends), then `wsdd2` (Windows discovery; a failure is logged, not fatal; the job also runs once per start when the people feature installed Samba earlier and wsdd2 is missing), then `avahi-daemon`
  if it is missing (macOS discovery). It enables and starts `smbd`, `wsdd2` and `avahi-daemon` over D-Bus.
- **Config:** `/etc/samba/yard.conf` is generated from the shares: a `[global]` part (`server min protocol = SMB2_10`,
  `smb ports = 445`, `multicast dns register = no` (Yard announces the shares itself; Samba's own registration collides with it), `hosts allow` for the home network and tailnet ranges and `hosts deny = ALL`, `interfaces` and
  `bind interfaces only` for the interfaces that have a home or tailnet address, `map to guest = Bad User` only while a
  share has guests) and a section per share with `valid users`, `read list`, `write list`, the recycle bin
  (`vfs objects = recycle`) or Time Machine (`vfs objects = catia fruit streams_xattr`,
  `fruit:time machine max size`). SMB1 is never offered, and nothing exposes SMB to the internet.
- **Order:** the candidate is written to `/etc/samba/yard.conf.new`, checked with `testparm -s`, and only then moved
  over `yard.conf`; a failed check changes nothing and the candidate is removed. `/etc/samba/smb.conf` gets one
  `# BEGIN yard` … `# END yard` block holding `include = /etc/samba/yard.conf`, and nothing else of it is touched.
  Samba is reloaded with `smbcontrol all reload-config`; the first time the include is added, a running `smbd` is restarted instead (the package starts it with its own settings and it registers itself over mDNS, which a reload does not undo).
- **Discovery:** an avahi entry group announces `_smb._tcp` (port 445) and `_device-info._tcp` for Finder, and
  `_adisk._tcp` with one `dk<n>` record per Time Machine share. The group lives and dies with Yard's D-Bus connection.
- **Upkeep:** every minute Yard re-applies the shares (the network interfaces may have changed); sizes are measured
  every ten minutes; once a day recycled files older than a share's `recycleDays` are deleted through `hostfs`.
- **File ownership:** every share is served as one system account, `yardshare` (`useradd --system --no-create-home
  --user-group --shell /usr/sbin/nologin yardshare`, created once; no login, no home). Each share section has
  `force user = yardshare` and `force group = yardshare`, with `create mask = 0664` and `directory mask = 0775`, so
  files a person saves belong to the account whoever the person is, and "Read and write" works on the filesystem.
  Access control stays Samba's `valid users`, `read list` and `write list`. Yard gives the **top level** of a share
  folder to the account (`hostfs.Own`, group read and write added) only while that folder is still root's, which is what
  a folder made by Yard is. A folder that belongs to anyone else is left alone, and the share reports
  `permissions: "needsFix"` (only when someone has Read and write); the person can then choose *Make it writable for the
  share* (the endpoint above). Existing files are never re-owned otherwise. Only folders on data disks and under `/srv`
  can be owned (never `/srv/yard`, never a mount point), links are not followed, another filesystem mounted inside the folder is skipped (like `find -xdev`), and every change is audited.
- **People:** `valid users`, `read list` and `write list` list only people whose Samba user works (the people feature's
  `ok` or `changed`); the rest keep their saved access, shown with `access[].samba`, and are added once their Samba
  user exists. If the people cannot be read, the apply fails and the settings stay as they were.
- **Audit:** `share.create`, `share.update` and `share.delete` with the share's name, plus the audited host changes
  underneath (`file.write`, `file.block`, `host.run` for `testparm`, `smbcontrol` and `apt-get`, `unit.enable`,
  `unit.start`, `mdns.services`).

## Not done by this endpoint

- Per-person file ownership: every file belongs to the share account (see *File ownership*), so Linux users who log in to the server see files owned by `yardshare`, not by the person who saved them.
- Samba passwords: a person's Samba password is set with their account (People), not here.
