// @file service.go
// @description The disks service: keeps the host's physical disks in step with the `disks` collection, caches SMART readings, turns both into the views the Disks screen shows, and runs the background loops (inventory poll, SMART refresh, scheduled self-tests, mounting known disks on attach).
// Used by: internal/server (wiring), internal/alerts (as the SMART health source), internal/folders (reads the same collection).
//
// Disks are recognised by serial number. A disk without a record is "new": the screen offers to set it up, and nothing
// is changed on it until a person says so. The system disk is the one exception: it is recorded on first sight because
// Yard never changes it, only shows it.
package disks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/routine"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/subscriptions"

	"yard/internal/auth"
	"yard/internal/confirm"
	"yard/internal/hostexec"
	"yard/internal/hostfs"
	"yard/internal/jobs"
)

// Collection is the PocketBase collection disks are recorded in; Topic is the realtime topic changes are sent on.
const (
	Collection = "disks"
	Topic      = "disks"
)

// Roles, as stored.
const (
	RoleData    = "data"
	RoleSystem  = "system"
	RoleBackup  = "backup"
	RoleIgnored = "ignored"
)

// FSUsage is one mounted filesystem's use, from internal/metrics.
type FSUsage struct {
	Mount string
	Size  uint64
	Used  uint64
}

// UsageSource reports mounted filesystems' use.
type UsageSource interface {
	Filesystems() []FSUsage
}

// AppMounts are the host paths one app binds into its containers.
type AppMounts struct {
	Slug  string
	Name  string
	Paths []string
	// Files is the part of Paths that is bulk files (a bind onto a container path the yard.files label names); the rest is state.
	Files []string
	// FilesInside are host folders of files paths that have no bind of their own but lie inside one of Paths (an app on the
	// system disk keeps its files in its app data folder). They are not binds: nothing here refuses a move over them.
	FilesInside []string
	// Owned are host folders of the app's yard.files.owned paths: the part of a files bind other apps share that this app
	// owns. They lie inside one of Paths (a bind of their own is not listed here).
	Owned []string
}

// StatePaths is the part of Paths that is not files: the app's state.
func (a AppMounts) StatePaths() []string {
	var out []string
	for _, p := range a.Paths {
		if !contains(a.Files, p) {
			out = append(out, p)
		}
	}
	return out
}

// AppSource lists apps' bind mounts, so the screen can say what lives on a disk and a safe eject can refuse while
// an app still uses it. A nil source means "unknown", not "none".
type AppSource interface {
	AppMounts(ctx context.Context) ([]AppMounts, error)
}

// Options configure a Service.
type Options struct {
	Exec    hostexec.Runner
	FS      *hostfs.FS
	Jobs    *jobs.Runner
	Usage   UsageSource
	Apps    AppSource
	Confirm *confirm.Store
	// Units stops a systemd mount unit (the host bus); nil on tests that do not care. Eject uses it so systemd does not
	// mount the disk again.
	Units interface {
		StopUnit(ctx context.Context, actor, unit string) error
	}
	// AppsInstalled says whether any app is installed (a record, or anything in /srv/yard/apps): the Apps disk is bound onto
	// /srv/yard/apps only while none is, because the bind would hide what is there. Nil means "unknown", and no bind is made.
	AppsInstalled func(ctx context.Context) (bool, error)
	// IsMountPoint says whether path is a mount point both on the host and in Yard's own container (the bind reaches Yard only
	// when /srv/yard is mounted rslave). Nil means "yes", for tests and the fake host.
	IsMountPoint func(path string) bool
	// MountInfo reads Yard's own /proc/self/mountinfo, to refuse the bind while its mount of /srv/yard is private. Nil means "fine".
	MountInfo func() ([]byte, error)
	// AllowLoop lists loop devices as disks (the VM suite).
	AllowLoop bool
	Now       func() time.Time
	// Sleep waits between polls inside a job; tests make it instant.
	Sleep func(ctx context.Context, d time.Duration) error
	// PollEvery is the inventory poll (the fallback to the uevent listener); default 30 s.
	PollEvery time.Duration
	// SmartEvery is how often SMART is read for every disk; default 30 minutes.
	SmartEvery time.Duration
	// OnBackupDiskReady is called with the serial of a backup disk (role=backup) each time it becomes mounted: plugged in,
	// or mounted again after an eject. Backups use it to catch up runs the missing disk made impossible.
	OnBackupDiskReady func(serial string)
	// OnDiskReady is called with the view of a data or backup disk (a role with a recorded mount) each time it becomes
	// mounted, and for each one that is mounted at the first look after Yard starts. Apps use it to start again what
	// the missing disk stopped. It runs on the inventory's goroutine: keep it short, or hand off.
	OnDiskReady func(v View)
	// Busy names the mass move (internal/moves) that holds a disk, as a plain sentence, or returns "" when none does. A disk
	// with a move cannot be ejected, forgotten or have its use changed. Nil means no moves.
	Busy func(serial string) string
}

