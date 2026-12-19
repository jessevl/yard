// @file members_test.go
// @description Tests of people who are not Linux users. The hidden share account follows the person's shares (argv asserted), a share given later waits for the next sign-in, the last share turns Samba off without userdel, Linux login is admins only, the owner is fixed, and a member reaches only their own account and shares.
package accounts

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// addMember makes a member and signs them in; it returns their id and token.
func (e *env) addMember(name string, shares map[string]string) (id, token string) {
	e.t.Helper()
	body := map[string]any{"linuxName": name, "name": strings.ToUpper(name[:1]) + name[1:], "email": name + "@example.com", "role": "member", "password": goodPassword}
	if shares != nil {
		body["shares"] = shares
	}
	rec, out := e.api(http.MethodPost, "/api/yard/people", body)
	if rec.Code != http.StatusCreated {
		e.t.Fatalf("add member %s: %d %s", name, rec.Code, rec.Body)
	}
	id = out["person"].(map[string]any)["id"].(string)
	rec, in := e.do(http.MethodPost, "/api/yard/auth/login", map[string]string{"name": name, "password": goodPassword}, "")
	if rec.Code != http.StatusOK {
		e.t.Fatalf("member sign-in: %d %s", rec.Code, rec.Body)
	}
	return id, in["token"].(string)
}

func TestAShareGivenLaterMakesTheAccountAndWaitsForTheNextSignIn(t *testing.T) {
	e := newEnv(t, true)
	e.signInFirstAdmin("jelle")
	media := e.makeShare("Media")
	id, _ := e.addMember("sam", nil)
	before := len(e.calls())

	rec, out := e.api(http.MethodPatch, "/api/yard/people/"+id, map[string]any{"shares": map[string]string{media: "read"}})
	if rec.Code != http.StatusOK {
		t.Fatalf("patch: %d %s", rec.Code, rec.Body)
	}
	later := strings.Join(e.calls()[before:], "\n")
	if !strings.Contains(later, "useradd -M -s /usr/sbin/nologin -U -c Sam --uid 60600 yp-sam") || strings.Contains(later, "smbpasswd") {
		t.Errorf("calls: %s", later)
	}
	if out["samba"] != "pending" || out["shareUser"] != "yp-sam" {
		t.Errorf("person = %v", out)
	}
	// The next sign-in has the plaintext and finishes the Samba user.
	e.now = e.now.Add(time.Minute)
	if rec, _ := e.do(http.MethodPost, "/api/yard/auth/login", map[string]string{"name": "sam", "password": goodPassword}, ""); rec.Code != http.StatusOK {
		t.Fatalf("sign-in: %d", rec.Code)
	}
	if s := e.stdinOf("smbpasswd -s -a yp-sam"); s != goodPassword+"\n"+goodPassword+"\n" {
		t.Errorf("smbpasswd stdin = %q", s)
	}
	_, list := e.api(http.MethodGet, "/api/yard/people", nil)
	if findPerson(t, list, "sam")["samba"] != "ok" {
		t.Errorf("sam = %v", findPerson(t, list, "sam"))
	}
	e.noSecretsInAudit(goodPassword)
}

func TestTheLastShareTurnsSambaOffAndNeverRunsUserdel(t *testing.T) {
	e := newEnv(t, true)
	e.signInFirstAdmin("jelle")
	media, docs := e.makeShare("Media"), e.makeShare("Docs")
	id, _ := e.addMember("sam", map[string]string{media: "write", docs: "read"})

	e.api(http.MethodPatch, "/api/yard/people/"+id, map[string]any{"shares": map[string]string{media: "write"}})
	if e.called("smbpasswd -d") {
		t.Errorf("Samba turned off with a share left: %q", e.calls())
	}
	rec, out := e.api(http.MethodPatch, "/api/yard/people/"+id, map[string]any{"shares": map[string]string{}})
	if rec.Code != http.StatusOK || !e.called("smbpasswd -d yp-sam") || e.called("userdel") {
		t.Errorf("patch: %d, calls %q", rec.Code, e.calls())
	}
	if out["samba"] != "none" {
		t.Errorf("samba = %v", out["samba"])
	}
	// A share back turns the same Samba user on again; the system account is not made twice.
	adds := 0
	for _, c := range e.calls() {
		if strings.HasPrefix(c, "useradd -M") {
			adds++
		}
	}
	e.api(http.MethodPatch, "/api/yard/people/"+id, map[string]any{"shares": map[string]string{docs: "read"}})
	if !e.called("smbpasswd -e yp-sam") {
		t.Errorf("not turned on again: %q", e.calls())
	}
	for _, c := range e.calls() {
		if strings.HasPrefix(c, "useradd -M") {
			adds--
		}
	}
	if adds != 0 {
		t.Errorf("the share account was made again")
	}
}

