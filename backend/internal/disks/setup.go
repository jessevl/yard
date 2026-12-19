// @file setup.go
// @description Setting up and letting go of a disk: format a disk and mount it under /mnt/<name>, mount a filesystem as it is, keep one where it already is mounted, mount a known disk again, safely eject a USB or backup disk, and ignore a disk. Also self-tests: starting one and the scheduler that starts the due ones.
// Used by: the endpoints in api.go.
//
// Erasing is the dangerous part. The steps run as a job; each destructive command (wipefs, parted, mkfs) carries the
// confirmation token the person obtained by typing "erase", and hostexec refuses it for any other disk. The disk must be
// unmounted and must not be the system disk. Every command, and every change to /etc/fstab, is audited by its gateway.
package disks

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/confirm"
	"yard/internal/hostexec"
	"yard/internal/jobs"
)

// Errors the API maps to status codes.
var (
	ErrNotFound = errors.New("no such disk")
	ErrInvalid  = errors.New("invalid request")
	ErrConflict = errors.New("not possible right now")
)

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
}

func conflict(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrConflict, fmt.Sprintf(format, a...))
}

// Setup modes.
const (
	ModeFormat = "format" // erase the disk, make one partition and a new filesystem
	ModeMount  = "mount"  // mount an existing filesystem as it is, and keep it mounted at boot
	ModeKeep   = "keep"   // record a filesystem that is already mounted, changing nothing
)

// SetupRequest is what a person chose for a new disk.
type SetupRequest struct {
	Mode string `json:"mode"`
	// Name labels the disk and sets its mount point /mnt/<name>.
	Name string `json:"name"`
	// FS is ext4 (default) or xfs, for ModeFormat.
	FS string `json:"fs"`
	// Role is data (default) or backup.
	Role string `json:"role"`
	// Use is what the disk is for: apps, files or both. Optional, only for role data; the default is both.
	Use []string `json:"use"`
	// Partition picks the filesystem to mount when the disk has several (ModeMount, ModeKeep).
	Partition string `json:"partition"`
	// Confirm is the token from the erase confirmation; required for ModeFormat.
	Confirm string `json:"confirm"`
}

// uuidPattern is what blkid prints for ext4, XFS, Btrfs, vfat and exFAT; anything else (spaces, line breaks) would corrupt an fstab line.
var uuidPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,63}$`)

var namePattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,11}$`)

// reservedNames cannot name a disk: they are places on a Linux box.
var reservedNames = map[string]bool{"system": true, "boot": true, "root": true, "home": true, "tmp": true, "var": true, "usr": true, "srv": true, "etc": true, "new": true}

// ValidName reports why name cannot label a disk, or "".
func ValidName(name string) string {
	switch {
	case !namePattern.MatchString(name):
		return "Use 1 to 12 lower-case letters, digits or dashes, starting with a letter."
	case reservedNames[name]:
		return fmt.Sprintf("%q is a name the system uses.", name)
	}
	return ""
}

// ErasePhrase is what a person types to erase a disk that holds data.
const ErasePhrase = "erase"

// EraseToken checks the typed confirmation for erasing the disk and hands out the token the destructive commands need.
// A disk with nothing on it needs no typed word, but still gets a token: the runner refuses mkfs without one.
func (s *Service) EraseToken(key, typed string) (string, time.Time, error) {
	d, ok := s.deviceOf(key)
	if !ok {
		return "", time.Time{}, ErrNotFound
	}
	if isSystemDisk(d) {
		return "", time.Time{}, conflict("This is the system disk; Yard never erases it.")
	}
	if len(mountpoints(d)) > 0 {
		return "", time.Time{}, conflict("The disk is in use. Eject it first.")
	}
	if _, refuse := PlanRelease(d, s.allDevices(), s.physicalVolumes()); refuse != "" {
		return "", time.Time{}, conflict("%s", refuse)
	}
	if hasData(d) && strings.TrimSpace(typed) != ErasePhrase {
		return "", time.Time{}, invalid("Type %q to erase a disk that holds data.", ErasePhrase)
	}
	tok, exp := s.opts.Confirm.IssueTarget(confirm.ActionEraseDisk, d.Path)
	return tok, exp, nil
}

