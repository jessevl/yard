// @file service.go
// @description The moves service: what it needs from the rest of Yard (interfaces), the record store, the disk locks, the queue (one running move per disk) and the realtime topic.
// Used by: internal/server (wiring); api.go (routes); run.go (the state machine).
//
// A move is a record plus a goroutine that follows a systemd unit. The goroutine is only a follower: rsync runs in
// the unit and survives Yard, and on start Recover finds each unit again by name. The record holds everything needed to
// carry on (state, phase, the pass in flight and its log offset), never the goroutine.
package moves

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/routine"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/subscriptions"

	"yard/internal/audit"
	"yard/internal/auth"
	"yard/internal/compose"
	"yard/internal/confirm"
	"yard/internal/disks"
	"yard/internal/folders"
	"yard/internal/hostexec"
	"yard/internal/hostfs"
	"yard/internal/jobs"
	"yard/internal/sysbus"
)

// Errors the API maps to status codes.
var (
	ErrNotFound = errors.New("no such move")
	ErrInvalid  = errors.New("invalid request")
	ErrConflict = errors.New("not possible right now")
)

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
}

func conflict(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrConflict, fmt.Sprintf(format, a...))
}

// DiskSource is the disks service.
type DiskSource interface {
	Views() []disks.View
}

// FolderSource is the folders service.
type FolderSource interface {
	Get(id string) (folders.View, error)
	Ensure(actor string, in folders.Input) (folders.View, bool, error)
	Repoint(id, diskID, path string) (folders.View, error)
	UsedBy(id string) []string
	// List returns every folder, so a move can tell what else lies on the paths it moves.
	List(ctx context.Context) ([]folders.View, error)
}

// Bind is one bind mount of an app: where it comes from on the host and where it lands in a service's container.
type Bind struct {
	Service string
	Target  string
	Source  string
	// Files is true when the app's yard.files label names Target: bulk files, which an app-files move carries, not state.
	Files bool
	// ReadOnly is true when the app mounts the folder read-only, which a rewrite of the mount must keep.
	ReadOnly bool
}

// Apps is what a move does to an app: read its mounts and compose file, stop it, recreate it, ask if it is healthy.
type Apps interface {
	Name(ctx context.Context, slug string) (string, error)
	Binds(ctx context.Context, slug string) ([]Bind, error)
	Compose(slug string) (string, error)
	// Splits says which of the app's files paths still sit inside another bind of the given compose text (its files are
	// in ./data). Empty for any other app.
	Splits(slug, text string) []compose.FilesSplit
	WriteCompose(actor, slug, text string) error
	Stop(ctx context.Context, slug string) error
	Start(ctx context.Context, slug string) error
	Recreate(ctx context.Context, slug, actor string) error
	// Healthy says whether every container runs without a failing check; why names the first that does not.
	Healthy(ctx context.Context, slug string) (ok bool, why string, err error)
}

// Options configure a Service.
type Options struct {
	// Exec runs the plan's dry runs and starts units (hostexec, production: nsenter).
	Exec hostexec.Runner
	// Jobs runs the rsync install; nil only in tests that do not install.
	Jobs  *jobs.Runner
	Bus   sysbus.Bus
	FS    *hostfs.FS
	Disks DiskSource
	// Folders and Apps may be nil in tests of the kinds that do not use them.
	Folders FolderSource
	Apps    Apps
	// AppMounts says which apps bind which host paths, so a folder move can refuse while an app uses the folder.
	AppMounts disks.AppSource
	Confirm   *confirm.Store
	// OnSwitched is called after a folder record was pointed at its new place (shares rebuild their config).
	OnSwitched func(ctx context.Context, folderID string)
	// OnFinished is called when a move ended as done, so the new place gets measured. Nil does nothing.
	OnFinished func()
	// Dir is Yard's data directory (YARD_DATA); logs are Dir/moves/<id>/log. It must be the same path on the host.
	Dir string
	Now func() time.Time
	// Tick is how often a running move looks at its unit and log; ProgressEvery is how often progress is stored.
	Tick          time.Duration
	ProgressEvery time.Duration
	// DiskWait is how long a move found again after Yard restarted waits for the disk list before it pauses for an unmounted disk.
	DiskWait time.Duration
	// HealthWait is how long the switch waits for an app to be healthy; Sleep waits between polls (tests make it instant).
	HealthWait time.Duration
	Sleep      func(ctx context.Context, d time.Duration) error
}

