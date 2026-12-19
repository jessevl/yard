// @file folders.go
// @description Folders: a named path on one disk that Yard knows about. Apps, shares and backups point at folders, so moving or checking usage works across all three. This file is the registry: create (making the directory), rename, delete (the record only, never the data), and the view with where the folder is and whether its disk is mounted.
// Used by: internal/server (wiring), internal/shares and internal/backups (they hold relations to the `folders` collection).
//
// A folder's path is relative to its disk's mount point and never climbs out of it. The system disk holds folders only
// under srv/, so a folder can never be /etc or /home by accident.
package folders

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/disks"
	"yard/internal/hostfs"
)

// Collection is the PocketBase collection folders are stored in.
const Collection = "folders"

// Errors the API maps to status codes.
var (
	ErrNotFound = errors.New("no such folder")
	ErrInvalid  = errors.New("invalid request")
	ErrConflict = errors.New("not possible right now")
)

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
}

// OverlapError says a new place for a folder lies inside another recorded folder, or holds one. It is a conflict (errors.Is
// ErrConflict); callers that can tell the person what to do read Folder with errors.As.
type OverlapError struct {
	// Folder is the name of the folder that is in the way.
	Folder string
}

func (e *OverlapError) Error() string {
	return fmt.Sprintf("%s: This place overlaps the folder %q. Choose a place outside it, or remove that folder in Storage first (its files stay on the disk).", ErrConflict, e.Folder)
}

// Plain is what to tell a person about an error of this package: the sentence without the sentinel that only the API
// maps to a status ("not possible right now: …"). It ends in a full stop so a sentence can follow it.
func Plain(err error) string {
	msg := err.Error()
	for _, sentinel := range []error{ErrConflict, ErrInvalid, ErrNotFound} {
		msg = strings.TrimPrefix(msg, sentinel.Error()+": ")
	}
	if msg != "" && !strings.HasSuffix(msg, ".") {
		msg += "."
	}
	return msg
}

func (e *OverlapError) Is(target error) bool { return target == ErrConflict }

func conflict(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrConflict, fmt.Sprintf(format, a...))
}

// DiskSource is the disks service.
type DiskSource interface {
	Views() []disks.View
}

// SizeFunc measures a host path in bytes.
type SizeFunc func(ctx context.Context, hostPath string) (uint64, error)

// History keeps a folder's size over time.
type History interface {
	// Record stores a folder's size at a time.
	Record(ctx context.Context, folderID string, at time.Time, bytes uint64) error
	// Points reads the sizes over a named range ("30d", "1y"): unix seconds and bytes.
	Points(ctx context.Context, folderID, rng string, now time.Time) ([][2]float64, error)
}

// Options configure a Service.
type Options struct {
	FS   *hostfs.FS
	Apps disks.AppSource
	// Disks says which disks are mounted.
	Disks   DiskSource
	Size    SizeFunc // default: walk the directory through FS
	History History  // nil keeps no history
	Now     func() time.Time
	// MeasureEvery is how often sizes are measured and recorded; default 6 hours.
	MeasureEvery time.Duration
	// RetryFailedAfter is how long a path whose measurement failed waits before MeasureMissing tries it again; default 1 hour.
	RetryFailedAfter time.Duration
}

// How a size stands (View.State, AppPlace.State): measured has bytes; measuring is in a run now or in the queued full
// run; pending is waiting for the next run; failed means the last measurement failed (the error says why).
const (
	StateMeasured  = "measured"
	StateMeasuring = "measuring"
	StatePending   = "pending"
	StateFailed    = "failed"
)

// Service is the folders feature.
type Service struct {
	app  core.App
	opts Options

	mu        sync.Mutex
	sizes     map[string]measured // by absolute host path
	measuring bool
	// run serialises measurements: a full Measure waits for a MeasureMissing, which skips when a run is going.
	run sync.Mutex
	// inflight are the paths of the run in progress that have no result yet.
	inflight map[string]bool
	lastKick time.Time
	// marks are the disks' used space when their paths were last measured, by mount (moved.go).
	marks map[string]usedMark
	// bg counts the background runs Kick started, so tests can wait for them.
	bg sync.WaitGroup
}

