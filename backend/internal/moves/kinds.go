// @file kinds.go
// @description What the phases after the copy do for each kind of move: verify, the folder's repoint, an app's stop, compose rewrite, recreate and health check with its roll back, and how a move ends (done, paused, failed, cancelled).
// Used by: run.go.
//
// The source is never changed by anything here. A folder move ends by pointing the folder record at the copy; an app move
// ends by pointing the app's compose bind at the copy and recreating it, and puts the old compose back if the app is not
// healthy afterwards. Removing the old copy is a separate, confirmed step (source.go).
package moves

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"yard/internal/compose"
	"yard/internal/folders"
	"yard/internal/hostexec"
)

// verify runs the checking pass for every pair; anything it lists fails the verify, file by file.
func (s *Service) verify(j *job) error {
	if err := s.disksReady(j.m); err != nil {
		return err
	}
	pairs := j.m.Pairs
	for i := j.progress.Item; i < len(pairs); i++ {
		if err := j.check(); err != nil {
			return err
		}
		if s.skipMissing(j.m, PhaseVerify, pairs[i]) {
			j.progress.Item = i + 1
			continue // nothing was copied, so there is nothing to compare
		}
		out, err := s.runPass(j, PhaseVerify, i, verifyArgs(pairs[i], j.m.Options.VerifyChecksum))
		if err != nil {
			return err
		}
		for _, d := range out.diffs {
			d.Path = shortPath(pairs[i].Src, d.Path)
			if len(j.report.Differences) < maxDiffs {
				j.report.Differences = append(j.report.Differences, d)
			}
		}
		j.report.DifferenceCnt += out.diffCnt
		j.report.Warnings = appendUnique(j.report.Warnings, out.warnings...)
		j.progress.Item, j.progress.Inflight = i+1, false
		if err := j.persist(); err != nil {
			return err
		}
	}
	j.report.VerifyMode = "size-and-time"
	if j.m.Options.VerifyChecksum {
		j.report.VerifyMode = "checksum"
	}
	if j.report.DifferenceCnt > 0 {
		return failf("The check found %d files that are not the same in the copy. They are listed in the report; Resume copies them again.", j.report.DifferenceCnt)
	}
	j.report.Verified = true
	return j.persist()
}

// shortPath keeps a path under its source's name so the report says which source a file was in.
func shortPath(src, p string) string { return filepath.Base(src) + "/" + p }

// stopApp stops the app for the last pass. The flag is saved first: if Yard dies here, the app must be started again.
func (s *Service) stopApp(j *job) error {
	if s.opts.Apps == nil {
		return failf("Apps are not available.")
	}
	j.report.AppStopped = true
	if err := j.persist(); err != nil {
		return err
	}
	for _, slug := range j.m.appSlugs() {
		if err := j.check(); err != nil {
			return err
		}
		if err := s.opts.Apps.Stop(j.ctx, slug); err != nil {
			return failf("Yard could not stop the app %s: %v", slug, err)
		}
	}
	return nil
}

// switchOver points the folder or the app at the copy.
func (s *Service) switchOver(j *job) error {
	m := j.m
	if err := s.disksReady(m); err != nil {
		return err
	}
	dst, _ := s.diskBySerial(m.DestDisk)
	var bytes int64
	if m.Plan != nil {
		bytes = m.Plan.Bytes
	}
	switch m.Kind {
	case KindFolder:
		if m.stopsApps() {
			return s.switchFolderApps(j, bytes)
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(m.Destination, strings.TrimSuffix(dst.Mount, "/")), "/")
		if cur, err := s.opts.Folders.Get(m.Folder); err == nil && cur.DiskID == dst.ID && cur.Path == rel {
			return nil // a resume after the switch was made
		}
		if _, err := s.opts.Folders.Repoint(m.Folder, dst.ID, rel); err != nil {
			return failf("The files are copied and checked at %s, but the folder could not be pointed there: %s The old place is untouched.", m.Destination, folders.Plain(err))
		}
		j.report.SwitchedAt = s.opts.Now()
		if err := j.persist(); err != nil {
			return err
		}
		s.auditMove(m.Actor, "", "move.switch", m.ID, map[string]any{"kind": m.Kind, "folder": m.Folder, "to": m.Destination, "bytes": bytes})
		if s.opts.OnSwitched != nil {
			s.opts.OnSwitched(j.ctx, m.Folder)
		}
		return nil
	case KindAppFiles, KindAppState:
		return s.switchApp(j, bytes)
	}
	return nil
}

