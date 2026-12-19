// @file fakestorage.go
// @description Gives the example box (YARD_HOST=fake) the disk and folder records the example box has: data1 and data2 set up (data2 with eight remapped sectors since 1 October), a USB backup disk that is plugged in, the blank disk still to set up, folders on both data disks and a month of growth for each.
// Used by: wireStorage in storage.go (fake host only).
package server

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/disks"
	"yard/internal/fakehost"
	"yard/internal/folders"
	"yard/internal/host"
	"yard/internal/metrics"
)

type fakeFolder struct {
	name, disk, path string
	bytes            float64
	// growth is bytes per day.
	growth float64
}

const tb, gb = 1e12, 1e9

// fakeFolders add up to what the box's fake filesystems say is used (5.3 TB on data1, 1.9 TB on data2).
var fakeFolders = []fakeFolder{
	{"Photos", "data1", "Photos", 2.1 * tb, 4 * gb},
	{"Software", "data1", "Software", 0.9 * tb, 0.2 * gb},
	{"Games", "data1", "Games", 1.6 * tb, 1 * gb},
	{"Projects", "data1", "Projects", 0.7 * tb, 0.5 * gb},
	{"Media", "data2", "Media", 1.1 * tb, 6 * gb},
	{"Archive", "data2", "Archive", 0.3 * tb, 0.1 * gb},
	{"Time Machine", "data2", "Time Machine", 0.25 * tb, 20 * gb},
	{"Scans", "data2", "Scans", 0.25 * tb, 0.4 * gb},
}

// fakeFolderSize measures the example box's folders (and the app paths inside them) from the table, growing as the
// day goes on.
func fakeFolderSize(start time.Time) folders.SizeFunc {
	return func(_ context.Context, p string) (uint64, error) {
		days := time.Since(start).Hours() / 24
		for _, f := range fakeFolders {
			root := "/mnt/" + f.disk + "/" + f.path
			switch {
			case p == root:
				return uint64(f.bytes + f.growth*days), nil
			case p == root+"/consume":
				return uint64(18 * gb), nil
			case f.name == "Media" && p == root+"/library": // Jellyfin owns this part of the Media folder
				return uint64(0.8 * tb), nil
			}
		}
		switch {
		case strings.HasPrefix(p, "/srv/yard/apps/"): // an app's own folder: a few hundred megabytes, steady per app
			sum := 0
			for _, c := range p {
				sum += int(c)
			}
			return uint64(90+sum%310) << 20, nil
		case strings.HasSuffix(p, "/apps"): // the app-data folder Yard makes on a disk it set up
			return uint64(3 * gb), nil
		}
		return 0, fmt.Errorf("%s: no such directory", p)
	}
}

