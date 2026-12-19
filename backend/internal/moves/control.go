// @file control.go
// @description What a person does to a move: start a plan, pause, resume and cancel; and Recover, which finds the units of moves again after Yard starts.
// Used by: api.go, internal/server (Recover).
//
// Pause is a stop of the unit (rsync keeps its partial files). Resume starts the same pass again in a new unit of the same
// name. Cancel stops the unit and ends the move; the source is untouched.
package moves

import (
	"context"

	"ganigeorgiev.com/pocketbase/dbx"

	"yard/internal/hostexec"
)

// Start queues a planned move. The plan must be fresh and have no problems, and no other move may hold its disks (a second one waits, it is not refused).
func (s *Service) Start(actor, ip, planID string) (Move, error) {
	rec, err := s.record(planID)
	if err != nil {
		return Move{}, err
	}
	m := moveOf(rec)
	if m.State != StatePlanned || m.Plan == nil {
		return Move{}, conflict("This plan was already started. Plan the move again to start it again.")
	}
	if s.opts.Now().After(m.Plan.Expires) {
		return Move{}, conflict("This plan is more than %d minutes old and the disks may have changed. Plan the move again.", int(PlanTTL.Minutes()))
	}
	if !m.Plan.OK {
		return Move{}, conflict("This plan has problems. Fix them and plan the move again.")
	}
	if err := s.disksReady(m); err != nil {
		return Move{}, conflict("%s", err.Error())
	}
	rec.Set("state", StateQueued)
	rec.Set("actor", actor)
	if err := s.save(rec); err != nil {
		return Move{}, err
	}
	s.auditMove(actor, ip, "move.start", rec.Id, map[string]any{"kind": m.Kind, "files": m.Plan.Files, "bytes": m.Plan.Bytes, "sources": m.Sources, "destination": m.Destination})
	s.kick()
	return moveOf(rec), nil
}

func (s *Service) follower(id string) *job {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.jobs[id]
}

// stopUnit asks systemd to stop the move's unit. A unit that is not there is not an error: the pass had just ended.
func (s *Service) stopUnit(ctx context.Context, actor, id string) error {
	service := hostexec.MoveUnit(id) + ".service"
	st, err := s.opts.Bus.UnitStatus(ctx, service)
	if err == nil && !unitRunning(st) {
		return nil
	}
	if err := s.opts.Bus.StopUnit(ctx, actor, service); err != nil {
		if st2, e2 := s.opts.Bus.UnitStatus(ctx, service); e2 == nil && !unitRunning(st2) {
			return nil
		}
		return err
	}
	return nil
}

// Pause stops a running move's unit. Not during the switch, nor while an app the move stopped is down: those steps are short and finish first.
func (s *Service) Pause(ctx context.Context, actor, ip, id string) (Move, error) {
	rec, err := s.record(id)
	if err != nil {
		return Move{}, err
	}
	m := moveOf(rec)
	j := s.follower(id)
	if (m.State != StateRunning && m.State != StateVerifying) || j == nil {
		return Move{}, conflict("Only a move that is copying or checking can be paused.")
	}
	if m.stopsApps() && m.Report != nil && m.Report.AppStopped {
		return Move{}, conflict("The app is stopped for the last pass. Wait for it to finish, or cancel the move.")
	}
	j.setWant("pause")
	if err := s.stopUnit(ctx, actor, id); err != nil {
		return Move{}, err
	}
	s.auditMove(actor, ip, "move.pause", id, map[string]any{"phase": m.Phase})
	return m, nil
}

// Resume continues a paused move, or copies again the files a failed check listed.
func (s *Service) Resume(actor, ip, id string) (Move, error) {
	rec, err := s.record(id)
	if err != nil {
		return Move{}, err
	}
	m := moveOf(rec)
	switch {
	case m.State == StatePaused:
		phase := m.Phase
		if m.stopsApps() && (phase == PhaseLastPass || phase == PhaseVerify) {
			phase = PhaseStopApp // the app was started again when the move paused
		}
		rec.Set("phase", phase)
		if m.Phase != phase {
			rec.Set("progress", Progress{})
		}
	case m.State == StateFailed && m.Report != nil && m.Report.DifferenceCnt > 0 && !m.Report.Verified:
		rec.Set("phase", PhaseCopy)
		rec.Set("progress", Progress{})
		rep := *m.Report
		// The listed differences stay: the repair pass reads its file names from them. The next check clears them.
		rep.Repairing, rep.CopiedBytes, rep.CopiedFiles = true, 0, 0
		rep.Warnings = nil
		rec.Set("report", rep)
		rec.Set("finished", nil)
	default:
		return Move{}, conflict("Only a paused move can be resumed, or one whose check found differences.")
	}
	if err := s.disksReady(m); err != nil {
		return Move{}, conflict("%s", err.Error())
	}
	rec.Set("state", StateQueued)
	rec.Set("error", "")
	if err := s.save(rec); err != nil {
		return Move{}, err
	}
	s.auditMove(actor, ip, "move.resume", id, map[string]any{"phase": rec.GetString("phase")})
	s.kick()
	return moveOf(rec), nil
}

// Cancel ends a move. One that is waiting or paused ends at once; a running one is stopped and its follower ends it. The source is untouched either way.
func (s *Service) Cancel(ctx context.Context, actor, ip, id string) (Move, error) {
	rec, err := s.record(id)
	if err != nil {
		return Move{}, err
	}
	m := moveOf(rec)
	j := s.follower(id)
	switch {
	case m.State == StateDone || m.State == StateCancelled || m.State == StateFailed:
		return Move{}, conflict("This move already ended.")
	case j != nil:
		if m.State == StateSwitching && m.Phase == PhaseSwitch {
			return Move{}, conflict("The app is being switched to the new place now. Wait a moment and cancel again if you still want to.")
		}
		j.setWant("cancel")
		if err := s.stopUnit(ctx, actor, id); err != nil {
			return Move{}, err
		}
	default: // planned, queued or paused: nothing runs
		s.mu.Lock()
		rep := Report{Differences: []Diff{}, Warnings: []string{}}
		_ = rec.UnmarshalJSONField("report", &rep)
		if m.Progress != nil && m.State == StatePaused {
			rep.Warnings = append(rep.Warnings, "Cancelled. About "+human(uint64(max(m.Progress.Done+m.Progress.Bytes, 0)))+" had been copied to "+m.Destination+" and stays there; the original files were not touched.")
		}
		rec.Set("report", rep)
		rec.Set("state", StateCancelled)
		rec.Set("error", "")
		rec.Set("finished", s.opts.Now())
		s.mu.Unlock()
		if err := s.save(rec); err != nil {
			return Move{}, err
		}
	}
	s.auditMove(actor, ip, "move.cancel", id, map[string]any{"phase": m.Phase, "state": m.State})
	if r, err := s.record(id); err == nil {
		return moveOf(r), nil
	}
	return m, nil
}

// Recover runs once when Yard starts. A move that was running, checking or switching gets its follower again: it finds its
// unit by name and carries on, or, when the unit is gone and the pass did not finish, goes to paused. Queued moves start if their disks are free.
func (s *Service) Recover() error {
	recs, err := s.app.FindAllRecords(Collection, dbx.NewExp("state IN ('running','verifying','switching')"))
	if err != nil {
		return err
	}
	s.mu.Lock()
	for _, rec := range recs {
		if _, ok := s.jobs[rec.Id]; !ok {
			s.startJob(rec, true)
		}
	}
	s.mu.Unlock()
	s.kick()
	return nil
}