type measured struct {
	bytes uint64
	at    time.Time
	err   string
}

// New returns a service. Call Run to measure sizes in the background.
func New(app core.App, opts Options) *Service {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.RetryFailedAfter <= 0 {
		opts.RetryFailedAfter = time.Hour
	}
	if opts.MeasureEvery <= 0 {
		opts.MeasureEvery = 6 * time.Hour
	}
	s := &Service{app: app, opts: opts, sizes: map[string]measured{}, marks: map[string]usedMark{}}
	if s.opts.Size == nil {
		s.opts.Size = s.walk
	}
	return s
}

// View is a folder as the API returns it.
type View struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	DiskID   string `json:"disk"`
	DiskName string `json:"diskName"`
	// Path is relative to the disk's mount point; Abs is where it is on the host.
	Path string `json:"path"`
	Abs  string `json:"abs"`
	// Available: the disk is mounted, so the folder can be used.
	Available  bool       `json:"available"`
	Bytes      *uint64    `json:"bytes"`
	MeasuredAt *time.Time `json:"measuredAt"`
	// State is measured, measuring, pending or failed (empty while the disk is not mounted); Error says why it failed.
	State string `json:"state,omitempty"`
	Error string `json:"error,omitempty"`
	// Apps are the apps with a bind mount inside this folder, or the folder inside their mount.
	Apps []string `json:"apps"`
}

var namePattern = func(s string) bool {
	return s != "" && len(s) <= 80 && strings.TrimSpace(s) == s && !strings.ContainsAny(s, "\x00\r\n/\\")
}

// CleanPath checks a folder path and returns it in its clean relative form.
func CleanPath(p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" || strings.ContainsRune(p, 0) {
		return "", invalid("Choose a folder path such as Media or photos/2024.")
	}
	if strings.HasPrefix(p, "/") {
		return "", invalid("The path is relative to the disk, so it cannot start with a slash.")
	}
	c := path.Clean(p)
	if c == "." || c == ".." || strings.HasPrefix(c, "../") {
		return "", invalid("The path cannot leave the disk.")
	}
	return c, nil
}

func (s *Service) diskOf(id string) (*core.Record, error) {
	rec, err := s.app.FindRecordById(disks.Collection, id)
	if err != nil {
		return nil, invalid("That disk is not known to Yard.")
	}
	return rec, nil
}

// HostPath is where a folder is on the host: its path under its disk's mount point. Shares, backups and the folder views
// all use it, so a folder means the same place everywhere.
func HostPath(mount, rel string) string { return abs(mount, rel) }

// abs is the folder's place on the host.
func abs(mount, rel string) string {
	if mount == "/" {
		return "/" + rel
	}
	return strings.TrimSuffix(mount, "/") + "/" + rel
}

// Input is a folder as the API accepts it.
type Input struct {
	Name string `json:"name"`
	Disk string `json:"disk"`
	Path string `json:"path"`
}

