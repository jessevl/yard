// @file reuse.go
// @description Moving an app back onto the old copy a finished move kept: finding that copy, the plan's words about it, and marking it as live data once the new move has switched the app onto it.
// Used by: plan.go (destination checks), run.go (prepare, copy flags), kinds.go (switch), source.go (the old copy is no longer removable).
//
// An app move leaves the old copy where it was until a person removes it. Moving the app back lands on that very folder, so the
// folder is not "files Yard did not put there": it is Yard's own earlier copy, only out of date. Anything else that is in the way
// is still refused.
package moves

import (
	"context"
	"fmt"
	"path"
	"time"
)

// Reuse says a destination folder is the old copy of an earlier move, which this move brings up to date and the app uses again.
type Reuse struct {
	Path    string    `json:"path"`
	MoveID  string    `json:"moveId"`
	Date    time.Time `json:"date"`
	Message string    `json:"message"`
}

// notEmptyMessage fits the kind: an app move has no place to choose, so the person is told what is in the way.
func notEmptyMessage(kind, dir string) string {
	if isApp(kind) {
		return fmt.Sprintf("%s already has files that Yard did not put there. Move or remove them first, then plan again.", dir)
	}
	return fmt.Sprintf("%s already has files in it. Choose an empty place.", dir)
}

// destProblems is notEmpty for a move's destination folder, allowing the one thing an app move may land on: the kept old copy of
// an earlier finished move of the same app.
func (s *Service) destProblems(kind, app, dir string) ([]string, *Reuse) {
	probs := s.notEmpty(kind, dir)
	if len(probs) == 0 || !isApp(kind) || app == "" {
		return probs, nil
	}
	if r := s.keptCopy(app, dir); r != nil {
		return nil, r
	}
	return probs, nil
}

// keptCopy finds the earlier move of the app, done, whose old copy at dir is still there to be reused: neither removed nor being
// removed, and not already taken back into use.
func (s *Service) keptCopy(app, dir string) *Reuse {
	all, err := s.List()
	if err != nil {
		return nil
	}
	dir = path.Clean(dir)
	var best *Reuse
	for _, m := range all {
		if m.App != app || !isApp(m.Kind) || m.State != StateDone || m.Report == nil {
			continue
		}
		if m.Report.SourceRemoved || m.Report.Removing || m.Report.SourceReused {
			continue
		}
		for _, src := range m.Sources {
			if path.Clean(src) != dir {
				continue
			}
			when := m.Created
			if m.Finished != nil {
				when = *m.Finished
			}
			if best != nil && !when.After(best.Date) {
				continue
			}
			best = &Reuse{Path: dir, MoveID: m.ID, Date: when,
				Message: fmt.Sprintf("%s holds the copy Yard kept from the move on %s. Yard brings it up to date and the app uses it again.", dir, when.Format("2 January 2006"))}
		}
	}
	return best
}

// reuses says whether the move lands on a kept copy at dst.
func (m Move) reuses(dst string) bool {
	if m.Plan == nil {
		return false
	}
	for _, r := range m.Plan.Reuses {
		if path.Clean(r.Path) == path.Clean(dst) {
			return true
		}
	}
	return false
}

// markReused records on each earlier move that its old copy is live data again, so it is never offered for removal. It runs only
// once the app has switched onto the copy: a move that rolls back or is cancelled before then leaves the app running from the
// other place, so the earlier copy is still an old copy (only fresher) and may still be removed.
func (s *Service) markReused(m Move) {
	if m.Plan == nil {
		return
	}
	seen := map[string]bool{}
	for _, r := range m.Plan.Reuses {
		if seen[r.MoveID] {
			continue
		}
		seen[r.MoveID] = true
		rec, err := s.record(r.MoveID)
		if err != nil {
			s.app.Logger().Error("moves: mark a reused copy", "move", r.MoveID, "error", err)
			continue
		}
		var rep Report
		_ = rec.UnmarshalJSONField("report", &rep)
		if rep.SourceReused {
			continue
		}
		rep.SourceReused, rep.ReusedBy, rep.ReusedAt = true, m.ID, s.opts.Now()
		rec.Set("report", rep)
		if err := s.save(rec); err != nil {
			s.app.Logger().Error("moves: save a reused copy", "move", r.MoveID, "error", err)
			continue
		}
		s.auditMove(m.Actor, "", "move.reuse-source", r.MoveID, map[string]any{"by": m.ID, "app": m.App, "path": r.Path})
	}
}

// inUseAgain is the refusal for removing the old copy of a move whose copy the app uses again.
func (s *Service) inUseAgain(ctx context.Context, m Move) error {
	name := m.App
	if s.opts.Apps != nil {
		if n, err := s.opts.Apps.Name(ctx, m.App); err == nil {
			name = n
		}
	}
	return conflict("That copy is in use again by %s: it is not an old copy any more.", name)
}
