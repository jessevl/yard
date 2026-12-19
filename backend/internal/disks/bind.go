// @file bind.go
// @description The box-wide Apps disk ("State on another disk"): a bind mount of <mount>/yard-apps onto /srv/yard/apps, made only while no app is installed. Reading the bind from Yard's fstab block, creating it (folder, fstab line, mount) and removing it (unmount, fstab line), and mounting it again when its disk returns.
// Used by: use.go (SetUse), setup.go (a data disk set up for apps at first run), guard.go (Missing), service.go (SyncFstab, view), api.go (Eject).
//
// The fstab block is the only record of the bind, so Yard needs no schema for it: the line is there or it is not. Once apps
// exist, /srv/yard/apps is never rebound (it would hide their folders); each app's state moves on its own (internal/moves).
package disks

import (
	"context"
	"fmt"
	"strings"
	"time"

	"yard/internal/audit"
	"yard/internal/hostexec"
	"yard/internal/jobs"
)

// bindCacheFor is how long the fstab block read for the bind is reused; Missing and the views ask often.
const bindCacheFor = 5 * time.Second

// Answers to a use change that concern the bind.
const (
	// BindMade: /srv/yard/apps now comes from this disk.
	BindMade = "bound"
	// BindRemoved: /srv/yard/apps is on the system disk again.
	BindRemoved = "unbound"
	// BindPending: apps are installed, so nothing was rebound; new apps go to this disk once their state is moved.
	BindPending = "pending"
)

// pendingNote is what the person reads when apps exist and the Apps disk was chosen anyway.
const pendingNote = "Apps are already installed, so Yard leaves /srv/yard/apps where it is. New apps go to this disk only once they are moved: open an app and choose Move app data."

// currentBind is the Apps bind in Yard's fstab block, or nil. It reads the file at most every few seconds.
func (s *Service) currentBind() *Bind {
	if s.opts.FS == nil {
		return nil
	}
	s.bindMu.Lock()
	defer s.bindMu.Unlock()
	if !s.bindRead.IsZero() && s.opts.Now().Sub(s.bindRead) < bindCacheFor {
		return s.bind
	}
	return s.readBindLocked()
}

// freshBind reads the block now.
func (s *Service) freshBind() *Bind {
	if s.opts.FS == nil {
		return nil
	}
	s.bindMu.Lock()
	defer s.bindMu.Unlock()
	return s.readBindLocked()
}

func (s *Service) readBindLocked() *Bind {
	raw, err := s.opts.FS.ReadFile(FstabPath)
	if err != nil {
		s.bind = nil
	} else {
		s.bind = BlockBind(raw)
	}
	s.bindRead = s.opts.Now()
	return s.bind
}

func (s *Service) forgetBind() {
	s.bindMu.Lock()
	s.bindRead = time.Time{}
	s.bindMu.Unlock()
}

// BindedMount is the mount point of the disk /srv/yard/apps comes from, or "".
func (s *Service) BindedMount() string {
	if b := s.currentBind(); b != nil {
		return b.Mount
	}
	return ""
}

// bindMounted says /srv/yard/apps is a mount point (on the host and in Yard's container).
func (s *Service) bindMounted() bool {
	return s.opts.IsMountPoint == nil || s.opts.IsMountPoint(AppsDir)
}

// appsInstalled asks whether any app is installed. Without a way to ask, it says yes: a bind is never made blind.
func (s *Service) appsInstalled(ctx context.Context) (bool, error) {
	if s.opts.AppsInstalled == nil {
		return true, nil
	}
	return s.opts.AppsInstalled(ctx)
}

// writeFstab rewrites Yard's block: the managed disks and the given Apps bind.
func (s *Service) writeFstab(actor string, bind *Bind) error {
	entries, err := s.fstabEntries()
	if err != nil {
		return err
	}
	if _, err := s.opts.FS.SetBlock(actor, FstabPath, FstabBlockWith(entries, bind)); err != nil {
		return fmt.Errorf("write %s: %w", FstabPath, err)
	}
	s.forgetBind()
	return nil
}

// mountBind mounts /srv/yard/apps from its fstab line, unless it is mounted already.
func (s *Service) mountBind(ctx context.Context, actor string) error {
	if s.opts.IsMountPoint != nil && s.opts.IsMountPoint(AppsDir) {
		return nil
	}
	if _, err := s.opts.Exec.Run(ctx, hostexec.Cmd{Name: "mount", Args: []string{AppsDir}, Actor: actor}); err != nil {
		return fmt.Errorf("mount %s: %w", AppsDir, err)
	}
	return nil
}

// unmountBind unmounts /srv/yard/apps and stops its systemd unit so it is not mounted again behind our back.
func (s *Service) unmountBind(ctx context.Context, actor string) error {
	if s.opts.IsMountPoint != nil && !s.opts.IsMountPoint(AppsDir) {
		return nil
	}
	if _, err := s.opts.Exec.Run(ctx, hostexec.Cmd{Name: "umount", Args: []string{AppsDir}, Actor: actor}); err != nil {
		return fmt.Errorf("unmount %s: %w", AppsDir, err)
	}
	s.parkMountUnit(ctx, actor, AppsDir)
	return nil
}

// noPropagation is what the person reads when Yard's own mount of /srv/yard would not show a bind made on the host.
const noPropagation = "Yard's container cannot see a disk bound under /srv/yard yet. Update Yard first, then choose the Apps disk again."

