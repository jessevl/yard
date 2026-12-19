// @file switchfolder.go
// @description The switch of a folder move that repoints apps: save every app's compose file, point the folder record at the copy, rewrite each app's mounts, recreate each and wait for it to be healthy; any failure puts every compose file and the folder record back.
// Used by: kinds.go (switchOver).
//
// The old files are never touched here. The saved compose files live beside the move's log, one per app, so a switch that Yard
// resumes after a restart starts from the original text again and does the same thing twice without harm.
package moves

import (
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"yard/internal/compose"
	"yard/internal/folders"
)

// folderComposeBackup is where an app's compose file is saved before a folder move changes it.
func (s *Service) folderComposeBackup(id, slug string) string {
	return filepath.Join(s.logDir(id), "compose.before."+slug)
}

// relOnDisk is a host path below a disk's mount, the form folder records keep.
func relOnDisk(mount, abs string) string {
	return strings.TrimPrefix(strings.TrimPrefix(abs, strings.TrimSuffix(mount, "/")), "/")
}

// switchFolderApps repoints the folder record and every app that uses the folder, or puts everything back.
func (s *Service) switchFolderApps(j *job, bytes int64) error {
	m := j.m
	if s.opts.Apps == nil || s.opts.Folders == nil {
		return failf("Apps are not available.")
	}
	dst, _ := s.diskBySerial(m.DestDisk)
	rel := relOnDisk(dst.Mount, m.Destination)

	// Nothing may have started to use the folder since the plan: an app that did would be left on the old place.
	if err := s.noNewUsers(j); err != nil {
		return err
	}

	origs := map[string]string{}
	texts := map[string]string{}
	for _, rp := range m.Plan.Repoints {
		orig, err := s.savedCompose(m.ID, rp.App)
		if err != nil {
			return s.rollbackFolderApps(j, origs, fmt.Sprintf("Yard could not save the compose file of %s: %v", rp.Name, err))
		}
		origs[rp.App] = orig
		text, err := s.repointedCompose(j, rp, orig)
		if err != nil {
			return s.rollbackFolderApps(j, origs, err.Error())
		}
		texts[rp.App] = text
	}
	if cur, err := s.opts.Folders.Get(m.Folder); err != nil || cur.DiskID != dst.ID || cur.Path != rel {
		if _, err := s.opts.Folders.Repoint(m.Folder, dst.ID, rel); err != nil {
			return s.rollbackFolderApps(j, origs, fmt.Sprintf("the folder could not be pointed at %s: %s", m.Destination, folders.Plain(err)))
		}
	}
	for _, rp := range m.Plan.Repoints {
		if err := s.opts.Apps.WriteCompose(m.Actor, rp.App, texts[rp.App]); err != nil {
			return s.rollbackFolderApps(j, origs, fmt.Sprintf("Yard could not write the compose file of %s: %v", rp.Name, err))
		}
		if err := s.opts.Apps.Recreate(j.ctx, rp.App, m.Actor); err != nil {
			return s.rollbackFolderApps(j, origs, fmt.Sprintf("%s did not start from the new place: %v", rp.Name, err))
		}
		if why := s.waitHealthy(j.ctx, rp.App); why != "" {
			return s.rollbackFolderApps(j, origs, fmt.Sprintf("%s was not healthy after the switch (%s)", rp.Name, why))
		}
	}
	j.report.AppStopped, j.report.SwitchedAt = false, s.opts.Now()
	if err := j.persist(); err != nil {
		return err
	}
	for _, rp := range m.Plan.Repoints {
		s.auditMove(m.Actor, "", "move.switch", m.ID, map[string]any{"kind": m.Kind, "folder": m.Folder, "app": rp.App, "to": m.Destination, "bytes": bytes})
	}
	s.auditMove(m.Actor, "", "move.switch", m.ID, map[string]any{"kind": m.Kind, "folder": m.Folder, "to": m.Destination, "bytes": bytes, "apps": len(m.Plan.Repoints)})
	if s.opts.OnSwitched != nil {
		s.opts.OnSwitched(j.ctx, m.Folder)
	}
	return nil
}

// noNewUsers refuses the switch when an app that is not in the plan now uses the folder, or something around it. Docker is
// asked again: the plan may be hours old. The apps in the plan are not looked at: a switch that was cut short may have
// rewritten some of them already, and what they mount is read from the saved compose files.
func (s *Service) noNewUsers(j *job) error {
	m := j.m
	if s.opts.AppMounts == nil {
		return nil
	}
	mounts, err := s.opts.AppMounts.AppMounts(j.ctx)
	if err != nil {
		return failf("Yard could not ask Docker which apps use the folder, so it did not switch: %v", err)
	}
	planned := map[string]bool{}
	for _, rp := range m.Plan.Repoints {
		planned[rp.App] = true
	}
	for _, a := range mounts {
		if planned[a.Slug] || !slices.ContainsFunc(a.Paths, func(p string) bool { return usesAny(p, []string{m.Sources[0]}) }) {
			continue
		}
		return failf("The files are copied and checked, but %s uses the folder now and was not in the plan, so nothing was switched. Plan the move again. The old place is untouched.", a.Name)
	}
	return nil
}