// Service is the disks feature.
type Service struct {
	app  core.App
	opts Options

	mu       sync.Mutex
	devs     []Device // physical disks, as of the last inventory
	all      []Device // every top-level device of that inventory, for sets that span disks
	pvs      []PV     // LVM's physical volumes at that inventory
	devsAt   time.Time
	reports  map[string]Report // by disk key
	readAt   map[string]time.Time
	busy     map[string]string    // disk key → active job id
	mountTry map[string]time.Time // disk key → last automount attempt
	lastSig  string
	// backupReady: backup disks that were mounted at the last inventory, to notice the moment one becomes mounted.
	backupReady map[string]bool
	// diskReady: data and backup disks that were mounted at the last inventory, for OnDiskReady.
	diskReady map[string]bool
	// smartMissing: the last SMART reads failed because smartctl is not installed.
	smartMissing bool
	// bind caches the Apps bind read from the fstab block, for bindAt.
	bindMu   sync.Mutex
	bind     *Bind
	bindRead time.Time

	opMu sync.Mutex // one inventory reconcile at a time
	wake chan struct{}
}

// New returns a service. Call Run to start its loops.
func New(app core.App, opts Options) *Service {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Sleep == nil {
		opts.Sleep = func(ctx context.Context, d time.Duration) error {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(d):
				return nil
			}
		}
	}
	if opts.PollEvery <= 0 {
		opts.PollEvery = 30 * time.Second
	}
	if opts.SmartEvery <= 0 {
		opts.SmartEvery = 30 * time.Minute
	}
	return &Service{app: app, opts: opts, reports: map[string]Report{}, readAt: map[string]time.Time{}, busy: map[string]string{},
		mountTry: map[string]time.Time{}, wake: make(chan struct{}, 1)}
}

// moveBusy is the conflict that says a move holds the disk, or nil.
func (s *Service) moveBusy(serial string) error {
	if s.opts.Busy == nil || serial == "" {
		return nil
	}
	if msg := s.opts.Busy(serial); msg != "" {
		return conflict("%s", msg)
	}
	return nil
}

// Poke asks Run to look at the disks now (a uevent arrived, or a job finished).
func (s *Service) Poke() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Run polls the disks, reads SMART and starts due self-tests until ctx ends.
func (s *Service) Run(ctx context.Context) {
	poll := time.NewTicker(s.opts.PollEvery)
	smart := time.NewTicker(s.opts.SmartEvery)
	sched := time.NewTicker(time.Minute)
	defer poll.Stop()
	defer smart.Stop()
	defer sched.Stop()
	go s.watchUevents(ctx)
	s.refreshAll(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-poll.C:
			s.refresh(ctx)
		case <-s.wake:
			// Several events arrive per disk; let them settle before asking the host.
			if s.opts.Sleep(ctx, 2*time.Second) != nil {
				return
			}
			select {
			case <-s.wake:
			default:
			}
			s.refresh(ctx)
		case <-smart.C:
			s.refreshAll(ctx)
		case <-sched.C:
			s.runSchedules(ctx)
		}
	}
}

func (s *Service) refreshAll(ctx context.Context) {
	s.refresh(ctx)
	if err := s.RefreshSmart(ctx, ""); err != nil && ctx.Err() == nil {
		s.app.Logger().Warn("Could not read SMART", "error", err)
	}
}

func (s *Service) refresh(ctx context.Context) {
	if err := s.Refresh(ctx); err != nil && ctx.Err() == nil {
		s.app.Logger().Warn("Could not list disks", "error", err)
	}
}

