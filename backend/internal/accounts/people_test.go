// @file people_test.go
// @description Endpoint tests of creating, adopting, changing and listing people: the exact argv sent to the host, stdin for passwords, role rules, system accounts left alone, partial failures reported.
package accounts

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"yard/internal/hostexec"
)

func TestSetupCreatesTheOwnersLinuxLogin(t *testing.T) {
	e := newEnv(t, true)
	e.signInFirstAdmin("jelle")
	got := e.calls()
	for _, w := range []string{"pdbedit -L -v", "useradd -m -s /bin/bash -U --uid 1000 jelle", "chpasswd"} {
		if !e.called(w) {
			t.Errorf("missing command %q in %q", w, got)
		}
	}
	// The owner has no share, so there is no Samba user and no share account yet.
	if e.called("smbpasswd") || e.called("useradd --system") {
		t.Errorf("Samba touched at setup: %q", got)
	}
	if s := e.stdinOf("chpasswd"); s != "jelle:"+goodPassword+"\n" {
		t.Errorf("chpasswd stdin = %q", s)
	}
	e.noSecretsInAudit(goodPassword)
	if e.admin.GetInt("uid") != 1000 || !e.admin.GetBool("owner") || !e.admin.GetBool("linuxUser") || !e.admin.GetBool("login") || e.admin.GetString("email") != "jelle@example.com" {
		t.Errorf("record: uid %d owner %v linuxUser %v login %v email %q", e.admin.GetInt("uid"), e.admin.GetBool("owner"), e.admin.GetBool("linuxUser"), e.admin.GetBool("login"), e.admin.GetString("email"))
	}
	// Setup needs a valid e-mail address.
	e2 := newEnv(t, true)
	rec, start := e2.do(http.MethodPost, "/api/yard/setup/start", map[string]string{"code": e2.signin.SetupCode()}, "")
	secret, _ := start["totpSecret"].(string)
	for _, bad := range []string{"", "not an address", "Jelle <j@example.com>"} {
		rec, _ = e2.do(http.MethodPost, "/api/yard/setup/finish", map[string]string{"setupToken": start["setupToken"].(string), "name": "jelle", "email": bad, "password": goodPassword, "totpCode": e2.code(secret)}, "")
		if rec.Code != http.StatusBadRequest {
			t.Errorf("setup with e-mail %q: %d", bad, rec.Code)
		}
	}
}

func TestSetupAdoptsAnExistingHumanUser(t *testing.T) {
	e := newEnv(t, false)
	e.acc.AddUserOutside("jelle", "/bin/bash")
	e.signInFirstAdmin("jelle")
	if e.called("useradd") {
		t.Error("useradd ran for a user that exists")
	}
	if !e.admin.GetBool("adopted") || !e.admin.GetBool("owner") {
		t.Errorf("adopted %v owner %v", e.admin.GetBool("adopted"), e.admin.GetBool("owner"))
	}
}

