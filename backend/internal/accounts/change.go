// @file change.go
// @description Changing a person: name and note, sudo and SSH keys for admins, a new password on all three systems, a new authenticator, and accepting or fixing what a scan flagged.
// Used by: api.go, selfservice.go.
package accounts

import (
	"context"
	"net/http"
	"strings"
	"unicode/utf8"

	"yard/internal/audit"
	"yard/internal/auth"
	"yard/internal/hostexec"
)

// Patch is a partial update; a nil field is left as it is.
type Patch struct {
	Name  *string
	Note  *string
	Email *string
	// Role is admin or member. The owner stays an admin.
	Role *string
	// Login is the Linux login: none, shell or sudo. Admins only.
	Login      *string
	SSHEnabled *bool
	SSHKeys    *[]string
	// Shares replaces the person's access to shares: share id to read, write or none.
	Shares *map[string]string
}

// Updated is the result of changing a person: the person, and a new authenticator when the change made them an admin.
type Updated struct {
	Person
	TOTPSecret string `json:"totpSecret,omitempty"`
	OTPAuthURL string `json:"otpauthUrl,omitempty"`
}

// managed returns the person's current Linux login user, refusing anything that is not a human user Yard manages:
// system accounts are never touched, a person without a Linux user has nothing to change, and a person whose
// Linux user is gone has to be removed or re-added first.
func (s *Service) managed(ctx context.Context, r record) (snapshot, PasswdEntry, *Problem) {
	snap, err := s.host.read(ctx)
	if err != nil {
		return snap, PasswdEntry{}, problem(http.StatusInternalServerError, "Could not read the accounts on this box: %v", err)
	}
	if !r.GetBool("linuxUser") {
		return snap, PasswdEntry{}, problem(http.StatusConflict, "%s has no Linux login.", displayName(r))
	}
	p, ok := snap.passwd[r.GetString("linuxName")]
	switch {
	case !ok:
		return snap, p, problem(http.StatusConflict, "The Linux account of %s is gone. Remove %s from the list, or add them again.", displayName(r), displayName(r))
	case !isHuman(p):
		return snap, p, problem(http.StatusForbidden, "That is a system account. Yard never changes those.")
	}
	return snap, p, nil
}

// Update applies a patch.
func (s *Service) Update(ctx context.Context, admin record, ip, id string, patch Patch) (Updated, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, prob := s.person(id)
	if prob != nil {
		return Updated{}, prob
	}
	actor := actorOf(admin)
	var out Updated
	var changed []string
	fail := func(p *Problem) (Updated, error) { return Updated{}, p }

	if patch.Note != nil && *patch.Note != r.GetString("note") {
		if utf8.RuneCountInString(*patch.Note) > 200 {
			return fail(problem(http.StatusBadRequest, "Use a shorter note (at most 200 characters)."))
		}
		r.Set("note", *patch.Note)
		changed = append(changed, "note")
	}
	if patch.Name != nil && strings.TrimSpace(*patch.Name) != r.GetString("name") {
		name := strings.TrimSpace(*patch.Name)
		if utf8.RuneCountInString(name) > 64 {
			return fail(problem(http.StatusBadRequest, "Use a shorter name (at most 64 characters)."))
		}
		if r.GetBool("linuxUser") {
			if _, err := s.host.exec.Run(ctx, hostexec.Cmd{Name: "usermod", Args: []string{"-c", cleanComment(name), r.GetString("linuxName")}, Actor: actor}); err != nil {
				return fail(problem(http.StatusBadGateway, "Linux step failed: %v", err))
			}
		}
		r.Set("name", name)
		changed = append(changed, "name")
	}
	if patch.Email != nil {
		email, msg := auth.CheckEmail(*patch.Email)
		if msg != "" {
			return fail(problem(http.StatusBadRequest, "%s", msg))
		}
		if email != r.GetString("email") {
			if err := s.emailFree(email, r.Id); err != nil {
				return Updated{}, err
			}
			r.Set("email", email)
			changed = append(changed, "email")
		}
	}
	if patch.Role != nil && *patch.Role != r.GetString("role") {
		o, p := s.changeRole(ctx, r, actor, *patch.Role, admin.Id)
		if p != nil {
			return fail(p)
		}
		if o != nil {
			out.TOTPSecret, out.OTPAuthURL = o.Secret, o.OTPAuthURL
		}
		changed = append(changed, "role")
	}
	if p := s.changeLogin(ctx, actor, r, patch, &changed); p != nil {
		return fail(p)
	}
	if patch.Shares != nil {
		if err := s.checkGrants(*patch.Shares); err != nil {
			return Updated{}, err
		}
		if err := s.writeGrants(r.Id, *patch.Shares); err != nil {
			return fail(problem(http.StatusInternalServerError, "Could not change the shares: %v", err))
		}
		changed = append(changed, "shares")
	}
	if patch.Shares != nil {
		if _, err := s.syncFiles(ctx, actor, r, ""); err != nil {
			return fail(problem(http.StatusBadGateway, "Samba step failed: %v", err))
		}
	}
	snap, _ := s.host.read(ctx)
	if len(changed) == 0 {
		out.Person = s.view(r, snap, admin.Id)
		return out, nil
	}
	if err := s.app.Save(r); err != nil {
		return fail(problem(http.StatusInternalServerError, "Could not save: %v", err))
	}
	if err := audit.Log(s.app, audit.Entry{Actor: actor, Action: "people.update", Target: "person:" + r.GetString("linuxName"), IP: ip, Detail: map[string]any{"changed": changed}}); err != nil {
		return Updated{}, err
	}
	if patch.Shares != nil || patch.Role != nil {
		s.sambaChanged()
	}
	if contains(changed, "name") || contains(changed, "email") {
		s.personChanged(r.Id)
	}
	after, _ := s.host.read(ctx)
	out.Person = s.view(r, after, admin.Id)
	return out, nil
}