// run executes a host command inside a job, copying its output to the job log.
func (s *Service) run(ctx context.Context, j *jobs.Job, c hostexec.Cmd) (hostexec.Result, error) {
	j.Logf("$ %s", c.Line())
	res, err := s.opts.Exec.Run(ctx, c)
	for _, out := range []string{string(res.Stdout), string(res.Stderr)} {
		if out = strings.TrimSpace(out); out != "" {
			if len(out) > 4000 {
				out = "…" + out[len(out)-4000:]
			}
			j.Logf("%s", out)
		}
	}
	return res, err
}

// Setup validates a request and starts the job that carries it out. It returns the job.
func (s *Service) Setup(actor, key string, req SetupRequest) (*jobs.Job, error) {
	d, ok := s.deviceOf(key)
	if !ok {
		return nil, ErrNotFound
	}
	if req.Role == "" {
		req.Role = RoleData
	}
	if req.Role != RoleData && req.Role != RoleBackup {
		return nil, invalid("The role must be data or backup.")
	}
	if len(req.Use) > 0 {
		if req.Role != RoleData {
			return nil, invalid("Only a data disk has a use; a backup disk receives backups.")
		}
		if msg := ValidUse(req.Use); msg != "" {
			return nil, invalid("%s", msg)
		}
	}
	if msg := ValidName(req.Name); msg != "" {
		return nil, invalid("%s", msg)
	}
	if isSystemDisk(d) {
		return nil, conflict("This is the system disk; Yard never changes it.")
	}
	if rec := s.record(key); rec != nil && rec.GetString("role") != RoleIgnored {
		return nil, conflict("This disk is already set up.")
	}
	if other, err := s.app.FindFirstRecordByData(Collection, "name", req.Name); err == nil && other.GetString("serial") != key {
		return nil, conflict("Another disk is already called %q.", req.Name)
	}
	mount := "/mnt/" + req.Name
	for _, m := range mountpoints(d) {
		if req.Mode != ModeKeep && m != mount {
			return nil, conflict("The disk is already in use at %s. Eject it first, or choose to keep it where it is.", m)
		}
	}

	var work func(ctx context.Context, j *jobs.Job) error
	switch req.Mode {
	case ModeFormat:
		if req.FS == "" {
			req.FS = "ext4"
		}
		if req.FS != "ext4" && req.FS != "xfs" {
			return nil, invalid("The filesystem must be ext4 or xfs.")
		}
		if !s.opts.Confirm.Valid(req.Confirm, confirm.ActionEraseDisk, d.Path) {
			return nil, invalid("Erasing needs a confirmation; ask for one first.")
		}
		if _, refuse := PlanRelease(d, s.allDevices(), s.physicalVolumes()); refuse != "" {
			return nil, conflict("%s", refuse)
		}
		work = func(ctx context.Context, j *jobs.Job) error { return s.format(ctx, j, actor, key, req) }
	case ModeMount, ModeKeep:
		part, err := pickPartition(d, req.Partition)
		if err != nil {
			return nil, err
		}
		work = func(ctx context.Context, j *jobs.Job) error { return s.adopt(ctx, j, actor, key, req, part) }
	default:
		return nil, invalid("The mode must be format, mount or keep.")
	}
	return s.startDiskJob(actor, "disk.setup", key, work)
}

// startDiskJob runs work as a job on the disk's resource lock, and keeps the disk marked busy while it runs.
func (s *Service) startDiskJob(actor, kind, key string, work func(ctx context.Context, j *jobs.Job) error) (*jobs.Job, error) {
	s.mu.Lock()
	if id := s.busy[key]; id != "" {
		s.mu.Unlock()
		return nil, conflict("Another job is already working on this disk.")
	}
	s.busy[key] = "pending"
	s.mu.Unlock()
	j, err := s.opts.Jobs.Start(actor, kind, "disk:"+key, func(ctx context.Context, j *jobs.Job) error {
		defer func() {
			s.mu.Lock()
			delete(s.busy, key)
			s.mu.Unlock()
			// Look at the result at once rather than at the next poll, whether the job worked or not.
			s.refresh(context.Background())
		}()
		return work(ctx, j)
	})
	if err != nil {
		s.mu.Lock()
		delete(s.busy, key)
		s.mu.Unlock()
		return nil, err
	}
	s.mu.Lock()
	s.busy[key] = j.ID
	s.mu.Unlock()
	s.publish()
	return j, nil
}

