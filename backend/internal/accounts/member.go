// @file member.go
// @description The small surface a signed-in member has in Yard: their own account (name, e-mail, password with the current one, two-step) and the shares they open with how to connect. Every other /api/yard route stays RequireAdmin; these use RequireUser and only ever read or change the caller's own record.
// Used by: api.go (Routes).
//
// The caller's record comes from the session (e.Auth), never from an id in the request, so nobody can reach another
// person through these routes. Password attempts are rate limited per person like the own-password page.
package accounts

import (
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/audit"
	"yard/internal/auth"
	"yard/internal/gate"
	"yard/internal/network"
)

// Account is the caller's own account as the Your account page shows it.
type Account struct {
	ID string `json:"id"`
	// Name is the display name; SignInName is the name they sign in with.
	Name       string `json:"name"`
	SignInName string `json:"signInName"`
	Email      string `json:"email"`
	Role       string `json:"role"`
	Owner      bool   `json:"owner"`
	// TwoStep: an authenticator is set up. Admins always have one; a member may.
	TwoStep bool `json:"twoStep"`
	// Login is the Linux login (none, shell or sudo), shown to admins.
	Login string `json:"login"`
}

func accountOf(r record) Account {
	return Account{
		ID: r.Id, Name: displayName(r), SignInName: r.GetString("linuxName"), Email: r.GetString("email"), Role: r.GetString("role"),
		Owner: r.GetBool("owner"), TwoStep: r.GetString("totpSecret") != "", Login: loginOf(r),
	}
}

func (s *Service) getAccount(e *core.RequestEvent) error {
	if err := auth.RequireUser(e); err != nil {
		return err
	}
	return e.JSON(http.StatusOK, accountOf(e.Auth))
}

