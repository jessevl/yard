// @file destgone.go
// @description A destination whose backups are gone: someone deleted the repository, or the Azure container,
// outside Yard. A run or a test that finds nothing there marks the destination; the person then chooses Start again,
// which makes a new, empty repository in the same place with the same password. Yard never does that by itself: the
// place may only look empty (an SFTP server's disk that is not mounted), and the person should know the old restore
// points are gone.
package backups

import (
	"context"
	"errors"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/types"

	"yard/internal/activity"
)

// repoGone says whether an error from opening a repository means nothing is there any more. A missing Azure container
// counts: restic reports it, after retrying, instead of "no repository".
func repoGone(err error) bool {
	return errors.Is(err, ErrRepoMissing) || (errors.Is(err, ErrAzureContainer) && !errors.Is(err, ErrAzurePermission))
}

// noteReach records what opening the destination found: gone or not. Only a definite answer changes the mark; an
// unreachable storage says nothing about whether the backups are still there.
func (s *Service) noteReach(rec *core.Record, err error) {
	gone := repoGone(err)
	if err != nil && !gone {
		return
	}
	if rec.GetBool("repoGone") == gone {
		return
	}
	rec.Set("repoGone", gone)
	if serr := s.o.App.Save(rec); serr != nil {
		s.o.App.Logger().Warn("backups: save destination mark", "destination", rec.Id, "error", serr)
	}
}

// StartAgain makes a new repository where the destination's backups were. It refuses while the old repository is
// still there (nothing is ever replaced) and when the place cannot be reached or its disk is not mounted.
func (s *Service) StartAgain(ctx context.Context, actor, id string) (Destination, error) {
	rec, err := s.o.App.FindRecordById(ColDestinations, id)
	if err != nil {
		return Destination{}, ErrNotFound
	}
	if rec.GetString("kind") == KindLocal && s.o.DiskGuard != nil {
		var c DestConfig
		_ = rec.UnmarshalJSONField("config", &c)
		if err := s.o.DiskGuard.Check([]string{c.Path}); err != nil {
			return Destination{}, err
		}
	}
	r, err := s.open(ctx, rec)
	if err != nil {
		return Destination{}, err
	}
	defer r.Close()
	actor = s.actorFor(actor)
	perr := s.restic.Probe(ctx, r.Repo, actor)
	s.noteReach(rec, perr)
	if perr == nil {
		return Destination{}, invalid("The backups at %s are still there. Yard goes on using them.", rec.GetString("name"))
	}
	if !repoGone(perr) {
		return Destination{}, perr
	}
	// init refuses when a repository is there, so a race with someone putting one back cannot overwrite it.
	if err := s.restic.Init(ctx, r.Repo, actor); err != nil && !errors.Is(err, ErrRepoExists) {
		return Destination{}, err
	}
	rec.Set("repoGone", false)
	rec.Set("initialisedAt", types.NowDateTime())
	rec.Set("lastCheck", nil)
	rec.Set("usage", nil)
	if err := s.o.App.Save(rec); err != nil {
		return Destination{}, err
	}
	_, _ = activity.Record(s.o.App, activity.Event{Kind: "backup.destination", Level: activity.Info,
		Title: "Backups started again at " + rec.GetString("name"), Detail: "The earlier restore points there were gone.",
		Link: "/backups/destinations", Actor: actor})
	s.emit(Change{Kind: "destination", ID: id, Status: "ok"})
	return s.destView(ctx, rec), nil
}