// pickPartition chooses the filesystem to use: the named one, the only one, or the disk itself.
func pickPartition(d Device, want string) (Partition, error) {
	parts := partitionsOf(d)
	if want != "" {
		for _, p := range parts {
			if p.Path == want {
				if !p.Usable {
					return Partition{}, invalid("Yard can mount ext4, XFS and Btrfs filesystems; %s is %s.", p.Path, p.FS)
				}
				return p, nil
			}
		}
		return Partition{}, invalid("%s is not on this disk.", want)
	}
	var usable []Partition
	for _, p := range parts {
		if p.Usable {
			usable = append(usable, p)
		}
	}
	switch len(usable) {
	case 0:
		return Partition{}, invalid("There is no ext4, XFS or Btrfs filesystem on this disk to mount.")
	case 1:
		return usable[0], nil
	}
	return Partition{}, invalid("The disk has several filesystems; choose which one to mount.")
}

func partitionPath(d Device) (string, bool) {
	if len(d.Children) > 0 {
		return d.Children[0].Path, true
	}
	return "", false
}

func (s *Service) format(ctx context.Context, j *jobs.Job, actor, key string, req SetupRequest) error {
	d, ok := s.deviceOf(key)
	if !ok {
		return ErrNotFound
	}
	if isSystemDisk(d) || inUse(d) {
		return conflict("The disk is in use; nothing was changed.")
	}
	cmd := func(name string, args ...string) hostexec.Cmd {
		return hostexec.Cmd{Name: name, Args: args, Actor: actor, Confirm: req.Confirm}
	}
	if err := s.ensureTools(ctx, j, actor, req.FS); err != nil {
		return err
	}
	if err := s.release(ctx, j, actor, key, d, req.Confirm); err != nil {
		return err
	}
	j.Progress(5, "Erasing the old signatures")
	for _, c := range d.Children {
		if _, err := s.run(ctx, j, cmd("wipefs", "--all", c.Path)); err != nil {
			return fmt.Errorf("erase %s: %w", c.Path, err)
		}
	}
	if _, err := s.run(ctx, j, cmd("wipefs", "--all", d.Path)); err != nil {
		return fmt.Errorf("erase %s: %w", d.Path, err)
	}
	j.Progress(20, "Creating the partition")
	if _, err := s.run(ctx, j, cmd("parted", "--script", d.Path, "mklabel", "gpt", "mkpart", req.Name, req.FS, "1MiB", "100%")); err != nil {
		return fmt.Errorf("partition %s: %w", d.Path, err)
	}
	part, err := s.waitPartition(ctx, key)
	if err != nil {
		return err
	}
	j.Progress(40, "Creating the "+req.FS+" filesystem")
	mkfs := cmd("mkfs.ext4", "-F", "-L", req.Name, part)
	if req.FS == "xfs" {
		mkfs = cmd("mkfs.xfs", "-f", "-L", req.Name, part)
	}
	if _, err := s.run(ctx, j, mkfs); err != nil {
		return fmt.Errorf("format %s: %w", part, err)
	}
	j.Progress(70, "Reading the new filesystem")
	res, err := s.run(ctx, j, hostexec.Cmd{Name: "blkid", Args: []string{"-s", "UUID", "-o", "value", part}, Actor: actor})
	if err != nil {
		return fmt.Errorf("read the UUID of %s: %w", part, err)
	}
	uuid := strings.TrimSpace(string(res.Stdout))
	if uuid == "" {
		return fmt.Errorf("read the UUID of %s: blkid printed nothing", part)
	}
	return s.register(ctx, j, actor, d, key, req, req.FS, uuid, "/mnt/"+req.Name, true)
}

