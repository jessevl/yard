// @file service.go
// @description The shares and their access: validation, create, update, delete, and the views the screen shows with connection paths, sizes and flags. Every change ends in Reconcile (reconcile.go), which makes Samba match.
// Used by: the endpoints in api.go and internal/server (wiring).
//
// Rules enforced here, not only in the UI, because a share decides who can read a folder of the box:
//   - names are SMB-safe and unique ignoring case; guests are off unless asked for;
//   - a share points at a folder Yard knows, never at a typed path;
//   - Time Machine shares have no guests and no recycle bin;
//   - every person in the access list exists, once, with read or write.
package shares

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/audit"
	"yard/internal/hostexec"
	"yard/internal/hostfs"
	"yard/internal/jobs"
	"yard/internal/sysbus"
)

// Sentinel errors, so handlers can pick a status code.
var (
	// ErrInvalid: the input breaks a rule above.
	ErrInvalid = errors.New("invalid share")
	// ErrConflict: another share already has the name.
	ErrConflict = errors.New("name already in use")
	// ErrNotFound: no such share.
	ErrNotFound = errors.New("share not found")
)

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, args...))
}

// Access levels.
const (
	LevelRead  = "read"
	LevelWrite = "write"
)

// AccessInput gives one person access.
type AccessInput struct {
	// User is the person's id (users collection).
	User  string `json:"user"`
	Level string `json:"level"`
}

// Input is a share as the API accepts it.
type Input struct {
	Name   string `json:"name"`
	Folder string `json:"folder"`
	Guests bool   `json:"guests"`
	// RecycleDays keeps deleted files this long; 0 turns the recycle bin off.
	RecycleDays int  `json:"recycleDays"`
	Browseable  bool `json:"browseable"`
	TimeMachine bool `json:"timeMachine"`
	// TMQuotaGB is the Time Machine size limit in GB; 0 means none.
	TMQuotaGB int           `json:"tmQuotaGB"`
	Access    []AccessInput `json:"access"`
}

// AccessView is one person's access as the screen shows it.
type AccessView struct {
	User      string `json:"user"`
	LinuxName string `json:"linuxName"`
	Level     string `json:"level"`
	// Samba is the state of this person's Samba user; the person is left out of the Samba settings until it is ok.
	Samba string `json:"samba"`
	// SambaName is the user name Samba knows the person by (the hidden share account); never sent to the browser.
	SambaName string `json:"-"`
}

// Paths are the connection paths people type.
type Paths struct {
	Windows string `json:"windows"`
	Mac     string `json:"mac"`
}

// View is a share as the API returns it.
type View struct {
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	Folder      string       `json:"folder"`
	FolderName  string       `json:"folderName"`
	FolderPath  string       `json:"folderPath"`
	Guests      bool         `json:"guests"`
	RecycleDays int          `json:"recycleDays"`
	Browseable  bool         `json:"browseable"`
	TimeMachine bool         `json:"timeMachine"`
	TMQuotaGB   int          `json:"tmQuotaGB"`
	Access      []AccessView `json:"access"`
	Paths       Paths        `json:"paths"`
	// SizeBytes is the folder's size, nil until it was measured.
	SizeBytes *int64 `json:"sizeBytes"`
	// Flags are the short facts the list shows: "guests", "recycle", "timeMachine", "hidden".
	Flags []string `json:"flags"`
	// Permissions is "ok" when the share folder belongs to the share account, "needsFix" when someone else owns it so
	// people with Read and write could not save (the person can choose "Make it writable"), and "" when it does not matter.
	Permissions string `json:"permissions"`
	// Problem says why the share is not served ("" while it is): its folder is gone.
	Problem string `json:"problem"`
}