func TestCreateMemberWithAShareMakesAHiddenShareAccount(t *testing.T) {
	e := newEnv(t, true)
	e.signInFirstAdmin("jelle")
	media := e.makeShare("Media")
	rec, out := e.api(http.MethodPost, "/api/yard/people", map[string]any{
		"linuxName": "sam", "name": "Sam", "email": "Sam@Example.com", "role": "member", "password": goodPassword,
		"shares": map[string]string{media: "write"},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	// No Linux login: only the hidden share account, in the reserved uid range, with no home and no login shell.
	if e.called("useradd -m -s /bin/bash -U -c Sam") || !e.called("useradd -M -s /usr/sbin/nologin -U -c Sam --uid 60600 yp-sam") {
		t.Errorf("calls: %q", e.calls())
	}
	// Its password is for Samba only: no chpasswd, so the shadow entry stays locked.
	if e.called("chpasswd") && strings.Contains(e.stdinOf("chpasswd"), "sam") {
		t.Errorf("a share account got a Linux password: %q", e.stdinOf("chpasswd"))
	}
	if s := e.stdinOf("smbpasswd -s -a yp-sam"); s != goodPassword+"\n"+goodPassword+"\n" {
		t.Errorf("smbpasswd stdin = %q", s)
	}
	if _, ok := out["totpSecret"]; ok {
		t.Error("a member got an authenticator")
	}
	person := out["person"].(map[string]any)
	if person["role"] != "member" || person["samba"] != "ok" || person["login"] != "none" || person["shareUser"] != "yp-sam" || person["email"] != "sam@example.com" {
		t.Errorf("person = %v", person)
	}
	if shares := person["shares"].([]any); len(shares) != 1 || shares[0].(map[string]any)["level"] != "write" {
		t.Errorf("shares = %v", shares)
	}
	shadow, _ := os.ReadFile(filepath.Join(e.root, "etc", "shadow"))
	if !strings.Contains(string(shadow), "yp-sam:!:") {
		t.Errorf("the share account's password is not locked:\n%s", shadow)
	}
	e.noSecretsInAudit(goodPassword)

	// The hidden account is never listed as a person or found on the box.
	_, list := e.api(http.MethodGet, "/api/yard/people", nil)
	for _, f := range list["found"].([]any) {
		if strings.HasPrefix(f.(map[string]any)["linuxName"].(string), "yp-") {
			t.Errorf("share account listed under Found on this box: %v", f)
		}
	}
	if len(list["people"].([]any)) != 2 {
		t.Errorf("people = %v", list["people"])
	}

	// A member signs in to Yard with the password alone.
	rec, _ = e.do(http.MethodPost, "/api/yard/auth/login", map[string]string{"name": "sam", "password": goodPassword}, "")
	if rec.Code != http.StatusOK {
		t.Errorf("member sign-in: %d %s", rec.Code, rec.Body)
	}
}

func TestCreateMemberWithoutShareHasNoLinuxOrSambaAccount(t *testing.T) {
	e := newEnv(t, true)
	e.signInFirstAdmin("jelle")
	before := len(e.calls())
	rec, out := e.api(http.MethodPost, "/api/yard/people", map[string]any{"linuxName": "nina", "email": "nina@example.com", "role": "member", "password": goodPassword})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	for _, c := range e.calls()[before:] {
		if !strings.HasPrefix(c, "pdbedit -L") {
			t.Errorf("a member without a share changed the host: %q", c)
		}
	}
	if p := out["person"].(map[string]any); p["samba"] != "none" || p["shareUser"] != "" {
		t.Errorf("person = %v", p)
	}
	// A member can never have a Linux login, SSH keys or sudo.
	for _, extra := range []map[string]any{{"login": "shell"}, {"login": "sudo"}, {"sshKeys": []string{"ssh-ed25519 AAAA"}}} {
		body := map[string]any{"linuxName": "tom", "email": "tom@example.com", "role": "member", "password": goodPassword}
		for k, v := range extra {
			body[k] = v
		}
		if rec, _ := e.api(http.MethodPost, "/api/yard/people", body); rec.Code != http.StatusBadRequest {
			t.Errorf("member with %v: %d", extra, rec.Code)
		}
	}
	// The old role is gone.
	if rec, _ := e.api(http.MethodPost, "/api/yard/people", map[string]any{"linuxName": "tom", "email": "tom@example.com", "role": "shares", "password": goodPassword}); rec.Code != http.StatusBadRequest {
		t.Errorf("role shares: %d", rec.Code)
	}
}

func TestCreateAdminGetsHomeKeysSudoAndAnAuthenticator(t *testing.T) {
	e := newEnv(t, true)
	e.signInFirstAdmin("jelle")
	key := "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIGVyZGVyZGVyZGVyZGVyZGVyZGVyZGVyZGVyZGVyZGVy anna@laptop"
	rec, out := e.api(http.MethodPost, "/api/yard/people", map[string]any{
		"linuxName": "anna", "name": "Anna", "email": "anna@example.com", "role": "admin", "password": goodPassword, "login": "sudo", "sshKeys": []string{key},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	for _, w := range []string{"useradd -m -s /bin/bash -U -c Anna --uid 1001 anna", "usermod -aG sudo anna"} {
		if !e.called(w) {
			t.Errorf("missing %q in %q", w, e.calls())
		}
	}
	secret, _ := out["totpSecret"].(string)
	if secret == "" || !strings.HasPrefix(out["otpauthUrl"].(string), "otpauth://") {
		t.Fatalf("no authenticator: %v", out)
	}
	b, err := os.ReadFile(filepath.Join(e.root, "home", "anna", ".ssh", "authorized_keys"))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(b), "# BEGIN yard\n"+key+"\n# END yard\n"; got != want {
		t.Errorf("authorized_keys = %q, want %q", got, want)
	}
	// The new admin signs in with the password and the code from the secret just shown.
	e.now = e.now.Add(time.Minute)
	rec, _ = e.do(http.MethodPost, "/api/yard/auth/login", map[string]string{"name": "anna", "password": goodPassword, "code": e.code(secret)}, "")
	if rec.Code != http.StatusOK {
		t.Errorf("new admin sign-in: %d %s", rec.Code, rec.Body)
	}
}

func TestCreateRefusesSystemAndExistingNames(t *testing.T) {
	e := newEnv(t, true)
	e.signInFirstAdmin("jelle")
	body := func(name string) map[string]any {
		return map[string]any{"linuxName": name, "email": name + "@example.net", "role": "member", "password": goodPassword}
	}
	for name, want := range map[string]int{
		"root": 400, "www-data": 400, "Bad Name": 400, "jelle": 409, "yp-bob": 400, "a-name-that-is-thirty-chars-xx": 400,
	} {
		if rec, _ := e.api(http.MethodPost, "/api/yard/people", body(name)); rec.Code != want {
			t.Errorf("create %q: %d, want %d", name, rec.Code, want)
		}
	}
	// A Linux user that exists but isn't Yard's can't be created over; it can be adopted.
	e.acc.AddUserOutside("kim", "/bin/bash")
	if rec, _ := e.api(http.MethodPost, "/api/yard/people", body("kim")); rec.Code != http.StatusConflict {
		t.Errorf("create over existing: %d", rec.Code)
	}
	// System accounts can never be adopted, whether or not their names are reserved.
	passwd := filepath.Join(e.root, "etc", "passwd")
	old, _ := os.ReadFile(passwd)
	if err := os.WriteFile(passwd, append(old, "fakesvc:x:120:120::/var/lib/fakesvc:/usr/sbin/nologin\n"...), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"daemon", "nobody", "sshd", "fakesvc"} {
		if rec, _ := e.api(http.MethodPost, "/api/yard/people/adopt", body(name)); rec.Code != http.StatusNotFound && rec.Code != http.StatusBadRequest {
			t.Errorf("adopt %q: %d", name, rec.Code)
		}
	}
	if rec, _ := e.api(http.MethodPost, "/api/yard/people", map[string]any{"linuxName": "tom", "email": "tom@example.com", "role": "member", "password": "short"}); rec.Code != http.StatusBadRequest {
		t.Errorf("short password: %d", rec.Code)
	}
	if rec, _ := e.api(http.MethodPost, "/api/yard/people", map[string]any{"linuxName": "tom", "email": "tom@example.com", "role": "member", "password": "line\nbreak-password"}); rec.Code != http.StatusBadRequest {
		t.Errorf("password with a line break: %d", rec.Code)
	}
}

func TestAdoptMemberTurnsTheShellOff(t *testing.T) {
	e := newEnv(t, true)
	e.signInFirstAdmin("jelle")
	e.acc.AddUserOutside("kim", "/bin/bash")
	rec, _ := e.api(http.MethodPost, "/api/yard/people/adopt", map[string]any{"linuxName": "kim", "name": "Kim", "email": "kim@example.com", "role": "member", "password": goodPassword})
	if rec.Code != http.StatusCreated {
		t.Fatalf("adopt: %d %s", rec.Code, rec.Body)
	}
	if e.called("useradd -M -s /usr/sbin/nologin -U kim") || !e.called("usermod -s /usr/sbin/nologin kim") {
		t.Errorf("calls: %q", e.calls())
	}
}

func TestPasswordResetReportsPartialFailure(t *testing.T) {
	e := newEnv(t, true)
	e.signInFirstAdmin("jelle")
	id := e.addShares("sam")

	// Samba refuses: Linux has the new password, Yard does not, and the response says so.
	e.exec.On(hostexec.Answer{ExitCode: 1, Stderr: "smbd is not running"}, "smbpasswd", "-s", "-a", "sam")
	rec, out := e.api(http.MethodPost, "/api/yard/people/"+id+"/password", map[string]string{"password": "another long password"})
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("partial: %d %s", rec.Code, rec.Body)
	}
	steps := out["data"].(map[string]any)["steps"].([]any)
	if len(steps) != 2 || steps[0].(map[string]any)["ok"] != true || steps[1].(map[string]any)["ok"] == true {
		t.Errorf("steps = %v", steps)
	}
	_, list := e.api(http.MethodGet, "/api/yard/people", nil)
	sam := findPerson(t, list, "sam")
	if flags := sam["flags"].([]any); len(flags) == 0 || flags[0].(map[string]any)["code"] != "partial" {
		t.Errorf("flags = %v", sam["flags"])
	}
	// Setting it again, with Samba back, brings everything in step and clears the flag.
	e.exec.On(hostexec.Answer{}, "smbpasswd", "-s", "-a", "sam")
	if rec, _ := e.api(http.MethodPost, "/api/yard/people/"+id+"/password", map[string]string{"password": "another long password"}); rec.Code != http.StatusOK {
		t.Fatalf("retry: %d %s", rec.Code, rec.Body)
	}
	_, list = e.api(http.MethodGet, "/api/yard/people", nil)
	if flags := findPerson(t, list, "sam")["flags"].([]any); len(flags) != 0 {
		t.Errorf("flags after retry = %v", flags)
	}
	e.noSecretsInAudit(goodPassword, "another long password")
}

func findPerson(t *testing.T, list map[string]any, name string) map[string]any {
	t.Helper()
	for _, p := range list["people"].([]any) {
		if m := p.(map[string]any); m["linuxName"] == name {
			return m
		}
	}
	t.Fatalf("no %s in %v", name, list["people"])
	return nil
}

func TestSambaIsInstalledWhenAShareNeedsIt(t *testing.T) {
	e := newEnv(t, false)
	e.signInFirstAdmin("jelle")
	media := e.makeShare("Media")
	rec, _ := e.api(http.MethodPost, "/api/yard/people", map[string]any{"linuxName": "sam", "email": "sam@example.com", "role": "member", "password": goodPassword, "shares": map[string]string{media: "read"}})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	var install hostexec.Cmd
	for _, c := range e.exec.Calls() {
		if c.Name == "apt-get" {
			install = c
		}
	}
	if !reflect.DeepEqual(install.Args, []string{"install", "-y", "--no-install-recommends", "samba"}) || len(install.Env) != 1 {
		t.Errorf("apt-get call = %+v", install)
	}
	if !e.called("smbpasswd -s -a yp-sam") {
		t.Errorf("no Samba user: %q", e.calls())
	}
}

func TestPeopleEndpointsNeedAnAdmin(t *testing.T) {
	e := newEnv(t, true)
	e.signInFirstAdmin("jelle")
	for _, r := range [][2]string{
		{http.MethodGet, "/api/yard/people"}, {http.MethodPost, "/api/yard/people"}, {http.MethodPost, "/api/yard/people/adopt"},
		{http.MethodPost, "/api/yard/people/scan"}, {http.MethodPatch, "/api/yard/people/x"}, {http.MethodPost, "/api/yard/people/x/password"},
		{http.MethodPost, "/api/yard/people/x/totp"}, {http.MethodPost, "/api/yard/people/x/accept"}, {http.MethodPost, "/api/yard/people/x/remove"},
	} {
		if rec, _ := e.do(r[0], r[1], map[string]string{}, ""); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without a token: %d", r[0], r[1], rec.Code)
		}
	}
}

// The list tells when each home folder last changed; no home (or one that is gone) is null, never an error.
func TestListShowsWhenHomeChanged(t *testing.T) {
	e := newEnv(t, true)
	e.signInFirstAdmin("jelle")
	touched := time.Date(2026, 10, 30, 8, 15, 0, 0, time.UTC)
	if err := os.Chtimes(filepath.Join(e.root, "home", "jelle"), touched, touched); err != nil {
		t.Fatal(err)
	}
	if rec, _ := e.api(http.MethodPost, "/api/yard/people", map[string]any{"linuxName": "sam", "name": "Sam", "email": "sam@example.com", "role": "member", "password": goodPassword}); rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	rec, _ := e.api(http.MethodGet, "/api/yard/people", nil)
	var out struct {
		People []struct {
			LinuxName     string  `json:"linuxName"`
			HomeChangedAt *string `json:"homeChangedAt"`
		} `json:"people"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	got := map[string]*string{}
	for _, p := range out.People {
		got[p.LinuxName] = p.HomeChangedAt
	}
	if got["jelle"] == nil || *got["jelle"] != "2026-10-30T08:15:00Z" {
		t.Errorf("jelle homeChangedAt = %v", got["jelle"])
	}
	if h, ok := got["sam"]; !ok || h != nil {
		t.Errorf("a member has no home: %v", h)
	}
	// A home folder removed behind Yard's back is null as well.
	if err := os.RemoveAll(filepath.Join(e.root, "home", "jelle")); err != nil {
		t.Fatal(err)
	}
	rec, _ = e.api(http.MethodGet, "/api/yard/people", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"homeChangedAt":null`) {
		t.Errorf("missing home: %d %s", rec.Code, rec.Body)
	}
}