func (s *Service) composeBackup(id string) string {
	return filepath.Join(s.logDir(id), "compose.before")
}

// switchApp rewrites the app's bind sources, recreates it and waits for health; if health fails the old compose goes back.
func (s *Service) switchApp(j *job, bytes int64) error {
	m := j.m
	old, err := s.opts.Apps.Compose(m.App)
	if err != nil {
		return failf("Yard could not read the app's compose file: %v", err)
	}
	if _, serr := os.Stat(s.composeBackup(m.ID)); serr == nil {
		// A resume after a half-made switch: the saved copy is the original, the file may already be rewritten.
		if b, rerr := os.ReadFile(s.composeBackup(m.ID)); rerr == nil {
			old = string(b)
		}
	} else if err := os.WriteFile(s.composeBackup(m.ID), []byte(old), 0o600); err != nil {
		return failf("Yard could not save the app's compose file before changing it: %v", err)
	}
	binds, err := s.opts.Apps.Binds(j.ctx, m.App)
	if err != nil {
		return failf("Yard could not read the app's folders: %v", err)
	}
	// A folder inside ./data (an app that keeps everything in one folder) has no bind to re-point: it gets one of its
	// own and the yard.files label, like a fresh install's. They are found in the saved original, so a resume is the same.
	splits := s.opts.Apps.Splits(m.App, old)
	var mounts, splitMounts []compose.Mount
	var unsplit []Bind
	resumed := false
	for _, p := range m.Pairs {
		if fb, ok := s.unsplitBind(binds, p); ok {
			unsplit = append(unsplit, fb)
			continue
		}
		if alreadyUnsplit(binds, p) {
			resumed = true // the compose file was written before a restart: nothing left to take out
			continue
		}
		if sp, ok := splitOf(splits, p.Src); ok {
			splitMounts = append(splitMounts, compose.Mount{Service: sp.Service, Target: sp.Target, Source: p.Dst})
			continue
		}
		for _, b := range binds {
			if filepath.Clean(b.Source) == filepath.Clean(p.Src) || filepath.Clean(b.Source) == filepath.Clean(p.Dst) {
				mounts = append(mounts, compose.Mount{Service: b.Service, Target: b.Target, Source: p.Dst})
			}
		}
	}
	if len(mounts) == 0 && len(splitMounts) == 0 && len(unsplit) == 0 && !resumed {
		return s.rollbackSwitch(j, old, "the app's compose file no longer mounts the folders that were copied")
	}
	text, err := compose.AddMounts(old, mounts)
	for _, fb := range unsplit {
		if err == nil {
			text, err = compose.RemoveMount(text, fb.Service, fb.Target)
		}
	}
	if err == nil && len(splitMounts) > 0 {
		text, err = compose.SplitFiles(text, splitMounts)
	}
	if err != nil {
		return s.rollbackSwitch(j, old, err.Error())
	}
	if err := s.opts.Apps.WriteCompose(m.Actor, m.App, text); err != nil {
		return s.rollbackSwitch(j, old, fmt.Sprintf("Yard could not write the compose file: %v", err))
	}
	if err := s.opts.Apps.Recreate(j.ctx, m.App, m.Actor); err != nil {
		return s.rollbackSwitch(j, old, fmt.Sprintf("the app did not start from the new place: %v", err))
	}
	if why := s.waitHealthy(j.ctx, m.App); why != "" {
		return s.rollbackSwitch(j, old, "the app was not healthy after the switch ("+why+")")
	}
	j.report.AppStopped, j.report.SwitchedAt = false, s.opts.Now()
	if len(splitMounts) > 0 {
		s.recordSplitFolders(j, splitMounts)
	}
	if err := j.persist(); err != nil {
		return err
	}
	s.markReused(m)
	s.auditMove(m.Actor, "", "move.switch", m.ID, map[string]any{"kind": m.Kind, "app": m.App, "to": m.Destination, "bytes": bytes, "split": len(splitMounts) > 0})
	return nil
}

