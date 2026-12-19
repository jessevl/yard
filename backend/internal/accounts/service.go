// @file service.go
// @description People: a person is a Yard record first. Linux is involved only when needed: a hidden share account for Samba when the person has a share, and a real login user for admins who are given one. The Service holds the gateways and the lock that serialises account changes, and builds the views the API and the shares package read.
// Used by: internal/server (wiring), internal/shares through the PeopleSource interface.
//
// The places an account lives are changed in a fixed order (Linux login, Samba, then Yard's record) from the same
// plaintext inside one request, and the plaintext is dropped when the request ends. When a step fails, the steps that
// already ran are reported (Problem.Steps) and nothing is undone: undoing a created user would need `userdel`, which
// only runs after a typed confirmation, and a half-made account is safe (it has no password, so it can't sign in).
// When a change has no plaintext (a share given later, a login switched on), the Linux or Samba password waits
// (linuxPending, smbPending) and is set at the person's next sign-in or password change.
package accounts

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"sync"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/audit"
	"yard/internal/auth"
	"yard/internal/confirm"
	"yard/internal/hostexec"
	"yard/internal/hostfs"
)

// SignIn is what the Service needs from the sign-in service (internal/auth.Service implements it).
type SignIn interface {
	CheckCode(user *core.Record, code string) bool
	CheckSealedCode(sealed, code string) (int64, bool)
	SealSecret(secret string) (string, error)
	RevokeUserSessions(userID string) (int, error)
	DeleteUserSessions(userID string) error
}

// Options connect the Service to the host and to sign-in.
type Options struct {
	Exec    hostexec.Runner
	FS      *hostfs.FS
	Confirm *confirm.Store
	SignIn  SignIn
	Now     func() time.Time
	// NoChown skips giving SSH files to their owner, for hosts whose files cannot be chowned (tests, Windows).
	NoChown bool
	// HostName labels the authenticator entry ("orchard.local"); empty uses "Yard".
	HostName func() string
}

// Service manages people.
type Service struct {
	app     core.App
	host    hostOps
	confirm *confirm.Store
	signin  SignIn
	now     func() time.Time
	label   func() string
	// onSambaChange runs after a change that can alter who may open shares (a person made, removed or given a password),
	// so the shares are applied at once rather than by the 60 s loop.
	onSambaChange func()
	// onPersonChanged and onPersonRemoved tell the suite (push.go) about people.
	onPersonChanged func(id string)
	onPersonRemoved func(id string, apps map[string]string)
	// self limits the own-password page by address and by name.
	self *auth.Limiter

	// mu serialises every change to accounts, so two requests never interleave useradd and the record they belong to.
	mu sync.Mutex
}

// New returns the people service.
func New(app core.App, o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	label := o.HostName
	if label == nil {
		label = func() string { return "Yard" }
	}
	return &Service{
		app: app, host: hostOps{exec: o.Exec, fs: o.FS, noChown: o.NoChown}, confirm: o.Confirm, signin: o.SignIn, now: o.Now, label: label,
		self: auth.NewLimiter(5, time.Minute, o.Now),
	}
}

// OnSambaChange sets the function called after a person is made, removed or given a password. It runs with the
// service locked: it must not wait for the work (the shares package reads people through ListPeople), so start a
// goroutine.
func (s *Service) OnSambaChange(fn func()) { s.onSambaChange = fn }

// OnPersonChanged sets the function called after a person's name or e-mail changed, and OnPersonRemoved the one called
// after a person was removed (apps says per suite app whether their things are kept or deleted). Both only hand the
// id on; the suite service pushes in the background.
func (s *Service) OnPersonChanged(fn func(id string))                         { s.onPersonChanged = fn }
func (s *Service) OnPersonRemoved(fn func(id string, apps map[string]string)) { s.onPersonRemoved = fn }

func (s *Service) personChanged(id string) {
	if s.onPersonChanged != nil {
		s.onPersonChanged(id)
	}
}

func (s *Service) sambaChanged() {
	if s.onSambaChange != nil {
		s.onSambaChange()
	}
}

// Step is one place an account is changed, for reporting partial failures.
type Step struct {
	System string `json:"system"` // linux, samba, yard, ssh
	OK     bool   `json:"ok"`
	Error  string `json:"error,omitempty"`
}

// Problem is an error with the HTTP status and the message to show, plus the steps that ran.
type Problem struct {
	Status  int
	Message string
	Steps   []Step
}