// Create registers a folder and makes its directory on the disk.
func (s *Service) Create(actor string, in Input) (View, error) {
	in.Name = strings.TrimSpace(in.Name)
	if !namePattern(in.Name) {
		return View{}, invalid("Give the folder a name of up to 80 characters, without slashes.")
	}
	rel, err := CleanPath(in.Path)
	if err != nil {
		return View{}, err
	}
	disk, err := s.diskOf(in.Disk)
	if err != nil {
		return View{}, err
	}
	switch disk.GetString("role") {
	case disks.RoleData, disks.RoleBackup:
	case disks.RoleSystem:
		if rel != "srv" && !strings.HasPrefix(rel, "srv/") {
			return View{}, invalid("On the system disk, folders live under srv/ (for example srv/data).")
		}
	default:
		return View{}, invalid("Folders can be on data, backup and system disks.")
	}
	mount := disk.GetString("mount")
	if mount == "" || !s.mounted(mount) {
		return View{}, conflict("The disk is not ready, so the folder cannot be made.")
	}
	if _, err := s.app.FindFirstRecordByData(Collection, "name", in.Name); err == nil {
		return View{}, conflict("A folder is already called %q.", in.Name)
	}
	if recs, _ := s.app.FindAllRecords(Collection, dbx.HashExp{"disk": disk.Id, "path": rel}); len(recs) > 0 {
		return View{}, conflict("%s is already a folder (%s).", rel, recs[0].GetString("name"))
	}
	// A folder inside another folder would count its bytes twice in the usage view.
	if other := s.overlap(disk.Id, rel); other != "" {
		return View{}, &OverlapError{Folder: other}
	}
	if _, err := s.opts.FS.MkdirAll(actor, abs(mount, rel), 0o755, nil); err != nil {
		return View{}, fmt.Errorf("create %s: %w", abs(mount, rel), err)
	}
	col, err := s.app.FindCachedCollectionByNameOrId(Collection)
	if err != nil {
		return View{}, err
	}
	rec := core.NewRecord(col)
	rec.Set("name", in.Name)
	rec.Set("disk", disk.Id)
	rec.Set("path", rel)
	if err := s.app.Save(rec); err != nil {
		return View{}, fmt.Errorf("save folder: %w", err)
	}
	return s.viewOf(rec, disk, nil), nil
}

// Ensure is Create for a caller that may run twice (an app's files folder at reinstall): a folder already recorded at
// this path on this disk is returned as it is, with created false, and its directory is made if it is gone. Only a
// folder this call recorded may be rolled back by the caller.
func (s *Service) Ensure(actor string, in Input) (View, bool, error) {
	rel, err := CleanPath(in.Path)
	if err != nil {
		return View{}, false, err
	}
	disk, err := s.diskOf(in.Disk)
	if err != nil {
		return View{}, false, err
	}
	if recs, _ := s.app.FindAllRecords(Collection, dbx.HashExp{"disk": disk.Id, "path": rel}); len(recs) > 0 {
		mount := disk.GetString("mount")
		if mount == "" || !s.mounted(mount) {
			return View{}, false, conflict("The disk is not ready, so the folder cannot be made.")
		}
		if _, err := s.opts.FS.MkdirAll(actor, abs(mount, rel), 0o755, nil); err != nil {
			return View{}, false, fmt.Errorf("create %s: %w", abs(mount, rel), err)
		}
		return s.viewOf(recs[0], disk, nil), false, nil
	}
	v, err := s.Create(actor, in)
	return v, err == nil, err
}

// overlap names a folder on the disk that contains rel or is inside it, or "".
func (s *Service) overlap(diskID, rel string) string {
	recs, _ := s.app.FindAllRecords(Collection, dbx.HashExp{"disk": diskID})
	for _, r := range recs {
		o := r.GetString("path")
		if strings.HasPrefix(rel, o+"/") || strings.HasPrefix(o, rel+"/") {
			return r.GetString("name")
		}
	}
	return ""
}

// mounted is true when the host's mount table has mount; the disks service decides what is attached, so a stat of
// the mount directory is not enough (an unmounted /mnt/data1 is an empty directory on the system disk).
func (s *Service) mounted(mount string) bool {
	if s.opts.Disks == nil {
		return false
	}
	for _, v := range s.opts.Disks.Views() {
		if v.Mounted && v.Mount == mount {
			return true
		}
	}
	return false
}

// Rename changes a folder's name. Its path stays: moving a folder is a change to where data lives.
func (s *Service) Rename(id, name string) (View, error) {
	rec, err := s.app.FindRecordById(Collection, id)
	if err != nil {
		return View{}, ErrNotFound
	}
	name = strings.TrimSpace(name)
	if !namePattern(name) {
		return View{}, invalid("Give the folder a name of up to 80 characters, without slashes.")
	}
	if other, err := s.app.FindFirstRecordByData(Collection, "name", name); err == nil && other.Id != id {
		return View{}, conflict("A folder is already called %q.", name)
	}
	rec.Set("name", name)
	if err := s.app.Save(rec); err != nil {
		return View{}, err
	}
	disk, _ := s.app.FindRecordById(disks.Collection, rec.GetString("disk"))
	return s.viewOf(rec, disk, nil), nil
}

