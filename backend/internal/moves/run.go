// @file run.go
// @description The move's state machine: a follower goroutine per move that walks the phases of its kind, runs each rsync pass in a systemd unit and follows it, and ends in done, paused, failed or cancelled.
// Used by: service.go (the queue), api.go (pause, resume, cancel), recover.go.
//
// The follower never holds the work: stop it (Yard closes) and the unit carries on; start it again (Recover) and it finds
// the unit by name. Pause stops the unit (rsync keeps its partial files); resume starts the same pass again in a new unit
// of the same name, which rsync makes cheap.
package moves

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/hostexec"
	"yard/internal/sysbus"
)

var (
	errDetached  = errors.New("yard stopped following the move")
	errCancelled = errors.New("the move was cancelled")
)

// pausedError ends a follower with the move paused and a sentence saying why.
type pausedError struct{ msg string }

func (e *pausedError) Error() string { return e.msg }

// failure ends a follower with the move failed; resumable marks a verify that found differences.
type failure struct{ msg string }

func (e *failure) Error() string { return e.msg }

func failf(format string, a ...any) error { return &failure{fmt.Sprintf(format, a...)} }

// job is the follower of one move.
type job struct {
	svc    *Service
	id     string
	ctx    context.Context
	cancel context.CancelFunc

	mu   sync.Mutex
	want string // "", "pause" or "cancel"

	// recovered marks a follower Yard started again after its own restart (see waitDisks).
	recovered bool

	rec      *core.Record
	m        Move
	report   Report
	progress Progress
	lastSave time.Time
	began    time.Time
}

func (j *job) detach() { j.cancel() }

func (j *job) wanted() string {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.want
}

func (j *job) setWant(w string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.want == "" {
		j.want = w
	}
}

// check is called between steps: a stop, pause or cancel request takes effect at the next one.
func (j *job) check() error {
	if j.ctx.Err() != nil {
		return errDetached
	}
	switch j.wanted() {
	case "cancel":
		return errCancelled
	case "pause":
		return &pausedError{"Paused."}
	}
	return nil
}

// persist writes the job's copies of the progress and report onto the record and saves it.
func (j *job) persist() error {
	j.rec.Set("progress", j.progress)
	j.rec.Set("report", j.report)
	j.lastSave = j.svc.opts.Now()
	return j.svc.save(j.rec)
}

func (j *job) setState(state, phase string) error {
	j.rec.Set("state", state)
	j.rec.Set("phase", phase)
	j.m.State, j.m.Phase = state, phase
	return j.persist()
}

// startJob claims a move for a follower. Callers hold s.mu.
func (s *Service) startJob(rec *core.Record, recovered bool) {
	ctx, cancel := context.WithCancel(context.Background())
	j := &job{svc: s, id: rec.Id, ctx: ctx, cancel: cancel, rec: rec, m: moveOf(rec), recovered: recovered}
	_ = rec.UnmarshalJSONField("progress", &j.progress)
	_ = rec.UnmarshalJSONField("report", &j.report)
	s.jobs[rec.Id] = j
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.runJob(j)
		s.mu.Lock()
		delete(s.jobs, j.id)
		s.mu.Unlock()
		s.kick()
	}()
}

// kick starts the queued moves whose disks no running move holds, oldest first: one move per disk at a time.
func (s *Service) kick() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	recs, err := s.app.FindAllRecords(Collection, dbx.HashExp{"state": StateQueued})
	if err != nil {
		s.app.Logger().Error("moves: read the queue", "error", err)
		return
	}
	sort.Slice(recs, func(i, k int) bool {
		return recs[i].GetDateTime("created").Time().Before(recs[k].GetDateTime("created").Time())
	})
	held := map[string]bool{}
	for _, j := range s.jobs {
		held[j.m.SourceDisk], held[j.m.DestDisk] = true, true
	}
	for _, rec := range recs {
		if _, running := s.jobs[rec.Id]; running {
			continue
		}
		src, dst := rec.GetString("sourceDisk"), rec.GetString("destDisk")
		if held[src] || held[dst] {
			continue
		}
		held[src], held[dst] = true, true
		s.startJob(rec, false)
	}
}

