# Pre-built apps: the catalogue

The list behind the Pre-built apps page (`/apps/prebuilt`). The catalogue is a fixed list of apps shipped inside Yard: no remote index, no way to add an entry. Code: `backend/internal/catalogue`.

An **entry** is a Go value (`catalogue.Entry`): id, name, one-line summary, section, image, floor (the bundled minimum release), embedded compose file, web port, the container paths that are files (`yard.files`), a `Recipe` and the kinds of link it makes. A `Recipe` is what Yard does to one app beyond running its compose file: `Prepare` (first config before the first start), `Configure` (after the health check), `ResetPassword` and `Link` (idempotent).

Sections:

- `yard`: Harbour, Drift, Lighthouse and Reel, the first entries. Their recipe delegates to `internal/suite`: the setup claim, the password reset through the app's environment and the database admin switch. They are installed, retried and managed through the **suite endpoints** in [suite.md](suite.md) (`POST /api/yard/suite/{id}/install` and the others), which already handle placement; the `installPath` of each entry says which. Nothing about those endpoints changed.
- `media`: the media app of the pre-built apps catalogue (SABnzbd), listed after the Yard apps. Their setup, passwords and keys are in [media.md](media.md); its `installPath` is `/api/yard/media/setup`.

All endpoints need a signed-in admin: `401` without a session, `403` for anyone else.

## `GET /api/yard/prebuilt`

Response `200`:

```json
{
  "entries": [
    {
      "id": "drift", "name": "Drift", "summary": "Notes, tasks and files.", "section": "yard",
      "image": "ghcr.io/jessevl/drift", "webPort": 8090,
      "files": ["/app/pb_data/storage"],
      "state": "running", "version": "0.1.9", "minimum": "0.1.9",
      "placement": { "state": {"serial": "S1", "name": "system"}, "files": {"serial": "S2", "name": "data1"} },
      "installPath": "/api/yard/suite/drift/install"
    }
  ]
}
```

- `state`: `not-installed`, `installing` (the first deploy runs), `running`, `waiting` (a disk the app uses is not mounted; `waitingFor` names it), `attention` (failed, unhealthy or restarting) or `stopped` (a person stopped it; not one of the five on the page, shown as "Stopped").
- `version`: the installed release tag, or `latest` before an install (the newest release is looked up when the install starts). `minimum` is the bundled floor.
- `placement`: where the app's state and files live, read from its compose file, or where a new install would put them. `files` is `null` when they sit together. The same shape as the suite install answer. `filesInState` is true for an installed Yard app whose files still sit inside its `./data`: the screens offer a move of them to a Files disk, an `app-files` move ([moves.md](moves.md)).
- `files`: never `null`. `waitingFor` (left out when empty) lists the disks the app waits for while `state` is `waiting`.

Entries are in the order the page shows them. Nothing here is a secret.