// changeRole makes a member an admin (with an authenticator, shown once) or an admin a member (their Linux login ends
// first). The owner is always an admin, and nobody changes their own role.
func (s *Service) changeRole(ctx context.Context, r record, actor, role, selfID string) (*TOTPSetup, *Problem) {
	if role != auth.RoleAdmin && role != auth.RoleMember {
		return nil, problem(http.StatusBadRequest, "Choose Admin or Member.")
	}
	if r.GetBool("owner") {
		return nil, problem(http.StatusConflict, "The owner is always an admin.")
	}
	if r.Id == selfID {
		return nil, problem(http.StatusConflict, "You can't change your own role. Ask another admin.")
	}
	if role == auth.RoleMember {
		if r.GetBool("login") {
			if p := s.setLogin(ctx, actor, r, loginNone); p != nil {
				return nil, p
			}
		}
		r.Set("role", role)
		return nil, nil
	}
	secret, err := auth.NewTOTPSecret()
	if err != nil {
		return nil, problem(http.StatusInternalServerError, "%v", err)
	}
	sealed, err := s.signin.SealSecret(secret)
	if err != nil {
		return nil, problem(http.StatusInternalServerError, "%v", err)
	}
	r.Set("role", role)
	r.Set("totpSecret", sealed)
	r.Set("totpLastStep", 0)
	return &TOTPSetup{Secret: secret, OTPAuthURL: auth.OTPAuthURL(r.GetString("linuxName"), s.label(), secret)}, nil
}

// changeLogin applies the Linux login, SSH enabled and SSH keys parts of a patch.
func (s *Service) changeLogin(ctx context.Context, actor string, r record, patch Patch, changed *[]string) *Problem {
	if patch.Login == nil && patch.SSHEnabled == nil && patch.SSHKeys == nil {
		return nil
	}
	if r.GetString("role") != auth.RoleAdmin {
		return problem(http.StatusBadRequest, "A Linux login, SSH keys and sudo are for admins only.")
	}
	if patch.Login != nil {
		if !validLogin(*patch.Login) {
			return problem(http.StatusBadRequest, "Choose no Linux login, a shell, or a shell with sudo.")
		}
		if *patch.Login != loginOf(r) {
			if r.GetBool("owner") && *patch.Login == loginNone {
				return problem(http.StatusConflict, "The owner keeps a Linux login.")
			}
			if p := s.setLogin(ctx, actor, r, *patch.Login); p != nil {
				return p
			}
			*changed = append(*changed, "login")
		}
	}
	if patch.SSHEnabled == nil && patch.SSHKeys == nil {
		return nil
	}
	if !r.GetBool("login") {
		return problem(http.StatusBadRequest, "SSH keys need a Linux login.")
	}
	_, p, prob := s.managed(ctx, r)
	if prob != nil {
		return prob
	}
	keys := splitKeys(r.GetString("sshKeys"))
	if patch.SSHKeys != nil {
		cleaned, msg := checkKeys(*patch.SSHKeys)
		if msg != "" {
			return problem(http.StatusBadRequest, "%s", msg)
		}
		keys = cleaned
	}
	enabled := r.GetBool("sshEnabled")
	if patch.SSHEnabled != nil {
		enabled = *patch.SSHEnabled
	}
	if enabled && len(keys) == 0 {
		return problem(http.StatusBadRequest, "Add an SSH key to turn SSH on.")
	}
	written := keys
	if !enabled {
		written = nil
	}
	if err := s.host.writeKeys(actor, p, written); err != nil {
		return problem(http.StatusBadGateway, "SSH step failed: %v", err)
	}
	r.Set("sshKeys", strings.Join(keys, "\n"))
	r.Set("sshEnabled", enabled)
	*changed = append(*changed, "ssh")
	return nil
}