// physical filters an inventory down to the disks Yard manages.
func (s *Service) physical(all []Device) []Device {
	if s.opts.AllowLoop {
		return PhysicalDisksOrLoop(all)
	}
	return PhysicalDisks(all)
}

// diskKey is how a disk is recognised: its serial number, or model and size for a USB bridge that hides it.
func diskKey(d Device) string {
	if d.Serial != "" {
		return d.Serial
	}
	if d.Type == "loop" {
		return "loop-" + d.Name // a sparse file under test has no serial; the name is all there is
	}
	return fmt.Sprintf("noserial-%s-%d", strings.ReplaceAll(strings.TrimSpace(d.Model), " ", "_"), d.Size)
}

// mountpoints lists where a disk or any of its partitions is mounted, ignoring swap.
// mountpoints is never nil: the API sends [] for none, and the screens read its length.
func mountpoints(d Device) []string {
	out := []string{}
	for _, m := range d.Mountpoints {
		if m != "" && m != "[SWAP]" {
			out = append(out, m)
		}
	}
	for _, c := range d.Children {
		out = append(out, mountpoints(c)...)
	}
	return out
}

// hasSwap is true when the disk, a partition of it or anything built on one (a RAID array, a logical volume) is active swap
// space. lsblk lists swap as the mountpoint "[SWAP]", which mountpoints leaves out on purpose (it is no folder to unmount).
func hasSwap(d Device) bool {
	if slices.Contains(d.Mountpoints, "[SWAP]") {
		return true
	}
	for _, c := range d.Children {
		if hasSwap(c) {
			return true
		}
	}
	return false
}

// inUse is true when the disk cannot be formatted or erased now: something on it is mounted or the system swaps to it.
func inUse(d Device) bool { return len(mountpoints(d)) > 0 || hasSwap(d) }

// hasData is true when the disk carries a partition table or a filesystem, which erasing would destroy.
func hasData(d Device) bool { return len(d.Children) > 0 || d.FSType != "" }

// Refresh reads the host's disks and brings the records up to date: sightings, size, the system disk, ejected disks
// that were unplugged, and known disks that came back and should be mounted.
func (s *Service) Refresh(ctx context.Context) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	all, err := Inventory(ctx, s.opts.Exec, "system")
	if err != nil {
		return err
	}
	phys := s.physical(all)
	now := s.opts.Now()
	pvs := ReadPvs(ctx, s.opts.Exec, "system")
	s.mu.Lock()
	s.devs, s.all, s.pvs, s.devsAt = phys, all, pvs, now
	s.mu.Unlock()

	seen := map[string]bool{}
	var errs []error
	remounted := false
	for _, d := range phys {
		key := diskKey(d)
		seen[key] = true
		rec := s.record(key)
		if rec == nil {
			if isSystemDisk(d) {
				// The system disk can be known under another key than before (a serial that udev reports only now, a
				// different bus order): the one "system" record follows it instead of a second one colliding on the name.
				if old, err := s.app.FindFirstRecordByData(Collection, "role", RoleSystem); err == nil {
					old.Set("serial", key)
					rec = old
				} else {
					rec = s.newRecord(key, d)
				}
				rec.Set("name", "system")
				rec.Set("role", RoleSystem)
				rec.Set("mount", "/")
				if rec.IsNew() {
					rec.Set("use", []string{UseApps, UseFiles})
					rec.Set("schedule", DefaultSchedule(now))
				}
				fsType, uuid := rootFilesystem(d)
				rec.Set("fs", fsType)
				rec.Set("uuid", uuid)
			} else {
				continue
			}
		}
		changed := s.syncRecord(rec, d, now)
		if changed {
			if err := s.app.Save(rec); err != nil {
				errs = append(errs, fmt.Errorf("save disk %s: %w", key, err))
			}
		}
		did, err := s.automount(ctx, rec, d)
		if err != nil {
			errs = append(errs, err)
		}
		remounted = remounted || did
	}
	// An ejected disk that was unplugged is no longer ejected: plugging it in again mounts it.
	recs, _ := s.app.FindAllRecords(Collection)
	for _, rec := range recs {
		if rec.GetBool("ejected") && !seen[rec.GetString("serial")] {
			rec.Set("ejected", false)
			if err := s.app.Save(rec); err != nil {
				errs = append(errs, err)
			}
		}
	}
	if remounted {
		// What was just mounted should show now, not at the next poll.
		if all, err := Inventory(ctx, s.opts.Exec, "system"); err == nil {
			s.mu.Lock()
			s.devs = s.physical(all)
			s.mu.Unlock()
		}
	}
	s.notifyBackupDisks()
	s.publish()
	return errors.Join(errs...)
}