func splitOf(splits []compose.FilesSplit, src string) (compose.FilesSplit, bool) {
	for _, sp := range splits {
		if filepath.Clean(sp.Source) == filepath.Clean(src) {
			return sp, true
		}
	}
	return compose.FilesSplit{}, false
}

// recordSplitFolders makes the folder record of each split files folder, "<App> files", as a fresh install does, so usage,
// shares and backups see it. The app already runs on the new place, so a failure here is a warning in the report, not a failed
// move.
func (s *Service) recordSplitFolders(j *job, mounts []compose.Mount) {
	m := j.m
	dst, ok := s.diskBySerial(m.DestDisk)
	if !ok || s.opts.Folders == nil {
		return
	}
	name, err := s.opts.Apps.Name(j.ctx, m.App)
	if err != nil {
		name = m.App
	}
	for _, mt := range mounts {
		label := name + " files"
		if len(mounts) > 1 {
			label += " (" + filepath.Base(mt.Target) + ")"
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(mt.Source, strings.TrimSuffix(dst.Mount, "/")), "/")
		if _, _, err := s.opts.Folders.Ensure(m.Actor, foldersInput(label, dst.ID, rel)); err != nil {
			j.report.Warnings = appendUnique(j.report.Warnings, fmt.Sprintf("The files are on %s and %s runs from them, but Yard could not list the folder %q: %v", dst.Name, name, label, err))
		}
	}
}

// waitHealthy polls until the app is healthy and returns "", or returns why it is not once HealthWait has passed.
func (s *Service) waitHealthy(ctx context.Context, slug string) string {
	deadline := s.opts.Now().Add(s.opts.HealthWait)
	why := "it did not report"
	for {
		ok, w, err := s.opts.Apps.Healthy(ctx, slug)
		switch {
		case err != nil:
			why = err.Error()
		case ok:
			return ""
		default:
			why = w
		}
		if !s.opts.Now().Before(deadline) || ctx.Err() != nil {
			return why
		}
		if err := s.opts.Sleep(ctx, 2*time.Second); err != nil {
			return why
		}
	}
}

// rollbackSwitch puts the old compose back, recreates the app and ends the move as failed. The source was never touched, so the
// app runs from its old files; the copy stays where it is for another try.
func (s *Service) rollbackSwitch(j *job, old, reason string) error {
	m := j.m
	// The switch itself was cancelled by the engine going away must not stop the rollback.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(j.ctx), 10*time.Minute)
	defer cancel()
	note := ""
	if err := s.opts.Apps.WriteCompose(m.Actor, m.App, old); err != nil {
		note = fmt.Sprintf(" Yard could not put the old compose file back (%v); its saved copy is %s.", err, s.composeBackup(m.ID))
	} else if err := s.opts.Apps.Recreate(ctx, m.App, m.Actor); err != nil {
		note = fmt.Sprintf(" Yard put the old compose file back but could not start the app again (%v).", err)
	} else if why := s.waitHealthy(ctx, m.App); why != "" {
		note = " The app is back on its old files but is still not healthy (" + why + "), so the problem was not the move."
	}
	j.report.RolledBack, j.report.AppStopped = true, false
	_ = j.persist()
	return failf("The app was put back on its old files because %s. Nothing was lost: the old files were never touched and the copy at %s is kept.%s", reason, m.Destination, note)
}

// finish writes the report's totals and ends the move as done.
func (s *Service) finish(j *job) error {
	now := s.opts.Now()
	j.report.Seconds = int64(now.Sub(j.began).Seconds())
	if j.report.Seconds > 0 {
		j.report.AverageRate = j.report.CopiedBytes / j.report.Seconds
	}
	if j.report.Differences == nil {
		j.report.Differences = []Diff{}
	}
	j.report.NoOldCopy = s.leftNothingBehind(j.m)
	j.rec.Set("finished", now)
	j.progress.Percent, j.progress.Inflight, j.progress.UpdatedAt = 100, false, now
	j.rec.Set("error", "")
	err := j.setState(StateDone, "done")
	if err == nil && s.opts.OnFinished != nil {
		s.opts.OnFinished()
	}
	return err
}