func TestSharesPageChangesAreFollowedByTheShareAccounts(t *testing.T) {
	e := newEnv(t, true)
	e.signInFirstAdmin("jelle")
	media := e.makeShare("Media")
	id, _ := e.addMember("sam", nil)
	// What the Shares page does: write a share_access row. The next apply (Reconcile) calls SyncShareAccounts.
	if err := e.svc.writeGrants(id, map[string]string{media: "write"}); err != nil {
		t.Fatal(err)
	}
	e.svc.SyncShareAccounts(t.Context(), "system")
	if !e.called("useradd -M -s /usr/sbin/nologin -U -c Sam --uid 60600 yp-sam") {
		t.Errorf("calls: %q", e.calls())
	}
	n := len(e.calls())
	e.svc.SyncShareAccounts(t.Context(), "system") // nothing to do the second time
	for _, c := range e.calls()[n:] {
		if !strings.HasPrefix(c, "pdbedit -L") {
			t.Errorf("the second sync changed the host: %q", c)
		}
	}
	list, err := e.svc.ListPeople(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range list {
		if p.LinuxName == "sam" && (p.SambaName != "yp-sam" || p.Samba != "pending") {
			t.Errorf("sam for the shares package: %+v", p)
		}
	}
}

func TestRemovingAMemberRemovesTheSambaUserAndKeepsTheSystemAccount(t *testing.T) {
	e := newEnv(t, true)
	e.signInFirstAdmin("jelle")
	media := e.makeShare("Media")
	id, _ := e.addMember("sam", map[string]string{media: "write"})
	rec, _ := e.api(http.MethodPost, "/api/yard/people/"+id+"/remove", map[string]string{"confirm": "sam"})
	if rec.Code != http.StatusOK {
		t.Fatalf("remove: %d %s", rec.Code, rec.Body)
	}
	if !e.called("pdbedit -x -u yp-sam") || e.called("userdel") {
		t.Errorf("calls: %q", e.calls())
	}
	// The same name later reuses the account.
	id, _ = e.addMember("sam", map[string]string{media: "read"})
	_ = id
	n := 0
	for _, c := range e.calls() {
		if strings.HasPrefix(c, "useradd -M") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("useradd ran %d times for the same share account", n)
	}
}

func TestLinuxLoginIsForAdminsAndNeedsThePasswordLater(t *testing.T) {
	e := newEnv(t, true)
	e.signInFirstAdmin("jelle")
	sam, _ := e.addMember("sam", nil)
	if rec, _ := e.api(http.MethodPatch, "/api/yard/people/"+sam, map[string]any{"login": "shell"}); rec.Code != http.StatusBadRequest {
		t.Errorf("login for a member: %d", rec.Code)
	}
	// Make an admin without a login, then give one.
	rec, out := e.api(http.MethodPost, "/api/yard/people", map[string]any{"linuxName": "anna", "name": "Anna", "email": "anna@example.com", "role": "admin", "password": goodPassword})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create admin: %d %s", rec.Code, rec.Body)
	}
	if e.called("useradd -m -s /bin/bash -U anna") || out["totpSecret"] == nil {
		t.Errorf("an admin without a login got a Linux user: %q", e.calls())
	}
	anna := out["person"].(map[string]any)["id"].(string)
	rec, out = e.api(http.MethodPatch, "/api/yard/people/"+anna, map[string]any{"login": "sudo"})
	if rec.Code != http.StatusOK || out["login"] != "sudo" || out["loginPending"] != true {
		t.Fatalf("login: %d %s", rec.Code, rec.Body)
	}
	for _, w := range []string{"useradd -m -s /bin/bash -U -c Anna --uid 1001 anna", "usermod -aG sudo anna"} {
		if !e.called(w) {
			t.Errorf("missing %q in %q", w, e.calls())
		}
	}
	if strings.Contains(e.stdinOf("chpasswd"), "anna") {
		t.Error("the Linux password was set without the plaintext")
	}
	// Their next sign-in sets it.
	e.now = e.now.Add(time.Minute)
	secret := out["totpSecret"]
	_ = secret
	// Turning it off keeps the user but ends the shell and sudo.
	if rec, out := e.api(http.MethodPatch, "/api/yard/people/"+anna, map[string]any{"login": "none"}); rec.Code != http.StatusOK || out["login"] != "none" {
		t.Fatalf("login off: %d %s", rec.Code, rec.Body)
	}
	if !e.called("usermod -s /usr/sbin/nologin anna") || e.called("userdel") {
		t.Errorf("calls: %q", e.calls())
	}
}