// Service is the moves feature.
type Service struct {
	app  core.App
	opts Options

	mu     sync.Mutex
	jobs   map[string]*job // moves with a follower, by id
	wg     sync.WaitGroup
	closed bool
}

// New returns a service. Call Recover once Yard serves.
func New(app core.App, opts Options) *Service {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Tick <= 0 {
		opts.Tick = 2 * time.Second
	}
	if opts.ProgressEvery <= 0 {
		opts.ProgressEvery = 5 * time.Second
	}
	if opts.DiskWait <= 0 {
		opts.DiskWait = 30 * time.Second
	}
	if opts.HealthWait <= 0 {
		opts.HealthWait = 3 * time.Minute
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
	if opts.Dir == "" {
		opts.Dir = filepath.Dir(hostexec.MovesDir)
	}
	return &Service{app: app, opts: opts, jobs: map[string]*job{}}
}

func (s *Service) logDir(id string) string  { return filepath.Join(s.opts.Dir, "moves", id) }
func (s *Service) logPath(id string) string { return filepath.Join(s.logDir(id), "log") }

// record finds a move's record.
func (s *Service) record(id string) (*core.Record, error) {
	rec, err := s.app.FindRecordById(Collection, id)
	if err != nil {
		return nil, ErrNotFound
	}
	return rec, nil
}

// Get returns one move.
func (s *Service) Get(id string) (Move, error) {
	rec, err := s.record(id)
	if err != nil {
		return Move{}, err
	}
	return moveOf(rec), nil
}

// List returns the moves, newest first. A plan nobody started and that has expired is dropped here.
func (s *Service) List() ([]Move, error) {
	recs, err := s.app.FindAllRecords(Collection)
	if err != nil {
		return nil, fmt.Errorf("read moves: %w", err)
	}
	out := make([]Move, 0, len(recs))
	for _, r := range recs {
		m := moveOf(r)
		if m.State == StatePlanned && (m.Plan == nil || s.opts.Now().After(m.Plan.Expires.Add(PlanTTL))) {
			_ = s.app.Delete(r)
			continue
		}
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Created.After(out[j].Created) })
	return out, nil
}

// Busy names the move that holds a disk, as a plain sentence, or returns "" when none does. It is disks.Options.Busy.
func (s *Service) Busy(serial string) string {
	if serial == "" {
		return ""
	}
	recs, err := s.app.FindAllRecords(Collection, dbx.NewExp("state IN ('queued','running','verifying','switching')"))
	if err != nil {
		return ""
	}
	// A move that holds the disk now is the one to name; a queued one is named only when none runs.
	var queued *Move
	for _, r := range recs {
		if r.GetString("sourceDisk") != serial && r.GetString("destDisk") != serial {
			continue
		}
		m := moveOf(r)
		if m.State != StateQueued {
			return s.busyMessage(m)
		}
		if queued == nil {
			queued = &m
		}
	}
	if queued != nil {
		return s.busyMessage(*queued)
	}
	return ""
}

func (s *Service) busyMessage(m Move) string {
	return fmt.Sprintf("A move is using this disk (%s). Wait for it to finish, or cancel it first.", s.describe(m))
}

// describe is the move in a few words: "Photos to data2".
func (s *Service) describe(m Move) string {
	what := confirmName(m.Sources)
	if what == "" {
		what = m.Kind
	}
	to := m.DestDisk
	for _, v := range s.opts.Disks.Views() {
		if v.Serial == m.DestDisk && v.Name != "" {
			to = v.Name
		}
	}
	return what + " to " + to
}

