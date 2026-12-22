# App updates

Registry checks, the update policy, the update flow with health wait and automatic rollback, History and manual rollback. Code: `backend/internal/updates`. The pre-update backup and database
restore are the backup hook from [backups.md](backups.md) (it does nothing when no backup destination is set up).

Every endpoint needs a signed-in admin (`Authorization: <token>`): `401` without one, `403` for anyone else. `{slug}`
is the app's slug: its directory name under `/srv/yard/apps`, or the slug in its `apps` record (an app adopted by link keeps its
original directory and project name).

**Which apps.** An app is managed here the way the apps list decides it: it has a record in the `apps` collection (deployed
or adopted, whatever directory it runs from), or else its compose project runs from `/srv/yard/apps/<slug>`. Every compose
command below uses the app's real project name and directory (`-p <project> --project-directory <dir>`), which are the slug
and `/srv/yard/apps/<slug>` only for apps Yard created.

## How it works

- **Check.** For each service of a managed app, Yard asks the image's own registry (from the image reference: Docker
  Hub, ghcr.io, quay.io, a self-hosted one) for the digest the tag points at (anonymously, or signed in when [Registries](registries.md) has a sign-in for that registry), and compares it with the
  repo digests of the image that runs. A different digest is "update available". A `HEAD` request is enough when
  nothing changed. For a version tag (`1.4.2`, `v16`) it also lists tags and reports the newest newer one of the same
  shape, and **a newer patch or minor tag is an update too**: the service gets a `target`, `available` is true.
  A newer major tag is only reported (`major`), except for the bundled suite apps (drift, harbour, lighthouse, reel:
  the slug and the image repository both match), whose `target` takes any newer tag. When the registry no longer has
  the tag that runs (it was deleted, or the project moved and published its images again), the newer version tags are
  still offered this way; with none, the row says the registry has no such tag. Images pinned by digest, built on the box or on a registry Yard has no sign-in for are shown with a reason
  instead of failing the app.
- **Daily.** Once a day per app (apps set to `off` are skipped). A new digest is announced once in the activity feed
  (`app.update_available`).
- **Update job** (`app.update`, locks `app:<slug>`):
  1. records the images that run (service, reference, image ID, digest);
  1a. for each service with a `target` (a version move), plans the edit of its `image:` line in the app's compose file; a
     file Yard cannot edit for sure (variable, digest, merge key, flow style, the line not in this file) stops the update
     here with a message that says to change the tag by hand;
  2. runs the backup hook (pre-update backup; a failure here stops the update before anything changes);
  2a. writes the new tag into the compose file (only that line changes, comments and line endings kept) and audits it as
     `app.image_tag`; if the pull then fails the old text is written back;
  3. `docker compose -p <project> --project-directory <dir> pull`;
  4. if no tag now points at a different image, ends: nothing to update;
  5. removes `yard.rollback.yml` if an earlier rollback left one, then
     `docker compose -p <project> --project-directory … up -d --wait --wait-timeout <seconds>` (5 minutes by default);
  6. writes a History record, an activity entry and a notification.
- **Automatic rollback.** If step 5 fails (a container stays unhealthy or does not start), Yard puts
  the compose file back byte for byte (audited as `app.image_tag` with `restored`), then writes
  `<dir>/yard.rollback.yml`, which sets `image:` for every service to the image ID it ran before (plus a `yard.image` label with the tag it had), and
  runs `up -d --wait` with the app's own compose files plus that file. Then the hook restores the backup made before the update (database included, see [backups.md](backups.md)).
  The update job ends `failed` whether going back worked or failed. Match its ID to `jobId` in History.
  Only `rolled_back` confirms recovery. If either the old images or the backup could not be restored, the result is
  `rollback_failed`. Without a matching record, show the job error and leave recovery unconfirmed.