// Files is the part of hostfs the service uses.
type Files interface {
	ReadFile(hostPath string) ([]byte, error)
	WriteFile(actor, hostPath string, data []byte, mode fs.FileMode, owner *hostfs.Owner) error
	SetBlock(actor, hostPath string, lines []string) (bool, error)
	MkdirAll(actor, hostPath string, mode fs.FileMode, owner *hostfs.Owner) (bool, error)
	Remove(actor, hostPath string) error
	Resolve(hostPath string) (string, error)
	OwnerOf(hostPath string) (owner hostfs.Owner, ok bool, err error)
	Own(actor, hostPath string, owner hostfs.Owner, add fs.FileMode) (bool, error)
	OwnTree(ctx context.Context, actor, hostPath string, owner hostfs.Owner, addDir, addFile fs.FileMode) (hostfs.OwnResult, error)
}

// Starter runs a long job (jobs.Runner in production).
type Starter interface {
	Start(actor, kind, resource string, fn jobs.Func) (*jobs.Job, error)
}

// Options are the Service's collaborators. Exec, Bus, Files, Jobs, Folders and HostName are required.
type Options struct {
	Exec    hostexec.Runner
	Bus     sysbus.Bus
	Files   Files
	Jobs    Starter
	Folders Folders
	// People tells who exists and whether their Samba user works; nil reads the users collection and trusts everyone.
	People PeopleSource
	// HostName returns the box's host name (sysbus.Hostname).
	HostName func(ctx context.Context) (string, error)
	// Interfaces returns the network interfaces smbd may bind to; nil uses LANInterfaces.
	Interfaces func() []string
	// Hosts are the CIDR ranges allowed to connect; the server passes the home and tailnet ranges.
	Hosts []string
	// HostsFunc, when set, is read at every reconcile instead of Hosts (the home prefixes change while Yard runs).
	HostsFunc func() []string
	// Sizer measures a folder; nil walks it through Files.
	Sizer Sizer
	// OnReady runs after Samba was installed, to apply the shares without waiting for the next tick.
	OnReady func()
	Now     func() time.Time
}

// Service owns the shares.
type Service struct {
	app  core.App
	opts Options

	mu    sync.Mutex // serialises Reconcile
	state state      // guarded by stateMu
	// stateMu guards state and sizes.
	stateMu sync.RWMutex
	sizes   map[string]sizeEntry
}

// New returns a Service.
func New(app core.App, opts Options) *Service {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Interfaces == nil {
		opts.Interfaces = LANInterfaces
	}
	if opts.Sizer == nil {
		opts.Sizer = walkSizer(opts.Files)
	}
	return &Service{app: app, opts: opts, sizes: map[string]sizeEntry{}}
}

func (in Input) normalize() Input {
	in.Name = strings.TrimSpace(in.Name)
	in.Folder = strings.TrimSpace(in.Folder)
	return in
}

type lookups struct {
	folders map[string]Folder
	people  map[string]Person
}

func (s *Service) lookups(ctx context.Context) (lookups, error) {
	l := lookups{folders: map[string]Folder{}, people: map[string]Person{}}
	folders, err := s.opts.Folders.List(ctx)
	if err != nil {
		return l, err
	}
	for _, f := range folders {
		l.folders[f.ID] = f
	}
	ps, err := s.people(ctx)
	if err != nil {
		return l, err
	}
	for _, p := range ps {
		l.people[p.ID] = p
	}
	return l, nil
}

// validate checks in against the rules in the file header. exceptID is the share being edited.
func (s *Service) validate(in Input, l lookups, exceptID string) error {
	if err := ValidShareName(in.Name); err != nil {
		return invalid("%v", err)
	}
	folder, ok := l.folders[in.Folder]
	if !ok {
		return invalid("pick one of the folders Yard knows")
	}
	if err := ValidHostPath(folder.Path); err != nil {
		return invalid("%v", err)
	}
	if in.RecycleDays < 0 || in.RecycleDays > 3650 {
		return invalid("the recycle bin keeps files 0 to 3650 days")
	}
	if in.TMQuotaGB < 0 || in.TMQuotaGB > 1_000_000 {
		return invalid("the Time Machine limit is 0 to 1000000 GB")
	}
	if in.TimeMachine && in.Guests {
		return invalid("a Time Machine share cannot allow guests")
	}
	if in.TimeMachine && in.RecycleDays > 0 {
		return invalid("a Time Machine share has no recycle bin")
	}
	if !in.TimeMachine && in.TMQuotaGB != 0 {
		return invalid("a size limit needs Time Machine")
	}
	seen := map[string]bool{}
	for _, a := range in.Access {
		if _, ok := l.people[a.User]; !ok {
			return invalid("person %q does not exist", a.User)
		}
		if a.Level != LevelRead && a.Level != LevelWrite {
			return invalid("access is read or write")
		}
		if seen[a.User] {
			return invalid("a person is listed twice")
		}
		seen[a.User] = true
	}
	taken, err := s.nameTaken(in.Name, exceptID)
	if err != nil {
		return err
	}
	if taken {
		return fmt.Errorf("%w: %s", ErrConflict, in.Name)
	}
	return nil
}

