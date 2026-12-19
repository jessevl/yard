# Metrics and storage

The host is sampled every 10 s and each container every 30 s. The newest samples are kept in memory and pushed
on realtime topics; history lives in `<dataRoot>/metrics.db`, a SQLite file of its own. Code: `backend/internal/metrics`.

Every endpoint needs a signed-in admin (`Authorization: <token>`): `401` without one, `403` for anyone else.

Units: bytes, bytes per second, percent (0–100), °C, seconds; times in history are unix seconds.

## `GET /api/yard/host/summary`

The Overview's header line ("Ubuntu 24.04.3 LTS · Docker 28.4 · Intel N100, 4 cores · 16 GB · up 23 days").

```json
{
  "hostname": "orchard",
  "os": "Ubuntu 24.04.3 LTS",
  "kernel": "6.8.0-85-generic",
  "docker": "28.4.0",
  "cpu": { "model": "Intel N100", "cores": 4, "threads": 4 },
  "memTotal": 16404975616,
  "uptime": 2001600,
  "interface": "enp1s0",
  "speed": 1000,
  "exampleBox": false
}
```

| Field | Meaning |
|---|---|
| `hostname`, `os`, `kernel` | From hostnamed over D-Bus. Empty when it does not answer. |
| `docker` | The engine's version; empty when the engine does not answer. |
| `cpu` | `cores` are physical cores, `threads` logical CPUs. ARM boards without a model name get vendor and core type ("ARM Cortex-A72") or the board ("Raspberry Pi 4 Model B Rev 1.4"). |
| `interface`, `speed` | The default route's interface and its link speed in Mb/s; `0` when unknown (bridges, Wi-Fi). |
| `exampleBox` | `true` with `YARD_HOST=fake`, so the UI can say so. |

A part that fails is left empty; the endpoint still answers `200`.

## `GET /api/yard/metrics/host/current`

The newest host sample, also pushed on the realtime topic `metrics/host`: every 10 s, and every 2 s while an admin is subscribed (live readings, not stored; their sensors repeat the last stored sample). `503` before the first one
(a second or two after start).

```json
{
  "time": "2026-10-22T09:14:20Z",
  "cpu": 18.4,
  "cores": [17.2, 21.0, 15.9, 19.3],
  "temp": 52.3,
  "load": { "one": 0.72, "five": 0.65, "fifteen": 0.58 },
  "mem": { "total": 16404975616, "used": 9800000000, "apps": 7140000000, "system": 1360000000, "cache": 1300000000,
           "available": 7904975616, "swapTotal": 4294967296, "swapUsed": 12582912 },
  "memPressure": { "some": { "avg10": 0.1, "avg60": 0.08, "avg300": 0.05 }, "full": { "avg10": 0, "avg60": 0, "avg300": 0 } },
  "net": { "name": "enp1s0", "speed": 1000, "rx": 5250000, "tx": 750000 },
  "interfaces": [ { "name": "enp1s0", "speed": 1000, "rx": 5250000, "tx": 750000 } ],
  "disks": [ { "name": "sda", "read": 3100000, "write": 900000, "busy": 6.2 } ],
  "temps": [ { "chip": "coretemp", "label": "Package id 0", "value": 52.3 } ],
  "fans": [ { "chip": "it8613", "label": "fan1", "value": 1150 } ],
  "uptime": 2001600,
  "graphics": { "use": 0, "memUsed": 5305794560, "memTotal": 6436159488, "temp": 45, "power": 7.6, "powerLimit": 70 }
}
```

