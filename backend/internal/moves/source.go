// @file source.go
// @description Removing the old copy of a finished move: a typed confirmation, a confirmation token, the checks that it is only ever the move's own source paths, and the removal through hostfs.
// Used by: api.go (POST /api/yard/moves/{id}/remove-source).
//
// This is the one place a move deletes anything, and it is its own step on purpose. It is allowed only for a move
// of kind folder or app-files that is done with a passed verify, only on the paths that move copied from, only while the
// copy is what the folder or the app now uses, and never for a mount point or a top-level directory. It runs in the
// background because removing terabytes takes minutes; the report says when it ends.
package moves

import (
	"context"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// ActionRemoveSource is the confirmation action of tokens for removing a move's old copy; the target is the move's id.
const ActionRemoveSource = "move.remove-source"

// Confirmation is the answer to the confirmation endpoint.
type Confirmation struct {
	Token   string    `json:"token"`
	Expires time.Time `json:"expires"`
}

// removable checks the move may have its old copy removed.
func (s *Service) removable(ctx context.Context, m Move) error {
	if m.State != StateDone || (m.Kind != KindFolder && !isApp(m.Kind)) {
		return conflict("Only a finished move of a folder, an app's files or an app's data has an old copy to remove.")
	}
	if m.Report != nil && m.Report.NoOldCopy {
		return conflict("Nothing was left behind.")
	}
	if m.Report != nil && m.Report.SourceReused {
		return s.inUseAgain(ctx, m)
	}
	if m.Report == nil || !m.Report.Verified || m.Report.DifferenceCnt > 0 {
		return conflict("The copy was not checked, so the old one stays.")
	}
	if m.Report.SourceRemoved || m.Report.Removing {
		return conflict("The old copy was already removed.")
	}
	// The copy must be what is in use: otherwise removing the source would remove the only live data.
	switch m.Kind {
	case KindFolder:
		dst, ok := s.diskBySerial(m.DestDisk)
		v, err := s.opts.Folders.Get(m.Folder)
		if err != nil || !ok || v.DiskID != dst.ID || path.Clean(v.Abs) != path.Clean(m.Destination) {
			return conflict("The folder does not use the copy any more, so the old one stays.")
		}
	case KindAppFiles, KindAppState:
		binds, err := s.opts.Apps.Binds(ctx, m.App)
		if err != nil {
			return conflict("Yard could not read the app's folders, so the old files stay.")
		}
		for _, p := range m.Pairs {
			used := false
			for _, b := range binds {
				// A copy that went back into the app's state (unsplit.go) is inside a bind rather than a bind of its own.
				used = used || filepath.Clean(b.Source) == filepath.Clean(p.Dst) || (b.Source != "" && within(p.Dst, b.Source))
			}
			if !used {
				return conflict("The app does not use the copy at %s, so the old files stay.", p.Dst)
			}
		}
	}
	for _, p := range m.Pairs {
		if err := s.safeToRemove(m, p.Src); err != nil {
			return err
		}
		if err := s.stillInUse(ctx, m, p.Src); err != nil {
			return err
		}
	}
	return nil
}

// safeToRemove refuses what removal must never touch: anything that is not one of the move's own sources, "/", a mount
// point, a top-level directory, and a source that holds the copy.
func (s *Service) safeToRemove(m Move, p string) error {
	p = path.Clean(p)
	own := false
	for _, src := range m.Sources {
		own = own || path.Clean(src) == p
	}
	switch {
	case !own:
		return conflict("%s is not one of this move's folders.", p)
	case p == "/" || len(strings.Split(strings.Trim(p, "/"), "/")) < 3:
		return conflict("%s is too close to the top of a disk to remove.", p)
	case within(m.Destination, p) || within(p, m.Destination):
		return conflict("%s and the copy hold each other.", p)
	}
	for _, v := range s.opts.Disks.Views() {
		if v.Mount != "" && path.Clean(v.Mount) == p {
			return conflict("%s is the top folder of a disk.", p)
		}
	}
	return nil
}

// RemoveSourceConfirmation checks the typed name and hands out the token the removal needs.
func (s *Service) RemoveSourceConfirmation(ctx context.Context, id, typed string) (Confirmation, error) {
	m, err := s.Get(id)
	if err != nil {
		return Confirmation{}, err
	}
	if err := s.removable(ctx, m); err != nil {
		return Confirmation{}, err
	}
	name := confirmName(m.Sources)
	if strings.TrimSpace(typed) != name {
		return Confirmation{}, invalid("Type the folder name to confirm: %s", name)
	}
	tok, exp := s.opts.Confirm.IssueTarget(ActionRemoveSource, id)
	return Confirmation{Token: tok, Expires: exp}, nil
}

// RemoveSource spends the token and removes the old copy in the background.
func (s *Service) RemoveSource(ctx context.Context, actor, ip, id, token string) (Move, error) {
	rec, err := s.record(id)
	if err != nil {
		return Move{}, err
	}
	m := moveOf(rec)
	if err := s.removable(ctx, m); err != nil {
		return Move{}, err
	}
	if !s.opts.Confirm.Consume(token, ActionRemoveSource, id) {
		return Move{}, invalid("Confirm the removal first: type the folder name. The confirmation expires after a few minutes and works once.")
	}
	rep := *m.Report
	rep.Removing = true
	rep.RemoveError = ""
	rec.Set("report", rep)
	if err := s.save(rec); err != nil {
		return Move{}, err
	}
	var freed int64
	if m.Plan != nil {
		freed = m.Plan.TotalBytes
	}
	s.auditMove(actor, ip, "move.remove-source", id, map[string]any{"paths": m.Sources, "bytes": freed})
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.removeSources(actor, id, m, freed)
	}()
	return moveOf(rec), nil
}

