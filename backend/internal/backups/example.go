// @file example.go
// @description The example backup state for the fake host (`make dev`): a USB disk, "Hetzner Object Storage" and "Azure Blob Storage", three jobs with two weeks of history (one failing on the cloud copy), restore points in the in-memory restic, and a fake exec and disk list. Lets the Backups screens be built without a server.
// Used by: internal/server (fake host only).
//
// Nothing here runs on a real box. The records are created through the same service methods the API uses, so the
// example is also a walk through them; the history is written back-dated.
package backups

import (
	"context"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

// FakeExec answers every exec with a believable dump, for the example box.
type FakeExec struct{}

// EnvValues implements Execer; the example box has no database passwords.
func (FakeExec) EnvValues(context.Context, string, ...string) (map[string]string, error) {
	return map[string]string{}, nil
}

// Exec implements Execer.
func (FakeExec) Exec(_ context.Context, _ string, o ExecOptions) (ExecResult, error) {
	if o.Stdout != nil {
		_, _ = io.WriteString(o.Stdout, "-- PostgreSQL database cluster dump\nCREATE TABLE example();\n-- PostgreSQL database cluster dump complete\n")
	}
	if o.Stdin != nil {
		_, _ = io.Copy(io.Discard, o.Stdin)
	}
	return ExecResult{}, nil
}

// FakeDisks lists a connected backup disk and one that is unplugged.
type FakeDisks struct {
	mu        sync.Mutex
	Connected bool
}

// BackupDisks implements DiskSource.
func (f *FakeDisks) BackupDisks(context.Context) ([]Disk, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return []Disk{
		{Serial: exampleUSBSerial, Label: "backup-usb", Model: "Elements 25A3", Mount: "/mnt/backup-usb", SizeBytes: 5_000_947_302_400, FreeBytes: 2_400_000_000_000},
		{Serial: "WD-WCC4N1", Label: "WD Elements 2 TB (off site)", Model: "WD Elements 25A2", SizeBytes: 2_000_398_934_016},
	}, nil
}

// exampleUSBSerial is the example box's backup disk as Storage knows it (fakehost.SerialBackup), so both pages tell one story about it.
const exampleUSBSerial = "575845EXAMPLE"

// SeedExample creates the example destinations and jobs the first time, and fills the in-memory repositories with
// restore points every time (they do not survive a restart, the database does).
func (s *Service) SeedExample(fr *FakeRestic) error {
	ctx := context.Background()
	if err := s.EnsureSystemJob(); err != nil {
		return err
	}
	dests, err := s.o.App.FindAllRecords(ColDestinations)
	if err != nil {
		return err
	}
	if len(dests) == 0 {
		if err := s.seedRecords(ctx); err != nil {
			return fmt.Errorf("example backups: %w", err)
		}
	}
	return s.seedRepos(ctx, fr)
}

func (s *Service) seedRecords(ctx context.Context) error {
	usb, err := s.CreateDestination(ctx, "system", DestinationInput{Name: "backup-usb", Kind: KindUSB,
		Config: DestConfig{DiskSerial: exampleUSBSerial, DiskLabel: "backup-usb", Subdir: "yard-backup"}})
	if err != nil {
		return err
	}
	cloud, err := s.CreateDestination(ctx, "system", DestinationInput{Name: "Hetzner Object Storage", Kind: KindS3,
		Config:      DestConfig{Endpoint: "https://fsn1.your-objectstorage.com", Bucket: "orchard-backup", Region: "fsn1", Prefix: "yard"},
		Credentials: Credentials{AccessKey: "EXAMPLEKEY", SecretKey: "example-secret"}})
	if err != nil {
		return err
	}
	// A fake key: 32 bytes of base64. The fake restic never contacts Azure.
	azure, err := s.CreateDestination(ctx, "system", DestinationInput{Name: "Azure Blob Storage", Kind: KindAzure,
		Config:      DestConfig{Account: "orchardhome", Container: "yard-backup", Folder: "home"},
		Credentials: Credentials{AccountKey: "ZXhhbXBsZS1henVyZS1rZXktbm90LXJlYWwtMDAwMDA="}})
	if err != nil {
		return err
	}
	s.attachSystemJob(usb.ID)
	if sys, err := s.o.App.FindFirstRecordByData(ColJobs, "system", true); err == nil {
		sys.Set("destinations", []string{usb.ID, cloud.ID})
		if err := s.o.App.Save(sys); err != nil {
			return err
		}
	}
	photos, err := s.CreateJob(JobInput{Name: "Photos and family", Destinations: []string{usb.ID, cloud.ID}, Schedule: Schedule{Kind: "daily", Time: "02:00"},
		Sources: Sources{Apps: []AppSource{{Slug: "immich"}, {Slug: "drift"}}, Folders: []string{"/mnt/data1/Photos"}}, Retention: &Retention{Daily: 7, Weekly: 4, Monthly: 12}})
	if err != nil {
		return err
	}
	docs, err := s.CreateJob(JobInput{Name: "Documents", Destinations: []string{usb.ID, azure.ID}, Schedule: Schedule{Kind: "weekly", Time: "04:30", Weekday: 0},
		Sources: Sources{Apps: []AppSource{{Slug: "paperless", Consistency: ConsistencyStop}}}, Retention: &Retention{Daily: 0, Weekly: 8, Monthly: 6}})
	if err != nil {
		return err
	}
	now := s.o.Now()
	sys, _ := s.o.App.FindFirstRecordByData(ColJobs, "system", true)
	history := func(job BackupJob, dest Destination, days int, every int, failFrom int) error {
		col, err := s.o.App.FindCachedCollectionByNameOrId(ColRuns)
		if err != nil {
			return err
		}
		for d := days; d >= 0; d -= every {
			start := time.Date(now.Year(), now.Month(), now.Day(), 2, 0, 0, 0, now.Location()).AddDate(0, 0, -d)
			if start.After(now) {
				continue
			}
			r := core.NewRecord(col)
			r.Set("job", job.ID)
			r.Set("destination", dest.ID)
			r.Set("trigger", TriggerSchedule)
			r.Set("startedAt", start.UTC())
			r.Set("finishedAt", start.Add(6*time.Minute).UTC())
			r.Set("duration", 360+d*7%90)
			if failFrom >= 0 && d <= failFrom {
				r.Set("status", "failed")
				r.Set("error", PlainFor(KindS3, ErrAccess))
			} else {
				r.Set("status", "succeeded")
				r.Set("changedBytes", int64(120+d*13%400)<<20)
				r.Set("totalBytes", int64(310)<<30)
				r.Set("restorePoints", min(7+d/7, 23))
			}
			if err := s.o.App.Save(r); err != nil {
				return err
			}
		}
		return nil
	}
	pj, _ := s.o.App.FindRecordById(ColJobs, photos.ID)
	dj, _ := s.o.App.FindRecordById(ColJobs, docs.ID)
	for _, step := range []struct {
		job  BackupJob
		dest Destination
		days int
		step int
		fail int
	}{
		{s.jobView(pj), usb, 14, 1, -1}, {s.jobView(pj), cloud, 14, 1, 2},
		{s.jobView(dj), usb, 14, 7, -1}, {s.jobView(dj), azure, 14, 7, -1}, {s.jobView(sys), usb, 14, 1, -1}, {s.jobView(sys), cloud, 14, 1, 2},
	} {
		if err := history(step.job, step.dest, step.days, step.step, step.fail); err != nil {
			return err
		}
	}
	return s.ConfirmRecoveryKey()
}

// seedRepos writes restore points into the fake repositories of every destination.
func (s *Service) seedRepos(ctx context.Context, fr *FakeRestic) error {
	jobsRecs, err := s.o.App.FindAllRecords(ColJobs)
	if err != nil {
		return err
	}
	dests, err := s.o.App.FindAllRecords(ColDestinations)
	if err != nil {
		return err
	}
	now := s.o.Now()
	for _, d := range dests {
		r, err := s.open(ctx, d)
		if err != nil {
			continue // the example disk is "unplugged": no restore points to show
		}
		var snaps []fakeSnapSeed
		for _, j := range jobsRecs {
			v := s.jobView(j)
			if !containsStr(v.Destinations, d.Id) {
				continue
			}
			for day := 6; day >= 0; day-- {
				at := time.Date(now.Year(), now.Month(), now.Day(), 2, 0, 0, 0, now.Location()).AddDate(0, 0, -day)
				if at.After(now) {
					continue
				}
				tags := func(t string) []string { return []string{"yard", "job:" + v.ID, t} }
				for _, a := range v.Sources.Apps {
					snaps = append(snaps, SeedSnapshot(at, 140<<20, tags("app:"+a.Slug), s.o.AppsDir+"/"+a.Slug))
				}
				for _, f := range v.Sources.Folders {
					snaps = append(snaps, SeedSnapshot(at, 90<<20, tags("folder:"+f), s.hostPath(f)))
				}
				if v.Sources.Settings {
					snaps = append(snaps, SeedSnapshot(at, 6<<20, tags("settings"), s.stagingDir("settings"), s.o.AppsDir))
				}
			}
		}
		fr.Seed(r.Repo.Location, r.Repo.Password, snaps...)
		// The example Drift publishes its names (its container carries yard.backup.index, fakehost/catalog.go).
		fr.SeedFiles(r.Repo.Location, exampleDriftFiles(s.hostPath("/var/lib/docker/volumes/drift_drift-data/_data/storage")))
		r.Close()
	}
	return nil
}

func containsStr(ss []string, s string) bool {
	for _, x := range ss {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}