func (s *Service) runJob(j *job) {
	defer func() {
		if r := recover(); r != nil {
			s.fail(j, fmt.Errorf("internal error: %v", r))
		}
	}()
	err := s.waitDisks(j)
	if err == nil {
		err = s.drive(j)
	}
	var pe *pausedError
	var fe *failure
	switch {
	case err == nil, errors.Is(err, errDetached):
	case errors.Is(err, errCancelled):
		s.finishCancelled(j)
	case errors.As(err, &pe):
		s.finishPaused(j, pe.msg)
	case errors.As(err, &fe):
		s.fail(j, fe)
	default:
		s.fail(j, err)
	}
}

// waitDisks gives the disk list time to fill after Yard restarted. Yard follows a move it finds again at once, but the disk
// service has not read the host's disks yet, so every disk looks unmounted for the first seconds and the move would pause
// with "not ready" although its unit is copying happily. A disk that is really gone still pauses it, after DiskWait.
func (s *Service) waitDisks(j *job) error {
	if !j.recovered {
		return nil
	}
	deadline := s.opts.Now().Add(s.opts.DiskWait)
	for s.disksReady(j.m) != nil && s.opts.Now().Before(deadline) {
		if err := s.opts.Sleep(j.ctx, 500*time.Millisecond); err != nil {
			return errDetached
		}
	}
	return nil
}

// drive walks the phases from the one saved on the record.
func (s *Service) drive(j *job) error {
	phase := j.m.Phase
	if phase == "" {
		phase = PhasePrepare
	}
	if j.m.Started == nil {
		now := s.opts.Now()
		j.rec.Set("started", now)
		j.began = now
	} else {
		j.began = *j.m.Started
	}
	for phase != "" {
		if err := j.check(); err != nil {
			return err
		}
		if phase != j.m.Phase && phase != PhaseFinish {
			j.progress = Progress{}
			if phase == PhaseVerify {
				j.report.Differences, j.report.DifferenceCnt, j.report.Repairing = nil, 0, false
			}
		}
		if err := j.setState(stateOfPhase(phase), phase); err != nil {
			return err
		}
		next, err := s.step(j, phase)
		if err != nil {
			return err
		}
		phase = next
	}
	return nil
}

// step runs one phase and names the next, "" after the last.
func (s *Service) step(j *job, phase string) (string, error) {
	var err error
	switch phase {
	case PhasePrepare:
		err = s.prepare(j)
	case PhaseCopy, PhaseCopyAgain, PhaseLastPass:
		err = s.copyPhase(j, phase)
	case PhaseStopApp:
		err = s.stopApp(j)
	case PhaseVerify:
		err = s.verify(j)
	case PhaseSwitch:
		err = s.switchOver(j)
	case PhaseFinish:
		return "", s.finish(j)
	default:
		err = failf("unknown phase %q", phase)
	}
	if err != nil {
		return "", err
	}
	return nextPhase(j.m, phase), nil
}

// disksReady is nil when the source and destination disks are mounted.
func (s *Service) disksReady(m Move) error {
	for _, serial := range []string{m.SourceDisk, m.DestDisk} {
		v, ok := s.diskBySerial(serial)
		if !ok || !v.Mounted {
			name := serial
			if ok {
				name = v.Name
			}
			return &pausedError{fmt.Sprintf("The disk %s is not ready. Connect it, then Resume continues the move.", name)}
		}
	}
	return nil
}

func (s *Service) prepare(j *job) error {
	m := j.m
	if err := s.disksReady(m); err != nil {
		return err
	}
	fresh := m.Started == nil && j.progress.Item == 0
	dstDisk, _ := s.diskBySerial(m.DestDisk)
	if fresh && m.Kind != KindCopyIn {
		for _, p := range m.Pairs {
			if probs, _ := s.destProblems(m.Kind, m.App, p.Dst); len(probs) > 0 {
				return failf("%s", probs[0])
			}
		}
	}
	for _, p := range m.Pairs {
		if _, err := s.opts.FS.MkdirAll(m.Actor, p.Dst, 0o755, s.ownerForMissing(m, p)); err != nil {
			return failf("Yard could not make %s: %v", p.Dst, err)
		}
	}
	if err := mkdirLog(s.logDir(m.ID)); err != nil {
		return failf("Yard could not make the move's log folder: %v", err)
	}
	if n := m.Options.NewFolder; n != "" && m.Kind == KindCopyIn && s.opts.Folders != nil {
		rel := strings.TrimPrefix(strings.TrimPrefix(m.Destination, strings.TrimSuffix(dstDisk.Mount, "/")), "/")
		if _, _, err := s.opts.Folders.Ensure(m.Actor, foldersInput(n, dstDisk.ID, rel)); err != nil {
			return failf("Yard could not register the folder %q: %v", n, err)
		}
	}
	return nil
}

