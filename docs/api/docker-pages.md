# Docker pages: details, removal and clean-up

The Docker pages (Containers, Images, Volumes, Networks, and the totals) read from the lists in
[apps.md](apps.md#the-docker-pages). This file covers what a row's side panel and the **Clean up** menu call:
inspect per image, volume and network, removing one thing, and pruning. The container's own inspect and its start,
stop, restart and recreate are in [apps.md](apps.md#get-apiyardcontainersid).

All endpoints are admin only (`401` without a session, `403` for a member), and every change is written to
the audit log **before** it is made; if that write fails nothing is changed (`500`). Error answers are
`{ "message", "status", "data" }`; the `message` is meant to be shown as is.

## The safety rules the server enforces

The same rules decide what each list row says in `removable` and `blocked` (a sentence, empty when removable), so a
screen can disable a button and show the reason without guessing.

| Thing | Never removed from here | Refused with 409 while |
|---|---|---|
| Container | Yard's own containers (`403`); containers of a managed app (`409`, "use Recreate or Remove app") | it is not stopped; only `exited`, `created` and `dead` containers go |
| Image | Yard's own image `ghcr.io/jessevl/yard` (`403`) | any container, running or not, was created from it |
| Volume | A volume labelled with the compose project of a managed app (`403`) | any container mounts it |
| Network | `bridge`, `host`, `none`, the `yard` network and anything labelled `yard.*` (`403`) | any container is connected |

- **Nothing is forced.** Image and volume removal never send `force`; a container is removed without force and without
  its anonymous volumes (they stay and appear on the Volumes page, where removing one needs a typed confirmation).
- **Bulk clean-up is Yard's own list, not the engine's prune** (except the build cache). The engine's prune would also
  take what belongs to Yard's apps, so Yard picks candidates with the rules above and removes them one at a time. Each
  `GET …/prunable` shows exactly what the matching `POST …/prune` will remove right now, and `kept` lists what it leaves
  alone and why.
- Prune answers `200` even when some items failed: look at `skipped`.
- **Volumes need a one-time confirm token** (below); everything else needs only the admin session. The screens are
  expected to ask for a typed confirmation that names exactly what is lost before calling any of these.

## Shared shapes

```jsonc
// Prunable: GET …/prunable
{ "items": [ { "id": "…", "name": "…", "size": 1234, "detail": "unused" } ],   // size 0 when unknown (containers)
  "size": 1234,                                                                // sum of item sizes
  "kept": [ { "name": "…", "reason": "Needed to roll back immich." } ] }

// PruneResult: POST …/prune
{ "removed": [ /* same items */ ], "skipped": [ { "name": "…", "reason": "…" } ], "freed": 1234 }

// UsedBy (side panels): a container using the thing
{ "id": "…", "name": "immich-database-1", "state": "running", "app": "immich" }

// Confirmation: POST …/remove-confirmation, POST …/prune-confirmation
{ "token": "…", "expires": "2026-10-30T12:10:00Z" }
```

## Fields for the pages

`GET /api/yard/docker/containers|images|volumes|networks` rows also carry `removable` (bool) and `blocked` (string,
omitted when removable). Image rows also carry `rollbackFor`: slugs of apps whose latest update can be rolled back to
that image. A volume row's `size` is `-1` when the engine has not computed it.

## Containers

### DELETE /api/yard/containers/{id}

Remove one stopped container. `{id}` is a full ID, a 12+ character prefix or a name. No body.

`200` `{ "id", "name", "action": "remove" }`. Audit `container.remove`, target `container:<name>`, detail `id`,
`image`, `state`.

Errors: `404` unknown; `403` Yard's own container; `409` the container belongs to a managed app (message names the
app) or is not stopped; `502` the engine refused (its reason is in the message).

### GET /api/yard/docker/containers/prunable

`Prunable` of the stopped containers a prune would remove (`items[].detail` = "image, status"). `kept` lists stopped
containers it will not touch (Yard's own, managed apps').

### POST /api/yard/docker/containers/prune

No body. Removes the `prunable` items. `PruneResult` (`freed` is always `0`: container sizes are not known).
Audit `docker.container.prune`, target `docker:containers`, detail `containers` (names).

## Images

`{id}` is an image ID (`sha256:…`, with or without the prefix, or a 12+ character prefix) or a tag.

### GET /api/yard/docker/images/{id}

The list row (`id`, `tags`, `size`, `created`, `containers`, `apps`, `inUse`, `dangling`, `rollbackFor`, `removable`,
`blocked`) plus:

| Field | Meaning |
|---|---|
| `digests` | Repo digests (`ghcr.io/jessevl/drift@sha256:…`) |
| `architecture`, `os`, `author` | From the image config |
| `registry` | Host of the first tag (`ghcr.io`, `docker.io`); empty for an untagged image |
| `source` | The `org.opencontainers.image.source` label, a web link when the image sets it |
| `env` | `[ { name, value, masked } ]`, secrets masked like container inspect |
| `command`, `entrypoint`, `workingDir`, `user` | Config |
| `ports` | Exposed ports, `"8080/tcp"`, sorted |
| `labels` | All image labels |
| `layers` | Number of layers |
| `history` | `[ { createdBy, created, size } ]`, newest first |
| `usedBy` | `UsedBy[]`: every container created from it |

`404` unknown image.

### DELETE /api/yard/docker/images/{id}[?tag=repo:tag]

Without `tag`, takes every name off the image (tags one by one, so an image with several tags goes without `force`),
which deletes it. With `tag`, takes only that name off (the image stays if it has other names); `404` if the image has
no such tag.

`200` `{ "id", "removed": ["ghcr.io/jessevl/drift:2.4.0"] }` (the ID when the image had no tag). Audit
`docker.image.remove`, target `image:<first name>`, detail `id`, `names`, `size`, `rollbackFor`.

Errors: `404`; `403` Yard's own image; `409` in use ("In use by a, b. Remove or recreate those containers first.") or
the engine's own 409 text. **An image listed in `rollbackFor` can be removed**, but then that app can no longer roll back
to it: the screen must say so in its confirmation (list the apps).

### GET /api/yard/docker/images/prunable?dangling=true|false

`dangling` defaults to `true` (untagged images only); `false` means every unused image. `Prunable` with `items[].detail`
`"untagged"` or `"unused"`, biggest first. `kept` lists Yard's own images and images an app's latest update can roll back
to. Images in use are left out of both lists.

### POST /api/yard/docker/images/prune

Body `{ "dangling": true }` (optional; omitted or empty body means `true`). Removes the `prunable` items. `PruneResult`;
`freed` is measured from the engine's layer usage before and after (shared layers of images that stay are not counted),
so it can be less than the sum of the item sizes. Audit `docker.image.prune`, target `docker:images`, detail `dangling`,
`images`.

## Volumes

A volume is data. Removal needs two requests: one that checks the typed word and returns a token, and one that spends it.
A token works once, for one volume (or for the prune), and expires after 10 minutes. A restart of Yard invalidates tokens.

### GET /api/yard/docker/volumes/{name}

The list row (`name`, `driver`, `mountpoint`, `created`, `size`, `containers`, `apps`, `inUse`, `anonymous`, `removable`,
`blocked`) plus `scope`, `project` (compose project label), `labels`, `options`, `usedBy` (`UsedBy[]`). Whether a
backup job covers the volume is not here: join with `GET /api/yard/backups/coverage` and the jobs. `404` unknown.

### POST /api/yard/docker/volumes/{name}/remove-confirmation

Body `{ "typed": "<volume name>" }`. `200` `Confirmation`. `400` when what was typed is not exactly the name; `403`/`409`
with the reason when the volume cannot be removed at all (the person is not asked to type anything for those); `404`.

### DELETE /api/yard/docker/volumes/{name}

Body `{ "confirm": "<token>" }` (a JSON body on DELETE). `200` `{ "name", "freed" }` (`freed` = the size, `-1` unknown).
Audit `docker.volume.remove`, target `volume:<name>`, detail `size`, `anonymous`, `project`.

Errors: `400` missing, expired, spent or other-volume token (the person types the name again); `403` the volume belongs to
a managed app ("Remove the app (with its data) to delete it"); `409` a container mounts it (names them); `404`.

### GET /api/yard/docker/volumes/prunable

`Prunable` of unused volumes (`detail` `"unused"` or `"anonymous, left by a removed container"`), by name. `kept` lists
unused volumes that belong to a managed app. Show these names and their sizes before asking for the typed phrase.

### POST /api/yard/docker/volumes/prune-confirmation

Body `{ "typed": "delete volumes" }`. `200` `Confirmation`; `400` otherwise.

### POST /api/yard/docker/volumes/prune

Body `{ "names": ["…"], "confirm": "<token>" }`. `names` is required and must be the list the person reviewed: only names
that are **still** prunable are removed, anything else lands in `skipped` ("No longer unused, or not Yard's to remove").
`PruneResult` (`freed` = sum of sizes). Audit `docker.volume.prune`, target `docker:volumes`, detail `volumes`, `skipped`.
`400` for no names, or a missing, expired, spent or wrong token.

## Networks

`{id}` is a network ID, a 12+ character prefix or a name.

### GET /api/yard/docker/networks/{id}

The list row (`id`, `name`, `driver`, `scope`, `subnet`, `gateway`, `internal`, `builtin`, `containers`, `apps`, `inUse`,
`removable`, `blocked`) plus `created`, `ipv6`, `attachable`, `project` (compose project label), `managedBy` (slug of the
Yard app that project belongs to, if any; removing its network is allowed when empty and compose makes it again on the
next start, so the screen may add a warning), `labels`, `options` and `endpoints`:

```json
{ "id": "…", "name": "immich-database-1", "state": "running", "app": "immich",
  "ipv4": "172.19.0.2", "ipv6": "", "mac": "02:42:ac:13:00:02", "aliases": ["immich-database-1", "database"] }
```

`ipv4` is empty for a stopped container. `404` unknown.

### DELETE /api/yard/docker/networks/{id}

No body. `200` `{ "id", "name" }`. Audit `docker.network.remove`, target `network:<name>`, detail `id`, `project`. Errors: `404`;
`403` built-in (`bridge`, `host`, `none`) or Yard's own network; `409` containers are connected (names them).

### GET /api/yard/docker/networks/prunable and POST /api/yard/docker/networks/prune

`Prunable` / `PruneResult` of networks with nothing connected. Compose networks of managed apps and Yard's own are never
included (`kept` says why). Prune: audit `docker.network.prune`, target `docker:networks`, detail `networks`.

## Build cache

### POST /api/yard/docker/builder/prune

No body. Clears all unused build cache with the engine's prune (`/build/prune?all=1`; in-use records stay). `200`
`{ "freed": 1234 }` bytes. The size beforehand is `buildCache.reclaimable` in `GET /api/yard/docker/df`. Audit
`docker.buildcache.prune`, target `docker:buildcache`. `502` when the engine refuses.

## The Clean up menu

One menu over the four pages built from calls above. "Could free X" per item:

| Item | Size before | Preview | Run |
|---|---|---|---|
| Unused images | `images.reclaimable` in `GET …/df` (or `Prunable.size` of `images/prunable?dangling=false`) | `GET …/images/prunable` | `POST …/images/prune` |
| Stopped containers | none | `GET …/containers/prunable` | `POST …/containers/prune` |
| Unused volumes | `Prunable.size` | `GET …/volumes/prunable` | `prune-confirmation`, then `POST …/volumes/prune` |
| Unused networks | none (a few bytes) | `GET …/networks/prunable` | `POST …/networks/prune` |
| Build cache | `buildCache.reclaimable` | none | `POST …/builder/prune` |

## Audit actions

`container.remove`, `docker.container.prune`, `docker.image.remove`, `docker.image.prune`, `docker.volume.remove`,
`docker.volume.prune`, `docker.network.remove`, `docker.network.prune`, `docker.buildcache.prune`. Each carries the
actor, the address the request came from and the detail named above.
