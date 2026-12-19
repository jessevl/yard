// @file create.go
// @description Making a person: the Linux user, the Samba user and Yard's record from one password, in a fixed order with every step reported. Adopting an existing human Linux user takes the same path without useradd.
// Used by: api.go, provision.go.
package accounts

import (
	"context"
	"encoding/base64"
	"net/http"
	"strings"
	"unicode/utf8"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/audit"
	"yard/internal/auth"
)

// NewPerson is a request to add or adopt a person.
type NewPerson struct {
	LinuxName string
	Name      string
	Email     string
	Role      string
	Password  string
	Note      string
	// Login is the Linux login (admins only): "none" or "", "shell", or "sudo".
	Login   string
	SSHKeys []string
	// Shares gives the person access to shares from the start: share id to "read" or "write".
	Shares map[string]string
	// Adopt turns an existing human Linux user into a person instead of creating one.
	Adopt bool
}

// TOTPSetup is the authenticator enrolment of a new admin, shown once.
type TOTPSetup struct {
	Secret     string `json:"totpSecret"`
	OTPAuthURL string `json:"otpauthUrl"`
}

// Created is the result of adding a person.
type Created struct {
	Person Person
	TOTP   *TOTPSetup
	// Warnings are things that worked partly, such as Samba waiting to be installed.
	Warnings []string
}

var keyTypes = map[string]bool{
	"ssh-ed25519": true, "ssh-rsa": true, "ecdsa-sha2-nistp256": true, "ecdsa-sha2-nistp384": true,
	"ecdsa-sha2-nistp521": true, "sk-ssh-ed25519@openssh.com": true, "sk-ecdsa-sha2-nistp256@openssh.com": true,
}

