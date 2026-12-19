// @file restore_app.go
// @description Restores an app to a restore point: stop it, put its files and volumes back, start the database and load its dump, then start the rest. Used by the Restore panel and by the update flow's rollback.
// Used by: api.go, hook.go.
//
// Restoring is destructive: files of the restore point replace the ones on disk and the database is replaced by the
// dump. The Restore panel therefore asks the person to type the app's name. The update flow restores after its own
// rollback, where the confirmation is the person's choice of an automatic rollback.
package backups

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"yard/internal/jobs"
)

// StartRestoreApp queues a restore of slug to the restore point snapID in destination destID. confirm must be the
// app's slug.
func (s *Service) StartRestoreApp(actor, destID, snapID, slug, confirm string) (*jobs.Job, error) {
	if !slugRe.MatchString(slug) {
		return nil, invalid("That is not an app.")
	}
	if _, err := s.o.App.FindRecordById(ColDestinations, destID); err != nil {
		return nil, ErrNotFound
	}
	if confirm != slug {
		return nil, invalid("Restoring %s replaces its files and database with the restore point's. Type %q to confirm.", slug, slug)
	}
	if s.o.DiskGuard != nil {
		if p, err := s.planApp(context.Background(), slug, ConsistencyLive, ConsistencyLive); err == nil {
			if err := s.o.DiskGuard.Check(s.hostPathsBack(p.Paths)); err != nil {
				return nil, err
			}
		}
	}
	return s.o.Jobs.Start(s.actorFor(actor), KindRestore, "app:"+slug, func(ctx context.Context, j *jobs.Job) error {
		return s.RestoreApp(ctx, j.Logf, "job:"+j.ID, destID, snapID, slug)
	})
}

// RestoreApp does the restore itself; the caller holds whatever lock keeps other work off the app.
func (s *Service) RestoreApp(ctx context.Context, log func(string, ...any), actor, destID, snapID, slug string) error {
	_, r, err := s.destRepo(ctx, destID)
	if err != nil {
		return err
	}
	defer r.Close()
	sn, err := s.snapshot(ctx, r, actor, snapID)
	if err != nil {
		return err
	}
	if tagValue(sn.Tags, "app:") != slug {
		return invalid("That restore point is not a backup of %s.", slug)
	}
	p, err := s.planApp(ctx, slug, ConsistencyLive, ConsistencyLive)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	if errors.Is(err, ErrNotFound) {
		// The app is gone from this box; restore its files so it can be deployed again.
		p = appPlan{Slug: slug, Project: slug, Dir: filepath.Join(s.o.AppsDir, slug)}
	}

	// What restic writes is what the snapshot holds, and the app's own folders: none of them may sit on a missing disk.
	if err := s.o.DiskGuard.Check(s.hostPathsBack(append(append([]string{}, p.Paths...), sn.Paths...))); err != nil {
		return err
	}
	if p.Running {
		log("Stopping %s.", slug)
		if err := s.compose(ctx, actor, p, "stop"); err != nil {
			return err
		}
	}
	// From here on the app must come back, whatever fails.
	started := false
	defer func() {
		if started {
			return
		}
		sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Minute)
		defer cancel()
		if p.Running {
			if err := s.compose(sctx, actor, p, "start"); err != nil {
				log("The app could not be started again: %v", err)
			}
		}
	}()

	_ = os.RemoveAll(s.stagingDir(slug))
	log("Restoring files from %s.", shortID(sn.ID))
	res, err := s.restic.Restore(ctx, r.Repo, actor, sn.ID, "/", sn.Paths, func(pr Progress) { log("%.0f%% restored", pr.Percent) })
	if err != nil {
		return fmt.Errorf("restore files: %w", err)
	}
	log("Restored %d files (%s).", res.FilesRestored, humanBytes(res.BytesRestored))

	dumps := s.dumpsIn(slug)
	if len(dumps) > 0 && len(p.DBs) == 0 {
		log("The restore point holds %d database dump(s), but no database container of %s was found to load them into.", len(dumps), slug)
	}
	if len(p.DBs) > 0 && len(dumps) > 0 {
		if err := s.importDumps(ctx, actor, log, p, dumps); err != nil {
			return err
		}
	}
	_ = os.RemoveAll(s.stagingDir(slug))

	log("Starting %s.", slug)
	started = true
	if s.o.BeforeStart != nil {
		s.o.BeforeStart(ctx, slug)
	}
	if err := s.compose(ctx, actor, p, "start"); err != nil {
		// No containers (the app was removed): create them from the restored compose file.
		if err2 := s.compose(ctx, actor, p, "up", "-d"); err2 != nil {
			return fmt.Errorf("start %s: %w", slug, err2)
		}
	}
	return nil
}

// dumpsIn lists the dump files a restore brought back for slug.
func (s *Service) dumpsIn(slug string) []string {
	m, _ := filepath.Glob(filepath.Join(s.stagingDir(slug), "*.dump"))
	slices.Sort(m)
	return m
}

// importDumps starts each database container, waits for it to accept commands and loads its dump. The other services
// stay stopped until the data is back, so the app never sees a half-loaded database.
func (s *Service) importDumps(ctx context.Context, actor string, log func(string, ...any), p appPlan, dumps []string) error {
	for _, db := range p.DBs {
		var file string
		for _, d := range dumps {
			if filepath.Base(d) == db.File() {
				file = d
			}
		}
		if file == "" {
			continue
		}
		log("Starting %s to load its dump.", db.Service)
		if err := s.compose(ctx, actor, p, "start", db.Service); err != nil {
			return err
		}
		var last error
		for i := 0; i < 30; i++ {
			if last = s.Import(ctx, db, file); last == nil {
				break
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(s.importRetry()):
			}
		}
		if last != nil {
			return fmt.Errorf("load the database of %s: %w", p.Slug, last)
		}
		log("Loaded the %s dump.", db.Service)
	}
	return nil
}

func (s *Service) importRetry() time.Duration {
	if s.o.RetryWait > 0 {
		return s.o.RetryWait
	}
	return 3 * time.Second
}

// hostPathsBack shows restic's paths (under the host mount) as the box knows them, which is how disks record mounts.
func (s *Service) hostPathsBack(paths []string) []string {
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		out = append(out, s.hostPathBack(p))
	}
	return out
}