func (s *Service) patchAccount(e *core.RequestEvent) error {
	if err := auth.RequireUser(e); err != nil {
		return err
	}
	var body struct {
		Name            *string `json:"name"`
		Email           *string `json:"email"`
		CurrentPassword string  `json:"currentPassword"`
		NewPassword     string  `json:"newPassword"`
	}
	if err := e.BindBody(&body); err != nil {
		return e.BadRequestError("Send the changes.", err)
	}
	if body.NewPassword != "" {
		// A new password is only ever set at home.
		if err := gate.HomeOnly(s.app, e); err != nil {
			return err
		}
	}
	ctx, addr := hostCtx(e), network.ClientAddr(e.Request)
	changed := []string{}

	s.mu.Lock()
	r, err := s.app.FindRecordById("users", e.Auth.Id)
	if err != nil {
		s.mu.Unlock()
		return e.UnauthorizedError("Sign in first.", nil)
	}
	if body.Name != nil && strings.TrimSpace(*body.Name) != r.GetString("name") {
		name := strings.TrimSpace(*body.Name)
		if name == "" || utf8.RuneCountInString(name) > 64 {
			s.mu.Unlock()
			return e.BadRequestError("Use a name of 1 to 64 characters.", nil)
		}
		r.Set("name", name)
		changed = append(changed, "name")
	}
	if body.Email != nil {
		email, msg := auth.CheckEmail(*body.Email)
		if msg != "" {
			s.mu.Unlock()
			return e.BadRequestError(msg, nil)
		}
		if email != r.GetString("email") {
			if err := s.emailFree(email, r.Id); err != nil {
				s.mu.Unlock()
				return asHTTP(e, err)
			}
			r.Set("email", email)
			changed = append(changed, "email")
		}
	}
	if len(changed) > 0 {
		if err := s.app.Save(r); err != nil {
			s.mu.Unlock()
			return e.InternalServerError("", err)
		}
		if err := audit.Log(s.app, audit.Entry{Actor: actorOf(r), Action: "account.update", Target: "person:" + r.GetString("linuxName"), IP: addr, Detail: map[string]any{"changed": changed}}); err != nil {
			s.mu.Unlock()
			return e.InternalServerError("", err)
		}
	}
	s.mu.Unlock()
	if contains(changed, "name") || contains(changed, "email") {
		s.personChanged(r.Id)
	}

	if body.NewPassword != "" {
		if !s.self.Allow("acct:" + r.Id) {
			return e.TooManyRequestsError("Too many attempts. Wait a minute and try again.", nil)
		}
		if !r.ValidatePassword(body.CurrentPassword) {
			if err := audit.Log(s.app, audit.Entry{Actor: actorOf(r), Action: "people.password_failed", Target: r.GetString("linuxName"), IP: addr, Detail: map[string]any{"reason": "password"}}); err != nil {
				return e.InternalServerError("", err)
			}
			return e.BadRequestError("Your current password is wrong.", nil)
		}
		// The person stays signed in here: they just proved the old password, and this session is theirs.
		if err := s.SetPassword(ctx, actorOf(r), addr, r, body.NewPassword, true); err != nil {
			return asHTTP(e, err)
		}
		if r, err = s.app.FindRecordById("users", r.Id); err != nil {
			return e.InternalServerError("", err)
		}
	}
	// A new password or e-mail ends every token of the account; the person stays signed in with a fresh one.
	resp := struct {
		Account
		Token string `json:"token,omitempty"`
	}{Account: accountOf(r)}
	if len(changed) > 0 && contains(changed, "email") || body.NewPassword != "" {
		fresh, err := s.app.FindRecordById("users", r.Id)
		if err == nil {
			if sid := auth.CurrentSessionID(e); sid != "" {
				resp.Token, _ = auth.SessionToken(fresh, sid)
			}
		}
	}
	return e.JSON(http.StatusOK, resp)
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// twoStepStart makes a new authenticator seed for a member and keeps it pending until a code from it is confirmed, so a
// wrong scan never locks the person out.
func (s *Service) twoStepStart(e *core.RequestEvent) error {
	if err := auth.RequireUser(e); err != nil {
		return err
	}
	if err := gate.HomeOnly(s.app, e); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.app.FindRecordById("users", e.Auth.Id)
	if err != nil {
		return e.UnauthorizedError("Sign in first.", nil)
	}
	if r.GetString("totpSecret") != "" {
		return e.Error(http.StatusConflict, "Two-step sign-in is already on.", nil)
	}
	secret, err := auth.NewTOTPSecret()
	if err != nil {
		return e.InternalServerError("", err)
	}
	sealed, err := s.signin.SealSecret(secret)
	if err != nil {
		return e.InternalServerError("", err)
	}
	r.Set("totpPending", sealed)
	if err := s.app.Save(r); err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusOK, TOTPSetup{Secret: secret, OTPAuthURL: auth.OTPAuthURL(r.GetString("linuxName"), s.label(), secret)})
}

func (s *Service) twoStepConfirm(e *core.RequestEvent) error {
	if err := auth.RequireUser(e); err != nil {
		return err
	}
	if err := gate.HomeOnly(s.app, e); err != nil {
		return err
	}
	var body struct {
		Code string `json:"code"`
	}
	if err := e.BindBody(&body); err != nil {
		return e.BadRequestError("Send the code.", err)
	}
	if !s.self.Allow("acct:" + e.Auth.Id) {
		return e.TooManyRequestsError("Too many attempts. Wait a minute and try again.", nil)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.app.FindRecordById("users", e.Auth.Id)
	if err != nil {
		return e.UnauthorizedError("Sign in first.", nil)
	}
	pending := r.GetString("totpPending")
	if pending == "" {
		return e.BadRequestError("Start two-step sign-in first.", nil)
	}
	step, ok := s.signin.CheckSealedCode(pending, strings.TrimSpace(body.Code))
	if !ok {
		return e.BadRequestError("That code doesn't match. Check the time on your phone and try the next code.", nil)
	}
	r.Set("totpSecret", pending)
	r.Set("totpLastStep", step)
	r.Set("totpPending", "")
	if err := s.app.Save(r); err != nil {
		return e.InternalServerError("", err)
	}
	if err := audit.Log(s.app, audit.Entry{Actor: actorOf(r), Action: "account.two_step_on", Target: "person:" + r.GetString("linuxName"), IP: network.ClientAddr(e.Request)}); err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusOK, accountOf(r))
}