// diskOfPath finds the recorded, mounted disk a host path is on: the longest mount point that holds it.
func (s *Service) diskOfPath(p string) (disks.View, bool) {
	var best disks.View
	found := false
	// A path under /srv/yard/apps is on the disk it is bound from, not on the system disk that holds the empty folder under it.
	if within(p, disks.AppsDir) {
		for _, v := range s.opts.Disks.Views() {
			if v.AppsBound && v.ID != "" && v.Mounted && v.Mount != "" {
				return v, true
			}
		}
	}
	for _, v := range s.opts.Disks.Views() {
		if v.ID == "" || !v.Mounted || v.Mount == "" || v.Role == disks.RoleIgnored {
			continue
		}
		if within(p, v.Mount) && (!found || len(v.Mount) > len(best.Mount)) {
			best, found = v, true
		}
	}
	return best, found
}

// boundDisk is the disk /srv/yard/apps comes from, if it is bound.
func (s *Service) boundDisk() (disks.View, bool) {
	for _, v := range s.opts.Disks.Views() {
		if v.AppsBound && v.ID != "" {
			return v, true
		}
	}
	return disks.View{}, false
}

// noSystemWhileBound is the refusal of a move onto the system disk's /srv/yard/apps while that folder is another disk's: the
// destination would be the source. The way out is to move to a third disk, or to remove the apps and take the Apps use away.
func (s *Service) noSystemWhileBound(dst disks.View) error {
	if b, ok := s.boundDisk(); ok && dst.Role == disks.RoleSystem {
		return conflict("/srv/yard/apps comes from %s, so nothing can move to the system disk's apps folder while it is. Move it to another Apps disk, or take the Apps use away from %s once no app is installed.", b.Name, b.Name)
	}
	return nil
}

func (s *Service) diskBySerial(serial string) (disks.View, bool) {
	for _, v := range s.opts.Disks.Views() {
		if v.Serial == serial && v.ID != "" {
			return v, true
		}
	}
	return disks.View{}, false
}

// within reports whether p is dir or below it.
func within(p, dir string) bool {
	d := strings.TrimSuffix(path.Clean(dir), "/")
	p = path.Clean(p)
	return d == "" || p == d || strings.HasPrefix(p, d+"/")
}

// auditMove writes one audit record for a move. A failed write is logged, never swallowed.
func (s *Service) auditMove(actor, ip, action, id string, detail map[string]any) {
	if actor == "" {
		actor = "system"
	}
	if err := audit.Log(s.app, audit.Entry{Actor: actor, Action: action, Target: "move:" + id, IP: ip, Detail: detail}); err != nil {
		s.app.Logger().Error("audit write failed", "action", action, "error", err)
	}
}

// publish sends a move to admins subscribed to Topic. Custom topics carry no access rules, so the check happens here.
func (s *Service) publish(m Move) {
	clients := s.app.SubscriptionsBroker().Clients()
	if len(clients) == 0 {
		return
	}
	data, err := json.Marshal(m)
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

// save stores a record and tells watchers.
func (s *Service) save(rec *core.Record) error {
	if err := s.app.Save(rec); err != nil {
		return fmt.Errorf("save move: %w", err)
	}
	s.publish(moveOf(rec))
	return nil
}

// Close stops following moves. Their units keep running: that is the point.
func (s *Service) Close() {
	s.mu.Lock()
	s.closed = true
	for _, j := range s.jobs {
		j.detach()
	}
	s.mu.Unlock()
	s.wg.Wait()
}

func fileSize(p string) int64 {
	if fi, err := os.Stat(p); err == nil {
		return fi.Size()
	}
	return 0
}

func newRecord(col *core.Collection) *core.Record { return core.NewRecord(col) }

func foldersInput(name, diskID, rel string) folders.Input {
	return folders.Input{Name: name, Disk: diskID, Path: rel}
}

// mkdirLog makes a move's log directory. It is Yard's own state, under its data directory.
func mkdirLog(dir string) error { return os.MkdirAll(dir, 0o755) }

func verifyArgs(p Pair, checksum bool) []string { return hostexec.VerifyArgs(p.Src, p.Dst, checksum) }