| Field | Meaning |
|---|---|
| `cpu`, `cores` | Busy share of the machine and of each logical CPU since the previous sample. I/O wait counts as idle. |
| `temp` | The CPU package temperature; `null` when the hardware reports none (VMs). |
| `mem` | The split: `used = apps + system + cache` is everything not free. `cache` is what the kernel can drop (buffers, page cache, reclaimable slab, minus shared memory). `apps` is the containers' memory without their cache, as `docker stats` shows it; `system` is the rest. `available` is the kernel's MemAvailable. |
| `memPressure` | Memory PSI (share of time tasks stalled for memory); `null` on kernels without PSI. |
| `net` | The primary interface (default route). `interfaces` adds the other physical ones. |
| `disks` | Whole physical disks; `busy` is the share of time with I/O in flight. |
| `temps`, `fans` | Every hwmon sensor, for the Resources page. |
| `graphics` | The NVIDIA card: use (percent), memory (bytes), °C, watts drawn and the limit. A value the card does not report is `null`; the whole field is `null` without a card whose driver runs. Read every 10 s ([graphics.md](graphics.md#power)). |

## Container readings (`metrics/apps`)

The newest sample of every running, restarting or paused container, sorted by name, pushed on `metrics/apps`
every 30 s, and every 2 s while an admin is subscribed. There is no GET route for it.

```json
[
  { "id": "4f1c…", "name": "immich_server", "project": "immich", "service": "immich-server",
    "time": "2026-10-22T09:14:00Z", "cpu": 3.2, "mem": 536870912, "memLimit": 16404975616,
    "netRx": 12000, "netTx": 3400, "pids": 41 }
]
```

`cpu` is the share of the whole machine (`docker stats` ÷ cores), `mem` excludes page cache, `memLimit` is the
host's memory when the container has no limit, and `netRx`/`netTx` are bytes/s since the previous round (0 on the
first).

## History

- `GET /api/yard/metrics/host?series=cpu,mem_used&range=24h`
- `GET /api/yard/metrics/containers/{id}?series=cpu,mem&range=24h`: `{id}` is the full ID or at least 12 hex characters. `404` when Yard never sampled it.
- `GET /api/yard/metrics/projects/{project}?series=cpu,mem&range=24h`: a compose project's containers summed, including containers it has since replaced (an update recreates them under new IDs). For App detail. `404` when Yard never sampled one.

`range` is one of the following (default `24h`); it picks the table and the step between points:

| `range` | Read from | Step |
|---|---|---|
| `1h` | every sample (kept 48 h) | 10 s |
| `24h` | every sample | 5 min |
| `7d` | 5-minute averages (kept 30 days) | 30 min |
| `30d` | 5-minute averages | 2 h |
| `1y` | hourly averages (kept 1 year) | 1 day |

`series` is a comma-separated list, at most 40 (`400` otherwise or for a malformed name). Unknown names come back empty.
Defaults: `cpu,mem_used,net_rx,net_tx` for the host, `cpu,mem,net_rx,net_tx` for containers and projects.

Host series: `cpu`, `temp`, `load1`, `load5`, `load15`, `mem_total`, `mem_used`, `mem_apps`, `mem_system`, `mem_cache`,
`mem_psi` (some avg10), `gpu_use`, `gpu_mem`, `gpu_temp`, `gpu_power` (the NVIDIA card), `net_rx`, `net_tx` (primary interface), `disk_read`, `disk_write` (all disks), `storage_used`,
`storage_size`, and per device `core.<n>`, `net_rx.<if>`, `net_tx.<if>`, `disk_read.<disk>`, `disk_write.<disk>`.
Container series: `cpu`, `mem`, `net_rx`, `net_tx`.

```json
{
  "range": "24h",
  "resolution": "raw",
  "step": 300,
  "from": 1792660460,
  "to": 1792746860,
  "series": {
    "cpu": [[1792660500, 17.9], [1792660800, 18.3]],
    "mem_used": []
  }
}
```

Each point is `[unix seconds, value]`, oldest first, the average over its step (for projects, the sum of each
container's average). Steps without samples are missing rather than zero, so a chart shows a gap where Yard was down.
The newest few minutes of `7d`, `30d` and `1y` appear once the rollup (every 5 minutes) has run.

## `GET /api/yard/storage/summary`

The storage tile ("12.5 TB · 7.4 TB used · 5.1 TB free · about 9 months at this rate").

```json
{
  "filesystems": [
    { "mount": "/mnt/data1", "device": "/dev/sda1", "fsType": "ext4", "size": 8000000000000, "used": 5300000000000,
      "free": 2700000000000, "disk": "sda", "model": "WDC WD80EFZZ-68BTXN0", "label": "data1" }
  ],
  "total": { "size": 12499600000000, "used": 7400000000000, "free": 5099600000000 },
  "growthPerDay": 18613138686,
  "fullInDays": 274,
  "fullInMonths": 9
}
```

| Field | Meaning |
|---|---|
| `filesystems` | Data filesystems of the host's mount table (ext4, xfs, btrfs, zfs, vfat, exfat, ntfs…), once per device: no pseudo filesystems, Docker's or Yard's overlays, snaps, `/boot`, network shares or mergerfs pools (which would count their disks twice). A ZFS pool counts once. `free` is what a normal user can still write; reserved blocks are neither used nor free, as in `df`. |
| `disk`, `model`, `label` | From lsblk, matched by mount point or device; absent when Yard could not match. lsblk runs at most every 5 minutes. |
| `growthPerDay` | Least-squares slope of used space over the last 30 days; `null` with less than a day of history. |
| `fullInDays`, `fullInMonths` | When `free` runs out at that rate; `null` when storage is not growing. |

## Realtime

Subscribe through PocketBase's realtime API (`/api/realtime`) to:

- `metrics/host`: the host sample above, every 10 s, and every 2 s while an admin is subscribed;
- `metrics/apps`: the container list above, every 30 s, and every 2 s while an admin is subscribed (live readings from one-shot stats, not stored).

Only admins receive them; anyone else's subscription stays silent.

## Storage

`metrics.db` has one table per resolution (`points_raw` 48 h, `points_5m` 30 days, `points_1h` 1 year) with rows of
`(scope, series, ts, value)`: `scope` is `host`, `compass` (Compass's own series, [compass.md](compass.md)) or a container's 12-character ID, and a `containers` table remembers
each container's name and compose project for a year. A PocketBase cron job (`yardMetricsRollup`, every 5 minutes)
averages finished buckets into the coarser tables and prunes each table to its retention once an hour.

On the example box (`YARD_HOST=fake`) an empty `metrics.db` is filled with a year of history at startup, so every
range has something to draw and the storage estimate reads "about 9 months".