// savedCompose returns the original compose text of an app: the saved copy when a switch was started before, else the file
// as it is now, saved first.
func (s *Service) savedCompose(id, slug string) (string, error) {
	file := s.folderComposeBackup(id, slug)
	if b, err := os.ReadFile(file); err == nil {
		return string(b), nil
	}
	text, err := s.opts.Apps.Compose(slug)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		return "", err
	}
	return text, nil
}

// repointedCompose is the app's original compose text with the planned mounts pointing at the copy.
func (s *Service) repointedCompose(j *job, rp Repoint, orig string) (string, error) {
	binds, err := s.opts.Apps.Binds(j.ctx, rp.App)
	if err != nil {
		return "", fmt.Errorf("Yard could not read the folders of %s: %v", rp.Name, err)
	}
	var mounts []compose.Mount
	for _, rm := range rp.Mounts {
		found := false
		for _, b := range binds {
			// The current file may already have been rewritten by a switch that was cut short: either end of the move counts.
			if b.Service == rm.Service && path.Clean(b.Target) == path.Clean(rm.Target) && (path.Clean(b.Source) == path.Clean(rm.From) || path.Clean(b.Source) == path.Clean(rm.To)) {
				mounts = append(mounts, compose.Mount{Service: rm.Service, Target: rm.Target, Source: rm.To, ReadOnly: b.ReadOnly})
				found = true
				break
			}
		}
		if !found {
			return "", fmt.Errorf("the compose file of %s no longer mounts %s", rp.Name, rm.From)
		}
	}
	text, err := compose.AddMounts(orig, mounts)
	if err != nil {
		return "", fmt.Errorf("the compose file of %s cannot be changed: %v", rp.Name, err)
	}
	return text, nil
}

// rollbackFolderApps puts every app's compose file and the folder record back, starts the apps on the old place and ends the move
// as failed. origs holds the saved text of each app read so far; an app without one was not touched and is only started.
func (s *Service) rollbackFolderApps(j *job, origs map[string]string, reason string) error {
	m := j.m
	ctx, cancel := context.WithTimeout(context.WithoutCancel(j.ctx), 10*time.Minute)
	defer cancel()
	var notes []string
	if src, ok := s.diskBySerial(m.SourceDisk); ok && s.opts.Folders != nil {
		if cur, err := s.opts.Folders.Get(m.Folder); err == nil && cur.Abs != "" && path.Clean(cur.Abs) != path.Clean(m.Sources[0]) {
			if _, err := s.opts.Folders.Repoint(m.Folder, src.ID, relOnDisk(src.Mount, m.Sources[0])); err != nil {
				notes = append(notes, fmt.Sprintf("Yard could not point the folder back at %s (%s).", m.Sources[0], folders.Plain(err)))
			}
		}
	}
	for _, rp := range m.Plan.Repoints {
		orig, saved := origs[rp.App]
		if !saved {
			if err := s.opts.Apps.Start(ctx, rp.App); err != nil {
				notes = append(notes, fmt.Sprintf("Yard could not start %s again (%v).", rp.Name, err))
			}
			continue
		}
		switch {
		case s.opts.Apps.WriteCompose(m.Actor, rp.App, orig) != nil:
			notes = append(notes, fmt.Sprintf("Yard could not put the compose file of %s back; its saved copy is %s.", rp.Name, s.folderComposeBackup(m.ID, rp.App)))
		case s.opts.Apps.Recreate(ctx, rp.App, m.Actor) != nil:
			notes = append(notes, fmt.Sprintf("Yard put the compose file of %s back but could not start it again.", rp.Name))
		default:
			if why := s.waitHealthy(ctx, rp.App); why != "" {
				notes = append(notes, fmt.Sprintf("%s is back on its old files but is still not healthy (%s), so the problem was not the move.", rp.Name, why))
			}
		}
	}
	j.report.RolledBack, j.report.AppStopped = true, false
	_ = j.persist()
	note := ""
	if len(notes) > 0 {
		note = " " + strings.Join(notes, " ")
	}
	return failf("The apps were put back on the old place because %s. Nothing was lost: the old files were never touched and the copy at %s is kept.%s", reason, m.Destination, note)
}