// copyPhase runs the copy, the copy again, or the last pass for every pair that is not done.
func (s *Service) copyPhase(j *job, phase string) (err error) {
	if err := s.disksReady(j.m); err != nil {
		return err
	}
	pairs := j.m.Pairs
	for i := j.progress.Item; i < len(pairs); i++ {
		if err := j.check(); err != nil {
			return err
		}
		if s.skipMissing(j.m, phase, pairs[i]) {
			j.progress.Item = i + 1
			continue
		}
		// A folder move's last pass copies without --delete: the allowlist lets --delete into an app's files only (rsync.go), so files
		// deleted since the first copy stay in the copy as extras. The check does not list extras, and the old place is untouched.
		del := (phase == PhaseLastPass && j.m.Kind != KindFolder) || j.m.reuses(pairs[i].Dst)
		args := hostexec.CopyArgs(pairs[i].Src, pairs[i].Dst, del)
		if phase == PhaseCopy && j.report.Repairing {
			var skip bool
			if args, skip, err = s.repairArgs(j, pairs[i]); err != nil {
				return err
			}
			if skip {
				j.progress.Item = i + 1
				continue
			}
		}
		out, err := s.runPass(j, phase, i, args)
		if err != nil {
			return err
		}
		if phase == PhaseCopy {
			j.report.CopiedBytes += out.progress.Bytes
			j.report.CopiedFiles += out.progress.Files
		}
		j.report.Warnings = appendUnique(j.report.Warnings, out.warnings...)
		j.progress.Item = i + 1
		j.progress.Done += planBytes(j.m, i)
		j.progress.Inflight = false
		if err := j.persist(); err != nil {
			return err
		}
	}
	return nil
}

func planBytes(m Move, i int) int64 {
	if m.Plan != nil && i < len(m.Plan.Items) {
		return m.Plan.Items[i].Bytes
	}
	return 0
}

func appendUnique(dst []string, add ...string) []string {
	for _, a := range add {
		found := false
		for _, d := range dst {
			found = found || d == a
		}
		if !found {
			dst = append(dst, a)
		}
	}
	return dst
}

// passOut is what one finished pass left.
type passOut struct {
	progress RsyncProgress
	diffs    []Diff
	diffCnt  int
	warnings []string
}

func unitRunning(st sysbus.UnitStatus) bool {
	if st.LoadState == "not-found" {
		return false
	}
	switch st.ActiveState {
	case "active", "activating", "deactivating", "reloading":
		return true
	}
	return false
}

