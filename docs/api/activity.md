# Activity

The activity feed: what happened on the box, for Overview's Activity card and the full list behind "All
activity". Entries live in the `events` collection (migration 005, no API rules) and are written by Go code through
`activity.Record`. Code: `backend/internal/activity`.

Every endpoint needs a signed-in admin (`Authorization: <token>`): `401` without one, `403` for anyone else.

## The entry object

```json
{
  "id": "q8w2e4r6t8y0u1i",
  "created": "2026-10-22 11:05:12.034Z",
  "updated": "2026-10-22 11:07:40.511Z",
  "kind": "container.restart",
  "level": "failed",
  "title": "paperless-webserver restarted: out of memory (exit 137)",
  "detail": "",
  "link": "/apps/paperless",
  "actor": "system",
  "count": 2
}
```

| Field | Meaning |
|---|---|
| `created` | When it first happened. The feed is ordered by it. |
| `updated` | When it last happened (the latest merged repeat). |
| `kind` | What happened, as a dotted name (see below). |
| `level` | `info` (nothing to do), `watch` (keep an eye on it) or `failed` (act on it). The UI pairs each with an icon or word. |
| `title` | One line, as the feed shows it. |
| `link` | Where the entry leads in the UI, or empty. |
| `actor` | `user:<id>`, `system` or `schedule:<name>`. |
| `count` | How many times it happened. Repeats (same container and kind) within **5 minutes of the first** merge into one entry; the merged entry takes the latest title and level. |

## GET /api/yard/activity

Newest first. Query:

| Param | Default | Meaning |
|---|---|---|
| `limit` | 50 | 1–200 entries. |
| `before` | | A `created` value (URL-encoded): only older entries. Use the previous page's `next`. |

```json
{ "items": [ /* entries */ ], "next": "2026-10-22 03:20:00.112Z" }
```

`next` is empty on the last page. `400` for a bad `limit` or `before`.

## Realtime: `activity`

Subscribe to the topic `activity` through PocketBase's realtime API. Each new entry, and each entry a repeat merges
into, is sent as the entry object. Only admins receive it; other clients may subscribe but get nothing. A merged
entry arrives again with the same `id`, so the UI replaces it in place.

## Kinds

From the Docker events watcher (`internal/apps`), one per container:

| Kind | Level | Title |
|---|---|---|
| `container.restart` | `failed` after a crash or OOM, `info` when asked for | `paperless-webserver restarted: out of memory (exit 137)` |
| `container.die` | `failed` (non-zero exit), `info` (exit 0) | `paperless-webserver exited: exit 1` / `… exited` |
| `container.stop` | `info` | `speedtest-tracker stopped` |
| `container.start` | `info` | `jellyfin started` |
| `container.unhealthy` | `watch` | `paperless-webserver is unhealthy` (on the change, not on every failed check) |
| `container.healthy` | `info` | `paperless-webserver is healthy again` (only after unhealthy) |

The engine reports a crash and its restart as separate events (oom, die, start). A die is held for 90 s, since the
engine waits up to a minute between restarts in a crash loop. A start within that time makes one `container.restart`
entry with the reason it died (out of memory when an `oom` event preceded it, otherwise the exit code); without one it
becomes `container.stop` (a `kill` or `stop` came first) or `container.die`. The watcher only reads events from the
moment Yard starts; after a broken stream it replays from the last event it saw.

Containers are named `<project>-<service>` for compose containers and by their name otherwise. Links point at
`/apps/<slug>`; Yard's own containers have none.