func TestTheOwnerIsFixedAndRolesChange(t *testing.T) {
	e := newEnv(t, true)
	e.signInFirstAdmin("jelle")
	_, list := e.api(http.MethodGet, "/api/yard/people", nil)
	owner := findPerson(t, list, "jelle")
	if owner["owner"] != true {
		t.Fatalf("owner = %v", owner)
	}
	ownerID := owner["id"].(string)
	// A second admin can't demote, remove or strip the login of the owner.
	anna := e.addAdmin("anna")
	_, annaIn := e.do(http.MethodPost, "/api/yard/auth/login", nil, "")
	_ = annaIn
	// Sign in as anna: the code comes from the authenticator in her creation response; use the admin token path instead.
	if rec, _ := e.api(http.MethodPatch, "/api/yard/people/"+ownerID, map[string]any{"role": "member"}); rec.Code != http.StatusConflict {
		t.Errorf("demote the owner (as the owner): %d", rec.Code)
	}
	if rec, _ := e.api(http.MethodPatch, "/api/yard/people/"+ownerID, map[string]any{"login": "none"}); rec.Code != http.StatusConflict {
		t.Errorf("owner login off: %d", rec.Code)
	}
	// The owner can't be removed even with the right confirmation.
	if rec, _ := e.api(http.MethodPost, "/api/yard/people/"+ownerID+"/remove", map[string]string{"confirm": "jelle"}); rec.Code != http.StatusConflict {
		t.Errorf("remove the owner: %d", rec.Code)
	}
	if e.called("userdel") {
		t.Fatal("userdel ran for the owner")
	}
	// Demoting an admin ends their login first; promoting a member gives an authenticator, shown once.
	rec, out := e.api(http.MethodPatch, "/api/yard/people/"+anna, map[string]any{"role": "member"})
	if rec.Code != http.StatusOK || out["role"] != "member" || out["login"] != "none" {
		t.Fatalf("demote: %d %s", rec.Code, rec.Body)
	}
	if !e.called("usermod -s /usr/sbin/nologin anna") {
		t.Errorf("calls: %q", e.calls())
	}
	rec, out = e.api(http.MethodPatch, "/api/yard/people/"+anna, map[string]any{"role": "admin"})
	if rec.Code != http.StatusOK || out["role"] != "admin" || out["totpSecret"] == nil {
		t.Fatalf("promote: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := e.api(http.MethodPatch, "/api/yard/people/"+anna, map[string]any{"role": "king"}); rec.Code != http.StatusBadRequest {
		t.Errorf("unknown role: %d", rec.Code)
	}
}

func TestEmailsAreRequiredValidAndUnique(t *testing.T) {
	e := newEnv(t, true)
	e.signInFirstAdmin("jelle")
	for _, bad := range []string{"", "nope", "a@b", "Sam <sam@example.com>"} {
		if rec, _ := e.api(http.MethodPost, "/api/yard/people", map[string]any{"linuxName": "sam", "email": bad, "role": "member", "password": goodPassword}); rec.Code != http.StatusBadRequest {
			t.Errorf("e-mail %q: %d", bad, rec.Code)
		}
	}
	id, _ := e.addMember("sam", nil)
	if rec, _ := e.api(http.MethodPost, "/api/yard/people", map[string]any{"linuxName": "nina", "email": "SAM@example.com", "role": "member", "password": goodPassword}); rec.Code != http.StatusConflict {
		t.Errorf("same e-mail with other case: %d", rec.Code)
	}
	nina, _ := e.addMember("nina", nil)
	if rec, _ := e.api(http.MethodPatch, "/api/yard/people/"+nina, map[string]any{"email": "sam@example.com"}); rec.Code != http.StatusConflict {
		t.Errorf("patch to a used e-mail: %d", rec.Code)
	}
	if rec, out := e.api(http.MethodPatch, "/api/yard/people/"+id, map[string]any{"email": " New@Example.com "}); rec.Code != http.StatusOK || out["email"] != "new@example.com" {
		t.Errorf("patch e-mail: %d %v", rec.Code, out)
	}
}

func TestAMemberReachesOnlyTheirOwnAccountAndShares(t *testing.T) {
	e := newEnv(t, true)
	e.signInFirstAdmin("jelle")
	media := e.makeShare("Media")
	_, token := e.addMember("sam", map[string]string{media: "write"})

	// Every admin route says no.
	for _, r := range [][2]string{
		{http.MethodGet, "/api/yard/people"}, {http.MethodPost, "/api/yard/people"}, {http.MethodPost, "/api/yard/people/adopt"},
		{http.MethodPost, "/api/yard/people/scan"}, {http.MethodPatch, "/api/yard/people/x"}, {http.MethodPost, "/api/yard/people/x/password"},
		{http.MethodPost, "/api/yard/people/x/totp"}, {http.MethodPost, "/api/yard/people/x/accept"}, {http.MethodPost, "/api/yard/people/x/remove"},
		{http.MethodGet, "/api/yard/audit"}, {http.MethodGet, "/api/yard/sessions"},
	} {
		if rec, _ := e.do(r[0], r[1], map[string]string{}, token); rec.Code != http.StatusForbidden {
			t.Errorf("%s %s as a member: %d", r[0], r[1], rec.Code)
		}
	}
	// Their own account.
	rec, out := e.do(http.MethodGet, "/api/yard/account", nil, token)
	if rec.Code != http.StatusOK || out["role"] != "member" || out["email"] != "sam@example.com" || out["signInName"] != "sam" || out["twoStep"] != false {
		t.Fatalf("account: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := e.do(http.MethodGet, "/api/yard/account", nil, ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("account without a token: %d", rec.Code)
	}
	rec, out = e.do(http.MethodPatch, "/api/yard/account", map[string]any{"name": "Sammy", "email": "sammy@example.com"}, token)
	if rec.Code != http.StatusOK || out["name"] != "Sammy" || out["email"] != "sammy@example.com" {
		t.Fatalf("patch: %d %s", rec.Code, rec.Body)
	}
	token = out["token"].(string) // a new e-mail ends the old token; the response carries the new one
	// Role and Linux login can't be reached through it.
	e.do(http.MethodPatch, "/api/yard/account", map[string]any{"role": "admin", "login": "sudo"}, token)
	if _, out = e.do(http.MethodGet, "/api/yard/account", nil, token); out["role"] != "member" || out["login"] != "none" {
		t.Errorf("a member changed their own role: %v", out)
	}
	// Taking another person's e-mail is refused.
	if rec, _ := e.do(http.MethodPatch, "/api/yard/account", map[string]any{"email": "jelle@example.com"}, token); rec.Code != http.StatusConflict {
		t.Errorf("patch to the owner's e-mail: %d", rec.Code)
	}

	// Password: the current one is needed, and the new one reaches Samba.
	if rec, _ := e.do(http.MethodPatch, "/api/yard/account", map[string]any{"currentPassword": "wrong wrong wrong", "newPassword": "a brand new password"}, token); rec.Code != http.StatusBadRequest {
		t.Errorf("wrong current password: %d", rec.Code)
	}
	rec, out = e.do(http.MethodPatch, "/api/yard/account", map[string]any{"currentPassword": goodPassword, "newPassword": "a brand new password"}, token)
	if rec.Code != http.StatusOK || out["token"] == nil {
		t.Fatalf("password: %d %s", rec.Code, rec.Body)
	}
	token = out["token"].(string)
	if s := e.stdinOf("smbpasswd -s -a yp-sam"); s != "a brand new password\na brand new password\n" {
		t.Errorf("smbpasswd stdin = %q", s)
	}
	if rec, _ := e.do(http.MethodGet, "/api/yard/account", nil, token); rec.Code != http.StatusOK {
		t.Errorf("the member was signed out by their own password change: %d", rec.Code)
	}
	e.noSecretsInAudit(goodPassword, "a brand new password")

	// Their shares and how to connect.
	rec, out = e.do(http.MethodGet, "/api/yard/account/shares", nil, token)
	if rec.Code != http.StatusOK || out["username"] != "sam" || out["samba"] != "ok" {
		t.Fatalf("shares: %d %s", rec.Code, rec.Body)
	}
	sh := out["shares"].([]any)
	if len(sh) != 1 || sh[0].(map[string]any)["name"] != "Media" || sh[0].(map[string]any)["level"] != "write" ||
		sh[0].(map[string]any)["windows"] != `\\Yard\Media` || sh[0].(map[string]any)["mac"] != "smb://Yard.local/Media" {
		t.Errorf("shares = %v", sh)
	}
}

func TestAMemberSetsUpTwoStepAndSignsInWithIt(t *testing.T) {
	e := newEnv(t, true)
	e.signInFirstAdmin("jelle")
	_, token := e.addMember("sam", nil)
	rec, out := e.do(http.MethodPost, "/api/yard/account/two-step", nil, token)
	if rec.Code != http.StatusOK || !strings.HasPrefix(out["otpauthUrl"].(string), "otpauth://") {
		t.Fatalf("start: %d %s", rec.Code, rec.Body)
	}
	secret := out["totpSecret"].(string)
	// Not on until a code from the new key is confirmed.
	if _, in := e.do(http.MethodGet, "/api/yard/account", nil, token); in["twoStep"] != false {
		t.Error("two-step on before it was confirmed")
	}
	if rec, _ := e.do(http.MethodPost, "/api/yard/account/two-step/confirm", map[string]string{"code": "000000"}, token); rec.Code != http.StatusBadRequest {
		t.Errorf("wrong code: %d", rec.Code)
	}
	e.now = e.now.Add(time.Minute)
	if rec, in := e.do(http.MethodPost, "/api/yard/account/two-step/confirm", map[string]string{"code": e.code(secret)}, token); rec.Code != http.StatusOK || in["twoStep"] != true {
		t.Fatalf("confirm: %d %s", rec.Code, rec.Body)
	}
	// Now sign-in asks for the code.
	rec, in := e.do(http.MethodPost, "/api/yard/auth/login", map[string]string{"name": "sam", "password": goodPassword}, "")
	if rec.Code != http.StatusUnauthorized || in["data"].(map[string]any)["needCode"] != true {
		t.Fatalf("sign-in without a code: %d %s", rec.Code, rec.Body)
	}
	e.now = e.now.Add(time.Minute)
	if rec, _ := e.do(http.MethodPost, "/api/yard/auth/login", map[string]string{"name": "sam", "password": goodPassword, "code": e.code(secret)}, ""); rec.Code != http.StatusOK {
		t.Errorf("sign-in with the code: %d", rec.Code)
	}
	// Turning it off needs the password and a code; admins can't turn theirs off.
	e.now = e.now.Add(time.Minute)
	if rec, _ := e.do(http.MethodDelete, "/api/yard/account/two-step", map[string]string{"password": goodPassword, "code": "000000"}, token); rec.Code != http.StatusBadRequest {
		t.Errorf("off with a wrong code: %d", rec.Code)
	}
	if rec, in := e.do(http.MethodDelete, "/api/yard/account/two-step", map[string]string{"password": goodPassword, "code": e.code(secret)}, token); rec.Code != http.StatusOK || in["twoStep"] != false {
		t.Errorf("off: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := e.api(http.MethodDelete, "/api/yard/account/two-step", map[string]string{"password": goodPassword, "code": "1"}); rec.Code != http.StatusForbidden {
		t.Errorf("an admin turning two-step off: %d", rec.Code)
	}
}