// restartApp starts an app a move stopped, when the move ends without switching it.
func (s *Service) restartApp(j *job) string {
	if !j.m.stopsApps() || !j.report.AppStopped || !j.report.SwitchedAt.IsZero() || s.opts.Apps == nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(j.ctx), 5*time.Minute)
	defer cancel()
	j.report.AppStopped = false
	note := ""
	for _, slug := range j.m.appSlugs() {
		if err := s.opts.Apps.Start(ctx, slug); err != nil {
			j.report.AppStopped = true
			note += fmt.Sprintf(" Yard could not start %s again (%v); start it from the Apps page.", slug, err)
		}
	}
	return note
}

// finishPaused ends a follower with the move paused. An app that the move stopped is started again first: a paused move must not
// leave an app down, and Resume goes back to stopping it.
func (s *Service) finishPaused(j *job, msg string) {
	note := s.restartApp(j)
	j.progress.Inflight = false
	if msg == "Paused." {
		msg = "" // a pause the person asked for needs no explanation
	}
	j.rec.Set("error", strings.TrimSpace(msg+note))
	if err := j.setState(StatePaused, j.m.Phase); err != nil {
		s.app.Logger().Error("moves: save paused", "move", j.id, "error", err)
	}
}

// fail ends a move as failed with a sentence; an app it stopped is started again.
func (s *Service) fail(j *job, err error) {
	note := s.restartApp(j)
	j.progress.Inflight = false
	j.rec.Set("error", err.Error()+note)
	j.rec.Set("finished", s.opts.Now())
	if serr := j.setState(StateFailed, j.m.Phase); serr != nil {
		s.app.Logger().Error("moves: save failure", "move", j.id, "error", serr)
	}
}

// finishCancelled ends a move as cancelled. The source is untouched; the report says what was copied and where the partial copy is.
func (s *Service) finishCancelled(j *job) {
	note := s.restartApp(j)
	copied := j.progress.Done + j.progress.Bytes
	j.progress.Inflight = false
	if j.report.CopiedBytes < copied {
		j.report.CopiedBytes = copied
	}
	j.report.Warnings = appendUnique(j.report.Warnings, fmt.Sprintf("Cancelled. About %s had been copied to %s and stays there; the original files were not touched.", human(uint64(max(copied, 0))), j.m.Destination))
	j.rec.Set("error", strings.TrimSpace(note))
	j.rec.Set("finished", s.opts.Now())
	if err := j.setState(StateCancelled, j.m.Phase); err != nil {
		s.app.Logger().Error("moves: save cancel", "move", j.id, "error", err)
	}
}

// repairArgs builds the pass that copies again what the failed check listed for one pair. The names go into
// repair.list, relative to the source, through hostfs. skip is true when the pair had nothing listed. When the check found
// more files than the report keeps, the list is not the whole truth, so the pass reads the whole pair by content instead.
func (s *Service) repairArgs(j *job, p Pair) (args []string, skip bool, err error) {
	if j.report.DifferenceCnt > len(j.report.Differences) {
		return hostexec.RepairArgs(j.id, p.Src, p.Dst, false), false, nil
	}
	prefix := filepath.Base(p.Src) + "/"
	var b strings.Builder
	for _, d := range j.report.Differences {
		name, ok := strings.CutPrefix(d.Path, prefix)
		if !ok || name == "" || strings.ContainsAny(name, "\n\r") || strings.HasPrefix(name, "/") {
			continue
		}
		b.WriteString(name + "\n")
	}
	if b.Len() == 0 {
		return nil, true, nil
	}
	// Replacing a file changes its folder's time; rsync sets the time of the folders on the way to a listed file but not of the
	// top folder, so it is named too, or the next check lists it.
	b.WriteString(".\n")
	if _, err := s.opts.FS.MkdirAll(j.m.Actor, filepath.Dir(hostexec.RepairList(j.id)), 0o755, nil); err != nil {
		return nil, false, failf("Yard could not make the move's folder: %v", err)
	}
	if err := s.opts.FS.WriteFile(j.m.Actor, hostexec.RepairList(j.id), []byte(b.String()), 0o644, nil); err != nil {
		return nil, false, failf("Yard could not write the list of files to copy again: %v", err)
	}
	return hostexec.RepairArgs(j.id, p.Src, p.Dst, true), false, nil
}