// twoStepOff turns the authenticator off for a member, with their password and a code. Admins can't: Yard sign-in for
// admins always needs the second factor.
func (s *Service) twoStepOff(e *core.RequestEvent) error {
	if err := auth.RequireUser(e); err != nil {
		return err
	}
	if err := gate.HomeOnly(s.app, e); err != nil {
		return err
	}
	var body struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if err := e.BindBody(&body); err != nil {
		return e.BadRequestError("Send your password and a code.", err)
	}
	if e.Auth.GetString("role") != auth.RoleMember {
		return e.ForbiddenError("Admins always sign in with an authenticator.", nil)
	}
	if !s.self.Allow("acct:" + e.Auth.Id) {
		return e.TooManyRequestsError("Too many attempts. Wait a minute and try again.", nil)
	}
	r, err := s.app.FindRecordById("users", e.Auth.Id)
	if err != nil {
		return e.UnauthorizedError("Sign in first.", nil)
	}
	if !r.ValidatePassword(body.Password) || !s.signin.CheckCode(r, strings.TrimSpace(body.Code)) {
		return e.BadRequestError("Password or code is wrong.", nil)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if r, err = s.app.FindRecordById("users", r.Id); err != nil {
		return e.InternalServerError("", err)
	}
	r.Set("totpSecret", "")
	r.Set("totpLastStep", 0)
	if err := s.app.Save(r); err != nil {
		return e.InternalServerError("", err)
	}
	if err := audit.Log(s.app, audit.Entry{Actor: actorOf(r), Action: "account.two_step_off", Target: "person:" + r.GetString("linuxName"), IP: network.ClientAddr(e.Request)}); err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusOK, accountOf(r))
}

// MyShare is a share the caller opens and how to connect to it.
type MyShare struct {
	Name  string `json:"name"`
	Level string `json:"level"`
	// Windows is the path to type in File Explorer, Mac the address for Finder's Connect to Server.
	Windows string `json:"windows"`
	Mac     string `json:"mac"`
}

// MyShares is the caller's shares with the sign-in they use to open them.
type MyShares struct {
	Shares []MyShare `json:"shares"`
	// Username is the user name to type when Windows or macOS asks (their Yard name: Samba maps it to the hidden share account, shares/conf.go); the password is the one
	// they sign in to Yard with.
	Username string `json:"username"`
	// Samba is ok, pending (the password is set at the next sign-in), none (no share) or off (not installed).
	Samba string `json:"samba"`
}

func (s *Service) myShares(e *core.RequestEvent) error {
	if err := auth.RequireUser(e); err != nil {
		return err
	}
	r, err := s.app.FindRecordById("users", e.Auth.Id)
	if err != nil {
		return e.UnauthorizedError("Sign in first.", nil)
	}
	snap, err := s.host.read(hostCtx(e))
	if err != nil {
		return e.InternalServerError("Could not read the accounts on this box.", err)
	}
	host := strings.TrimSuffix(s.label(), ".local")
	out := MyShares{Shares: []MyShare{}, Username: r.GetString("linuxName"), Samba: s.sambaState(r, snap)}
	for _, g := range s.sharesOf(r.Id) {
		out.Shares = append(out.Shares, MyShare{Name: g.Name, Level: g.Level, Windows: `\\` + host + `\` + g.Name, Mac: "smb://" + host + ".local/" + url.PathEscape(g.Name)})
	}
	return e.JSON(http.StatusOK, out)
}