// release lets go of what the kernel assembled on the disk: it reads the disk again, so a change since the person
// confirmed is noticed, deactivates each LVM group, then stops each md array. A failed step stops the job before the wipe, with
// the disk as it was. The erase token covers exactly the arrays and groups found here (confirm.Store.Release).
func (s *Service) release(ctx context.Context, j *jobs.Job, actor, key string, d Device, token string) error {
	plan, _ := PlanRelease(d, s.allDevices(), s.physicalVolumes())
	if plan.Empty() {
		return nil
	}
	j.Progress(3, "Releasing the storage set that was on the disk")
	if err := s.Refresh(ctx); err != nil {
		return fmt.Errorf("read the disk again before releasing it, so nothing was changed: %w", err)
	}
	fresh, ok := s.deviceOf(key)
	if !ok {
		return ErrNotFound
	}
	if isSystemDisk(fresh) || inUse(fresh) {
		return conflict("The disk is in use; nothing was changed.")
	}
	plan, refuse := PlanRelease(fresh, s.allDevices(), s.physicalVolumes())
	if refuse != "" {
		return conflict("%s Nothing was changed.", refuse)
	}
	if !s.opts.Confirm.Release(token, d.Path, plan.Names()) {
		return invalid("Erasing needs a confirmation; ask for one first.")
	}
	for _, vg := range plan.Groups {
		if _, err := s.run(ctx, j, hostexec.Cmd{Name: "vgchange", Args: []string{"-an", vg}, Actor: actor, Confirm: token}); err != nil {
			return fmt.Errorf("could not turn off the LVM group %s, so the disk was not erased: %w", vg, err)
		}
	}
	for _, md := range plan.Arrays {
		if _, err := s.run(ctx, j, hostexec.Cmd{Name: "mdadm", Args: []string{"--stop", md}, Actor: actor, Confirm: token}); err != nil {
			return fmt.Errorf("could not stop the RAID array %s, so the disk was not erased: %w", md, err)
		}
	}
	return nil
}

// ensureTools installs parted (and xfsprogs for XFS) before anything is erased. A minimal Debian or Ubuntu host has
// neither, and finding that out at the partition step would leave the disk wiped and unpartitioned. apt-get install is a
// no-op when they are there; when it fails the job stops here with the disk untouched.
func (s *Service) ensureTools(ctx context.Context, j *jobs.Job, actor, fs string) error {
	pkgs := []string{"parted"}
	if fs == "xfs" {
		pkgs = append(pkgs, "xfsprogs")
	}
	env := []string{"DEBIAN_FRONTEND=noninteractive"}
	install := hostexec.Cmd{Name: "apt-get", Args: append([]string{"install", "-y", "--no-install-recommends"}, pkgs...), Env: env, Actor: actor}
	j.Progress(2, "Checking the disk tools")
	if _, err := s.run(ctx, j, install); err == nil {
		return nil
	}
	j.Logf("The install failed; reading the package list and trying again.")
	if _, err := s.run(ctx, j, hostexec.Cmd{Name: "apt-get", Args: []string{"update"}, Env: env, Actor: actor}); err != nil {
		j.Logf("apt-get update failed: %v", err)
	}
	if _, err := s.run(ctx, j, install); err != nil {
		return fmt.Errorf("the tools to partition a disk (%s) are missing and could not be installed, so nothing was erased: %w", strings.Join(pkgs, ", "), err)
	}
	return nil
}

// waitPartition polls the inventory until the kernel shows the new partition, which takes a moment after parted.
func (s *Service) waitPartition(ctx context.Context, key string) (string, error) {
	for i := 0; i < 20; i++ {
		if err := s.Refresh(ctx); err != nil {
			return "", err
		}
		if d, ok := s.deviceOf(key); ok {
			if p, ok := partitionPath(d); ok {
				return p, nil
			}
		}
		if err := s.opts.Sleep(ctx, 500*time.Millisecond); err != nil {
			return "", err
		}
	}
	return "", errors.New("the new partition did not appear")
}

func (s *Service) adopt(ctx context.Context, j *jobs.Job, actor, key string, req SetupRequest, part Partition) error {
	d, ok := s.deviceOf(key)
	if !ok {
		return ErrNotFound
	}
	var uuid string
	var walk func(Device)
	walk = func(x Device) {
		if x.Path == part.Path {
			uuid = x.UUID
		}
		for _, c := range x.Children {
			walk(c)
		}
	}
	walk(d)
	if uuid == "" {
		return fmt.Errorf("%s has no UUID, so Yard could not find it again after a restart", part.Path)
	}
	if req.Mode == ModeKeep {
		if len(part.Mountpoints) == 0 {
			return conflict("%s is not in use yet, so there is nothing to keep. Choose to use what is on it instead.", part.Path)
		}
		return s.register(ctx, j, actor, d, key, req, part.FS, uuid, part.Mountpoints[0], false)
	}
	return s.register(ctx, j, actor, d, key, req, part.FS, uuid, "/mnt/"+req.Name, true)
}

