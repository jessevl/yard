# Yard's own update

Check for a newer Yard release, update to it with a health wait and automatic rollback, and say what happened. Code: `backend/internal/selfupdate`. How to verify a release: [SECURITY.md](../../SECURITY.md#verifying-an-image).

Every endpoint needs a signed-in admin (`Authorization: <token>`): `401` without one, `403` for anyone else.

## How it works

- **Check.** Once a day (first one two minutes after start) and on demand: the latest GitHub release of `jessevl/yard`
  gives the version, the notes and the link; the registry gives the digest of `ghcr.io/jessevl/yard:<version>`. The
  result is kept in `/srv/yard/selfupdate/state.json`, and "update available" is worked out again against the running
  version every time it is read. A build whose version is not a number (`dev`, a CI build) is never told it is outdated.
- **A private fork.** When Yard runs from a private repository or package, GitHub answers an anonymous request with 404 and ghcr.io with
  401. That is not an error: the check ends in the state `cant_check` with reason `needs_token`, and the screen asks for a
  GitHub access token. Use a **classic** token (`ghp_…`) with the `repo` and `read:packages` scopes: one token reads the release and pulls the image. A fine-grained token (`github_pat_…`) can read the release but ghcr.io refuses it for packages, so the pull is denied.
  The token is sealed at rest (`internal/secrets`), never returned (only `tokenSet`), and also used as the ghcr.io sign-in
  unless [Registries](registries.md) has one; when the Registries sign-in is refused (the check's digest lookup or the pull), the token is tried as the second sign-in, so a poor sign-in in one place does not hide a working one in the other. When GitHub's release API answers 404 (no token, or a token without the `repo` scope) the check reads the newest plain `x.y.z` tag of `ghcr.io/jessevl/yard` with the registry sign-ins instead, so a classic token with only `read:packages` (what Registries needs) is enough to update; `latest` then has no `publishedAt` unless the image says when it was made, and its `notes` say the release notes are on GitHub. A 401 is never covered this way. Reasons: `needs_token` (no token saved), `token_rejected` (a token is saved but GitHub answers 401, expired, deleted or mistyped, or 404 because it cannot read the repository; the message says which), `rate_limited`, `offline`, `error`. `note` on a successful check says the release was found but its image could not be read with the sign-ins Yard has (an update would fail at the pull). Saving a token checks at once and answers with the new status; every check is logged (`self-update: checked` / `check failed` / `release found but the image is not reachable`).
- **Update job** (`self-update`, locks `yard-self-update`), in the Yard that is running:
  1. audit `yard.update.start`;
  2. when the running image has no tag that still names it (the containerd image store after a pull or rebuild of the same tag), tags its image ID `yard:rollback-<UTC yyyymmddhhmmss>` first (an earlier attempt's tag is reused), then pulls the image through the Docker Engine API (skipped with `pull: false`), signing in to ghcr.io with the sealed token if there is one, and checks it is on the box;
  3. starts a one-shot container `yard-updater` from the **new** image: `yard self-update --from <this container> --image
     <ref> …`, with the Docker socket and `/srv/yard`, host network, auto-removed. It is the only thing that can
     replace Yard while Yard is stopped.
- **The helper** (`yard self-update`, never opens the database), each step logged to the job's log and to the outcome:
  1. reads the old container's full definition and both images' (the new image must be there: it pulls nothing);
  2. creates the new container as `yard-next` while the old one still runs, so a bad definition fails before anything is
     stopped. It has the old container's `HostConfig` as the engine reported it (privileged, pid, network, restart
     policy, binds), its environment and labels, and the new image. Fields that only came from the old image (command,
     health check, image labels, image environment) are dropped so the new image's own apply. The label
     `yard.run.image` is set to the new reference, so install.sh repairs keep it;
  3. stops the old container (30 s), renames it `yard-previous`, renames `yard-next` to `yard`, starts it;
  4. waits up to 2 minutes for `GET /api/health` to answer `{"status":"ok"}` on the HTTP listener, failing at once if the
     new container stops;
  5. healthy: removes `yard-previous`, and the `yard:rollback-…` tag if one was made. After a rollback the tag stays (the old container runs on that image and the engine would refuse to drop its last name); the next update reuses it. Not healthy, or any step after the stop failing: removes the new container,
     renames the old one back and starts it again (if that fails, recreates it from the saved definition on the old image
     ID), waits for health again.
- **The outcome** is written to `/srv/yard/selfupdate/outcome.json` (status `succeeded`, `rolled_back` or `failed`, the
  message, both versions and every step). The helper writes it only after the new container answered its health check, which takes the new Yard under a second, so the Yard that starts afterwards looks for it every 2 seconds for its first 10 minutes. It audits it (`yard.update.succeeded`,
  `yard.update.rolled_back`, `yard.update.failed`, with the steps in `detail`), settles the update's job record (the
  restart had marked it failed) and serves it as `lastOutcome`.
- **Going back** is the same operation with an older version: `{"version": "0.1.4"}`.
- The previous outcome stays on screen until the helper is about to start, so an update that fails earlier (an image that is not on the box, a failed pull) does not erase it.
- If the helper cannot even start, or a step fails before the old container is stopped, nothing has changed and the job
  fails with the reason. If the box is left without a running Yard (both containers broken), the old container is kept as
  `yard-previous` and `install.sh` repairs.

## `GET /api/yard/host/yard`

```json
{
  "version": "0.1.0",
  "image": "ghcr.io/jessevl/yard:latest",
  "canUpdate": true,
  "currentIsRelease": true,
  "updateAvailable": true,
  "tokenSet": false,
  "updatingJob": "",
  "check": {
    "state": "ok",
    "checkedAt": "2026-10-30T10:00:00Z",
    "latest": {
      "version": "0.2.0", "tag": "v0.2.0", "image": "ghcr.io/jessevl/yard:0.2.0",
      "digest": "sha256:…", "notes": "## What's changed\n* …", "url": "https://github.com/jessevl/yard/releases/tag/v0.2.0",
      "publishedAt": "2026-10-30T09:58:00Z"
    }
  },
  "lastOutcome": null
}
```

- `check.state` is `never`, `ok` or `cant_check`; a `cant_check` carries `reason` and a `message` for the screen.
- `canUpdate` is false, with `cannotUpdateReason`, when Yard does not know its own container (not made by install.sh, or the
  example box).
- `updatingJob` is the job to follow (`/api/yard/jobs/<id>`) while an update runs. The page loses its connection when
  Yard restarts; it reconnects, then reads `lastOutcome`.
- `lastOutcome`: `{status, message, fromImage, toImage, fromVersion, toVersion, startedAt, finishedAt, steps[{at, text}], jobId}` or `null`.

## `POST /api/yard/host/yard/check`

Checks now and answers like `GET`. A failed check is still `200`, with `check.state: "cant_check"`.

## `POST /api/yard/host/yard/update`

Body (all optional): `{"version": "0.2.0", "image": "ghcr.io/jessevl/yard:0.2.0", "pull": true}`. Without a body it updates
to the checked release. `image` overrides the whole reference and `pull: false` uses an image already on the box (this is how
the VM suite moves between two locally built tags). Only images of `ghcr.io/jessevl/yard` (any tag or digest) are accepted: any other repository is a `400` ("Yard can only update to images from ghcr.io/jessevl/yard"), unless Yard runs with the environment variable `YARD_DEV_IMAGES=1` (the VM suite; `install.sh` stores it in `yard.run.env`, so repairs and self-updates keep it). Yard does not verify the cosign signature itself. `202 {"jobId"}`. Errors: `400` for a bad version or reference, `409` when no
newer version is known, an update is already running, or Yard cannot find its own container, `502` when the job cannot start.

## `PUT /api/yard/host/yard/token`, `DELETE …/token`

`PUT {"token": "…"}` stores the GitHub access token (sealed; audit `yard.update.token.set`), `DELETE` removes it
(`yard.update.token.clear`). Both answer with the status.

## A private fork: the token from install.sh

When the image package is private, `docker pull` is refused with unauthorized or denied. Then `install.sh` asks on the terminal for a GitHub token with `read:packages` (input hidden; it refuses to go on without a terminal and says to run it interactively), writes the token into a temporary `DOCKER_CONFIG` (never in argv; not `docker login`, which could hand it to a credential helper outside that directory) that is deleted afterwards, and pulls. Only after the pull worked does it write the token to `/srv/yard/selfupdate/token.in` (mode 0600). Yard seals it at its next start as the same token as `PUT …/token` (audit `yard.update.token.set`, actor `install`) and deletes the file; it never shows up in any API answer (`tokenSet` only). Self-update's pull and the release check then authenticate to ghcr.io with it (`X-Registry-Auth`). At the same time Yard stores it as the `ghcr.io` sign-in of [Private registries](registries.md) (user name `yard`, audit `registry.save`, actor `install`), so `yard-proxy` and the apps pull their private images with it from the first start; a `ghcr.io` sign-in that already exists is left as it is. The person can replace or remove it under Apps → Images; that does not touch the self-update token.

## Audit actions

`yard.update.start` (actor, image, from, job), `yard.update.failed` (pull failed), `yard.update.succeeded`,
`yard.update.rolled_back`, `yard.update.failed` (from the outcome, actor `system`), `yard.update.token.set`, `yard.update.token.clear`.
