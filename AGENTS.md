# Rules for contributors and coding agents

These rules apply to everyone who changes this repository, people and coding agents alike. [CONTRIBUTING.md](CONTRIBUTING.md) is the longer how-to.

## Project

Yard manages one Ubuntu or Debian home server from the browser: apps from Docker Compose and a pre-built catalogue, disks, folders and SMB shares, people, backups, host updates, network routes and monitoring. It runs as one privileged container on the box it manages, so **its bugs can damage someone's server**. Go + PocketBase backend, React 19 + TypeScript frontend on [Frameer](https://github.com/jessevl/frameer), the UI kit shared with the other suite apps. License: AGPL-3.0.

## Layout

| Path | What it is |
| --- | --- |
| `backend/` | The Go module: `cmd/yard` (the binary), `internal/<area>` (one package per area), `migrations` |
| `frontend/` | The React app. `frontend/frameer` is the Frameer submodule |
| `install/`, `deploy/`, `proxy/` | The install script, the compose file, the reverse proxy image |
| `scripts/` | `make` targets, the VM host suite, browser checks |
| `docs/` | [architecture.md](docs/architecture.md), [product.md](docs/product.md), [api/](docs/api/README.md) (every endpoint, topic and job kind), [sign-in.md](docs/sign-in.md), [design/](docs/design/), [known-issues.md](docs/known-issues.md) |

If two sources contradict each other, ask in the issue or pull request. The code is the truth for what exists. Fix a document that is stale.

## How to work

1. Read the architecture section and the code your task touches.
2. Branch from `main`: `feat/...`, `fix/...`, `docs/...`, `test/...`. Open a pull request; do not push to `main`.
3. Make small commits, with the tests in the same change. Do not start unrelated work.
4. Run `make check` until everything passes. For anything that changes the host, also run `make vm-test`. Never skip, delete or weaken a test to get green.
5. Update the docs the change touches.

## Code rules

### Host safety (never break these)

- **Three gateways.** Every command that runs on the host goes through `internal/hostexec`. Every call to the host's D-Bus goes through `internal/sysbus`, through typed methods only, and every change it makes is audited. Nothing else calls `nsenter`, `os/exec` on host binaries or the host's system bus. Only `internal/hostfs` writes under `/host`. The binaries bundled in the image (docker, compose, restic) run through hostexec's local mode, never through `os/exec` elsewhere.
- **Argv, never a shell.** Commands are an argv slice. No `sh -c`, no string concatenation of user input into a command.
- **Allowlist.** A host binary must be on the allowlist in `internal/hostexec/allowlist.go` before it can run. Adding one is a reviewed change with a reason in the commit message.
- **Destructive commands** (`mkfs`, `wipefs`, `userdel`, `parted` and anything else marked destructive in the allowlist) require a confirmation token that the UI obtains only after the person types the confirmation. The runner refuses them otherwise.
- **Only Yard's own files and marked blocks.** Yard writes its own files (`/etc/samba/yard.conf`, `/etc/apt/apt.conf.d/52yard`, drop-ins) or `# BEGIN yard` … `# END yard` blocks in shared files (`/etc/fstab`). It never rewrites a user's file.
- **Audit.** Every host change writes an audit record: who, what, when, from where.
- **Secrets** are sealed at rest (`internal/secrets`), never logged, and masked in API reads.
- **Yard itself is never public.** The one exception is its sign-in page, on its own name, when the owner turns on Sign in from the internet. No other route, flag or setting may make Yard's own UI reachable from the internet.

### Go