// notifyBackupDisks tells OnBackupDiskReady about backup disks that are mounted now and were not at the last look.
func (s *Service) notifyBackupDisks() {
	s.notifyDataDisks()
	if s.opts.OnBackupDiskReady == nil {
		return
	}
	now := map[string]bool{}
	s.mu.Lock()
	devs := append([]Device(nil), s.devs...)
	s.mu.Unlock()
	for _, d := range devs {
		key := diskKey(d)
		if rec := s.record(key); rec != nil && rec.GetString("role") == RoleBackup && len(mountpoints(d)) > 0 {
			now[key] = true
		}
	}
	s.mu.Lock()
	was := s.backupReady
	s.backupReady = now
	s.mu.Unlock()
	for key := range now {
		if !was[key] {
			s.opts.OnBackupDiskReady(key)
		}
	}
}

// notifyDataDisks tells OnDiskReady about data and backup disks that are mounted now and were not at the last look.
func (s *Service) notifyDataDisks() {
	if s.opts.OnDiskReady == nil {
		return
	}
	now := map[string]bool{}
	s.mu.Lock()
	devs := append([]Device(nil), s.devs...)
	s.mu.Unlock()
	for _, d := range devs {
		key := diskKey(d)
		if rec := s.record(key); rec != nil && (rec.GetString("role") == RoleData || rec.GetString("role") == RoleBackup) && len(mountpoints(d)) > 0 {
			now[key] = true
		}
	}
	s.mu.Lock()
	was := s.diskReady
	s.diskReady = now
	s.mu.Unlock()
	for key := range now {
		if was[key] {
			continue
		}
		if v, ok := s.ViewOf(key); ok {
			s.opts.OnDiskReady(v)
		}
	}
}

func isSystemDisk(d Device) bool {
	for _, m := range mountpoints(d) {
		if m == "/" {
			return true
		}
	}
	return false
}

func rootFilesystem(d Device) (fsType, uuid string) {
	var walk func(Device) bool
	walk = func(x Device) bool {
		for _, m := range x.Mountpoints {
			if m == "/" {
				fsType, uuid = x.FSType, x.UUID
				return true
			}
		}
		for _, c := range x.Children {
			if walk(c) {
				return true
			}
		}
		return false
	}
	walk(d)
	return
}

func (s *Service) newRecord(key string, d Device) *core.Record {
	col, err := s.app.FindCachedCollectionByNameOrId(Collection)
	if err != nil {
		// The migrations always create it; a missing collection is a broken install, surfaced by the save error.
		col = core.NewBaseCollection(Collection)
	}
	rec := core.NewRecord(col)
	rec.Set("serial", key)
	rec.Set("model", d.Model)
	rec.Set("size", d.Size)
	return rec
}

// syncRecord copies what the host reports into the record and says whether anything changed.
func (s *Service) syncRecord(rec *core.Record, d Device, now time.Time) bool {
	changed := rec.IsNew()
	set := func(k string, v any) {
		if fmt.Sprint(rec.Get(k)) != fmt.Sprint(v) {
			rec.Set(k, v)
			changed = true
		}
	}
	set("model", d.Model)
	set("size", d.Size)
	// lastSeen moves at most hourly, so a quiet box does not write every poll.
	if now.Sub(rec.GetDateTime("lastSeen").Time()) > time.Hour {
		rec.Set("lastSeen", now)
		changed = true
	}
	if rec.GetString("role") == RoleSystem {
		return changed
	}
	if mp := rec.GetString("mount"); mp != "" {
		if u := s.usageOf(mp); u != nil {
			set("lastUsed", u.Used)
		}
	}
	return changed
}

// record finds a disk's record by key, or nil.
func (s *Service) record(key string) *core.Record {
	rec, err := s.app.FindFirstRecordByData(Collection, "serial", key)
	if err != nil {
		return nil
	}
	return rec
}

