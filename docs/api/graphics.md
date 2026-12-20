# Graphics card

Code: `backend/internal/graphics`. Screens: Host > Compass and Host > Hardware.

Yard can set up the server's NVIDIA card so that apps can use it: on request it installs Ubuntu's NVIDIA driver and the NVIDIA Container Toolkit. Nothing needs a card; without a usable one [Compass](compass.md#gpu) runs on the processor. All endpoints are for admins.

## Status

`GET /api/yard/host/graphics`

```json
{
  "state": "driverMissing",
  "message": "The card is not used yet: this server has no NVIDIA driver.",
  "card": {"slot": "0000:01:00.0", "deviceId": "0x2531", "name": "NVIDIA RTX A2000"},
  "driver": {"running": "", "installed": ""},
  "toolkit": false,
  "canSetUp": true,
  "job": null
}
```

| `state` | Meaning | `canSetUp` |
|---|---|---|
| `none` | No NVIDIA card; `card` is `null` | no |
| `tooOld` | The card is from before Turing (GTX 16, RTX 20), which CUDA 13 and the open kernel modules need | no |
| `unsupported` | Something is missing and this is not Ubuntu; the message says what to install by hand | no |
| `driverOld` | The driver is older than branch 580. Yard does not replace a driver it did not install | no |
| `driverMissing` | No NVIDIA driver | yes |
| `toolkitMissing` | The driver is there, the container toolkit is not | yes |
| `notRunning` | The driver was installed before the last start of the server and still does not run the card | yes, for Ubuntu's server driver |
| `restart` | Everything is installed; the server must restart | no |
| `ready` | Apps can use the card | no |

- `message` is one or two sentences for a person.
- `driver.running` is the version the kernel has loaded and that has this card; `driver.installed` is the version in the package list. They differ after an update until the restart.
- `job` is the setup that is queued or running, or the last one when it did not succeed: `{"id", "status", "error"}`. It goes away once the card no longer needs a setup.
- With several NVIDIA cards, the first one that is new enough counts.

**When a card is `ready`.** All of these hold:

1. The driver runs (`/proc/driver/nvidia/version`) and has the card (`/proc/driver/nvidia/gpus/<slot>/information`). An installed driver that does not run is not enough.
2. The toolkit's `/usr/bin/nvidia-container-runtime-hook` exists.
3. Docker started after Yard's last finished setup, and after the last time it refused the card.

Yard does not change `/etc/docker/daemon.json`. Docker's device driver `nvidia`, which Compass's compose file asks for, does not need an `nvidia` runtime there: the daemon registers it when it starts and finds the hook. Until that start, containers with the card fail with `could not select device driver "nvidia"`, also when `docker info` already lists an `nvidia` runtime or the card's CDI devices. The Engine API does not list device drivers, so Yard compares times (systemd's `ActiveEnterTimestamp` of `docker.service`, which a reload does not move). When somebody installs the toolkit by hand and Docker has not restarted since, the first start of Compass on the card is refused: Compass then runs on the processor and the state becomes `restart`.

## Plan

`GET /api/yard/host/graphics/plan` says what a setup would install, for the confirmation. It changes nothing (`apt-get … --print-uris`). `409` when there is nothing to set up.

```json
{
  "driver": "595",
  "needsDriver": true,
  "packages": ["nvidia-headless-no-dkms-595-server-open", "linux-modules-nvidia-595-server-open-generic", "nvidia-utils-595-server", "nvidia-container-toolkit"],
  "download": 185000000,
  "addsSource": true,
  "problem": ""
}
```

- `driver` is empty when the driver stays as it is, or when apt's lists do not name one yet (`needsDriver` tells them apart; the setup reads the lists first).
- `download` is in bytes, from apt's own list; the toolkit counts as 9 MB while its source is not added.
- `problem` says in plain words why a setup would fail, for example because other NVIDIA packages are in the way.

## Setup

`POST /api/yard/host/graphics/setup` returns `202 {"job": {"id": "…"}}`, or `409` with the reason when there is nothing to set up or a setup already runs. The job has kind `graphics.setup`, runs on the lane `host:apt` with the other package installs, and writes the audit action `graphics.setup`. It can be started again after a failure and carries on with what is still missing.

1. `apt-get update`. A broken source elsewhere on the server does not stop the setup.
2. When apt does not offer `nvidia-container-toolkit`: write NVIDIA's key (`/usr/share/keyrings/nvidia-container-toolkit-keyring.asc`) and source (`/etc/apt/sources.list.d/nvidia-container-toolkit.list`), and read that source. A file of that name with other content is left alone and fails the setup.
3. Choose the driver: the newest branch from 580 up that apt offers whole for this kernel. The packages are `nvidia-headless-no-dkms-<branch>-server-open`, `linux-modules-nvidia-<branch>-server-open-<kernel>` and `nvidia-utils-<branch>-server`. `<kernel>` follows the installed kernel package (`generic`, `generic-hwe-24.04`, `oracle`), so kernel updates bring the modules along. The modules are Ubuntu's signed ones: nothing is compiled and Secure Boot accepts them. An installed server driver keeps its branch.
4. Switch persistence mode on: `/etc/systemd/system/nvidia-persistenced.service.d/yard.conf` ([Power](#power)).
5. With a driver to install: write an empty `/run/udev/rules.d/71-nvidia.rules`, which takes the place of the driver package's own rules until the restart. Those rules load the driver's other modules whenever the driver loads. While `nouveau` holds the card the driver finds none and unloads, and the rules would load it again, several times a second.
6. `apt-get install --no-install-recommends --no-remove`. Yard never removes a package for this.

The setup restarts nothing and does not load the new driver: replacing `nouveau` in a running kernel is not safe, and Docker learns about the toolkit only when it starts. The state is then `restart`, and the page offers the normal [restart](host-updates.md). After it, Yard's check at start moves Compass to the card.

Activity: `host.graphics.installed` and `host.graphics.failed`.

## Power

Host > Hardware shows what the card draws now, with its use, memory and temperature; Resources has the power and the use over time. Both work while Compass is off. `graphics.Service.Watch` runs one pinned, read-only `nvidia-smi` query every 10 s; the audit log keeps only the failed ones. The collector puts the answer in the [host sample](metrics.md) as `graphics`.

**Persistence mode.** Without it the driver closes the card when no program has it open. A closed card does not rest: an RTX A2000 draws 27 W closed and 7.5 W open and idle, also with Compass's models loaded. Ubuntu's unit for `nvidia-persistenced` starts it with persistence mode off, so the setup adds a drop-in that switches it on. Yard never opens a closed card to read it: `/proc/driver/nvidia/gpus/<slot>/power` says `?` for one.

**When the card rests at about twice that.** Now and then an RTX A2000 stays at 14 W after a program started on it, with the same clocks and settings as at 7.5 W. Stopping the program does not change that. The card has to be closed and opened again, and a restart of the server does that.

## On the example box

`YARD_FAKE_GRAPHICS` (only with `YARD_HOST=fake`) sets where the example box's RTX A2000 starts:

| Value | State |
|---|---|
| empty | `driverMissing` at first; the box remembers a setup |
| `none`, `old`, `debian`, `driverold` | `none`, `tooOld`, `unsupported`, `driverOld` |
| `missing` | `driverMissing` |
| `fail` | `driverMissing`, and the first setup fails while it downloads |
| `toolkit` | `toolkitMissing` |
| `stuck` | `notRunning` |
| `restart` | `restart` |
| `ready` | `ready`, with Compass on the card from the start |

A restart from the page brings the card up, as a real one would.