func (s *Service) nameTaken(name, exceptID string) (bool, error) {
	recs, err := s.app.FindAllRecords("shares")
	if err != nil {
		return false, fmt.Errorf("list shares: %w", err)
	}
	for _, r := range recs {
		if r.Id != exceptID && strings.EqualFold(r.GetString("name"), name) {
			return true, nil
		}
	}
	return false, nil
}

func (s *Service) accessOf(shareID string) ([]*core.Record, error) {
	return s.app.FindRecordsByFilter("share_access", "share = {:s}", "", 0, 0, map[string]any{"s": shareID})
}

func (s *Service) view(rec *core.Record, access []*core.Record, l lookups, host string) View {
	v := View{
		ID: rec.Id, Name: rec.GetString("name"), Folder: rec.GetString("folder"),
		Guests: rec.GetBool("guests"), RecycleDays: rec.GetInt("recycleDays"), Browseable: rec.GetBool("browseable"),
		TimeMachine: rec.GetBool("timeMachine"), TMQuotaGB: rec.GetInt("tmQuotaGB"), Access: []AccessView{}, Flags: []string{},
	}
	for _, a := range access {
		p, ok := l.people[a.GetString("user")]
		if !ok {
			continue
		}
		v.Access = append(v.Access, AccessView{User: p.ID, LinuxName: p.LinuxName, Level: a.GetString("level"), Samba: p.Samba, SambaName: p.sambaName()})
	}
	slices.SortFunc(v.Access, func(a, b AccessView) int { return strings.Compare(a.LinuxName, b.LinuxName) })
	if f, ok := l.folders[v.Folder]; ok {
		v.FolderName, v.FolderPath = f.Name, f.Path
		writers := false
		for _, a := range v.Access {
			writers = writers || a.Level == LevelWrite
		}
		v.Permissions = s.permissionState(f.Path, writers)
		v.SizeBytes = s.size(f)
	} else {
		v.Problem = "The folder this share points at is gone."
	}
	if host != "" {
		v.Paths = Paths{Windows: `\\` + host + `\` + v.Name, Mac: "smb://" + host + ".local/" + url.PathEscape(v.Name)}
	}
	if v.Guests {
		v.Flags = append(v.Flags, "guests")
	}
	if v.RecycleDays > 0 {
		v.Flags = append(v.Flags, "recycle")
	}
	if v.TimeMachine {
		v.Flags = append(v.Flags, "timeMachine")
	}
	if !v.Browseable {
		v.Flags = append(v.Flags, "hidden")
	}
	return v
}

// List returns every share, ordered by name.
func (s *Service) List(ctx context.Context) ([]View, error) {
	recs, err := s.app.FindRecordsByFilter("shares", "id != ''", "name", 0, 0)
	if err != nil {
		return nil, fmt.Errorf("list shares: %w", err)
	}
	l, err := s.lookups(ctx)
	if err != nil {
		return nil, err
	}
	host, _ := s.opts.HostName(ctx)
	out := make([]View, 0, len(recs))
	for _, r := range recs {
		access, err := s.accessOf(r.Id)
		if err != nil {
			return nil, fmt.Errorf("list access: %w", err)
		}
		out = append(out, s.view(r, access, l, host))
	}
	slices.SortFunc(out, func(a, b View) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return out, nil
}

// Get returns one share.
func (s *Service) Get(ctx context.Context, id string) (View, error) {
	rec, err := s.app.FindRecordById("shares", id)
	if err != nil {
		return View{}, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	l, err := s.lookups(ctx)
	if err != nil {
		return View{}, err
	}
	access, err := s.accessOf(rec.Id)
	if err != nil {
		return View{}, err
	}
	host, _ := s.opts.HostName(ctx)
	return s.view(rec, access, l, host), nil
}

func applyInput(rec *core.Record, in Input) {
	rec.Set("name", in.Name)
	rec.Set("folder", in.Folder)
	rec.Set("guests", in.Guests)
	rec.Set("recycleDays", in.RecycleDays)
	rec.Set("browseable", in.Browseable)
	rec.Set("timeMachine", in.TimeMachine)
	rec.Set("tmQuotaGB", in.TMQuotaGB)
}

// save writes the share and replaces its access rows in one transaction.
func (s *Service) save(rec *core.Record, in Input) error {
	return s.app.RunInTransaction(func(tx core.App) error {
		applyInput(rec, in)
		if err := tx.Save(rec); err != nil {
			return fmt.Errorf("save share: %w", err)
		}
		old, err := tx.FindRecordsByFilter("share_access", "share = {:s}", "", 0, 0, map[string]any{"s": rec.Id})
		if err != nil {
			return fmt.Errorf("read access: %w", err)
		}
		for _, o := range old {
			if err := tx.Delete(o); err != nil {
				return fmt.Errorf("clear access: %w", err)
			}
		}
		col, err := tx.FindCollectionByNameOrId("share_access")
		if err != nil {
			return err
		}
		for _, a := range in.Access {
			r := core.NewRecord(col)
			r.Set("share", rec.Id)
			r.Set("user", a.User)
			r.Set("level", a.Level)
			if err := tx.Save(r); err != nil {
				return fmt.Errorf("save access: %w", err)
			}
		}
		return nil
	})
}

// Create validates and saves a share, then makes Samba match. The share is kept when Samba cannot be updated (not
// installed yet, a failed check): the returned error says so, together with the saved view.
func (s *Service) Create(ctx context.Context, actor string, in Input) (View, error) {
	in = in.normalize()
	l, err := s.lookups(ctx)
	if err != nil {
		return View{}, err
	}
	if err := s.validate(in, l, ""); err != nil {
		return View{}, err
	}
	col, err := s.app.FindCollectionByNameOrId("shares")
	if err != nil {
		return View{}, err
	}
	rec := core.NewRecord(col)
	if err := s.save(rec, in); err != nil {
		return View{}, err
	}
	s.logAudit(actor, "share.create", in.Name)
	v, _ := s.Get(ctx, rec.Id)
	return v, s.Reconcile(ctx, actor)
}

// Update replaces a share.
func (s *Service) Update(ctx context.Context, actor, id string, in Input) (View, error) {
	in = in.normalize()
	rec, err := s.app.FindRecordById("shares", id)
	if err != nil {
		return View{}, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	l, err := s.lookups(ctx)
	if err != nil {
		return View{}, err
	}
	if err := s.validate(in, l, id); err != nil {
		return View{}, err
	}
	if err := s.save(rec, in); err != nil {
		return View{}, err
	}
	s.logAudit(actor, "share.update", in.Name)
	v, _ := s.Get(ctx, id)
	return v, s.Reconcile(ctx, actor)
}

// Delete removes the share, never its files, and makes Samba match.
func (s *Service) Delete(ctx context.Context, actor, id string) error {
	rec, err := s.app.FindRecordById("shares", id)
	if err != nil {
		return fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	name := rec.GetString("name")
	if err := s.app.Delete(rec); err != nil {
		return fmt.Errorf("delete share: %w", err)
	}
	s.logAudit(actor, "share.delete", name)
	return s.Reconcile(ctx, actor)
}

func (s *Service) logAudit(actor, action, target string) {
	if err := audit.Log(s.app, audit.Entry{Actor: actor, Action: action, Target: target}); err != nil {
		s.app.Logger().Error("audit write failed", "action", action, "error", err)
	}
}