func (s *Service) usageOf(mount string) *Usage {
	if s.opts.Usage == nil {
		return nil
	}
	for _, f := range s.opts.Usage.Filesystems() {
		if f.Mount == mount {
			return &Usage{Used: f.Used, Size: f.Size}
		}
	}
	return nil
}

// automount mounts a known data or backup disk that is attached but not mounted (recognised when attached,
// mounted for backups), unless the person ejected it. A failed attempt is retried at most every five minutes.
func (s *Service) automount(ctx context.Context, rec *core.Record, d Device) (bool, error) {
	role := rec.GetString("role")
	if (role != RoleData && role != RoleBackup) || !rec.GetBool("managed") || rec.GetBool("ejected") || len(mountpoints(d)) > 0 {
		return false, nil
	}
	mount := rec.GetString("mount")
	if mount == "" || rec.GetString("uuid") == "" {
		return false, nil
	}
	key := rec.GetString("serial")
	s.mu.Lock()
	last, tried := s.mountTry[key]
	if tried && s.opts.Now().Sub(last) < 5*time.Minute {
		s.mu.Unlock()
		return false, nil
	}
	s.mountTry[key] = s.opts.Now()
	s.mu.Unlock()
	if err := s.mountPoint(ctx, "system", mount); err != nil {
		return false, fmt.Errorf("mount %s: %w", rec.GetString("name"), err)
	}
	return true, nil
}

// mountPoint creates the mount directory and mounts it from Yard's fstab line.
func (s *Service) mountPoint(ctx context.Context, actor, mount string) error {
	if _, err := s.opts.FS.MkdirAll(actor, mount, 0o755, nil); err != nil {
		return err
	}
	if _, err := s.opts.Exec.Run(ctx, hostexec.Cmd{Name: "mount", Args: []string{mount}, Actor: actor}); err != nil {
		return err
	}
	s.remountBind(ctx, actor, mount)
	return nil
}

// RefreshSmart reads SMART for one disk (by key) or, with an empty key, every disk, and records baselines and the
// trend. A disk that gives no SMART data is remembered as such, so the screen can say so.
func (s *Service) RefreshSmart(ctx context.Context, only string) error {
	s.mu.Lock()
	devs := append([]Device(nil), s.devs...)
	s.mu.Unlock()
	var errs []error
	for _, d := range devs {
		key := diskKey(d)
		if only != "" && key != only {
			continue
		}
		rep, err := ReadSmart(ctx, s.opts.Exec, "system", d.Path)
		if err != nil {
			var ee *hostexec.ExitError
			if errors.As(err, &ee) && (strings.Contains(ee.Stderr, "No such file") || strings.Contains(ee.Stderr, "not found")) {
				s.mu.Lock()
				s.smartMissing = true
				s.mu.Unlock()
			}
			errs = append(errs, err)
			continue
		}
		now := s.opts.Now()
		if rep.Asleep {
			// A sleeping disk is left asleep: keep the last real reading (and its time) and mark it.
			s.mu.Lock()
			s.smartMissing = false
			if prev, ok := s.reports[key]; ok && prev.Supported {
				prev.Asleep = true
				rep = prev
			}
			s.reports[key] = rep
			s.mu.Unlock()
			continue
		}
		s.mu.Lock()
		s.smartMissing = false
		s.reports[key] = rep
		s.readAt[key] = now
		s.mu.Unlock()
		if rec := s.record(key); rec != nil && rep.Supported {
			var b Baseline
			_ = rec.UnmarshalJSONField("smartBaseline", &b)
			rec.Set("smartBaseline", b.Record(WatchedOf(rep, now)))
			if err := s.app.Save(rec); err != nil {
				errs = append(errs, fmt.Errorf("save baseline of %s: %w", key, err))
			}
		}
	}
	s.publish()
	return errors.Join(errs...)
}

// Usage is a filesystem's use in bytes.
type Usage struct {
	Used uint64 `json:"used"`
	Size uint64 `json:"size"`
}

// Partition is a partition or filesystem on a disk, for choosing which one to use as it is.
type Partition struct {
	Path        string   `json:"path"`
	FS          string   `json:"fs"`
	Label       string   `json:"label"`
	Size        uint64   `json:"size"`
	Mountpoints []string `json:"mountpoints"`
	// Usable is true when Yard can mount it as it is (ext4, xfs, btrfs).
	Usable bool `json:"usable"`
}