func (p *Problem) Error() string { return p.Message }

func problem(status int, format string, args ...any) *Problem {
	return &Problem{Status: status, Message: fmt.Sprintf(format, args...)}
}

// Flag is one change made outside Yard that was found on a person.
type Flag struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// ShareAccess is a share a person can open.
type ShareAccess struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Level string `json:"level"`
}

// Person is a person as the API shows them. Nothing secret is in it: no hashes, no TOTP seed.
type Person struct {
	ID string `json:"id"`
	// LinuxName is the person's sign-in name. It is also the name of their Linux login user when they have one.
	LinuxName string `json:"linuxName"`
	Name      string `json:"name"`
	Email     string `json:"email"`
	// Role is admin or member; Owner marks the first admin, who can't be demoted or removed.
	Role  string `json:"role"`
	Owner bool   `json:"owner"`
	// Login is the Linux login: none, shell, or sudo (shell and sudo). Only admins can have one.
	Login string `json:"login"`
	// LoginPending: the Linux password is set at the person's next sign-in or password reset.
	LoginPending bool `json:"loginPending"`
	// ShareUser is the Samba user that opens the person's shares (the hidden share account), "" while they have none.
	ShareUser string        `json:"shareUser"`
	UID       int           `json:"uid"`
	Sudo      bool          `json:"sudo"`
	SSH       bool          `json:"ssh"`
	SSHKeys   []string      `json:"sshKeys"`
	TOTP      bool          `json:"totp"`
	Note      string        `json:"note"`
	Adopted   bool          `json:"adopted"`
	Flags     []Flag        `json:"flags"`
	Samba     string        `json:"samba"` // ok, pending, missing, changed, none (no share), off (not installed)
	LastSeen  *time.Time    `json:"lastSeen"`
	You       bool          `json:"you"`
	Shares    []ShareAccess `json:"shares"`
	Home      string        `json:"home,omitempty"`
	// HomeChangedAt is when the home folder last had something added, removed or renamed (RFC 3339, UTC); null without a home folder.
	HomeChangedAt *string `json:"homeChangedAt"`
}

// PersonSamba is the small view the shares package needs: who exists and whether their Samba user is in place.
type PersonSamba struct {
	ID        string `json:"id"`
	LinuxName string `json:"linuxName"`
	Name      string `json:"name"`
	Role      string `json:"role"`
	UID       int    `json:"uid"`
	// SambaName is the Samba user that opens the person's shares: the hidden share account yp-<name>, or an adopted
	// Linux user. The shares package puts it in valid users, read list and write list.
	SambaName string `json:"sambaName"`
	// Samba is "ok", "pending" (waiting for the person's next password), "missing", "changed" (set outside Yard), "none"
	// (no share given) or "off" (Samba is not installed). Only "ok" and "changed" people can open shares.
	Samba string `json:"samba"`
}

// PeopleSource is what internal/shares reads to build `valid users`, `read list` and `write list`.
type PeopleSource interface {
	ListPeople(ctx context.Context) ([]PersonSamba, error)
}

var _ PeopleSource = (*Service)(nil)

// ListPeople lists every person Yard manages with the state of their Samba user.
func (s *Service) ListPeople(ctx context.Context) ([]PersonSamba, error) {
	recs, err := s.records()
	if err != nil {
		return nil, err
	}
	snap, err := s.host.read(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]PersonSamba, 0, len(recs))
	for _, r := range recs {
		out = append(out, PersonSamba{
			ID: r.Id, LinuxName: r.GetString("linuxName"), Name: displayName(r), Role: r.GetString("role"),
			UID: r.GetInt("uid"), SambaName: sambaNameOf(r), Samba: s.sambaState(r, snap),
		})
	}
	return out, nil
}

func (s *Service) records() ([]*core.Record, error) {
	var recs []*core.Record
	if err := s.app.RecordQuery("users").OrderBy("created ASC", "linuxName ASC").All(&recs); err != nil {
		return nil, fmt.Errorf("list people: %w", err)
	}
	return recs, nil
}

func (s *Service) person(id string) (*core.Record, *Problem) {
	r, err := s.app.FindRecordById("users", id)
	if err != nil {
		return nil, problem(http.StatusNotFound, "That person doesn't exist.")
	}
	return r, nil
}

func displayName(r *core.Record) string {
	if n := r.GetString("name"); n != "" {
		return n
	}
	return r.GetString("linuxName")
}

