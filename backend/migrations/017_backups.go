// @file 017_backups.go
// @description Backups: destinations (one restic repository each), backup_jobs, backup_runs (one per job run and destination), backup_ignored (the "that's fine" list of the coverage view) and backup_state (small facts such as "the recovery key was shown").
//
// Secrets (cloud keys, SSH keys, repository passwords) are sealed with internal/secrets in hidden fields and never returned by the API. Folders are referenced by path: the folders collection comes with Storage. Idempotent: each collection is created only when missing.
package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		base := func(name string, fields ...core.Field) (*core.Collection, bool) {
			if _, err := app.FindCollectionByNameOrId(name); err == nil {
				return nil, false
			}
			col := core.NewBaseCollection(name)
			col.Fields.Add(&core.AutodateField{Name: "created", OnCreate: true}, &core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true})
			col.Fields.Add(fields...)
			return col, true
		}
		if col, ok := base("destinations",
			&core.TextField{Name: "name", Required: true, Max: 100},
			// local: a folder on the box. usb: a backup disk (role=backup), found by serial. s3 and sftp: remote.
			&core.SelectField{Name: "kind", Required: true, MaxSelect: 1, Values: []string{"local", "usb", "s3", "sftp"}},
			// Everything that is not secret: path, disk serial, endpoint, bucket, region, prefix, host, port, user, remote path.
			&core.JSONField{Name: "config", MaxSize: 1 << 16},
			// Sealed JSON of the credentials: {accessKey, secretKey} or {privateKey}.
			&core.TextField{Name: "secrets", Max: 20000, Hidden: true},
			// The restic repository password, sealed. Derived from the recovery key unless the person brought an existing repository.
			&core.TextField{Name: "repoPassword", Max: 4000, Hidden: true},
			&core.BoolField{Name: "passwordDerived"},
			&core.DateField{Name: "initialisedAt"},
			// Last integrity check: {at, ok, errors, detail, subset}.
			&core.JSONField{Name: "lastCheck", MaxSize: 1 << 14},
			// Repository size: {bytes, snapshots, at}.
			&core.JSONField{Name: "usage", MaxSize: 1 << 12},
		); ok {
			col.AddIndex("idx_destinations_name", true, "name", "")
			if err := app.Save(col); err != nil {
				return err
			}
		}
		if col, ok := base("backup_jobs",
			&core.TextField{Name: "name", Required: true, Max: 100},
			&core.BoolField{Name: "enabled"},
			// The default "Yard and host settings" job cannot be deleted.
			&core.BoolField{Name: "system"},
			// {apps: [{slug, consistency}], folders: [path], settings: bool}
			&core.JSONField{Name: "sources", MaxSize: 1 << 18},
			// Destination ids.
			&core.JSONField{Name: "destinations", MaxSize: 1 << 14},
			// {kind: daily|weekly|custom, time: "02:00", weekday: 0-6, cron: "m h dom mon dow"}
			&core.JSONField{Name: "schedule", MaxSize: 1 << 12},
			// {daily, weekly, monthly}
			&core.JSONField{Name: "retention", MaxSize: 1 << 12},
			// Default for apps without their own choice: auto, dump, stop or live.
			&core.TextField{Name: "dumpMode", Max: 20},
		); ok {
			col.AddIndex("idx_backup_jobs_name", true, "name", "")
			if err := app.Save(col); err != nil {
				return err
			}
		}
		if col, ok := base("backup_runs",
			&core.TextField{Name: "job", Required: true, Max: 50},
			&core.TextField{Name: "destination", Required: true, Max: 50},
			// running, succeeded, warning (some files missed), failed, waiting (the disk is not connected)
			&core.SelectField{Name: "status", Required: true, MaxSelect: 1, Values: []string{"running", "succeeded", "warning", "failed", "waiting"}},
			&core.SelectField{Name: "trigger", MaxSelect: 1, Values: []string{"schedule", "manual", "pre-update", "catch-up"}},
			&core.DateField{Name: "startedAt"},
			&core.DateField{Name: "finishedAt"},
			&core.NumberField{Name: "changedBytes"},
			&core.NumberField{Name: "totalBytes"},
			&core.NumberField{Name: "duration"},
			// Restore points the job holds in this destination after retention was applied.
			&core.NumberField{Name: "restorePoints"},
			// [{source: "app:immich", id: "…", added: 123}]
			&core.JSONField{Name: "snapshots", MaxSize: 1 << 18},
			// Plain-words error or warning.
			&core.TextField{Name: "error", Max: 2000},
			// The jobs record whose log shows the details.
			&core.TextField{Name: "jobId", Max: 50},
		); ok {
			col.AddIndex("idx_backup_runs_job", false, "job, destination, startedAt", "")
			if err := app.Save(col); err != nil {
				return err
			}
		}
		if col, ok := base("backup_ignored",
			&core.SelectField{Name: "kind", Required: true, MaxSelect: 1, Values: []string{"app", "folder"}},
			&core.TextField{Name: "ref", Required: true, Max: 500},
		); ok {
			col.AddIndex("idx_backup_ignored", true, "kind, ref", "")
			if err := app.Save(col); err != nil {
				return err
			}
		}
		if col, ok := base("backup_state",
			&core.TextField{Name: "key", Required: true, Max: 100},
			&core.JSONField{Name: "value", MaxSize: 1 << 14},
		); ok {
			col.AddIndex("idx_backup_state_key", true, "key", "")
			if err := app.Save(col); err != nil {
				return err
			}
		}
		return nil
	}, nil)
}