// register records the disk, writes its fstab line, mounts it and checks that it is mounted.
func (s *Service) register(ctx context.Context, j *jobs.Job, actor string, d Device, key string, req SetupRequest, fsType, uuid, mount string, managed bool) error {
	if !uuidPattern.MatchString(uuid) {
		return fmt.Errorf("the filesystem UUID %q is not one fstab can name it by", uuid)
	}
	j.Progress(80, "Recording the disk")
	now := s.opts.Now()
	rec := s.record(key)
	if rec == nil {
		rec = s.newRecord(key, d)
	}
	rec.Set("name", req.Name)
	rec.Set("role", req.Role)
	switch {
	case req.Role != RoleData:
		rec.Set("use", []string{})
	case len(req.Use) > 0:
		rec.Set("use", normalizeUse(req.Use))
	default:
		rec.Set("use", []string{UseApps, UseFiles})
	}
	rec.Set("mount", mount)
	rec.Set("fs", fsType)
	rec.Set("uuid", uuid)
	rec.Set("managed", managed)
	rec.Set("ejected", false)
	rec.Set("lastSeen", now)
	rec.Set("schedule", DefaultSchedule(now))
	if err := s.app.Save(rec); err != nil {
		return fmt.Errorf("record the disk: %w", err)
	}
	if managed {
		j.Progress(85, "Writing /etc/fstab")
		if err := s.SyncFstab(actor); err != nil {
			return err
		}
		j.Progress(90, "Mounting at "+mount)
		j.Logf("$ mount %s", mount)
		if err := s.mountPoint(ctx, actor, mount); err != nil {
			return fmt.Errorf("mount %s: %w", mount, err)
		}
	}
	if err := s.Refresh(ctx); err != nil {
		j.Logf("Could not re-read the disks: %v", err)
	}
	if nd, ok := s.deviceOf(key); !ok || !contains(mountpoints(nd), mount) {
		return fmt.Errorf("%s did not come up after Yard connected it", mount)
	}
	if managed && req.Role == RoleData && contains(req.Use, UseApps) {
		s.bindAtSetup(ctx, j, actor, key)
	}
	if err := s.RefreshSmart(ctx, key); err != nil {
		j.Logf("Could not read SMART: %v", err)
	}
	j.Progress(100, "Ready")
	j.Logf("%s is ready at %s.", req.Name, mount)
	return nil
}

// fstabEntries are the managed data and backup disks' lines.
func (s *Service) fstabEntries() ([]FstabEntry, error) {
	recs, err := s.app.FindAllRecords(Collection)
	if err != nil {
		return nil, fmt.Errorf("read disks: %w", err)
	}
	var entries []FstabEntry
	for _, r := range recs {
		role := r.GetString("role")
		if (role != RoleData && role != RoleBackup) || !r.GetBool("managed") || r.GetString("uuid") == "" || r.GetString("mount") == "" {
			continue
		}
		entries = append(entries, FstabEntry{UUID: r.GetString("uuid"), Mount: r.GetString("mount"), FS: r.GetString("fs")})
	}
	return entries, nil
}

// SyncFstab makes Yard's block in /etc/fstab hold exactly the disks Yard manages, and the Apps bind if there is one. Lines
// outside the block are never touched.
func (s *Service) SyncFstab(actor string) error {
	return s.writeFstab(actor, s.freshBind())
}

// Mount mounts a known disk that is attached but not mounted (the person asked, so a prior eject no longer counts).
func (s *Service) Mount(ctx context.Context, actor, key string) error {
	d, ok := s.deviceOf(key)
	rec := s.record(key)
	if !ok || rec == nil {
		return ErrNotFound
	}
	if len(mountpoints(d)) > 0 {
		return conflict("The disk is already connected.")
	}
	if !rec.GetBool("managed") || rec.GetString("mount") == "" {
		return conflict("Yard does not manage this disk's mount.")
	}
	rec.Set("ejected", false)
	if err := s.app.Save(rec); err != nil {
		return err
	}
	if err := s.mountPoint(ctx, actor, rec.GetString("mount")); err != nil {
		return fmt.Errorf("mount %s: %w", rec.GetString("mount"), err)
	}
	return s.Refresh(ctx)
}