- **Manual rollback** (`app.rollback`) also puts the tag of each service back in the compose file when it differs from
  the one running (the tag of the History record's `from` image), so the file, the pin and the version shown agree.
- **The pin stays** after a rollback, so restarts keep the old images. The next update removes it. Anything else that
  runs `docker compose` for the app (redeploy, restart, recreate) must pass `compose.Files(dir, configFiles)`
  as `-f` files, or the containers would be recreated from the tags again.
- **Old images** are not removed by Yard; image cleanup (keep 7 days) comes with the Docker pages' prune.
- **Patch policy.** In the nightly window (03:00 for 2 hours, local time) an app with policy `patch` is updated
  unattended when every image with an update has a tag with at least two version numbers (`1.4.2`, `v16.2`, `1.27`).
  Never for `latest`, untagged or one-number tags like `16`. An app that ran in the last 24 hours is not retried.
  A version move is applied only as a **patch** move (`1.4.2` → `1.4.9`, the newest tag with the same first two numbers);
  an app whose only newer tag is a minor or a major one is left alone.

## The update state object

```json
{
  "slug": "immich",
  "policy": "ask",
  "checkedAt": "2026-10-28T12:00:00Z",
  "available": true,
  "images": [
    {
      "service": "immich-server",
      "image": "ghcr.io/immich-app/immich-server:v1.131.3",
      "current": "sha256:…",
      "latest": "sha256:…",
      "available": true,
      "newer": { "patch": "v1.131.4", "minor": "v1.132.0", "major": "v2.0.0" },
      "target": "v1.132.0",
      "major": "v2.0.0",
      "currentVersion": "v1.131.3",
      "latestVersion": "v1.131.4",
      "notes": "https://github.com/immich-app/immich/releases"
    },
    { "service": "database", "image": "postgres:16", "current": "sha256:…", "latest": "sha256:…", "available": false, "newer": {} },
    { "service": "tool", "image": "yard-local/tool:dev", "available": false, "newer": {}, "skipped": "built on this machine" }
  ]
}
```

| Field | Meaning |
|---|---|
| `policy` | `ask` (default), `patch` or `off`. Read from `apps.updatePolicy` of the app's record; an app without a record always has `ask`. |
| `checkedAt` | `null` until the first check. |
| `available` | Any image has a new digest or a `target` version. A newer major alone does not count (except for a suite app). |
| `images[].current`, `latest` | Repo digest running now; digest the registry has for the tag. |
| `images[].newer` | Newest newer tag of the same shape, by step: `patch` (same first two numbers; only for tags with three or more numbers), `minor` (same first number), `major`. Absent keys mean none. |
| `images[].target` | The version tag an update moves the service to: the newest `minor` else `patch` tag (a suite app: the newest of all, major included). Absent when there is no newer tag. A newer version supersedes a new build of the old tag, so a service with both has the `target` (one round for Update all). When present `available` is true, and `latest` is the digest the current tag still has. |
| `images[].major` | The newest newer major tag, for an app that is not a suite app: offered with `POST …/update {"major": true}` and never included otherwise. `majorSkipped: true` when the person skipped it. |
| `images[].currentVersion`, `images[].latestVersion` | What the running image and the tag's newest image say they are (their `org.opencontainers.image.version` label); the UI headlines an update with them. `latestVersion` is read from the registry only when the tag moved, and is absent when the image does not say. |
| `images[].notes` | Where to read what changed: the image's `org.opencontainers.image.source` label, else its `org.opencontainers.image.url`, else `github.com/linuxserver/docker-<name>` for linuxserver.io images, else `github.com/<owner>/<repo>` for `ghcr.io/<owner>/<repo>`, else the image's Docker Hub page. A GitHub repository links to its `/releases`. Only ever a web link. |
| `images[].skipped` | Why the image was not checked: `pinned by digest`, `built on this machine`, `the container does not run a tagged image`. |
| `images[].error` | Why the registry check failed, for example `The registry needs a sign-in for this image.` |

## GET /api/yard/updates

```json
{ "apps": [ /* update state objects, by slug, for apps checked at least once */ ], "available": 2 }
```

`available` counts apps with an update. Drives the Updates tab and the "updates" filter.

## POST /api/yard/updates/check

Checks now and waits for the registries. Body `{"slug": "immich"}` checks that one app whatever its policy;
no body checks every app that is not `off` and answers like `GET /api/yard/updates`. `404` for an unknown slug,
`502` when Docker does not answer. For one app the answer is `{"apps": [<state>]}`.

## GET /api/yard/apps/{slug}/updates

One state object. An app never checked answers with `policy: "ask"`, `checkedAt: null`, no images.

## PUT /api/yard/apps/{slug}/update-policy

Body `{"policy": "ask" | "patch" | "off"}`. Answers with the state object. `400` for another value, `404` for an
unknown app, `409` when Yard has no record of the app (it is not one Yard manages: adopt it first), so there is nowhere to keep a policy. The example box (`YARD_HOST=fake`) starts with a record for each of its managed apps. The policy is stored in `apps.updatePolicy`. Audited as `app.update_policy`.

## PUT /api/yard/apps/{slug}/skip-update

Body `{"skip": true}` skips the update the stored check shows ("Skip this version"): each available image gets `available: false, skippedVersion: true` (and `majorSkipped: true` when a `major` is offered), and the state's `available` follows. The digest, or for a version move the `target` tag (a major under `<service>@major`), is kept per service in `apps.skippedUpdate` (migration 041), so every later check keeps the image as skipped until the registry has a different digest or a newer target, then offers it again. `{"skip": false}` clears it and the update shows again at once. Neither calls a registry. Answers with the state object. `409` when Yard has no record of the app. Audited as `app.update_skip` or `app.update_unskip`. The update flow itself ignores a skip: "Update now" on the app still works if the person changes their mind in another way.

## POST /api/yard/apps/{slug}/update

Starts an update job. Optional body `{"major": true}` also moves services that have a newer `major` tag to it; without it Yard takes patch and minor moves only (suite apps: every newer tag), so Update all and the schedule never take a major. `409` with "There is no newer major version to update to." when `major` is asked for and no service has one. Which services move, and to what, is read from the stored check; the audit record `app.update` lists them as `moves` (`service`, `from`, `to`), and every write of the compose file is audited as `app.image_tag` (`file`, `moves`, `rollback`, or `restored`). `202` with `{"jobId": "…"}`; follow it with `/api/yard/jobs/{id}` and `/log`. `404` when the
app is not managed or its directory has no compose file (`compose.yaml`, `compose.yml`, `docker-compose.yaml` or `docker-compose.yml`), `409` when an update or rollback of the app is already queued or running, `409` with `Disk data1 is not ready. Connect it, then try again.` when a disk that holds a bind source of its compose file is not mounted (the same check, and the same sentence, as deploy; nothing runs; the scheduled update logs it and tries again at the next check), `502` when Docker
does not answer. Audited as `app.update`. Job kind `app.update`, resource `app:<slug>`.

## GET /api/yard/apps/{slug}/history

History, newest first. Query `limit` (1–200, default 50). An app without runs answers `[]`.

```json
[
  {
    "id": "q8x2…",
    "slug": "immich",
    "kind": "update",
    "result": "updated",
    "from": [ { "service": "immich-server", "image": "ghcr.io/…:v1.131.3", "imageId": "sha256:…", "digest": "sha256:…" } ],
    "to":   [ { "service": "immich-server", "image": "ghcr.io/…:v1.131.3", "imageId": "sha256:…", "digest": "sha256:…" } ],
    "restorePoint": "",
    "healthy": true,
    "createdBy": "user:a1b2c3d4e5f6g7h",
    "jobId": "k3v9x0q2m1b7c4d",
    "created": "2026-10-28 03:10:41.120Z",
    "started": "2026-10-28 03:10:02.001Z",
    "finished": "2026-10-28 03:10:41.100Z",
    "canRollback": true
  }
]
```

| Field | Meaning |
|---|---|
| `kind` | `update` or `rollback`. |
| `result` | `updated`: new images healthy. `rolled_back`: the update failed and the old images are back (`error` says why). `rollback_failed`: the update failed and so did going back. `restored`: a manual rollback worked. `failed`: a manual rollback failed and the previous state was put back. |
| `from`, `to` | The images before and after, per service. |
| `restorePoint` | The pre-update backup, `"<destination id>:<snapshot id>"` (see [backups.md](backups.md)); empty when no destination was set up. |
| `healthy` | Every container was healthy when the run ended. |
| `createdBy` | `user:<id>` or `schedule:updates`. |
| `canRollback` | The run changed something and every image in `from` is still on the box. |

## POST /api/yard/apps/{slug}/rollback

Goes back to the images in `from` of a History record. Body `{"version": "<history id>", "restoreData": false}`. With `restoreData` the app's data also goes back to the pre-update backup (`restorePoint`) of that run, after the images are back; it does nothing when the run made no backup, and everything the app saved since the update is lost, so the UI asks (on by default when a backup exists). If the restore fails the run ends `rollback_failed` with the images already back. `202` with `{"jobId"}`.
`400` without a version, `404` for an unknown version or app, `409` when the images are gone, another run is
active or a disk that holds a bind source of the app is not mounted (`Disk data1 is not ready. Connect it, then try again.`). Job kind `app.rollback`. If the pinned recreate fails, Yard pins the images it started from again, so a failed
rollback never leaves the app half way. Audited as `app.rollback` (with whether the data was restored).

## Written elsewhere

- Jobs (`app.update`, `app.rollback`): [jobs.md](jobs.md).
- Activity kinds: `app.update_available`, `app.update.updated`, `app.update.rolled_back`,
  `app.update.rollback_failed`, `app.rollback.restored`, `app.rollback.failed`.
- Notifications: one per finished run (good news as a resolved message, a rollback as `watch`, a failed rollback as
  `failed`).
