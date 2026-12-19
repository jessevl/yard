// @file storagemap.go
// @description Wires the storage map: adapters from the disks, folders, shares and backups services to storagemap's small sources.
// Used by: Setup in server.go.
package server

import (
	"context"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/backups"
	"yard/internal/disks"
	"yard/internal/folders"
	"yard/internal/shares"
	"yard/internal/storagemap"
	"yard/internal/sysbus"
)

func wireStorageMap(se *core.ServeEvent, store *storage, shareSvc *shares.Service, backupSvc *backups.Service, bus sysbus.Bus) *storagemap.Service {
	svc := storagemap.New(storagemap.Sources{
		// The host's clock, not the container's: "last night's backup" means the household's night.
		Now:   func() time.Time { return time.Now().In(hostLocation(bus)) },
		Disks: func() []storagemap.Disk { return mapDisks(store.Disks.Views()) },
		Usage: func(ctx context.Context) ([]storagemap.Folder, []storagemap.App, error) {
			u, err := store.Folders.Usage(ctx)
			if err != nil {
				return nil, nil, err
			}
			return mapFolders(u.Folders), mapApps(u.Apps), nil
		},
		Shares: func(ctx context.Context) ([]storagemap.Share, error) {
			vs, err := shareSvc.List(ctx)
			if err != nil {
				return nil, err
			}
			out := make([]storagemap.Share, 0, len(vs))
			for _, v := range vs {
				out = append(out, storagemap.Share{Name: v.Name, FolderID: v.Folder})
			}
			return out, nil
		},
		Backups: func(ctx context.Context) ([]storagemap.Cover, []storagemap.Job, error) {
			c, err := backupSvc.Coverage(ctx)
			if err != nil {
				return nil, nil, err
			}
			js, err := backupSvc.ListJobs()
			if err != nil {
				return nil, nil, err
			}
			return mapCover(c), mapJobs(js), nil
		},
	})
	svc.Routes(se.Router)
	return svc
}

func mapDisks(vs []disks.View) []storagemap.Disk {
	var out []storagemap.Disk
	for _, v := range vs {
		if v.ID == "" || v.Role == disks.RoleIgnored || v.Role == "" {
			continue
		}
		d := storagemap.Disk{Serial: v.Serial, Name: v.Name, Role: v.Role, Use: v.Use, Mount: v.Mount, Size: v.Size, Attached: v.Attached, Mounted: v.Mounted}
		if v.Usage != nil {
			d.HasUsage, d.Used = true, v.Usage.Used
			if v.Usage.Size > 0 {
				d.Size = v.Usage.Size
			}
		}
		out = append(out, d)
	}
	return out
}

func mapFolders(vs []folders.View) []storagemap.Folder {
	out := make([]storagemap.Folder, 0, len(vs))
	for _, v := range vs {
		if v.Abs != "" {
			out = append(out, storagemap.Folder{ID: v.ID, Name: v.Name, Abs: v.Abs, Bytes: v.Bytes, State: v.State, Error: v.Error, Apps: v.Apps})
		}
	}
	return out
}

func mapApps(as []folders.AppUsage) []storagemap.App {
	out := make([]storagemap.App, 0, len(as))
	for _, a := range as {
		app := storagemap.App{Slug: a.Slug, Name: a.Name}
		for _, p := range a.Places {
			app.Places = append(app.Places, storagemap.Place{Path: p.Path, Files: p.Files, Owned: p.Owned, Bytes: p.Bytes, State: p.State, Error: p.Error})
		}
		out = append(out, app)
	}
	return out
}

func mapCover(c backups.Coverage) []storagemap.Cover {
	out := make([]storagemap.Cover, 0, len(c.Items))
	for _, it := range c.Items {
		out = append(out, storagemap.Cover{Kind: it.Kind, Ref: it.Ref, JobIDs: it.JobIDs, Covered: it.Covered, Ignored: it.Ignored})
	}
	return out
}

// mapJobs keeps the enabled jobs (coverage only counts those). The newest success is the newest of the destinations'.
func mapJobs(js []backups.BackupJob) []storagemap.Job {
	out := make([]storagemap.Job, 0, len(js))
	for _, j := range js {
		if !j.Enabled {
			continue
		}
		m := storagemap.Job{ID: j.ID, Name: j.Name, Weekly: j.Schedule.Kind == "weekly"}
		if j.Status != nil {
			m.Failed = j.Status.Status == "failed"
			for _, d := range j.Status.Destinations {
				if d.LastSuccess != nil {
					t := runTime(d.LastSuccess)
					if m.LastSuccess == nil || t.After(*m.LastSuccess) {
						m.LastSuccess = &t
					}
				}
			}
		}
		out = append(out, m)
	}
	return out
}

func runTime(r *backups.RunView) time.Time {
	if r.FinishedAt != nil {
		return *r.FinishedAt
	}
	return r.StartedAt
}

// hostLocation is the host's time zone, read over the system bus; UTC when it cannot be read.
func hostLocation(bus sysbus.Bus) *time.Location {
	if bus == nil {
		return time.UTC
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if tz, err := bus.Timezone(ctx); err == nil {
		if loc, err := time.LoadLocation(tz); err == nil {
			return loc
		}
	}
	return time.UTC
}