// insideBind says src lies below a folder the app still binds (not at it): the old copy of files split off ./data. Removing the
// folder itself would take the mount point away from the running app, so its contents go and it stays.
func (s *Service) insideBind(m Move, src string) bool {
	if !isApp(m.Kind) || s.opts.Apps == nil {
		return false
	}
	binds, err := s.opts.Apps.Binds(context.Background(), m.App)
	if err != nil {
		return true // not knowing, emptying the folder is the safe way to remove either kind
	}
	for _, b := range binds {
		if b.Source != "" && path.Clean(b.Source) != path.Clean(src) && within(src, b.Source) {
			return true
		}
	}
	return false
}

func (s *Service) removeSources(actor, id string, m Move, freed int64) {
	var failed error
	for _, p := range m.Pairs {
		// Checked again at the moment of removal: the lists and disks may have changed since the request, and so may what
		// uses the files (an app installed since mounts them, a folder or a share was added).
		if err := s.safeToRemove(m, p.Src); err != nil {
			failed = err
			break
		}
		if err := s.stillInUse(context.Background(), m, p.Src); err != nil {
			failed = err
			break
		}
		var err error
		if s.insideBind(m, p.Src) {
			// Files split off ./data: the folder is the mount point of the new bind inside the app's container, so only what is in it goes.
			err = s.opts.FS.RemoveContents(actor, p.Src)
		} else {
			err = s.opts.FS.RemoveAll(actor, p.Src)
		}
		if err != nil {
			failed = err
			break
		}
	}
	rec, err := s.record(id)
	if err != nil {
		return
	}
	var rep Report
	_ = rec.UnmarshalJSONField("report", &rep)
	rep.Removing = false
	if failed != nil {
		rep.RemoveError = failed.Error()
	} else {
		rep.SourceRemoved, rep.FreedBytes = true, freed
	}
	rec.Set("report", rep)
	if err := s.save(rec); err != nil {
		s.app.Logger().Error("moves: save the removal", "move", id, "error", err)
	}
}
