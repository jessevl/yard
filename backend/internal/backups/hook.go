// @file hook.go
// @description The update flow's backup hook: a restore point of the app right before it is updated, and, when an update fails and its images are rolled back, the restore of that point, database included.
// Used by: internal/server (passes it to updates.Options.Backup).
//
// The hook runs inside the update job, which already holds the app's lock, so it never starts jobs of its own. The
// restore point is "<destination id>:<snapshot id>"; History stores it and the Restore panel can open it later.
// Without any destination the update goes ahead without a restore point (it says so in the update's log), because a
// person who has not set up backups should still be able to update.
package backups

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"yard/internal/updates"
)

// PreUpdateKeep is how many pre-update restore points are kept per app and destination.
const PreUpdateKeep = 3

var _ updates.BackupHook = (*Service)(nil)

// candidateDestinations are where a pre-update restore point goes, best first: destinations of jobs that already
// cover the app, then any other destination in use, then any destination at all. Local disks come before remote storage:
// they are faster, and the update waits for the copy.
func (s *Service) candidateDestinations(slug string) []string {
	var covering, used []string
	if recs, err := s.o.App.FindAllRecords(ColJobs); err == nil {
		for _, r := range recs {
			v := s.jobView(r)
			if !v.Enabled {
				continue
			}
			has := slices.ContainsFunc(v.Sources.Apps, func(a AppSource) bool { return a.Slug == slug })
			for _, d := range v.Destinations {
				if has && !slices.Contains(covering, d) {
					covering = append(covering, d)
				}
				if !slices.Contains(used, d) {
					used = append(used, d)
				}
			}
		}
	}
	all := []string{}
	if recs, err := s.o.App.FindAllRecords(ColDestinations); err == nil {
		for _, r := range recs {
			all = append(all, r.Id)
		}
	}
	var out []string
	for _, group := range [][]string{covering, used, all} {
		for _, id := range group {
			if !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
	}
	slices.SortStableFunc(out, func(a, b string) int { return s.speedRank(a) - s.speedRank(b) })
	return out
}

func (s *Service) speedRank(destID string) int {
	rec, err := s.o.App.FindRecordById(ColDestinations, destID)
	if err != nil {
		return 9
	}
	switch rec.GetString("kind") {
	case KindLocal, KindUSB:
		return 0
	}
	return 1
}

// Before implements updates.BackupHook.
func (s *Service) Before(ctx context.Context, slug string, log func(format string, args ...any)) (string, error) {
	cands := s.candidateDestinations(slug)
	if len(cands) == 0 {
		log("No backup destination is set up, so no restore point was taken before this update.")
		return "", nil
	}
	var lastErr error
	for _, id := range cands {
		rp, err := s.preUpdateTo(ctx, id, slug, log)
		if err == nil {
			return rp, nil
		}
		if errors.Is(err, ErrDestinationAbsent) {
			log("%s", Plain(err))
		} else {
			log("Backup to a destination failed: %v", err)
		}
		lastErr = err
	}
	return "", fmt.Errorf("%s", Plain(lastErr))
}

func (s *Service) preUpdateTo(ctx context.Context, destID, slug string, log func(string, ...any)) (string, error) {
	rec, r, err := s.destRepo(ctx, destID)
	if err != nil {
		return "", err
	}
	defer r.Close()
	actor := "update:" + slug
	if err := s.restic.Probe(ctx, r.Repo, actor); err != nil {
		return "", err
	}
	paths, excludes, finish, err := s.prepareApp(ctx, actor, AppSource{Slug: slug}, ConsistencyAuto, true, log)
	if err != nil {
		return "", err
	}
	res, bErr := s.restic.Backup(ctx, r.Repo, actor, BackupSpec{Paths: paths, Excludes: excludes, Tags: []string{"yard", "pre-update", "app:" + slug}})
	if finish != nil {
		if fErr := finish(); fErr != nil {
			if bErr == nil {
				bErr = fErr
			}
			log("%v", fErr)
		}
	}
	if bErr != nil {
		return "", bErr
	}
	log("Restore point %s saved in %s (%s changed).", shortID(res.Summary.SnapshotID), rec.GetString("name"), humanBytes(res.Summary.DataAdded))
	if _, err := s.restic.ForgetLast(ctx, r.Repo, actor, []string{"pre-update", "app:" + slug}, PreUpdateKeep); err != nil {
		log("Old pre-update restore points could not be removed: %v", err)
	}
	return destID + ":" + res.Summary.SnapshotID, nil
}

// Restore implements updates.BackupHook.
func (s *Service) Restore(ctx context.Context, slug, restorePoint string, log func(string, ...any)) error {
	destID, snapID, ok := strings.Cut(restorePoint, ":")
	if !ok || destID == "" || snapID == "" {
		return fmt.Errorf("%q is not a restore point", restorePoint)
	}
	return s.RestoreApp(ctx, log, "update:"+slug, destID, snapID, slug)
}