// seedFakeStorage creates the example disks and folders that have no record yet, writes /etc/fstab for the managed
// disks and fills in a month of folder history. Deterministic and idempotent.
func seedFakeStorage(app core.App, d *disks.Service, h *host.Host, store *metrics.Store) error {
	now := time.Now()
	col, err := app.FindCachedCollectionByNameOrId(disks.Collection)
	if err != nil {
		return err
	}
	byName := map[string]*core.Record{}
	type seed struct {
		serial, name, role, mount, uuid, model string
		size, used                             uint64
		ejected                                bool
		base                                   disks.Watched
	}
	firstOct := time.Date(now.Year(), 10, 1, 8, 0, 0, 0, time.UTC)
	if now.Before(firstOct) {
		firstOct = firstOct.AddDate(-1, 0, 0)
	}
	for _, s := range []seed{
		{serial: fakehost.SerialData1, name: "data1", role: disks.RoleData, mount: "/mnt/data1", uuid: fakehost.UUIDData1, model: "WDC WD80EFZZ-68BTXN0", size: 8001563222016, used: 5.3e12},
		// data2 had no remapped sectors on 1 October; the fake disk reports eight now.
		{serial: fakehost.SerialData2, name: "data2", role: disks.RoleData, mount: "/mnt/data2", uuid: fakehost.UUIDData2, model: "ST4000VN006-3CW104", size: 4000787030016, used: 1.9e12,
			base: disks.Watched{At: firstOct}},
		{serial: fakehost.SerialBackup, name: "backup-usb", role: disks.RoleBackup, mount: "/mnt/backup-usb", uuid: fakehost.UUIDBackup, model: "Elements 25A3", size: 5000947302400, used: 2.6e12},
	} {
		rec, err := app.FindFirstRecordByData(disks.Collection, "serial", s.serial)
		if err != nil {
			rec = core.NewRecord(col)
			rec.Set("serial", s.serial)
			rec.Set("name", s.name)
			rec.Set("role", s.role)
			if s.role == disks.RoleData {
				rec.Set("use", []string{disks.UseFiles}) // the NVMe system disk holds the apps
			}
			rec.Set("mount", s.mount)
			rec.Set("fs", "ext4")
			rec.Set("uuid", s.uuid)
			rec.Set("model", s.model)
			rec.Set("size", s.size)
			rec.Set("lastUsed", s.used)
			rec.Set("managed", true)
			rec.Set("ejected", s.ejected)
			rec.Set("lastSeen", now)
			rec.Set("schedule", disks.DefaultSchedule(now.AddDate(0, 0, -10)))
			if !s.base.At.IsZero() {
				rec.Set("smartBaseline", disks.Baseline{Base: s.base, History: []disks.Watched{s.base}})
			}
			if err := app.Save(rec); err != nil {
				return fmt.Errorf("record for %s: %w", s.name, err)
			}
		}
		byName[s.name] = rec
	}
	if err := d.SyncFstab("system"); err != nil {
		return err
	}
	fcol, err := app.FindCachedCollectionByNameOrId(folders.Collection)
	if err != nil {
		return err
	}
	ctx := context.Background()
	for _, f := range fakeFolders {
		disk := byName[f.disk]
		rec, err := app.FindFirstRecordByData(folders.Collection, "name", f.name)
		if err != nil {
			rec = core.NewRecord(fcol)
			rec.Set("name", f.name)
			rec.Set("disk", disk.Id)
			rec.Set("path", f.path)
			if err := app.Save(rec); err != nil {
				return fmt.Errorf("folder %s: %w", f.name, err)
			}
		}
		if _, err := h.FS.MkdirAll("system", "/mnt/"+f.disk+"/"+f.path, 0o755, nil); err != nil {
			return err
		}
		if err := backfillFolder(ctx, store, rec.Id, f, now); err != nil {
			return err
		}
	}
	return nil
}

// backfillFolder writes a year of daily sizes ending now, unless the folder already has history. The curve is the
// table's growth with a little weekly wobble, so the chart looks like a real library.
func backfillFolder(ctx context.Context, store *metrics.Store, id string, f fakeFolder, now time.Time) error {
	r, _ := metrics.RangeFor("1y")
	if got, err := store.Query(ctx, []string{scopeOf(id)}, []string{folderSeries}, r, now); err == nil && len(got[folderSeries]) > 0 {
		return nil
	}
	var pts []metrics.Point
	for day := 365; day >= 1; day-- {
		at := now.AddDate(0, 0, -day).Truncate(24 * time.Hour).Add(12 * time.Hour)
		wobble := 1 + 0.004*math.Sin(float64(day)/3.1)
		pts = append(pts, metrics.Point{Scope: scopeOf(id), Series: folderSeries, TS: at.Unix(), Value: (f.bytes - f.growth*float64(day)) * wobble})
	}
	// The 30-day chart reads the 5-minute table and the 1-year chart the hourly one; the raw table is pruned after two days.
	for _, res := range []string{metrics.Res5m, metrics.Res1h} {
		if err := store.Write(ctx, res, pts); err != nil {
			return fmt.Errorf("history of %s: %w", f.name, err)
		}
	}
	return nil
}