// checkKeys returns the keys cleaned up (trimmed, without blanks and duplicates), or why one can't be used. Only
// plain "type key comment" lines are accepted: an options prefix such as command="…" could turn a key into something
// else than a login.
func checkKeys(keys []string) ([]string, string) {
	seen := map[string]bool{}
	out := []string{}
	for _, k := range keys {
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		parts := strings.Fields(k)
		if len(parts) < 2 || !keyTypes[parts[0]] {
			return nil, "That doesn't look like a public SSH key. It starts with ssh-ed25519, ssh-rsa or ecdsa-… and has no options in front."
		}
		if _, err := base64.StdEncoding.DecodeString(parts[1]); err != nil {
			return nil, "That SSH key is damaged: its key part is not valid."
		}
		if len(k) > 4000 {
			return nil, "That SSH key is too long."
		}
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	if len(out) > 20 {
		return nil, "Add at most 20 SSH keys per person."
	}
	return out, ""
}

func (n *NewPerson) check() *Problem {
	if msg := auth.CheckName(n.LinuxName); msg != "" {
		return problem(http.StatusBadRequest, "%s", msg)
	}
	if !n.Adopt && (len(n.LinuxName) > maxPersonName || strings.HasPrefix(n.LinuxName, ShareAccountPrefix)) {
		return problem(http.StatusBadRequest, "Use a name of at most %d characters that doesn't start with %s.", maxPersonName, ShareAccountPrefix)
	}
	if n.Role != auth.RoleAdmin && n.Role != auth.RoleMember {
		return problem(http.StatusBadRequest, "Choose Admin or Member.")
	}
	email, msg := auth.CheckEmail(n.Email)
	if msg != "" {
		return problem(http.StatusBadRequest, "%s", msg)
	}
	n.Email = email
	if msg := validPassword(n.Password); msg != "" {
		return problem(http.StatusBadRequest, "%s", msg)
	}
	n.Name = strings.TrimSpace(n.Name)
	if utf8.RuneCountInString(n.Name) > 64 {
		return problem(http.StatusBadRequest, "Use a shorter name (at most 64 characters).")
	}
	if utf8.RuneCountInString(n.Note) > 200 {
		return problem(http.StatusBadRequest, "Use a shorter note (at most 200 characters).")
	}
	keys, msg := checkKeys(n.SSHKeys)
	if msg != "" {
		return problem(http.StatusBadRequest, "%s", msg)
	}
	n.SSHKeys = keys
	if n.Login == "" {
		n.Login = loginNone
	}
	if !validLogin(n.Login) {
		return problem(http.StatusBadRequest, "Choose no Linux login, a shell, or a shell with sudo.")
	}
	if n.Role == auth.RoleMember && n.Login != loginNone {
		return problem(http.StatusBadRequest, "A Linux login is for admins only.")
	}
	if n.Login == loginNone && len(keys) > 0 {
		return problem(http.StatusBadRequest, "SSH keys need a Linux login.")
	}
	return nil
}

// Create adds a person (or adopts one) and returns what to show. actor is the audit name of who asked.
func (s *Service) Create(ctx context.Context, actor, ip string, in NewPerson) (*Created, error) {
	if p := in.check(); p != nil {
		return nil, p
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, c, err := s.establish(ctx, actor, in)
	if err != nil {
		return nil, err
	}
	action := "people.create"
	if in.Adopt {
		action = "people.adopt"
	}
	if err := audit.Log(s.app, audit.Entry{Actor: actor, Action: action, Target: "person:" + in.LinuxName, IP: ip,
		Detail: map[string]any{"role": in.Role, "login": in.Login, "keys": len(in.SSHKeys), "shares": len(in.Shares)}}); err != nil {
		return nil, err
	}
	snap, err := s.host.read(ctx)
	if err != nil {
		return nil, err
	}
	s.sambaChanged()
	c.Person = s.view(rec, snap, "")
	return c, nil
}

// establish does the work of Create under the lock. It returns the saved record.
func (s *Service) establish(ctx context.Context, actor string, in NewPerson) (record, *Created, error) {
	snap, err := s.host.read(ctx)
	if err != nil {
		return nil, nil, problem(http.StatusInternalServerError, "Could not read the accounts on this box: %v", err)
	}
	if _, err := s.app.FindFirstRecordByData("users", "linuxName", in.LinuxName); err == nil {
		return nil, nil, problem(http.StatusConflict, "%s is already a person here.", in.LinuxName)
	}
	if err := s.emailFree(in.Email, ""); err != nil {
		return nil, nil, err
	}
	existing, onHost := snap.passwd[in.LinuxName]
	switch {
	case in.Adopt && (!onHost || !isHuman(existing)):
		return nil, nil, problem(http.StatusNotFound, "There is no such user on this box to adopt. System accounts can't be adopted.")
	case !in.Adopt && onHost:
		return nil, nil, problem(http.StatusConflict, "A Linux user called %s already exists. Adopt it instead of creating a new one.", in.LinuxName)
	}
	if err := s.checkGrants(in.Shares); err != nil {
		return nil, nil, err
	}

	admin := in.Role == auth.RoleAdmin
	c := &Created{}
	var steps []Step
	fail := func(system string, err error, tail string) error {
		steps = append(steps, Step{System: system, Error: err.Error()})
		return &Problem{Status: http.StatusBadGateway, Message: system + " step failed: " + err.Error() + ". " + tail, Steps: steps}
	}

	// A Linux user exists only for an adopted one or when an admin is given a login.
	linux := in.Adopt || in.Login != loginNone
	const unfinished = "The Linux account may exist without a password; it can't be used. It is listed under Found on this box, where you can adopt it to finish."
	login := in.Login != loginNone
	if linux {
		if !in.Adopt {
			if err := s.host.addUser(ctx, actor, in.LinuxName, in.Name, true, s.nextUID()); err != nil {
				return nil, nil, fail("Linux", err, "Nothing was created.")
			}
			steps = append(steps, Step{System: "linux", OK: true})
		}
		if err := s.host.setLinuxPassword(ctx, actor, in.LinuxName, in.Password); err != nil {
			return nil, nil, fail("Linux", err, unfinished)
		}
		// An adopted account takes on what it was given: a login shell for a login, none otherwise.
		if in.Adopt {
			want := nologin
			if login {
				want = loginShell
			}
			if _, homeErr := s.host.fs.Stat(existing.Home); noLoginShells[existing.Shell] == login && (!login || homeErr == nil) {
				if err := s.host.setShell(ctx, actor, in.LinuxName, want); err != nil {
					return nil, nil, fail("Linux", err, unfinished)
				}
			}
		}
	}

	after, err := s.host.read(ctx)
	if err != nil {
		return nil, nil, problem(http.StatusInternalServerError, "Could not read the accounts on this box: %v", err)
	}
	p := after.passwd[in.LinuxName]
	sudo := false
	if login && in.Login == loginSudo {
		if err := s.host.setSudo(ctx, actor, after, in.LinuxName, true); err != nil {
			c.Warnings = append(c.Warnings, "Sudo could not be turned on: "+err.Error())
		} else {
			sudo = true
		}
	}
	if login && len(in.SSHKeys) > 0 {
		if err := s.host.writeKeys(actor, p, in.SSHKeys); err != nil {
			c.Warnings = append(c.Warnings, "The SSH keys could not be written: "+err.Error())
			in.SSHKeys = nil
		}
	}
	after, _ = s.host.read(ctx)

	users, err := s.app.FindCachedCollectionByNameOrId("users")
	if err != nil {
		return nil, nil, err
	}
	rec := core.NewRecord(users)
	rec.Set("linuxName", in.LinuxName)
	rec.Set("name", in.Name)
	rec.Set("email", in.Email)
	rec.Set("role", in.Role)
	rec.Set("note", in.Note)
	rec.Set("adopted", in.Adopt)
	rec.Set("linuxUser", linux)
	rec.Set("login", login)
	rec.Set("sudo", sudo)
	rec.Set("sshKeys", strings.Join(in.SSHKeys, "\n"))
	rec.Set("sshEnabled", login && len(in.SSHKeys) > 0)
	if linux {
		rec.Set("uid", p.UID)
		setLinuxBaseline(rec, after, in.LinuxName)
	}
	if in.Adopt {
		// An adopted Linux user already is a Linux user with a name Samba can know: it serves the person's shares itself.
		rec.Set("sambaUser", in.LinuxName)
	}
	rec.SetPassword(in.Password)
	rec.SetVerified(true)
	if admin {
		secret, err := auth.NewTOTPSecret()
		if err != nil {
			return nil, nil, fail("Yard", err, unfinished)
		}
		sealed, err := s.signin.SealSecret(secret)
		if err != nil {
			return nil, nil, fail("Yard", err, unfinished)
		}
		rec.Set("totpSecret", sealed)
		c.TOTP = &TOTPSetup{Secret: secret, OTPAuthURL: auth.OTPAuthURL(in.LinuxName, s.label(), secret)}
	}
	if err := s.app.Save(rec); err != nil {
		return nil, nil, fail("Yard", err, unfinished)
	}
	if err := s.writeGrants(rec.Id, in.Shares); err != nil {
		return nil, nil, fail("Yard", err, unfinished)
	}
	// The Samba side from the same plaintext: the hidden share account when the person has a share.
	warn, err := s.syncFiles(ctx, actor, rec, in.Password)
	c.Warnings = append(c.Warnings, warn...)
	if err != nil {
		c.Warnings = append(c.Warnings, "The share account could not be set up ("+err.Error()+"). Set the password again to finish.")
		rec.Set("smbPending", true)
	}
	if err := s.app.Save(rec); err != nil {
		return nil, nil, fail("Yard", err, unfinished)
	}
	return rec, c, nil
}

// emailFree returns a conflict when another person already has the e-mail address (compared without case).
func (s *Service) emailFree(email, exceptID string) error {
	var n int
	err := s.app.DB().NewQuery("SELECT COUNT(*) FROM users WHERE LOWER(email) = {:e} AND id != {:id}").Bind(dbx.Params{"e": strings.ToLower(email), "id": exceptID}).Row(&n)
	if err != nil {
		return err
	}
	if n > 0 {
		return problem(http.StatusConflict, "Another person already uses that e-mail address.")
	}
	return nil
}

// setLinuxBaseline records the host's Linux password state right after Yard set it, which later scans compare against.
func setLinuxBaseline(rec record, snap snapshot, name string) {
	rec.Set("pwFingerprint", snap.shadow[name].Fingerprint)
	rec.Set("externalChange", "")
}

// setSambaBaseline records the Samba user's state right after Yard set its password.
func setSambaBaseline(rec record, snap snapshot, acct string, pending bool) {
	rec.Set("smbChanged", snap.samba[acct].PasswordSet)
	rec.Set("smbPending", pending)
}