// View is a disk as the API returns it.
type View struct {
	// ID is the record id; empty for a disk Yard has not recorded.
	ID     string `json:"id"`
	Serial string `json:"serial"`
	Name   string `json:"name"`
	Model  string `json:"model"`
	// Path is the device node, empty when the disk is not attached.
	Path string `json:"path"`
	// Kind is NVMe, USB, HDD or SSD.
	Kind string `json:"kind"`
	Size uint64 `json:"size"`
	// Role is data, system, backup, ignored, or empty for a new disk.
	Role string `json:"role"`
	// Use is what the disk is for: apps, files or both (system and data disks); empty for the others.
	Use []string `json:"use"`
	// SuggestedUse is what Yard suggests from what it sees: apps, files, both, or ["backup"]. Empty for a disk that is not attached.
	SuggestedUse []string `json:"suggestedUse"`
	// UseHint is the one plain sentence that explains the suggestion.
	UseHint  string `json:"useHint"`
	Mount    string `json:"mount"`
	FS       string `json:"fs"`
	UUID     string `json:"uuid"`
	Attached bool   `json:"attached"`
	Mounted  bool   `json:"mounted"`
	// New: attached, not recorded, and nothing has been decided about it.
	New     bool `json:"new"`
	HasData bool `json:"hasData"`
	Ejected bool `json:"ejected"`
	// Managed: Yard keeps this disk's fstab line.
	Managed bool `json:"managed"`
	// AppsBound: /srv/yard/apps is a bind of a folder on this disk, so the apps' state is here (never stored; read from the fstab block).
	AppsBound  bool        `json:"appsBound"`
	Usage      *Usage      `json:"usage"`
	Partitions []Partition `json:"partitions"`
	LastSeen   *time.Time  `json:"lastSeen"`
	// Job is the active setup or eject job on this disk.
	Job string `json:"job"`
	// SMART summary.
	Health         string    `json:"health"` // ok, watch, failed, unknown
	Findings       []Finding `json:"findings"`
	SmartSupported bool      `json:"smartSupported"`
	Temperature    *int      `json:"temperature"`
	PowerOnHours   int64     `json:"powerOnHours"`
	WearUsed       int       `json:"wearUsed"`
	TestRunning    bool      `json:"testRunning"`
	// Asleep is true when the disk is in standby and Yard left it asleep; the other SMART fields are the last reading.
	Asleep bool `json:"asleep"`
	// Tests is the disk's own self-test schedule; nil without a record or for an ignored disk.
	Tests *TestPlan `json:"tests"`
	// Release is what erasing the disk releases first (RAID arrays, LVM groups from another system) and what stands in the way; nil when neither applies.
	Release *ReleaseInfo `json:"release"`
}

