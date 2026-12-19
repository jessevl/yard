# Contributing to Yard

Thank you for helping. The rules in [AGENTS.md](AGENTS.md) apply to every change; this page is the how-to. Read [docs/architecture.md](docs/architecture.md) for how the code is organised, [docs/product.md](docs/product.md) for what Yard does and [docs/api/](docs/api/README.md) for the endpoints. Everyone follows the [Code of Conduct](CODE_OF_CONDUCT.md). Report security problems as [SECURITY.md](SECURITY.md) says, not in an issue.

## Setup

You need Go 1.27 (the exact toolchain is pinned in `backend/go.mod` and fetched automatically), Node 24 with npm, and Git.

```sh
git clone --recurse-submodules https://github.com/jessevl/yard.git
cd yard
(cd frontend && npm ci)
make dev        # backend :7080 (fake host) + frontend :3000; Ctrl-C stops both
make check      # must pass before every commit
```

Frameer, the UI kit, is the submodule `frontend/frameer`. If it is empty, run `git submodule update --init`.

`make dev` runs the backend against a fake host that serves an example box, so you need no Linux server for UI and API work. `scripts/serve-example.sh PORT` serves the production build the same way. Without make (Git Bash on Windows), run `./scripts/dev.sh`, `./scripts/check.sh` and `./scripts/vm.sh` directly.

`make dev` sets `YARD_HOST=fake YARD_DEV=true YARD_HTTPS_ADDR=`. Other settings:

| Variable | What it does |
| --- | --- |
| `YARD_DATA` | The state directory (`/srv/yard` in the image) |
| `YARD_HTTP_ADDR` | Default `127.0.0.1:7080` |
| `YARD_HTTPS_ADDR` | Default `:7443`; empty turns it off |
| `YARD_HOST_ROOT` | Where the host's root is mounted, default `/host` |
| `YARD_SECRET_KEY_FILE` | The path of the key that seals secrets |
| `YARD_FAKE_GRAPHICS` | Where the example box's graphics card starts, see [graphics.md](docs/api/graphics.md#on-the-example-box) |
| `YARD_LOOP_DISKS` | Lists loop devices as disks, for the host suite |
| `YARD_ALLOW_ADMIN_UI` | Exposes PocketBase's dashboard outside development. Leave it off |
| `YARD_DEV_IMAGES`, `YARD_SUITE_REGISTRY` | See [Testing unreleased suite apps](#testing-unreleased-suite-apps) |

## Tests

- Parsers of host tool output are pure functions with golden files from real output under `testdata/`.
- Every endpoint has a test against a temporary PocketBase app (`internal/testutil`). Every host action has a test against the fake runner that asserts the exact argv.
- `backend/internal/server/route_access_test.go` calls every `/api/yard` route without a session and as a member, and fails when a route that is not on its list answers.
- Frontend tests use Vitest. Run one with `cd frontend && npx vitest run <path>`.

## The host suite

Anything that changes a real host is tested in a disposable VM with systemd, Docker and loop disks. The suite formats disks, makes users and replaces Yard, so never run it on a machine that matters.

**On Linux**, with Docker and `/dev/kvm`, a throwaway QEMU guest runs Ubuntu 24.04:

```
./scripts/vm-qemu.sh up           # download and boot the guest, install the tools, build and load the image
./scripts/vm-qemu.sh run test     # the whole suite, about 70 minutes; or one part: run storage, run raid, ...
./scripts/vm-qemu.sh down         # delete the guest's disk
```

It needs no sudo. The guest has user-mode networking and SSH on 127.0.0.1 only. Its size is set with `YARD_VM_CPUS`, `YARD_VM_MEM` and `YARD_VM_DISK`. It has no registry sign-in: the proxy image is copied from this machine's Docker when it is there, and the proxy sections are skipped when it is not.

**On Windows**, the suite uses a WSL2 distro: Ubuntu 24.04, or Debian 12 with `VM=debian`.

```
make vm-up                # import the distro, build the image, run install.sh
make vm-test              # vm-up, then the whole suite
./scripts/vm.sh storage   # one part: live, apps, storage, raid, recreate, backups, host or ui
make vm-down              # unregister the distro
```

**On a disposable Linux server**, `YARD_LOCAL_OK=1 VM=local ./scripts/vm.sh test` runs the suite on the machine itself and replaces Yard on it. It never reboots the machine, so the restart checks are skipped.

A section that cannot run prints `SKIP` with its reason. Loop devices are not real disks: SATA and USB disks, SMART and booting with a missing disk need a physical box. `scripts/azurite-test.sh` tests the Azure backup destination against an emulator.

## Testing unreleased suite apps

To try a build of Drift, Harbour, Lighthouse or Reel inside a real Yard, install the apps from a registry on your own machine. This works only together with `YARD_DEV_IMAGES=1`, and only for a registry on `localhost`, `127.0.0.1` or `::1`.

1. Start a registry: `docker run -d --name yard-registry -p 127.0.0.1:5000:5000 registry:3.1.1`
2. Build the app and push it with a plain three-number version, at or above the one in `backend/internal/suite/versions.json`:

   ```sh
   docker build -t localhost:5000/jessevl/harbour:0.9.0 ../harbour
   docker push localhost:5000/jessevl/harbour:0.9.0
   ```

3. Build Yard's image and install it, pointing the suite at the registry:

   ```sh
   make docker-build
   sudo env YARD_PULL=0 YARD_IMAGE=yard:dev YARD_DEV_IMAGES=1 YARD_SUITE_REGISTRY=localhost:5000/jessevl sh install/install.sh
   ```

A repair or self-update keeps these settings. To go back, remove the container (`docker rm -f yard`; the data stays) and run `install.sh` without them.

## Adding a host command

1. Add the binary to `backend/internal/hostexec/allowlist.go`, marking it destructive if it can lose data.
2. Wrap it in the package that owns the area (`disks`, `accounts`, `shares`…), building the argv there.
3. Test it against `hostexec.Fake`: assert the exact argv, and that a destructive command without a confirmation token is refused.
4. If it parses output, add a golden file from a real run under `testdata/` and a parser test.
5. Cover it in the host suite.

## Adding a migration

Migrations in `backend/migrations` are append-only and idempotent. Use the next free number, never edit one that has been merged, and add a test that runs it on a fresh app.

## Design system

The look comes from Frameer, imported as `@frameer/...` and never copied. Use its tokens only. Icons come from `@/icons/chrome`, which maps to Frameer's line set. `lucide-react` is not allowed, and a missing icon is drawn in Frameer's `src/icons/line/`. The mark and the pictures are described in [docs/design/](docs/design/).

## Pull requests

- Branch from `main` and keep the change small and about one thing.
- Include the tests and the docs it touches: [product.md](docs/product.md) for behavior, [architecture.md](docs/architecture.md) for structure, [api/](docs/api/README.md) for endpoints.
- Add screenshots for UI changes, in light and dark.
- Say in the description that you ran `make check`, and `make vm-test` for anything that changes the host.
- A change that touches the host safety rules in [AGENTS.md](AGENTS.md) needs an explanation of why they still hold.

CI runs the parts of `make check` that a pull request touches, and the image with a smoke test when the Dockerfile or the dependencies change.

## Releases

A push to `main` runs a quick check only. A release (full CI, signed images, the version bump and a GitHub release) runs when a commit subject contains `[release]`, `[minor]` or `[major]`, by hand from the Actions page, or nightly when `main` has changed. Pull `main` afterwards: the release commits the new version to it.