// Eject unmounts a disk so it can be unplugged. umount flushes what is still waiting to be written, so a disk
// is safe to unplug once it succeeds. It refuses while an app still has a folder on the disk, because the app would
// start writing to the empty mount point on the system disk.
func (s *Service) Eject(ctx context.Context, actor, key string) error {
	d, ok := s.deviceOf(key)
	rec := s.record(key)
	if !ok || rec == nil {
		return ErrNotFound
	}
	if rec.GetString("role") == RoleSystem {
		return conflict("This is the system disk.")
	}
	if err := s.moveBusy(key); err != nil {
		return err
	}
	mps := mountpoints(d)
	if len(mps) == 0 {
		return conflict("The disk is not connected, so there is nothing to eject.")
	}
	// The Apps bind is a child of its disk: apps under /srv/yard/apps live on it, and it goes down first.
	bind := s.freshBind()
	onBind := bind != nil && contains(mps, bind.Mount)
	if s.opts.Apps != nil {
		apps, err := s.opts.Apps.AppMounts(ctx)
		if err != nil {
			return fmt.Errorf("check which apps use the disk: %w", err)
		}
		held := mps
		if onBind {
			held = append(append([]string{}, mps...), AppsDir)
		}
		if using := appsUsing(apps, held); len(using) > 0 {
			return conflict("%s still use this disk. Stop them first.", strings.Join(using, ", "))
		}
	}
	if onBind {
		if err := s.unmountBind(ctx, actor); err != nil {
			return conflict("Something is still using /srv/yard/apps. Close it and try again.")
		}
	}
	if u := s.usageOf(mps[0]); u != nil {
		rec.Set("lastUsed", u.Used)
	}
	for i := len(mps) - 1; i >= 0; i-- {
		if _, err := s.opts.Exec.Run(ctx, hostexec.Cmd{Name: "umount", Args: []string{mps[i]}, Actor: actor}); err != nil {
			var ee *hostexec.ExitError
			if errors.As(err, &ee) && strings.Contains(ee.Stderr, "busy") {
				return conflict("Something is still using %s. Close it and try again.", mps[i])
			}
			return fmt.Errorf("unmount %s: %w", mps[i], err)
		}
		s.parkMountUnit(ctx, actor, mps[i])
	}
	rec.Set("ejected", true)
	if err := s.app.Save(rec); err != nil {
		return err
	}
	return s.Refresh(ctx)
}

// parkMountUnit stops the systemd mount unit of a mount point just unmounted. On a systemd host an fstab disk
// that was unmounted behind systemd's back is mounted again within seconds, which would undo the eject; stopping the unit
// afterwards keeps it down. It is best effort: a mount point systemd has no unit for answers an error nobody needs.
func (s *Service) parkMountUnit(ctx context.Context, actor, mount string) {
	if s.opts.Units == nil {
		return
	}
	if err := s.opts.Units.StopUnit(ctx, actor, MountUnit(mount)); err != nil {
		s.app.Logger().Debug("stop mount unit after eject", "mount", mount, "error", err)
	}
}

// MountUnit is the name systemd gives the mount unit of a path (systemd-escape --path --suffix=mount): the slashes
// become dashes and every byte outside letters, digits, ":", "_" and "." (and a leading ".") becomes \xNN.
func MountUnit(path string) string {
	p := strings.Trim(path, "/")
	if p == "" {
		return "-.mount"
	}
	var b strings.Builder
	for i := 0; i < len(p); i++ {
		c := p[i]
		switch {
		case c == '/':
			if i > 0 && p[i-1] == '/' {
				continue
			}
			b.WriteByte('-')
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == ':', c == '_', c == '.' && i > 0:
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "\\x%02x", c)
		}
	}
	return b.String() + ".mount"
}

// appsUsing names the apps with a bind mount at or under one of the mount points.
func appsUsing(apps []AppMounts, mounts []string) []string {
	var out []string
	for _, a := range apps {
	paths:
		for _, p := range a.Paths {
			for _, m := range mounts {
				if p == m || strings.HasPrefix(p, strings.TrimSuffix(m, "/")+"/") {
					out = append(out, a.Name)
					break paths
				}
			}
		}
	}
	return out
}

// appsKeepingState names the apps with state (a bind mount that is not files) at or under one of the mount points.
func appsKeepingState(apps []AppMounts, mounts []string) []string {
	var state []AppMounts
	for _, a := range apps {
		state = append(state, AppMounts{Slug: a.Slug, Name: a.Name, Paths: a.StatePaths()})
	}
	return appsUsing(state, mounts)
}