func (s *Service) view(rec *core.Record, d *Device) View {
	v := View{Findings: []Finding{}, Partitions: []Partition{}, WearUsed: -1, Health: "unknown", Use: []string{}, SuggestedUse: []string{}}
	var key string
	if rec != nil {
		v.ID, key = rec.Id, rec.GetString("serial")
		v.Name, v.Role, v.Model = rec.GetString("name"), rec.GetString("role"), rec.GetString("model")
		v.Mount, v.FS, v.UUID = rec.GetString("mount"), rec.GetString("fs"), rec.GetString("uuid")
		v.Size = uint64(rec.GetInt("size"))
		v.Use = append(v.Use, rec.GetStringSlice("use")...)
		v.Ejected, v.Managed = rec.GetBool("ejected"), rec.GetBool("managed")
		if t := rec.GetDateTime("lastSeen").Time(); !t.IsZero() {
			v.LastSeen = &t
		}
		if v.Role != RoleIgnored {
			v.Tests = PlanOf(s.schedule(rec), s.opts.Now())
		}
	}
	if d != nil {
		key = diskKey(*d)
		v.Attached, v.Path, v.Kind, v.Size = true, d.Path, d.Kind(), d.Size
		v.HasData = hasData(*d)
		if rec == nil {
			v.Model = d.Model
		}
		if mps := mountpoints(*d); len(mps) > 0 {
			v.Mounted = true
			if v.Role == RoleSystem {
				v.Mount = "/"
			} else if v.Mount == "" || !contains(mps, v.Mount) {
				v.Mount = mps[0]
			}
		}
		sg := SuggestUse(*d, s.physicalDevs())
		if v.Role == RoleSystem || isSystemDisk(*d) {
			sg = sg.WithApps()
		}
		v.SuggestedUse, v.UseHint = sg.Values(), sg.Hint
		v.Partitions = partitionsOf(*d)
		if !isSystemDisk(*d) {
			plan, blocker := PlanRelease(*d, s.allDevices(), s.physicalVolumes())
			if mps := mountpoints(*d); blocker == "" && !plan.Empty() && len(mps) > 0 {
				blocker = fmt.Sprintf("Something on this disk is in use (%s). Stop using it, or eject it, before erasing.", mps[0])
			}
			v.Release = plan.Info(blocker)
		}
		if v.FS == "" {
			v.FS = firstFS(*d)
		}
		if v.UUID == "" {
			v.UUID = firstUUID(*d)
		}
	}
	v.Serial = key
	if b := s.currentBind(); b != nil && v.Mount != "" && v.Mount == b.Mount && v.Role == RoleData {
		v.AppsBound = true
	}
	v.New = d != nil && rec == nil
	if v.Role == "" && rec != nil {
		v.Role = RoleIgnored
	}
	if v.Attached && v.Mounted {
		v.Usage = s.usageOf(v.Mount)
	}
	if v.Usage == nil && rec != nil && rec.GetInt("lastUsed") > 0 {
		v.Usage = &Usage{Used: uint64(rec.GetInt("lastUsed")), Size: v.Size}
	}
	s.mu.Lock()
	rep, haveRep := s.reports[key]
	v.Job = s.busy[key]
	s.mu.Unlock()
	if haveRep && rep.Supported && v.Attached {
		var base Watched
		if rec != nil {
			var b Baseline
			_ = rec.UnmarshalJSONField("smartBaseline", &b)
			base = b.Base
		} else {
			base = WatchedOf(rep, time.Time{})
		}
		v.SmartSupported = true
		// A healthy disk has none; the list is empty, never null, so the screens can map over it.
		if v.Findings = Assess(rep, base); v.Findings == nil {
			v.Findings = []Finding{}
		}
		v.Health = WorstLevel(v.Findings)
		v.Temperature, v.PowerOnHours, v.WearUsed, v.TestRunning = rep.Temperature, rep.PowerOnHours, rep.WearUsed, rep.TestRunning
		v.Asleep = rep.Asleep
	}
	return v
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

var mountableFS = map[string]bool{"ext4": true, "xfs": true, "btrfs": true}

func partitionsOf(d Device) []Partition {
	out := []Partition{} // never nil: a disk without a filesystem sends [], not null
	add := func(x Device) {
		if x.FSType == "" {
			return
		}
		out = append(out, Partition{Path: x.Path, FS: x.FSType, Label: x.Label, Size: x.Size, Mountpoints: mountpoints(x), Usable: mountableFS[x.FSType]})
	}
	if len(d.Children) == 0 {
		add(d)
	}
	for _, c := range d.Children {
		add(c)
	}
	return out
}

func firstFS(d Device) string {
	if d.FSType != "" {
		return d.FSType
	}
	for _, c := range d.Children {
		if c.FSType != "" {
			return c.FSType
		}
	}
	return ""
}

func firstUUID(d Device) string {
	if d.UUID != "" {
		return d.UUID
	}
	for _, c := range d.Children {
		if c.UUID != "" {
			return c.UUID
		}
	}
	return ""
}

// Views lists every attached disk and every recorded disk that is not attached: system first, then data, backup,
// new and ignored; by name within a group.
func (s *Service) Views() []View {
	s.mu.Lock()
	devs := append([]Device(nil), s.devs...)
	s.mu.Unlock()
	recs, _ := s.app.FindAllRecords(Collection)
	byKey := map[string]*core.Record{}
	for _, r := range recs {
		byKey[r.GetString("serial")] = r
	}
	var out []View
	attached := map[string]bool{}
	for i := range devs {
		key := diskKey(devs[i])
		attached[key] = true
		out = append(out, s.view(byKey[key], &devs[i]))
	}
	for key, r := range byKey {
		if !attached[key] && r.GetString("role") != RoleIgnored {
			out = append(out, s.view(r, nil))
		}
	}
	rank := map[string]int{RoleSystem: 0, RoleData: 1, RoleBackup: 2, "": 3, RoleIgnored: 4}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if rank[a.Role] != rank[b.Role] {
			return rank[a.Role] < rank[b.Role]
		}
		return a.Name+a.Model < b.Name+b.Model
	})
	return out
}

