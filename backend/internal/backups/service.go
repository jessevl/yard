// @file service.go
// @description The backups service: its dependencies, the paths it uses and small helpers shared by destinations, jobs, runs and restores.
// Used by: internal/server (wiring), api.go, the scheduler, the update flow (BackupHook).
//
// Everything that touches the box goes through a gateway: restic and docker compose through the local runner,
// container exec through the Execer, files under /host only through restic. Yard's own state under /srv/yard (staging
// dumps, the restic cache, temporary key files) is written directly, as the jobs package does for its logs.
package backups

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"yard/internal/diskguard"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/docker"
	"yard/internal/hostexec"
	"yard/internal/hostfs"
	"yard/internal/jobs"
	"yard/internal/notify"
	"yard/internal/secrets"
)

// Collections, as migration 017 creates them.
const (
	ColDestinations = "destinations"
	ColJobs         = "backup_jobs"
	ColRuns         = "backup_runs"
	ColIgnored      = "backup_ignored"
	ColState        = "backup_state"
)

// StatusCancelled is a run a person stopped.
const StatusCancelled = "cancelled"

// Job kinds in the jobs table.
const (
	KindRun     = "backup.run"
	KindRestore = "backup.restore"
	KindCheck   = "backup.check"
)

// ExecOptions, ExecResult and Execer are internal/docker's exec without a terminal (its streams stay separate and
// unmodified, which a database dump needs). Tests use a fake.
type (
	ExecOptions = docker.ExecOptions
	ExecResult  = docker.ExecResult
	Execer      = docker.Executor
)

// Disk is a backup disk (role=backup) that is connected and mounted.
type Disk struct {
	Serial string `json:"serial"`
	Label  string `json:"label"`
	Model  string `json:"model"`
	// Mount is the host path the disk is mounted at.
	Mount     string `json:"mount"`
	SizeBytes int64  `json:"sizeBytes"`
	FreeBytes int64  `json:"freeBytes"`
}

// DiskSource lists the disks Storage marks as backup disks. Connected is false for a known disk that is unplugged; those
// are still listed (with an empty Mount) so a destination can say which disk it is waiting for.
type DiskSource interface {
	BackupDisks(ctx context.Context) ([]Disk, error)
}

// Notifier sends a notification; *notify.Service implements it.
type Notifier interface {
	Enqueue(notify.Message)
}

// Options configure a Service.
type Options struct {
	App    core.App
	Local  hostexec.Runner
	Docker docker.Engine
	Exec   Execer
	Box    *secrets.Box
	Jobs   *jobs.Runner
	Disks  DiskSource
	// DiskGuard names the unmounted disks that hold an app's data; a restore is refused (409) while any is missing, or
	// it would write the app's files into the empty mount point on the system disk. Nil means no check.
	DiskGuard diskguard.Func
	// Folders lists the folders Storage knows; nil means none.
	Folders FolderSource
	// DataRoot is Yard's state directory, /srv/yard.
	DataRoot string
	// HostRoot is where the host's root is mounted, /host.
	HostRoot string
	// AppsDir is where app directories live; default /srv/yard/apps.
	AppsDir  string
	Notifier Notifier
	// Local time source for tests.
	Now func() time.Time
	// Exists reports whether a path exists as this container sees it; default os.Stat. Tests replace it.
	Exists func(path string) bool
	// RetryWait is the pause between tries to load a dump into a database that is still starting; default 3 seconds.
	RetryWait time.Duration
	// RecoveryDir is where the first-run restore stages a settings backup (see recover.go); default <DataRoot>/restore-pending.
	RecoveryDir string
	// SecretKeyFile is the path of secret.key, replaced when a settings backup is restored on a new box.
	SecretKeyFile string
	// Restart asks Yard to exit so the container restarts into restored state; nil means the person restarts it.
	Restart func()
	// History keeps each destination's stored size over time; nil keeps none.
	History History
	// HostFS places the files of a restore by name under the target folder (names.go); nil turns that restore off.
	HostFS *hostfs.FS
	// FreeBytes reports the free space of the filesystem at a path, for the scratch folder; default statfs.
	FreeBytes func(path string) (uint64, error)
	// BeforeStart runs before a restored app is started, so the suite can make the networks its restored compose file
	// names (Compass's). Nil does nothing.
	BeforeStart func(ctx context.Context, slug string)
	// Suite reaches the suite apps Yard manages, for "Back into <app>" (intoapp.go); nil turns that choice off.
	Suite SuiteApps
}

// Service is the backups feature.
type Service struct {
	o      Options
	restic Restic
	// usbSeen is the last known state of each USB destination (realtime.go).
	usbMu   sync.Mutex
	usbSeen map[string]bool
	// cacheMax bounds the cache of indexes (namecache.go); tests lower it.
	cacheMax int64
	// tickets are the one-time download links (downloads.go).
	tickets ticketBox
}

// New returns a service with defaults filled in.
func New(o Options) *Service {
	if o.DataRoot == "" {
		o.DataRoot = "/srv/yard"
	}
	o.DataRoot = filepath.ToSlash(o.DataRoot)
	if o.HostRoot == "" {
		o.HostRoot = "/host"
	}
	if o.AppsDir == "" {
		o.AppsDir = docker.AppsDir
	}
	o.AppsDir = filepath.ToSlash(o.AppsDir)
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Exists == nil {
		o.Exists = func(p string) bool { _, err := os.Stat(p); return err == nil }
	}
	if o.Disks == nil {
		o.Disks = noDisks{}
	}
	if o.FreeBytes == nil {
		o.FreeBytes = freeBytes
	}
	if o.RecoveryDir == "" {
		o.RecoveryDir = filepath.Join(o.DataRoot, "restore-pending")
	}
	s := &Service{o: o, restic: Restic{Run: o.Local, CacheDir: filepath.Join(o.DataRoot, "backup-cache", "restic")}, cacheMax: CacheMaxBytes}
	s.WatchRecords()
	return s
}

type noDisks struct{}

func (noDisks) BackupDisks(context.Context) ([]Disk, error) { return nil, nil }

// stagingDir is where database dumps of an app are written before the snapshot picks them up.
func (s *Service) stagingDir(slug string) string {
	return filepath.ToSlash(filepath.Join(s.o.DataRoot, "backup-cache", "staging", slug))
}

// hostPath maps a host path to where this container sees it: /srv/yard is mounted at the same path, everything
// else is under /host.
func (s *Service) hostPath(p string) string {
	p = filepath.ToSlash(filepath.Clean(p))
	if p == s.o.DataRoot || strings.HasPrefix(p, s.o.DataRoot+"/") {
		return p
	}
	return filepath.ToSlash(filepath.Join(s.o.HostRoot, p))
}

// hostPathBack is the inverse of hostPath, for showing a snapshot's paths as the box knows them.
func (s *Service) hostPathBack(p string) string {
	if p == s.o.HostRoot {
		return "/"
	}
	if strings.HasPrefix(p, s.o.HostRoot+"/") {
		return strings.TrimPrefix(p, s.o.HostRoot)
	}
	return p
}

// ErrNotFound: no such destination, job, run, app or snapshot.
var ErrNotFound = errors.New("not found")

// Invalid is an error in what the person sent, with a message fit to show.
type Invalid struct{ Msg string }

func (e *Invalid) Error() string { return e.Msg }

func invalid(format string, args ...any) error { return &Invalid{Msg: fmt.Sprintf(format, args...)} }

func (s *Service) actorFor(actor string) string {
	if actor == "" {
		return "system"
	}
	return actor
}