// runPass starts one rsync as the move's unit (or finds it again after a restart) and follows it to its end.
func (s *Service) runPass(j *job, phase string, item int, args []string) (passOut, error) {
	unit := hostexec.MoveUnit(j.id)
	service := unit + ".service"
	f := &follower{path: s.logPath(j.id)}
	attach := j.progress.Inflight && j.progress.Item == item && j.m.Phase == phase
	if attach {
		f.off = j.progress.LogOffset
	} else {
		if err := mkdirLog(s.logDir(j.id)); err != nil {
			return passOut{}, failf("Yard could not make the move's log folder: %v", err)
		}
		f.off = fileSize(f.path)
		if st, err := s.opts.Bus.UnitStatus(j.ctx, service); err == nil && unitRunning(st) {
			return passOut{}, failf("A unit named %s is still running from before. Stop it with systemctl stop %s, then Resume.", unit, unit)
		}
		j.progress.Item, j.progress.Inflight, j.progress.LogOffset = item, true, f.off
		j.rec.Set("unit", service)
		if err := j.persist(); err != nil {
			return passOut{}, err
		}
		argv := hostexec.MoveUnitArgs(j.id, j.m.Options.LowPriority, args)
		if _, err := s.opts.Exec.Run(j.ctx, hostexec.Cmd{Name: "systemd-run", Args: argv, Actor: j.m.Actor}); err != nil {
			j.progress.Inflight = false
			_ = j.persist()
			if j.ctx.Err() != nil {
				return passOut{}, errDetached
			}
			return passOut{}, failf("Yard could not start the copy: %v", err)
		}
	}
	tick := time.NewTicker(s.opts.Tick)
	defer tick.Stop()
	statusErrs := 0
	for first := true; ; first = false {
		if !first {
			select {
			case <-j.ctx.Done():
				return passOut{}, errDetached
			case <-tick.C:
			}
		}
		if err := f.poll(); err != nil {
			return passOut{}, failf("Yard could not read the move's log: %v", err)
		}
		s.noteProgress(j, phase, item, f)
		st, err := s.opts.Bus.UnitStatus(j.ctx, service)
		if err != nil {
			if j.ctx.Err() != nil {
				return passOut{}, errDetached
			}
			if statusErrs++; statusErrs > 30 {
				return passOut{}, failf("Yard could not ask systemd about %s: %v", unit, err)
			}
			continue
		}
		statusErrs = 0
		if unitRunning(st) {
			continue
		}
		if err := f.poll(); err != nil { // what the unit wrote as it ended
			return passOut{}, failf("Yard could not read the move's log: %v", err)
		}
		break
	}
	s.noteProgressNow(j, phase, item, f)
	return s.outcome(j, phase, f)
}

// outcome decides what a pass that ended means. A pass is finished only when rsync's closing line is in the log; a unit that
// is gone without it was stopped or killed, which is a pause, never a pass.
func (s *Service) outcome(j *job, phase string, f *follower) (passOut, error) {
	switch j.wanted() {
	case "cancel":
		return passOut{}, errCancelled
	case "pause":
		return passOut{}, &pausedError{"Paused."}
	}
	out := passOut{progress: f.progress, diffs: f.diffs, diffCnt: f.diffCount}
	switch {
	case f.finished && (f.code == 0 || f.code == 24):
		if f.code == 24 {
			out.warnings = []string{"Some files vanished while they were copied (an app or a person deleted them). Their later copies are in the next pass."}
		}
		return out, nil
	case f.code != 0 && f.code != 24:
		msg := strings.Join(f.errs, " ")
		if msg == "" {
			msg = fmt.Sprintf("rsync stopped with code %d", f.code)
		}
		return passOut{}, failf("The %s stopped with an error: %s", phaseName(phase), firstLines(msg, 4))
	}
	return passOut{}, &pausedError{"The " + phaseName(phase) + " stopped before it finished (the box restarted, or the unit was stopped). Resume continues it."}
}

func phaseName(phase string) string {
	switch phase {
	case PhaseVerify:
		return "check"
	case PhaseLastPass:
		return "last pass"
	}
	return "copy"
}

// noteProgress stores progress at most every ProgressEvery.
func (s *Service) noteProgress(j *job, phase string, item int, f *follower) {
	if s.opts.Now().Sub(j.lastSave) < s.opts.ProgressEvery {
		return
	}
	s.noteProgressNow(j, phase, item, f)
}

func (s *Service) noteProgressNow(j *job, phase string, item int, f *follower) {
	if f.haveProgress {
		p := f.progress
		j.progress.Bytes, j.progress.Rate, j.progress.Files, j.progress.ETASeconds = p.Bytes, p.Rate, p.Files, p.ETASeconds
		j.progress.Percent = overallPercent(j.m, phase, item, j.progress.Done, p)
	}
	j.progress.UpdatedAt = s.opts.Now()
	if err := j.persist(); err != nil {
		s.app.Logger().Warn("moves: save progress", "move", j.id, "error", err)
	}
}

// overallPercent covers every source: by bytes in the first copy (where the plan knows the total), by rsync's own figure otherwise.
func overallPercent(m Move, phase string, item int, done int64, p RsyncProgress) int {
	if phase == PhaseCopy && m.Plan != nil && m.Plan.Bytes > 0 {
		return int(min(100, (done+p.Bytes)*100/m.Plan.Bytes))
	}
	n := max(len(m.Pairs), 1)
	return min(100, (item*100+p.Percent)/n)
}