// Ignore records a disk as one to leave alone ("Not now"). A recorded, set-up disk cannot be ignored.
func (s *Service) Ignore(key string, ignore bool) error {
	d, ok := s.deviceOf(key)
	if !ok {
		return ErrNotFound
	}
	rec := s.record(key)
	switch {
	case ignore && rec == nil:
		if isSystemDisk(d) {
			return conflict("This is the system disk.")
		}
		rec = s.newRecord(key, d)
		rec.Set("role", RoleIgnored)
		rec.Set("lastSeen", s.opts.Now())
		if err := s.app.Save(rec); err != nil {
			return err
		}
	case !ignore && rec != nil && rec.GetString("role") == RoleIgnored:
		if err := s.app.Delete(rec); err != nil {
			return err
		}
	case ignore:
		return conflict("This disk is already set up.")
	}
	s.publish()
	return nil
}

// Forget removes the record of a disk that is not attached. Its folders must be removed first.
func (s *Service) Forget(actor, key string) error {
	rec := s.record(key)
	if rec == nil {
		return ErrNotFound
	}
	if err := s.moveBusy(key); err != nil {
		return err
	}
	if _, attached := s.deviceOf(key); attached {
		return conflict("The disk is attached.")
	}
	if rec.GetString("role") == RoleSystem {
		return conflict("This is the system disk.")
	}
	if n := len(s.folderRecords(rec.Id)); n > 0 {
		return conflict("%d folders are on this disk. Remove them first.", n)
	}
	if b := s.freshBind(); b != nil && b.Mount == rec.GetString("mount") {
		return conflict("/srv/yard/apps comes from this disk. Take the apps away from it first.")
	}
	if err := s.app.Delete(rec); err != nil {
		return err
	}
	if err := s.SyncFstab(actor); err != nil {
		return err
	}
	s.publish()
	return nil
}

// StartSelfTest starts a short or long SMART self-test now. It runs inside the drive; results show in the test
// history once it ends.
func (s *Service) StartSelfTest(ctx context.Context, actor, key, kind string) error {
	d, ok := s.deviceOf(key)
	if !ok {
		return ErrNotFound
	}
	if kind != "short" && kind != "long" {
		return invalid("The test must be short or long.")
	}
	s.mu.Lock()
	rep := s.reports[key]
	s.mu.Unlock()
	if !rep.Supported {
		return conflict("This disk gives no SMART data, so it cannot be tested.")
	}
	if rep.TestRunning {
		return conflict("A self-test is already running.")
	}
	if err := StartTest(ctx, s.opts.Exec, actor, d.Path, rep.DeviceType, kind); err != nil {
		return err
	}
	if rec := s.record(key); rec != nil {
		sch := s.schedule(rec)
		if kind == "short" {
			sch.LastShort = s.opts.Now()
		} else {
			sch.LastLong = s.opts.Now()
		}
		rec.Set("schedule", sch)
		_ = s.app.Save(rec)
	}
	return s.RefreshSmart(ctx, key)
}

func (s *Service) schedule(rec *core.Record) Schedule {
	var sch Schedule
	if err := rec.UnmarshalJSONField("schedule", &sch); err != nil || (sch == Schedule{}) {
		return DefaultSchedule(s.opts.Now())
	}
	return sch
}

// SetSchedule replaces a disk's self-test times; the "last" times stay.
func (s *Service) SetSchedule(key string, in Schedule) (Schedule, error) {
	rec := s.record(key)
	if rec == nil {
		return Schedule{}, ErrNotFound
	}
	if err := in.Validate(); err != nil {
		return Schedule{}, invalid("%s", err.Error())
	}
	cur := s.schedule(rec)
	cur.Short, cur.Long = in.Short, in.Long
	rec.Set("schedule", cur)
	if err := s.app.Save(rec); err != nil {
		return Schedule{}, err
	}
	return cur, nil
}

// runSchedules starts the self-tests that are due on attached disks that are not busy with a test.
func (s *Service) runSchedules(ctx context.Context) {
	for _, v := range s.Views() {
		if !v.Attached || v.ID == "" || v.Role == RoleIgnored || !v.SmartSupported || v.TestRunning {
			continue
		}
		rec := s.record(v.Serial)
		if rec == nil {
			continue
		}
		short, long := s.schedule(rec).Due(s.opts.Now())
		kind := map[bool]string{true: "short", false: "long"}[short]
		if !short && !long {
			continue
		}
		if err := s.StartSelfTest(ctx, "system", v.Serial, kind); err != nil {
			s.app.Logger().Warn("Could not start a scheduled self-test", "disk", v.Name, "kind", kind, "error", err)
		}
	}
}