// ViewOf finds one disk by key.
func (s *Service) ViewOf(key string) (View, bool) {
	for _, v := range s.Views() {
		if v.Serial == key {
			return v, true
		}
	}
	return View{}, false
}

// physicalDevs is the physical disks of the last inventory.
func (s *Service) physicalDevs() []Device {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Device(nil), s.devs...)
}

// allDevices is every top-level device of the last inventory, not only the physical disks.
func (s *Service) allDevices() []Device {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Device(nil), s.all...)
}

// physicalVolumes is what LVM reported at the last inventory (empty on a host without lvm2).
func (s *Service) physicalVolumes() []PV {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]PV(nil), s.pvs...)
}

func (s *Service) deviceOf(key string) (Device, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, d := range s.devs {
		if diskKey(d) == key {
			return d, true
		}
	}
	return Device{}, false
}

// Issue is one open SMART finding, for the alerts engine (the server adapts it; this package does not import alerts).
type Issue struct {
	Key, Level, Title, Detail string
	// Link opens the disk's panel on the Storage page.
	Link string
}

// DiskIssues lists the SMART findings of every recorded, attached disk.
func (s *Service) DiskIssues() ([]Issue, error) {
	var out []Issue
	for _, v := range s.Views() {
		if !v.Attached || v.Role == RoleIgnored || v.ID == "" {
			continue
		}
		name := v.Name
		if name == "" {
			name = v.Model
		}
		for _, f := range v.Findings {
			out = append(out, Issue{Key: "smart:" + v.Serial + ":" + f.Kind, Level: f.Level, Title: name + ": " + f.Title, Detail: f.Advice, Link: "/storage?open=" + url.QueryEscape(v.Serial)})
		}
	}
	return out, nil
}

// Summary is the total and used bytes across mounted data disks, for the screen's header.
type Summary struct {
	Used  uint64 `json:"used"`
	Size  uint64 `json:"size"`
	Disks int    `json:"disks"`
	New   int    `json:"new"`
}

func summarize(vs []View) Summary {
	var sum Summary
	for _, v := range vs {
		if v.New {
			sum.New++
		}
		if v.Usage != nil && v.Role != RoleIgnored {
			sum.Used += v.Usage.Used
			sum.Size += v.Usage.Size
		}
		if v.Role != "" && v.Role != RoleIgnored {
			sum.Disks++
		}
	}
	return sum
}

// publish tells watching admins that the disks changed, when they did.
func (s *Service) publish() {
	vs := s.Views()
	raw, err := json.Marshal(vs)
	if err != nil {
		return
	}
	sig := string(raw)
	s.mu.Lock()
	same := sig == s.lastSig
	s.lastSig = sig
	s.mu.Unlock()
	if same {
		return
	}
	s.broadcast(map[string]any{"disks": vs, "summary": summarize(vs)})
}

// broadcast sends v to admins subscribed to Topic. Custom topics carry no access rules, so the check happens here.
func (s *Service) broadcast(v any) {
	clients := s.app.SubscriptionsBroker().Clients()
	if len(clients) == 0 {
		return
	}
	data, err := json.Marshal(v)
	if err != nil {
		return
	}
	msg := subscriptions.Message{Name: Topic, Data: data}
	for _, c := range clients {
		rec, _ := c.Get(apis.RealtimeClientAuthKey).(*core.Record)
		if !c.HasSubscription(Topic) || rec == nil || rec.Collection().Name != "users" || rec.GetString("role") != auth.RoleAdmin {
			continue
		}
		routine.FireAndForget(func() { c.Send(msg) })
	}
}

// folderRecords are the folders on a disk, for the detail panel and for guarding changes.
func (s *Service) folderRecords(diskID string) []*core.Record {
	if diskID == "" {
		return nil
	}
	recs, err := s.app.FindAllRecords("folders", dbx.HashExp{"disk": diskID})
	if err != nil {
		return nil
	}
	return recs
}