// setLogin moves an admin to a Linux login of none, shell or sudo. The Linux user is made on the first login; its
// password waits for the person's next sign-in or password reset (the plaintext isn't here), so it can't be used before.
// Turning the login off keeps the user (nologin shell, no sudo, no keys): removing it needs userdel.
func (s *Service) setLogin(ctx context.Context, actor string, r record, want string) *Problem {
	name := r.GetString("linuxName")
	made := false
	if !r.GetBool("linuxUser") {
		if want == loginNone {
			return nil
		}
		snap, err := s.host.read(ctx)
		if err != nil {
			return problem(http.StatusInternalServerError, "Could not read the accounts on this box: %v", err)
		}
		if _, there := snap.passwd[name]; there {
			return problem(http.StatusConflict, "A Linux user called %s already exists on this box. Remove %s here and adopt that user instead.", name, displayName(r))
		}
		if err := s.host.addUser(ctx, actor, name, displayName(r), true, s.nextUID()); err != nil {
			return problem(http.StatusBadGateway, "Linux step failed: %v", err)
		}
		made = true
		after, err := s.host.read(ctx)
		if err != nil {
			return problem(http.StatusInternalServerError, "Could not read the accounts on this box: %v", err)
		}
		r.Set("linuxUser", true)
		r.Set("uid", after.passwd[name].UID)
		r.Set("linuxPending", true)
		r.Set("pwFingerprint", after.shadow[name].Fingerprint)
	}
	snap, p, prob := s.managed(ctx, r)
	if prob != nil {
		return prob
	}
	switch want {
	case loginNone:
		if r.GetBool("sudo") {
			if err := s.host.setSudo(ctx, actor, snap, name, false); err != nil {
				return problem(http.StatusBadGateway, "Linux step failed: %v", err)
			}
		}
		if err := s.host.setShell(ctx, actor, name, nologin); err != nil {
			return problem(http.StatusBadGateway, "Linux step failed: %v", err)
		}
		if r.GetBool("sshEnabled") {
			if err := s.host.writeKeys(actor, p, nil); err != nil {
				return problem(http.StatusBadGateway, "SSH step failed: %v", err)
			}
		}
		r.Set("login", false)
		r.Set("sudo", false)
		r.Set("sshEnabled", false)
	default:
		if !r.GetBool("login") {
			if _, err := s.host.fs.Stat(p.Home); err != nil {
				return problem(http.StatusConflict, "%s has no home folder on this box, so a login would not work.", displayName(r))
			}
			if !made { // a user made just now already has the login shell
				if err := s.host.setShell(ctx, actor, name, loginShell); err != nil {
					return problem(http.StatusBadGateway, "Linux step failed: %v", err)
				}
			}
			r.Set("login", true)
		}
		if on := want == loginSudo; on != r.GetBool("sudo") {
			if err := s.host.setSudo(ctx, actor, snap, name, on); err != nil {
				return problem(http.StatusBadGateway, "Linux step failed: %v", err)
			}
			r.Set("sudo", on)
		}
	}
	return nil
}

// SetPassword sets a person's password on Linux, Samba and Yard from one plaintext. keepSessions leaves the person's
// Yard sessions alone (an admin changing their own password); otherwise they are signed out everywhere.
func (s *Service) SetPassword(ctx context.Context, actor, ip string, r record, password string, keepSessions bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.setPasswordLocked(ctx, actor, ip, r, password, keepSessions)
}