func actorOf(admin *core.Record) string { return audit.UserActor(admin) }

// sambaNameOf is the Samba user a person's shares are served to: the one Yard recorded, else the name the hidden share
// account will get.
func sambaNameOf(r *core.Record) string {
	if n := r.GetString("sambaUser"); n != "" {
		return n
	}
	return shareAccountName(r.GetString("linuxName"))
}

// loginOf is the Linux login as the API shows it.
func loginOf(r *core.Record) string {
	switch {
	case !r.GetBool("login"):
		return "none"
	case r.GetBool("sudo"):
		return "sudo"
	}
	return "shell"
}

func (s *Service) sambaState(r *core.Record, snap snapshot) string {
	acct := r.GetString("sambaUser")
	switch {
	case acct == "":
		if len(s.sharesOf(r.Id)) > 0 {
			return "pending"
		}
		return "none"
	case snap.samba == nil:
		return "off"
	case r.GetBool("smbPending"):
		return "pending"
	}
	u, ok := snap.samba[acct]
	switch {
	case !ok:
		return "missing"
	case u.Disabled:
		if len(s.sharesOf(r.Id)) > 0 {
			return "pending" // turned on by the next apply
		}
		return "none"
	case r.GetString("smbChanged") != "" && u.PasswordSet != r.GetString("smbChanged"):
		return "changed"
	}
	return "ok"
}

// view builds a person's view from the record and the host's current state.
func (s *Service) view(r *core.Record, snap snapshot, currentID string) Person {
	name := r.GetString("linuxName")
	p := Person{
		ID: r.Id, LinuxName: name, Name: displayName(r), Email: r.GetString("email"), Role: r.GetString("role"),
		Owner: r.GetBool("owner"), Login: loginOf(r), LoginPending: r.GetBool("linuxPending"), ShareUser: r.GetString("sambaUser"),
		UID:  r.GetInt("uid"),
		Sudo: r.GetBool("sudo"), SSH: r.GetBool("sshEnabled"), SSHKeys: splitKeys(r.GetString("sshKeys")),
		TOTP: r.GetString("totpSecret") != "", Note: r.GetString("note"), Adopted: r.GetBool("adopted"),
		Flags: flagsOf(r.GetString("externalChange")), Samba: s.sambaState(r, snap), You: r.Id == currentID,
		Shares: s.sharesOf(r.Id),
	}
	if e, ok := snap.passwd[name]; ok && r.GetBool("linuxUser") {
		p.Home = e.Home
		p.HomeChangedAt = s.homeChangedAt(e.Home)
	}
	if ls := s.lastSeen(r.Id); !ls.IsZero() {
		p.LastSeen = &ls
	}
	return p
}

// lastSeen is the most recent time one of the person's Yard sessions was used. People who never signed in have none.
func (s *Service) lastSeen(userID string) time.Time {
	var rec []*core.Record
	err := s.app.RecordQuery("sessions").AndWhere(dbx.HashExp{"user": userID}).OrderBy("lastSeen DESC").Limit(1).All(&rec)
	if err != nil || len(rec) == 0 {
		return time.Time{}
	}
	return rec[0].GetDateTime("lastSeen").Time()
}

// sharesOf lists the shares a person can open. The collections belong to internal/shares; before they exist, or when
// a record can't be read, the list is empty.
func (s *Service) sharesOf(userID string) []ShareAccess {
	out := []ShareAccess{}
	grants, err := s.app.FindRecordsByFilter("share_access", "user = {:u}", "", 0, 0, dbx.Params{"u": userID})
	if err != nil {
		return out
	}
	for _, g := range grants {
		sh, err := s.app.FindRecordById("shares", g.GetString("share"))
		if err != nil {
			continue
		}
		out = append(out, ShareAccess{ID: sh.Id, Name: sh.GetString("name"), Level: g.GetString("level")})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// record is a users record; the short name keeps signatures readable.
type record = *core.Record

// homeChangedAt is the modification time of a person's home folder, read through hostfs. A folder's time moves when
// something is added, removed or renamed in it, which is all the people picture needs. A missing folder is not an
// error for the list: it is null.
func (s *Service) homeChangedAt(home string) *string {
	if home == "" || s.host.fs == nil {
		return nil
	}
	fi, err := s.host.fs.Stat(home)
	if err != nil {
		return nil
	}
	t := fi.ModTime().UTC().Format(time.RFC3339)
	return &t
}
