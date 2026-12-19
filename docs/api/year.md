# The box's year

A count of what the box did in a calendar year, for Overview's year card (24 December to 1 January). Read only, from records Yard already keeps. Code: `backend/internal/yearly`. Needs a signed-in admin (`Authorization: <token>`): `401` without one, `403` for anyone else.

## GET /api/yard/year?year=YYYY

`year` defaults to the current year (server time zone) and must be a number from 2020 to the current year; anything else is `400`.

```json
{ "year": 2026, "daysUp": 361, "restarts": 2, "updates": { "apps": 214, "host": 12 },
  "backups": { "ok": 363, "failed": 2 }, "apps": { "total": 9, "added": 3 } }
```

| Field | Counted from |
|---|---|
| `daysUp` | Distinct local dates in the year with a host `cpu` point in the metrics 1 h table. That table is kept for a year, so an older year shows only what is left of it; the newest hour appears once rolled up. |
| `restarts` | Audit entries with action `host.power` and target `restart` created in the year (shut downs are not counted). |
| `updates.apps` | `app_versions` records of kind `update` with result `updated`, created in the year. |
| `updates.host` | Jobs of kind `host.updates.install` with status `succeeded`, created in the year. |
| `backups.ok`, `backups.failed` | `backup_runs` finished in the year: `succeeded` and `warning` count as ok, `failed` as failed. Runs still going count in neither. |
| `apps.total` | Managed apps now (records in `apps`). |
| `apps.added` | Managed apps whose record was created in the year. |

Years are in the server's local time zone. No uptime percentage is given, by design.
