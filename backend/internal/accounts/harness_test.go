// @file harness_test.go
// @description Test setup: a temporary PocketBase app, the real sign-in service, this package's service on a fake host whose passwd, shadow and group files are real files in a temp directory, and a recording command runner.
package accounts

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"

	"yard/internal/auth"
	"yard/internal/confirm"
	"yard/internal/fakehost"
	"yard/internal/hostexec"
	"yard/internal/hostfs"
	"yard/internal/secrets"
	"yard/internal/testutil"
)

const goodPassword = "correct horse battery"

type env struct {
	t      *testing.T
	srv    *testutil.Server
	svc    *Service
	signin *auth.Service
	exec   *hostexec.Fake
	acc    *fakehost.Accounts
	root   string
	fs     *hostfs.FS
	now    time.Time
	mu     sync.Mutex
	// ran collects the audit lines of every command, which must never hold a password.
	ran []string
	// admin is a signed-in admin's token.
	token string
	admin *core.Record
}

// newEnv builds the app. withSamba controls whether Samba counts as installed on the fake host.
func newEnv(t *testing.T, withSamba bool) *env {
	t.Helper()
	e := &env{t: t, root: t.TempDir(), now: time.Unix(1_800_000_000, 0)}
	clock := func() time.Time { return e.now }
	var err error
	if e.fs, err = hostfs.New(hostfs.Options{Root: e.root}); err != nil {
		t.Fatal(err)
	}
	if e.acc, err = fakehost.NewAccounts(e.root, clock); err != nil {
		t.Fatal(err)
	}
	if withSamba {
		if err := e.acc.InstallSamba(); err != nil {
			t.Fatal(err)
		}
	}
	tokens := confirm.New(clock)
	e.exec = hostexec.NewFake(hostexec.Options{
		Confirm: tokens.Check,
		Audit:   func(r hostexec.AuditRecord) { e.mu.Lock(); e.ran = append(e.ran, r.Line); e.mu.Unlock() },
	})
	e.exec.Handle(e.acc.Handle)
	box, err := secrets.LoadOrCreate(filepath.Join(t.TempDir(), "secret.key"))
	if err != nil {
		t.Fatal(err)
	}
	e.srv = testutil.NewServer(t, func(app *tests.TestApp) {
		e.signin = auth.New(app, box, clock)
		e.svc = New(app, Options{Exec: e.exec, FS: e.fs, Confirm: tokens, SignIn: e.signin, Now: clock, NoChown: true})
		e.signin.SetAccountSync(e.svc)
		app.OnServe().BindFunc(func(se *core.ServeEvent) error {
			if err := e.signin.Prepare(); err != nil {
				return err
			}
			e.signin.Routes(se.Router)
			e.svc.Routes(se.Router)
			return se.Next()
		})
	})
	return e
}

// signInFirstAdmin runs setup for name and keeps the admin's token.
func (e *env) signInFirstAdmin(name string) (secret string) {
	e.t.Helper()
	rec, start := e.do(http.MethodPost, "/api/yard/setup/start", map[string]string{"code": e.signin.SetupCode()}, "")
	if rec.Code != http.StatusOK {
		e.t.Fatalf("setup/start: %d %s", rec.Code, rec.Body)
	}
	secret, _ = start["totpSecret"].(string)
	rec, fin := e.do(http.MethodPost, "/api/yard/setup/finish", map[string]string{
		"setupToken": start["setupToken"].(string), "name": name, "email": name + "@example.com", "password": goodPassword, "totpCode": e.code(secret),
	}, "")
	if rec.Code != http.StatusOK {
		e.t.Fatalf("setup/finish: %d %s", rec.Code, rec.Body)
	}
	e.token, _ = fin["token"].(string)
	var err error
	if e.admin, err = e.srv.App.FindFirstRecordByData("users", "linuxName", name); err != nil {
		e.t.Fatal(err)
	}
	return secret
}

func (e *env) code(secret string) string {
	e.t.Helper()
	c, err := auth.TOTPCodeAt(secret, e.now)
	if err != nil {
		e.t.Fatal(err)
	}
	return c
}

// do sends a JSON request from a home-network address and decodes an object response.
func (e *env) do(method, path string, body any, token string) (*httptest.ResponseRecorder, map[string]any) {
	return e.doFrom("192.168.1.20:5555", method, path, body, token)
}

func (e *env) doFrom(remote, method, path string, body any, token string) (*httptest.ResponseRecorder, map[string]any) {
	e.t.Helper()
	var rdr *bytes.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		rdr = bytes.NewReader(raw)
	} else {
		rdr = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, rdr)
	req.RemoteAddr = remote
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", token)
	}
	rec := e.srv.Do(req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out
}

// api sends a request as the signed-in admin.
func (e *env) api(method, path string, body any) (*httptest.ResponseRecorder, map[string]any) {
	return e.do(method, path, body, e.token)
}

// calls returns the commands the fake host ran, as "name arg arg" lines.
func (e *env) calls() []string {
	var out []string
	for _, c := range e.exec.Calls() {
		out = append(out, c.Line())
	}
	return out
}

func (e *env) called(prefix string) bool {
	for _, l := range e.calls() {
		if strings.HasPrefix(l, prefix) {
			return true
		}
	}
	return false
}

// stdinOf returns the stdin of the last call whose line starts with prefix.
func (e *env) stdinOf(prefix string) string {
	out := ""
	for _, c := range e.exec.Calls() {
		if strings.HasPrefix(c.Line(), prefix) {
			out = string(c.Stdin)
		}
	}
	return out
}

// noSecretsInAudit fails when a password shows up in what hostexec would audit.
func (e *env) noSecretsInAudit(passwords ...string) {
	e.t.Helper()
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, l := range e.ran {
		for _, p := range passwords {
			if strings.Contains(l, p) {
				e.t.Fatalf("a password is in an audit line: %q", l)
			}
		}
	}
}

func dbxHash(k string, v any) dbx.HashExp { return dbx.HashExp{k: v} }