// PropagatesTo reports whether the mount that holds path, in a mountinfo file as Yard's own process reads it, receives mounts made
// on the host afterwards: its optional fields carry master:N (a slave, rslave) or shared:N. A private mount shows neither.
func PropagatesTo(mountinfo []byte, path string) bool {
	best, bestLen, found := false, -1, false
	for _, line := range strings.Split(string(mountinfo), "\n") {
		f := strings.Fields(line)
		// id parent major:minor root mountpoint options [optional fields...] - fstype source superoptions
		if len(f) < 7 {
			continue
		}
		mp := f[4]
		if path != mp && !strings.HasPrefix(path, strings.TrimSuffix(mp, "/")+"/") {
			continue
		}
		if len(mp) < bestLen {
			continue
		}
		prop := false
		for _, o := range f[6:] {
			if o == "-" {
				break
			}
			if strings.HasPrefix(o, "master:") || strings.HasPrefix(o, "shared:") {
				prop = true
			}
		}
		best, bestLen, found = prop, len(mp), true
	}
	return found && best
}

// seesBinds is false when Yard can tell that its mount of /srv/yard is private. Without a way to read the table it says yes.
func (s *Service) seesBinds() bool {
	if s.opts.MountInfo == nil {
		return true
	}
	raw, err := s.opts.MountInfo()
	if err != nil {
		return true // cannot tell: the guard still refuses a deploy while the bind is not visible
	}
	return PropagatesTo(raw, "/srv/yard")
}

// enableAppsBind makes /srv/yard/apps come from <mount>/yard-apps: the folder, the fstab line, the mount. A failed mount takes
// the line out again. Another Apps disk's bind (no app installed, so nothing lives there) is replaced.
func (s *Service) enableAppsBind(ctx context.Context, actor string, v View) error {
	if !v.Attached || !v.Mounted || v.Mount == "" || v.Mount == "/" || v.Ejected {
		return conflict("%s is not ready. Connect it first, then give it the apps.", v.Name)
	}
	if !s.seesBinds() {
		return conflict("%s", noPropagation)
	}
	want := BindOf(v.Mount)
	old := s.freshBind()
	if old != nil && *old == want {
		return s.mountBind(ctx, actor)
	}
	if _, err := s.opts.FS.MkdirAll(actor, want.Source, 0o755, nil); err != nil {
		return fmt.Errorf("create %s: %w", want.Source, err)
	}
	if old != nil {
		if err := s.unmountBind(ctx, actor); err != nil {
			return conflict("Something is still using /srv/yard/apps. Close it and try again.")
		}
	}
	if err := s.writeFstab(actor, &want); err != nil {
		return err
	}
	if err := s.mountBind(ctx, actor); err != nil {
		if rerr := s.writeFstab(actor, old); rerr != nil {
			s.app.Logger().Error("take the Apps bind out of fstab again", "error", rerr)
		}
		return err
	}
	return nil
}

// disableAppsBind unmounts /srv/yard/apps and takes its line out of the block.
func (s *Service) disableAppsBind(ctx context.Context, actor string) error {
	if err := s.unmountBind(ctx, actor); err != nil {
		return conflict("Something is still using /srv/yard/apps. Close it and try again.")
	}
	return s.writeFstab(actor, nil)
}

// auditBind records a change of the Apps bind (who, what, when, from where). The fstab write and the mount are audited as well,
// by hostfs and hostexec; this one says why.
func (s *Service) auditBind(actor, ip, action, target string, detail map[string]any) {
	if err := audit.Log(s.app, audit.Entry{Actor: actor, Action: action, Target: target, IP: ip, Detail: detail}); err != nil {
		s.app.Logger().Error("audit write failed", "action", action, "error", err)
	}
}

// bindAtSetup gives a disk just set up for apps the box-wide Apps bind when no app is installed yet (the first-run wizard). Anything
// that goes wrong is said in the job's log and leaves the disk set up with its use: the person can still move state by hand.
func (s *Service) bindAtSetup(ctx context.Context, j *jobs.Job, actor, key string) {
	installed, err := s.appsInstalled(ctx)
	if err != nil || installed {
		j.Logf("%s", pendingNote)
		return
	}
	v, ok := s.ViewOf(key)
	if !ok {
		return
	}
	j.Progress(95, "Putting the apps on "+v.Name)
	if err := s.enableAppsBind(ctx, actor, v); err != nil {
		j.Logf("Could not put /srv/yard/apps on %s: %v", v.Name, err)
		return
	}
	s.auditBind(actor, "", "disk.apps-bind", key, map[string]any{"disk": v.Name, "source": BindOf(v.Mount).Source, "target": AppsDir, "via": "setup"})
	j.Logf("/srv/yard/apps now comes from %s.", BindOf(v.Mount).Source)
}

// remountBind mounts the bind again after the disk at mount was mounted: the bind is its child and was gone with it.
func (s *Service) remountBind(ctx context.Context, actor, mount string) {
	b := s.currentBind()
	if b == nil || b.Mount != mount {
		return
	}
	if err := s.mountBind(ctx, actor); err != nil {
		s.app.Logger().Warn("mount the Apps bind after its disk returned", "disk", mount, "error", err)
	}
}
