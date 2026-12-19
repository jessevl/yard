# Jobs

Long-running work a person waits on (deploys, updates, apt runs, backups) runs as a job: a record in the `jobs`
collection, a log file at `<dataRoot>/jobs/<id>.log`, and live updates. Packages start jobs in Go
(`internal/jobs`); this API reads and cancels them. Code: `backend/internal/jobs/api.go`.

Every endpoint needs a signed-in admin (`Authorization: <token>`): `401` without one, `403` for anyone else.

## The job object

```json
{
  "id": "k3v9x0q2m1b7c4d",
  "kind": "app.deploy",
  "resource": "app:nextcloud",
  "status": "running",
  "progress": 40,
  "message": "Pulling images",
  "actor": "user:a1b2c3d4e5f6g7h",
  "error": "",
  "created": "2026-10-22 09:14:02.511Z",
  "started": "2026-10-22 09:14:02.530Z",
  "finished": ""
}
```

| Field | Meaning |
|---|---|
| `kind` | What runs, as a dotted name. |
| `resource` | What it locks (`app:<id>`, `disk:<serial>`, `host:apt`); empty for jobs that lock nothing. |
| `status` | `queued`, `running`, `succeeded`, `failed` or `cancelled`. |
| `progress` | 0–100. Set to 100 when the job succeeds. |
| `message` | The current step, in words. |
| `error` | Why it failed. A job interrupted by a restart fails with `Yard restarted while this ran` (or `… before this ran` if it was still queued). |
| `started`, `finished` | Empty until they happen. A job cancelled while queued has no `started`. |

The log path stays on the server.

**Locks.** Jobs on the same `resource` run one at a time, in the order they were started. A second job is **queued,
not refused**: it shows `queued` until the jobs ahead of it finish, and can be cancelled while it waits.

## Live updates

Subscribe to the realtime topic `jobs/<id>` (PocketBase realtime, `/api/realtime`). Each message carries the job
object. Progress is saved and sent at most once a second, and the latest values are always sent. Only admins
receive these messages.

## `GET /api/yard/jobs`

Jobs, newest first.

| Query | Default | |
|---|---|---|
| `resource` | all | Only jobs on this resource. |
| `limit` | 50 | 1–200; anything else is `400`. |

`200`: an array of job objects.

## `GET /api/yard/jobs/{id}`

`200`: the job object. `404` if there is no such job.

## `GET /api/yard/jobs/{id}/log`

`200`, `text/plain; charset=utf-8`: the log so far, one line per entry, each starting with a UTC timestamp
(`2026-10-22T09:14:02Z pulling nextcloud:31`). Empty if the job wrote nothing. Callers mask secrets before they log
them; the log is shown as is.

### `?follow=1`

`200`, `text/event-stream`: the log as server-sent events, from the first line, until the job ends.

```
event: log
data: 2026-10-22T09:14:05Z pulling nextcloud:31

event: end
data: {"id":"k3v9x0q2m1b7c4d","status":"succeeded",…}
```

- one `log` event per line;
- one `end` event with the job object once it has finished, then the stream closes;
- for a job that already finished, the whole log and the `end` event come at once.

The token goes in the `Authorization` header, so read the stream with `fetch`, not `EventSource`.

## `POST /api/yard/jobs/{id}/cancel`

Asks the job to stop and writes a `job.cancel` audit entry.

- A queued job is cancelled at once.
- A running job's context is cancelled; it becomes `cancelled` when its work returns, so the response may still say `running`.

`200`: the job object. `404` if there is no such job. `409` if it has already finished.