func (s *Service) setPasswordLocked(ctx context.Context, actor, ip string, r record, password string, keepSessions bool) error {
	if msg := validPassword(password); msg != "" {
		return problem(http.StatusBadRequest, "%s", msg)
	}
	name := r.GetString("linuxName")
	linux := r.GetBool("linuxUser")
	if linux {
		if _, _, prob := s.managed(ctx, r); prob != nil {
			return prob
		}
	}
	var steps []Step
	partial := func(system string, err error) error {
		steps = append(steps, Step{System: system, Error: err.Error()})
		msg := system + " step failed: " + err.Error() + "."
		if len(steps) > 1 {
			// Something already changed, so the places now disagree. Flag it where people will see it.
			msg += " The other systems have the new password; set it again to bring them in step."
			r.Set("externalChange", mergeFlag(r.GetString("externalChange"), "partial"))
			_ = s.app.Save(r)
		}
		return &Problem{Status: http.StatusBadGateway, Message: msg, Steps: steps}
	}

	if linux {
		if err := s.host.setLinuxPassword(ctx, actor, name, password); err != nil {
			return partial("Linux", err)
		}
		steps = append(steps, Step{System: "linux", OK: true})
		r.Set("linuxPending", false)
	}
	// Samba: the hidden share account has this password when the person has a share (or already had one).
	files := r.GetString("sambaUser") != "" || len(s.sharesOf(r.Id)) > 0
	if files {
		if _, err := s.syncFiles(ctx, actor, r, password); err != nil {
			return partial("Samba", err)
		}
		steps = append(steps, Step{System: "samba", OK: true})
	}
	after, err := s.host.read(ctx)
	if err != nil {
		return partial("Yard", err)
	}
	r.SetPassword(password)
	if linux {
		setLinuxBaseline(r, after, name)
	} else {
		r.Set("externalChange", "")
	}
	if err := s.app.Save(r); err != nil {
		return partial("Yard", err)
	}
	steps = append(steps, Step{System: "yard", OK: true})
	if !keepSessions && s.signin != nil {
		if _, err := s.signin.RevokeUserSessions(r.Id); err != nil {
			return err
		}
	}
	s.sambaChanged()
	return audit.Log(s.app, audit.Entry{Actor: actor, Action: "people.password", Target: "person:" + name, IP: ip, Detail: map[string]any{"samba": files, "linux": linux}})
}

func mergeFlag(stored, code string) string {
	for _, c := range strings.Split(stored, ",") {
		if c == code {
			return stored
		}
	}
	if stored == "" {
		return code
	}
	return stored + "," + code
}

// ResetTOTP gives an admin a new authenticator seed (a lost phone) and signs them out everywhere.
func (s *Service) ResetTOTP(admin record, ip, id string) (*TOTPSetup, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, prob := s.person(id)
	if prob != nil {
		return nil, prob
	}
	if r.GetString("role") != auth.RoleAdmin && r.GetString("totpSecret") == "" {
		return nil, problem(http.StatusBadRequest, "This person doesn't use an authenticator. They can set one up in Your account.")
	}
	secret, err := auth.NewTOTPSecret()
	if err != nil {
		return nil, err
	}
	sealed, err := s.signin.SealSecret(secret)
	if err != nil {
		return nil, err
	}
	r.Set("totpSecret", sealed)
	r.Set("totpLastStep", 0)
	if err := s.app.Save(r); err != nil {
		return nil, err
	}
	if _, err := s.signin.RevokeUserSessions(r.Id); err != nil {
		return nil, err
	}
	if err := audit.Log(s.app, audit.Entry{Actor: actorOf(admin), Action: "people.totp_reset", Target: "person:" + r.GetString("linuxName"), IP: ip}); err != nil {
		return nil, err
	}
	return &TOTPSetup{Secret: secret, OTPAuthURL: auth.OTPAuthURL(r.GetString("linuxName"), s.label(), secret)}, nil
}

// Accept takes what a scan flagged as the new normal (a password someone else set, a uid, sudo as it is on the host)
// or puts it right (an account without a login that got a login shell). A missing Linux user and a missing or partial
// password can only be fixed by setting the password again, and say so.
func (s *Service) Accept(ctx context.Context, admin record, ip, id string) (Person, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, prob := s.person(id)
	if prob != nil {
		return Person{}, prob
	}
	var snap snapshot
	var p PasswdEntry
	if r.GetBool("linuxUser") {
		if snap, p, prob = s.managed(ctx, r); prob != nil {
			return Person{}, prob
		}
	} else {
		var err error
		if snap, err = s.host.read(ctx); err != nil {
			return Person{}, err
		}
	}
	actor := actorOf(admin)
	codes := strings.Split(r.GetString("externalChange"), ",")
	for _, c := range codes {
		switch c {
		case "partial", "samba-missing":
			return Person{}, problem(http.StatusConflict, "This can only be fixed by setting the password again.")
		case "shell":
			if err := s.host.setShell(ctx, actor, p.Name, nologin); err != nil {
				return Person{}, problem(http.StatusBadGateway, "Linux step failed: %v", err)
			}
		case "uid":
			r.Set("uid", p.UID)
		case "sudo":
			r.Set("sudo", inGroup(snap.groups, sudoGroup, p.Name))
		case "password":
			r.Set("pwFingerprint", snap.shadow[p.Name].Fingerprint)
		case "samba":
			r.Set("smbChanged", snap.samba[sambaNameOf(r)].PasswordSet)
		}
	}
	r.Set("externalChange", "")
	if err := s.app.Save(r); err != nil {
		return Person{}, err
	}
	if err := audit.Log(s.app, audit.Entry{Actor: actor, Action: "people.accept", Target: "person:" + p.Name, IP: ip, Detail: map[string]any{"flags": codes}}); err != nil {
		return Person{}, err
	}
	after, _ := s.host.read(ctx)
	return s.view(r, after, admin.Id), nil
}
