// @file restore_everything.go
// @description Restoring settings on a running box and restoring everything one backup run holds. Settings are staged exactly like on a new box (recover.go) with the box's own key; "everything" puts the chosen apps, folders and settings of one run back in one job, apps first, folders next and settings last, because staged settings only apply at the next start.
// Used by: api.go.
package backups

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"yard/internal/jobs"
)

// ConfirmSettings and ConfirmEverything are what the person types before settings or a whole backup come back.
const (
	ConfirmSettings   = "restore settings"
	ConfirmEverything = "restore everything"
)

// StageOwnSettings stages the settings restore point snapID of destination destID for the next start of this box. The
// repository's password is this box's own, so no recovery key is asked for; the box's own key is recorded as the one
// the restored box keeps. The running system is untouched until Yard restarts.
func (s *Service) StageOwnSettings(ctx context.Context, actor, destID, snapID, confirm string) error {
	if confirm != ConfirmSettings {
		return invalid("Restoring settings replaces people, shares, disks and backup settings with the backup's. Type %q to confirm.", ConfirmSettings)
	}
	return s.stageOwn(ctx, actor, destID, snapID)
}

func (s *Service) stageOwn(ctx context.Context, actor, destID, snapID string) error {
	_, r, err := s.destRepo(ctx, destID)
	if err != nil {
		return err
	}
	defer r.Close()
	return s.stageSettings(ctx, r, s.actorFor(actor), s.o.Box.RecoveryKey(), snapID)
}

// EverythingRequest names the parts of one run to put back.
type EverythingRequest struct {
	Destination string   `json:"destination"`
	Run         string   `json:"run"`
	Parts       []string `json:"parts"`
	Confirm     string   `json:"confirm"`
}

// StartRestoreEverything queues the restore. The bool is true when settings are among the parts (a restart follows).
func (s *Service) StartRestoreEverything(actor string, req EverythingRequest) (*jobs.Job, bool, error) {
	if _, err := s.o.App.FindRecordById(ColDestinations, req.Destination); err != nil {
		return nil, false, ErrNotFound
	}
	run, err := s.o.App.FindRecordById(ColRuns, req.Run)
	if err != nil || run.GetString("destination") != req.Destination {
		return nil, false, ErrNotFound
	}
	if st := run.GetString("status"); st != "succeeded" && st != "warning" {
		return nil, false, invalid("That backup did not make restore points.")
	}
	if req.Confirm != ConfirmEverything {
		return nil, false, invalid("Restoring everything replaces what is on this box with the backup's. Type %q to confirm.", ConfirmEverything)
	}
	if len(req.Parts) == 0 {
		return nil, false, invalid("Choose at least one part to put back.")
	}
	have := runView(run).Snapshots
	var parts []SnapRef
	for _, p := range req.Parts {
		i := slices.IndexFunc(have, func(x SnapRef) bool { return x.Source == p })
		if i < 0 || slices.ContainsFunc(parts, func(x SnapRef) bool { return x.Source == p }) {
			return nil, false, invalid("%q is not part of that backup.", p)
		}
		if strings.HasPrefix(p, "app:") && !slugRe.MatchString(strings.TrimPrefix(p, "app:")) {
			return nil, false, invalid("%q is not an app.", p)
		}
		// One job holds one lock, so this one cannot hold every app's: refuse while an app is being updated or changed
		// (and check again before each app, below) instead of restoring under a running update.
		if slug := strings.TrimPrefix(p, "app:"); strings.HasPrefix(p, "app:") && s.appBusy(slug) {
			return nil, false, invalid("%s is being updated or changed right now. Try again when that has finished.", slug)
		}
		parts = append(parts, have[i])
	}
	// Apps first, folders next, settings last.
	rank := func(src string) int {
		switch {
		case strings.HasPrefix(src, "app:"):
			return 0
		case src == "settings":
			return 2
		}
		return 1
	}
	slices.SortStableFunc(parts, func(a, b SnapRef) int { return rank(a.Source) - rank(b.Source) })
	hasSettings := slices.ContainsFunc(parts, func(x SnapRef) bool { return x.Source == "settings" })

	j, err := s.o.Jobs.Start(s.actorFor(actor), KindRestore, "backup-restore:"+req.Destination, func(ctx context.Context, j *jobs.Job) error {
		return s.restoreEverything(ctx, j, req.Destination, parts)
	})
	return j, hasSettings, err
}

// restoreEverything runs each part; a part that fails is logged and the others go on.
func (s *Service) restoreEverything(ctx context.Context, j *jobs.Job, destID string, parts []SnapRef) error {
	actor := "job:" + j.ID
	var results []string
	failed := 0
	for i, p := range parts {
		j.Progress(float64(i)*100/float64(len(parts)), "Putting back "+p.Source)
		j.Logf("Part %d of %d: %s.", i+1, len(parts), p.Source)
		err := s.restoreOnePart(ctx, j, actor, destID, p)
		if err != nil {
			failed++
			j.Logf("%s could not be put back: %v", p.Source, err)
			results = append(results, fmt.Sprintf("%s: failed: %v", p.Source, err))
			if ctx.Err() != nil {
				break
			}
			continue
		}
		results = append(results, p.Source+": put back")
	}
	j.Logf("Summary:")
	for _, r := range results {
		j.Logf("%s", r)
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d parts could not be put back", failed, len(parts))
	}
	return nil
}

func (s *Service) restoreOnePart(ctx context.Context, j *jobs.Job, actor, destID string, p SnapRef) error {
	switch {
	case strings.HasPrefix(p.Source, "app:"):
		slug := strings.TrimPrefix(p.Source, "app:")
		if s.appBusy(slug) {
			return fmt.Errorf("%s is being updated or changed right now; restore it on its own when that has finished", slug)
		}
		return s.RestoreApp(ctx, j.Logf, actor, destID, p.ID, slug)
	case p.Source == "settings":
		if err := s.stageOwn(ctx, actor, destID, p.ID); err != nil {
			return err
		}
		j.Logf("Settings are ready. Yard applies them when it restarts.")
		return nil
	case strings.HasPrefix(p.Source, "folder:"):
		_, r, err := s.destRepo(ctx, destID)
		if err != nil {
			return err
		}
		defer r.Close()
		sn, err := s.snapshot(ctx, r, actor, p.ID)
		if err != nil {
			return err
		}
		if len(sn.Paths) == 0 {
			return errors.New("the restore point holds no files")
		}
		// A folder on a disk that is not mounted would be written into the empty mount point on the system disk.
		if s.o.DiskGuard != nil {
			if err := s.o.DiskGuard.Check(s.hostPathsBack(sn.Paths)); err != nil {
				return err
			}
		}
		res, err := s.restic.Restore(ctx, r.Repo, actor, sn.ID, "/", sn.Paths, func(pr Progress) { j.Progress(pr.Percent, fmt.Sprintf("Restored %s", humanBytes(pr.BytesDone))) })
		if err != nil {
			return err
		}
		j.Logf("Restored %d files (%s).", res.FilesRestored, humanBytes(res.BytesRestored))
		return nil
	}
	return invalid("%q is not something to put back.", p.Source)
}