- **Layout.** Packages live under `backend/internal/<area>/`. `cmd/yard/main.go` only wires them together. Handlers and hooks take `core.App`, not `*pocketbase.PocketBase`.
- **Tooling.** Code must pass `gofmt`, `go vet` and staticcheck U1000 (no unused code). `CGO_ENABLED=0` must keep working; never add a dependency that needs CGO.
- **Errors.** Wrap errors with context (`fmt.Errorf("mount %s: %w", dev, err)`). Never call `log.Fatal` outside `main`.
- **Authorization.** Every `/api/yard/...` handler starts with `auth.RequireAdmin` and returns its error as is. The only exceptions:
  - for any signed-in person (`RequireUser`): the suite app list, `/api/yard/me`, `/api/yard/account` and below (only the caller's own record), `POST /api/yard/oidc/authorize` (only a token for the caller, for an app they have) and `POST /api/yard/auth/forward/grant` (only a route the Access matrix opens for the caller);
  - without a session: `GET /api/yard/setup`, the sign-in itself, `POST /api/yard/me/password` (the current password is the proof, from the home network only), forward auth's `verify` and `callback` (they only answer allow or deny), a restore-point download by its one-time link, and the local CA root certificate, which is served to private and tailnet addresses only.
- **Parsers** of host tool output (lsblk, smartctl, apt, restic, testparm) are pure functions with golden-file tests built from real output.
- **Tests.** Every endpoint gets a test against a temporary PocketBase app (`internal/testutil`). Every host action gets a test against the fake runner that asserts the exact argv.

### Comments and docs

- Every file starts with a header comment: `@file`, `@description`, and `Used by` for shared packages.
- Comments say *why*, in the present tense. Delete a comment that repeats the code.
- No decision numbers, dates or history in code or docs. Git has the history.
- Examples use neutral names, `example.com`-style domains and private addresses. The example box is called `orchard`.
- Write plain, short English sentences.

### TypeScript and React

- strict TypeScript, no `any`;
- named exports;
- feature folders that never import each other;
- files under 400 lines (600 is the hard limit);
- Zustand stores per concern;
- components call the API only through `src/api`.

**Styling.**

- Frameer tokens only: no new hex colors, shadows or radii in components.
- Coral marks actions, the current item and selection, and nothing else.
- Status uses Frameer's named hues, always with an icon or a word.
- Build screens from Frameer's components and follow the existing screens and [docs/design/](docs/design/).
- **Never copy a Frameer module into the app.** Import it from `@frameer/...`. If Frameer lacks something generic, add it to Frameer and bump the submodule.

**Words.** The UI says "App data", "Files" and "Backups", and "Storage" for the place that shows them. It never says state, bind, mount or volume.

**Accessibility.**

- Use real `<button>`, `<a href>` and labelled inputs.
- Every icon-only button has an `aria-label`.
- Text contrast is at least 4.5:1 in both themes.
- Everything is keyboard reachable.

## Dependencies

- Add only the dependencies the task needs, and ask first in the issue or pull request: give the reason, its size and its license. AGPL-compatible licenses only (MIT, BSD, Apache-2.0, ISC; MPL-2.0 for dev tools).
- Pin exact versions, choose releases at least two weeks old, commit lockfiles. Prefer the versions the other suite apps use.
- Exception: a release that fixes a vulnerability the code reaches (govulncheck or npm audit shows the path) may be taken as soon as it is out; say so in the commit message.

## Commands

| Command | What it runs |
| --- | --- |
| `make dev` | Backend on :7080 against the fake host (`YARD_HOST=fake`), frontend on :3000 with an `/api` proxy |
| `make check` | Everything that must pass before any commit: `gofmt`, `go vet`, staticcheck's unused-code check (U1000), `go test ./...`, a static build, then the frontend typecheck, lint, knip (unused files, exports and dependencies), tests and build |
| `make vm-test` | The host integration suite in a disposable Linux VM |
| `make docker-build` | The image for this machine, tagged `yard:dev` |

## Commits and releases

- **Commits:** Conventional Commits, scoped by area (`feat(hostexec): add allowlist`, `test(disks): golden lsblk output`). Each commit builds and passes `make check`.
- **Never commit** secrets, `pb_data/`, `secret.key`, binaries, `node_modules`, or a built `frontend/dist`.
- **Migrations** in `backend/migrations` are append-only and idempotent. Never edit a merged one.
- **Releases:** a push to `main` runs a quick check. A release runs when a commit subject contains `[release]`, `[minor]` or `[major]`, by hand, or nightly when `main` changed.

## When to ask first

Ask in the issue or pull request when:

- the task or the documents are ambiguous or contradict each other;
- you need a dependency, a new host binary on the allowlist, or a schema change that the task does not name;
- the change would weaken a host safety rule or open a new exception to the authorization rule;
- you would have to test a destructive host action anywhere but a disposable VM.