// Delete forgets a folder. The directory and its files stay on the disk. A folder a share or backup still uses stays.
func (s *Service) Delete(id string) error {
	rec, err := s.app.FindRecordById(Collection, id)
	if err != nil {
		return ErrNotFound
	}
	if users := s.UsedBy(id); len(users) > 0 {
		return conflict("%s uses this folder. Remove that first.", users[0])
	}
	return s.app.Delete(rec)
}

// UsedBy names the shares and backups that point at a folder, as `the share "Family"`. A share holds the folder in its
// `folder` field; a backup holds it as an id in its sources (folderIds) and reads the path through the record, so a
// forgotten folder would silently leave the backup.
func (s *Service) UsedBy(id string) []string {
	var out []string
	if col, err := s.app.FindCollectionByNameOrId("shares"); err == nil && col.Fields.GetByName("folder") != nil {
		users, _ := s.app.FindAllRecords(col, dbx.HashExp{"folder": id})
		for _, u := range users {
			out = append(out, fmt.Sprintf("The share %q", u.GetString("name")))
		}
	}
	// The collection is missing until the backups feature is installed.
	if col, err := s.app.FindCollectionByNameOrId("backup_jobs"); err == nil && col.Fields.GetByName("sources") != nil {
		jobs, _ := s.app.FindAllRecords(col)
		for _, j := range jobs {
			var src struct {
				FolderIDs []string `json:"folderIds"`
			}
			if err := j.UnmarshalJSONField("sources", &src); err == nil && slices.Contains(src.FolderIDs, id) {
				out = append(out, fmt.Sprintf("The backup %q", j.GetString("name")))
			}
		}
	}
	return out
}

// List returns every folder with its disk and last measured size.
func (s *Service) List(ctx context.Context) ([]View, error) {
	recs, err := s.app.FindAllRecords(Collection)
	if err != nil {
		return nil, fmt.Errorf("read folders: %w", err)
	}
	apps := s.appMounts(ctx)
	out := make([]View, 0, len(recs))
	for _, r := range recs {
		disk, _ := s.app.FindRecordById(disks.Collection, r.GetString("disk"))
		out = append(out, s.viewOf(r, disk, apps))
	}
	sortViews(out)
	return out, nil
}

func (s *Service) viewOf(rec, disk *core.Record, apps []disks.AppMounts) View {
	v := View{ID: rec.Id, Name: rec.GetString("name"), DiskID: rec.GetString("disk"), Path: rec.GetString("path"), Apps: []string{}}
	if disk != nil {
		v.DiskName = disk.GetString("name")
		v.Abs = abs(disk.GetString("mount"), v.Path)
		v.Available = s.mounted(disk.GetString("mount"))
	}
	s.mu.Lock()
	if m, ok := s.sizes[v.Abs]; ok && m.err == "" {
		b, at := m.bytes, m.at
		v.Bytes, v.MeasuredAt = &b, &at
	}
	if v.Available {
		v.State, v.Error = s.state(v.Abs)
	}
	s.mu.Unlock()
	for _, a := range apps {
		for _, p := range a.Paths {
			if p == v.Abs || strings.HasPrefix(p, v.Abs+"/") || strings.HasPrefix(v.Abs, strings.TrimSuffix(p, "/")+"/") {
				v.Apps = append(v.Apps, a.Name)
				break
			}
		}
	}
	return v
}

func (s *Service) appMounts(ctx context.Context) []disks.AppMounts {
	if s.opts.Apps == nil {
		return nil
	}
	apps, err := s.opts.Apps.AppMounts(ctx)
	if err != nil {
		return nil
	}
	return apps
}

func sortViews(vs []View) {
	sort.Slice(vs, func(i, j int) bool { return strings.ToLower(vs[i].Name) < strings.ToLower(vs[j].Name) })
}
