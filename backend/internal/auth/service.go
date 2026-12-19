// @file service.go
// @description Sign-in for Yard: the one-time setup code and first admin, and login with password plus TOTP. Each sign-in starts a session (sessions.go).
// Used by: internal/server (wiring).
//
// Setup is two requests so the person proves their authenticator works before the account exists:
//  1. POST /api/yard/setup/start with the setup code from the install output → a TOTP secret to scan.
//  2. POST /api/yard/setup/finish with name, password and a code from the app → the first admin, signed in.
//
// The setup code is generated in memory on every start while no admin exists, and logged (the install script and
// `docker logs yard` show it), so nobody else on the network can claim a fresh box first.
package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/hook"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"
	"golang.org/x/crypto/bcrypt"

	"yard/internal/audit"
	"yard/internal/clientip"
	"yard/internal/gate"
	"yard/internal/secrets"
)

const (
	minPasswordLength = 10
	pendingSetupTTL   = 15 * time.Minute
	// genericLoginError never says which part was wrong.
	genericLoginError = "Name, password or code is wrong."
	// waitLoginError is the answer while a name must wait after wrong tries; it says nothing about the account.
	waitLoginError = "Too many tries. Wait a moment and try again."
)

// linuxNamePattern is a safe Linux user name: what useradd accepts on Debian and Ubuntu without --badname.
var linuxNamePattern = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}$`)

// reservedNames are system accounts on Ubuntu and Debian that a person must never be created as.
var reservedNames = map[string]bool{
	"root": true, "daemon": true, "bin": true, "sys": true, "sync": true, "games": true, "man": true, "lp": true,
	"mail": true, "news": true, "uucp": true, "proxy": true, "www-data": true, "backup": true, "list": true,
	"irc": true, "gnats": true, "nobody": true, "_apt": true, "messagebus": true, "syslog": true, "sshd": true,
	"ubuntu": true, "admin": true, "sudo": true, "docker": true, "yard": true, "avahi": true, "tss": true,
	"uuidd": true, "tcpdump": true, "landscape": true, "pollinate": true, "polkitd": true, "dnsmasq": true,
}

// Service holds sign-in state.
type Service struct {
	app      core.App
	box      *secrets.Box
	now      func() time.Time
	limiter  *Limiter
	backoff  *Backoff
	accounts AccountSync // nil in tests of sign-in alone

	mu        sync.Mutex
	setupCode string                  // empty once an admin exists
	pending   map[string]pendingSetup // setup token → the TOTP secret it was given
}

type pendingSetup struct {
	secret  string
	expires time.Time
}

// New returns the sign-in service; now is time.Now outside tests.
func New(app core.App, box *secrets.Box, now func() time.Time) *Service {
	return &Service{
		app:     app,
		box:     box,
		now:     now,
		limiter: NewLimiter(10, time.Minute, now),
		backoff: NewBackoff(now),
		pending: map[string]pendingSetup{},
	}
}

// Prepare runs at server start: while no admin exists it creates a setup code and logs it.
func (s *Service) Prepare() error {
	needed, err := s.setupNeeded()
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !needed {
		s.setupCode = ""
		return nil
	}
	code, err := newSetupCode()
	if err != nil {
		return err
	}
	s.setupCode = code
	s.app.Logger().Warn("Yard is not set up yet. Open it in a browser and enter this setup code.", "setupCode", code)
	return nil
}

// SetupCode returns the current setup code (empty once set up); the server prints it, tests read it.
func (s *Service) SetupCode() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.setupCode
}

// Routes registers the sign-in, session and audit endpoints, together with the session check every request passes
// through and the hook that binds issued tokens to sessions (sessions.go). They are registered together because the
// tokens these routes issue are only safe with the check in place.
func (s *Service) Routes(r *router.Router[*core.RequestEvent]) {
	r.Bind(s.sessionMiddleware())
	s.app.OnRecordAuthRequest("users").Bind(&hook.Handler[*core.RecordAuthRequestEvent]{Id: "yardBindIssuedToken", Func: s.bindIssuedToken})

	// These four need no session and never read e.Auth. PocketBase's rejectUnknownToken answers 401 to a request whose
	// token loads no account, and a browser that still holds a dead token (the session ended, or a password change
	// ended it) sends it along, so signing in again would fail. The middleware is unbound on these routes only.
	open := func(route *router.Route[*core.RequestEvent]) {
		route.Unbind(apis.DefaultRejectUnknownTokenMiddlewareId)
	}
	open(r.GET("/api/yard/setup", s.setupStatus))
	open(r.POST("/api/yard/setup/start", s.setupStart))
	open(r.POST("/api/yard/setup/finish", s.setupFinish))
	open(r.POST("/api/yard/auth/login", s.login))
	r.POST("/api/yard/auth/logout", s.logout)
	r.GET("/api/yard/me", s.me)
	r.GET("/api/yard/sessions", s.listSessions)
	r.POST("/api/yard/sessions/revoke-others", s.revokeOtherSessions)
	r.DELETE("/api/yard/sessions/{id}", s.revokeSession)
	r.GET("/api/yard/audit", s.listAudit)
}

func (s *Service) setupNeeded() (bool, error) {
	n, err := s.app.CountRecords("users", dbx.HashExp{"role": RoleAdmin})
	if err != nil {
		return false, fmt.Errorf("count admins: %w", err)
	}
	return n == 0, nil
}

func (s *Service) setupStatus(e *core.RequestEvent) error {
	// On the public sign-in name setup never shows, and the page learns it is the gate's: it shows the plain sign-in
	// and, once signed in, only what the gate allows.
	if gate.Load(s.app).OnGate(e.Request) {
		return e.JSON(http.StatusOK, map[string]bool{"needed": false, "gate": true})
	}
	return e.JSON(http.StatusOK, map[string]bool{"needed": s.SetupCode() != "", "gate": false})
}

func (s *Service) setupStart(e *core.RequestEvent) error {
	if !s.limiter.Allow("setup:" + e.RealIP()) {
		return e.TooManyRequestsError("Too many attempts. Wait a minute and try again.", nil)
	}
	var body struct {
		Code string `json:"code"`
	}
	if err := e.BindBody(&body); err != nil {
		return e.BadRequestError("Send the setup code.", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.setupCode == "" {
		return e.Error(http.StatusConflict, "Yard is already set up.", nil)
	}
	if !sameCode(body.Code, s.setupCode) {
		return e.BadRequestError("That setup code is not right. It is in the install output and in `docker logs yard`.", nil)
	}
	secret, err := newTOTPSecret()
	if err != nil {
		return e.InternalServerError("", err)
	}
	token, err := randomToken()
	if err != nil {
		return e.InternalServerError("", err)
	}
	s.pending[token] = pendingSetup{secret: secret, expires: s.now().Add(pendingSetupTTL)}
	return e.JSON(http.StatusOK, map[string]string{
		"setupToken": token,
		"totpSecret": secret,
		"otpauthUrl": otpauthURL("admin", e.Request.Host, secret),
	})
}

func (s *Service) setupFinish(e *core.RequestEvent) error {
	if !s.limiter.Allow("setup:" + e.RealIP()) {
		return e.TooManyRequestsError("Too many attempts. Wait a minute and try again.", nil)
	}
	var body struct {
		SetupToken string `json:"setupToken"`
		Name       string `json:"name"`
		Email      string `json:"email"`
		Password   string `json:"password"`
		TOTPCode   string `json:"totpCode"`
	}
	if err := e.BindBody(&body); err != nil {
		return e.BadRequestError("Send name, e-mail, password and code.", err)
	}
	if msg := checkName(body.Name); msg != "" {
		return e.BadRequestError(msg, nil)
	}
	email, msg := CheckEmail(body.Email)
	if msg != "" {
		return e.BadRequestError(msg, nil)
	}
	if len(body.Password) < minPasswordLength {
		return e.BadRequestError(fmt.Sprintf("Use a password of at least %d characters.", minPasswordLength), nil)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.setupCode == "" {
		return e.Error(http.StatusConflict, "Yard is already set up.", nil)
	}
	p, ok := s.pending[body.SetupToken]
	if !ok || s.now().After(p.expires) {
		return e.BadRequestError("This setup step expired. Start again with the setup code.", nil)
	}
	step, ok := verifyTOTP(p.secret, body.TOTPCode, s.now(), 0)
	if !ok {
		return e.BadRequestError("That code doesn't match. Check the time on your phone and try the next code.", nil)
	}
	sealed, err := s.box.Seal(p.secret)
	if err != nil {
		return e.InternalServerError("", err)
	}

	users, err := s.app.FindCollectionByNameOrId("users")
	if err != nil {
		return e.InternalServerError("", err)
	}
	admin := core.NewRecord(users)
	admin.Set("linuxName", body.Name)
	admin.Set("name", body.Name)
	admin.Set("email", email)
	admin.Set("role", RoleAdmin)
	// The first admin is the owner: fixed, never demoted or removed. Their Linux login is made below.
	admin.Set("owner", true)
	admin.Set("linuxUser", true)
	admin.Set("login", true)
	admin.Set("totpSecret", sealed)
	admin.Set("totpLastStep", step)
	admin.SetPassword(body.Password)
	admin.SetVerified(true)
	// The Linux and Samba accounts come first, so a failure leaves setup open to try again.
	if s.accounts != nil {
		fields, err := s.accounts.CreateFirstAdmin(e.Request.Context(), body.Name, body.Password)
		if err != nil {
			return e.Error(http.StatusInternalServerError, "Could not create the Linux account for this admin: "+err.Error(), err)
		}
		for k, v := range fields {
			admin.Set(k, v)
		}
	}
	if err := s.app.Save(admin); err != nil {
		return e.BadRequestError("Could not create the account.", err)
	}
	s.setupCode = ""
	clear(s.pending)
	if err := audit.Log(s.app, audit.Entry{Actor: "setup", Action: "setup.admin_created", Target: audit.UserActor(admin), IP: e.RealIP()}); err != nil {
		return e.InternalServerError("", err)
	}
	sessionID, err := s.startSession(e, admin)
	if err != nil {
		return e.InternalServerError("", err)
	}
	if err := audit.Log(s.app, audit.Entry{Actor: audit.UserActor(admin), Action: "auth.login", IP: e.RealIP(), Detail: map[string]any{"session": sessionID}}); err != nil {
		return e.InternalServerError("", err)
	}
	return apis.RecordAuthResponse(e, admin, "password+totp", nil)
}

func (s *Service) login(e *core.RequestEvent) error {
	addr := clientip.ClientAddr(e.Request)
	onGate := gate.Load(s.app).OnGate(e.Request)
	if !s.limiter.Allow("login:" + addr) {
		return e.TooManyRequestsError("Too many attempts. Wait a minute and try again.", nil)
	}
	var body struct {
		Name     string `json:"name"`
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if err := e.BindBody(&body); err != nil {
		return e.BadRequestError(genericLoginError, nil)
	}
	// People sign in with their name or their e-mail address.
	name := strings.TrimSpace(body.Name)
	// Sign-ins from outside the home network are audited with the address, on the gate or not.
	detail := func(extra map[string]any) map[string]any {
		d := map[string]any{}
		if onGate {
			d["gate"] = true
		}
		if clientip.IsPublic(addr) {
			d["outside"] = true
		}
		for k, v := range extra {
			d[k] = v
		}
		return d
	}
	// Sign-ins on the sign-in name or from public addresses are slowed down per account; home and tailnet ones never are,
	// so outside tries can't lock the owner out at home (backoff.go).
	slowed := onGate || clientip.IsPublic(addr)
	field := "linuxName"
	if strings.Contains(name, "@") {
		field, name = "email", strings.ToLower(name)
	}
	user, lookupErr := s.app.FindFirstRecordByData("users", field, name)
	key := NameKey(name)
	if lookupErr == nil {
		key = AccountKey(user.Id)
	}
	// A name that failed too often must wait. Whether or not the account exists, the answer is the same.
	if slowed {
		if wait := s.backoff.Wait(key); wait > 0 {
			e.Response.Header().Set("Retry-After", fmt.Sprint(int(wait.Seconds())+1))
			return e.TooManyRequestsError(waitLoginError, nil)
		}
	}
	fail := func(reason string) error {
		if slowed {
			s.backoff.Fail(key)
		}
		if err := audit.Log(s.app, audit.Entry{Actor: "anonymous", Action: "auth.login_failed", Target: body.Name, IP: addr, Detail: detail(map[string]any{"reason": reason})}); err != nil {
			return e.InternalServerError("", err)
		}
		return e.BadRequestError(genericLoginError, nil)
	}

	if lookupErr != nil {
		// Spend the same time as a password check, so response times don't reveal which names exist.
		_ = bcrypt.CompareHashAndPassword(dummyHash(), []byte(body.Password))
		return fail("unknown name")
	}
	if !user.ValidatePassword(body.Password) {
		return fail("password")
	}
	if role := user.GetString("role"); role != RoleAdmin && role != RoleMember {
		return fail("not a person")
	}
	// Admins always have a second factor. A member has one only when they set it up; the browser learns that it must ask
	// for the code only after the password was right.
	sealedSecret := user.GetString("totpSecret")
	if sealedSecret == "" && user.GetString("role") == RoleAdmin {
		return fail("no second factor")
	}
	if sealedSecret == "" && onGate {
		// The sign-in name always needs the second factor, members too, and it can't be set up from here. The
		// answer is the one for a wrong password, so it never shows that the password was right; the sign-in page says
		// this in a fixed line.
		return fail("no second factor (gate)")
	}
	secret := ""
	if sealedSecret != "" {
		var err error
		if secret, err = s.box.Open(sealedSecret); err != nil {
			return fail("no second factor")
		}
		if strings.TrimSpace(body.Code) == "" {
			return e.JSON(http.StatusUnauthorized, map[string]any{"status": 401, "message": "Enter the code from your authenticator.", "data": map[string]any{"needCode": true}})
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	// Re-read under the lock so two requests with the same code can't both pass the replay check.
	fresh, err := s.app.FindRecordById("users", user.Id)
	if err != nil {
		return e.InternalServerError("", err)
	}
	user = fresh
	if secret != "" {
		step, ok := verifyTOTP(secret, body.Code, s.now(), int64(user.GetInt("totpLastStep")))
		if !ok {
			return fail("code")
		}
		user.Set("totpLastStep", step)
		if err := s.app.Save(user); err != nil {
			return e.InternalServerError("", err)
		}
	}
	if s.accounts != nil && !onGate {
		s.accounts.AfterLogin(e.Request.Context(), user, body.Password)
	}
	sessionID, err := s.startSession(e, user)
	if err != nil {
		return e.InternalServerError("", err)
	}
	s.backoff.Reset(key)
	if err := audit.Log(s.app, audit.Entry{Actor: audit.UserActor(user), Action: "auth.login", IP: addr, Detail: detail(map[string]any{"session": sessionID})}); err != nil {
		return e.InternalServerError("", err)
	}
	return apis.RecordAuthResponse(e, user, "password+totp", nil)
}

func (s *Service) me(e *core.RequestEvent) error {
	if err := RequireUser(e); err != nil {
		return err
	}
	return e.JSON(http.StatusOK, map[string]any{
		"id":        e.Auth.Id,
		"linuxName": e.Auth.GetString("linuxName"),
		"name":      e.Auth.GetString("name"),
		"email":     e.Auth.GetString("email"),
		"role":      e.Auth.GetString("role"),
		"owner":     e.Auth.GetBool("owner"),
	})
}

// checkName returns why a Linux name can't be used, or "".
func checkName(name string) string {
	switch {
	case !linuxNamePattern.MatchString(name):
		return "Use a name of lowercase letters, digits, - and _, starting with a letter (it becomes the Linux user name)."
	case reservedNames[name] || strings.HasPrefix(name, "systemd-"):
		return "That name belongs to the system. Pick another."
	}
	return ""
}

// sameCode compares setup codes ignoring case, spaces and dashes, in constant time.
func sameCode(got, want string) bool {
	norm := func(s string) string {
		return strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(strings.TrimSpace(s)))
	}
	return subtle.ConstantTimeCompare([]byte(norm(got)), []byte(norm(want))) == 1
}

// setupAlphabet leaves out characters that are easy to misread (0/O, 1/I/L).
const setupAlphabet = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"

// newSetupCode returns a code like K7QM-3XPA-ZR9D (12 characters of 31, about 59 bits).
func newSetupCode() (string, error) {
	// Rejection sampling: only bytes below the largest multiple of 31 are used, so every character is equally likely.
	limit := byte(256 - 256%len(setupAlphabet))
	var sb strings.Builder
	buf := make([]byte, 32)
	for n := 0; n < 12; {
		if _, err := rand.Read(buf); err != nil {
			return "", fmt.Errorf("generate setup code: %w", err)
		}
		for _, c := range buf {
			if c >= limit || n == 12 {
				continue
			}
			if n > 0 && n%4 == 0 {
				sb.WriteByte('-')
			}
			sb.WriteByte(setupAlphabet[int(c)%len(setupAlphabet)])
			n++
		}
	}
	return sb.String(), nil
}

// dummyHash is a bcrypt hash compared against when a name is unknown, computed once.
var dummyHash = sync.OnceValue(func() []byte {
	h, err := bcrypt.GenerateFromPassword([]byte("yard-timing-equaliser"), 12)
	if err != nil {
		// GenerateFromPassword fails only for passwords over 72 bytes or a bad cost; neither applies.
		panic(err)
	}
	return h
})

func randomToken() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate token: %w", err)
	}
	return fmt.Sprintf("%x", b), nil
}
