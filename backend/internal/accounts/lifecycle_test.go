// @file lifecycle_test.go
// @description Tests of outside-change detection and adoption, SSH keys and sudo, removing a person (typed confirmation, files kept), and the own-password page (home network only, rate limited, second factor for admins).
package accounts

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

// makeShare saves a share (with the folder and disk it needs) and returns its id.
func (e *env) makeShare(name string) string {
	e.t.Helper()
	app := e.srv.App
	dcol, _ := app.FindCollectionByNameOrId("disks")
	disk := core.NewRecord(dcol)
	disk.Set("serial", "s-"+name)
	disk.Set("role", "data")
	disk.Set("mount", "/mnt/"+name)
	if err := app.Save(disk); err != nil {
		e.t.Fatal(err)
	}
	fcol, _ := app.FindCollectionByNameOrId("folders")
	folder := core.NewRecord(fcol)
	folder.Set("name", name)
	folder.Set("disk", disk.Id)
	folder.Set("path", name)
	if err := app.Save(folder); err != nil {
		e.t.Fatal(err)
	}
	scol, _ := app.FindCollectionByNameOrId("shares")
	share := core.NewRecord(scol)
	share.Set("name", name)
	share.Set("folder", folder.Id)
	if err := app.Save(share); err != nil {
		e.t.Fatal(err)
	}
	return share.Id
}

// addShares makes a member who is an adopted Linux user without a shell and has one share, so the Linux and Samba
// checks of the older tests apply to them.
func (e *env) addShares(name string) string {
	e.t.Helper()
	e.acc.AddUserOutside(name, "/usr/sbin/nologin")
	share, err := e.srv.App.FindFirstRecordByData("shares", "name", "Files")
	shareID := ""
	if err == nil {
		shareID = share.Id
	} else {
		shareID = e.makeShare("Files")
	}
	rec, out := e.api(http.MethodPost, "/api/yard/people/adopt", map[string]any{
		"linuxName": name, "name": strings.ToUpper(name[:1]) + name[1:], "email": name + "@example.com", "role": "member",
		"password": goodPassword, "shares": map[string]string{shareID: "write"},
	})
	if rec.Code != http.StatusCreated {
		e.t.Fatalf("add %s: %d %s", name, rec.Code, rec.Body)
	}
	return out["person"].(map[string]any)["id"].(string)
}

// addAdmin makes an admin with a Linux login.
func (e *env) addAdmin(name string) string {
	e.t.Helper()
	rec, out := e.api(http.MethodPost, "/api/yard/people", map[string]any{
		"linuxName": name, "name": strings.ToUpper(name[:1]) + name[1:], "email": name + "@example.com", "role": "admin", "login": "shell", "password": goodPassword,
	})
	if rec.Code != http.StatusCreated {
		e.t.Fatalf("add admin %s: %d %s", name, rec.Code, rec.Body)
	}
	return out["person"].(map[string]any)["id"].(string)
}

func flagCodes(p map[string]any) []string {
	var out []string
	for _, f := range p["flags"].([]any) {
		out = append(out, f.(map[string]any)["code"].(string))
	}
	return out
}

func TestOutsideChangesAreFlaggedAndCanBeAccepted(t *testing.T) {
	e := newEnv(t, true)
	e.signInFirstAdmin("jelle")
	id := e.addShares("sam")
	e.addShares("nina")
	_, list := e.api(http.MethodGet, "/api/yard/people", nil)
	if len(list["people"].([]any)) != 3 || list["systemHidden"].(float64) < 4 {
		t.Fatalf("list = %v", list)
	}
	if got := flagCodes(findPerson(t, list, "sam")); len(got) != 0 {
		t.Fatalf("fresh person flagged: %v", got)
	}

	e.acc.SetPasswordOutside("sam", "changed with passwd")
	e.acc.SetSambaPasswordOutside("nina")
	e.acc.RemoveUserOutside("jelle")
	e.acc.AddUserOutside("kim", "/bin/bash")
	_, list = e.api(http.MethodPost, "/api/yard/people/scan", nil)
	if got := flagCodes(findPerson(t, list, "sam")); len(got) != 1 || got[0] != "password" {
		t.Errorf("sam flags = %v", got)
	}
	if got := flagCodes(findPerson(t, list, "nina")); len(got) != 1 || got[0] != "samba" {
		t.Errorf("nina flags = %v", got)
	}
	if got := flagCodes(findPerson(t, list, "jelle")); len(got) == 0 || got[0] != "missing" {
		t.Errorf("jelle flags = %v", got)
	}
	found := list["found"].([]any)
	if len(found) != 1 || found[0].(map[string]any)["linuxName"] != "kim" {
		t.Errorf("found = %v", found)
	}
	// Flags are in the audit log and the activity feed, once.
	n, _ := e.srv.App.CountRecords("audit", dbxHash("action", "people.outside_change"))
	if n != 3 {
		t.Errorf("outside_change audit records = %d, want 3", n)
	}
	e.api(http.MethodPost, "/api/yard/people/scan", nil)
	if n2, _ := e.srv.App.CountRecords("audit", dbxHash("action", "people.outside_change")); n2 != n {
		t.Errorf("a repeat scan audited again: %d", n2)
	}

	// Accepting takes the host's state as the new normal.
	if rec, _ := e.api(http.MethodPost, "/api/yard/people/"+id+"/accept", nil); rec.Code != http.StatusOK {
		t.Fatalf("accept: %d %s", rec.Code, rec.Body)
	}
	_, list = e.api(http.MethodGet, "/api/yard/people", nil)
	if got := flagCodes(findPerson(t, list, "sam")); len(got) != 0 {
		t.Errorf("sam still flagged: %v", got)
	}
}

func TestAcceptSetsAShellBackAndRefusesWhatNeedsAPassword(t *testing.T) {
	e := newEnv(t, true)
	e.signInFirstAdmin("jelle")
	id := e.addShares("sam")
	e.acc.AddUserOutside("tmp", "/bin/sh") // only to make the passwd file change below easy to reason about
	passwd := filepath.Join(e.root, "etc", "passwd")
	b, _ := os.ReadFile(passwd)
	if err := os.WriteFile(passwd, []byte(strings.Replace(string(b), "sam:x:1001:1001::/home/sam:/usr/sbin/nologin", "sam:x:1001:1001::/home/sam:/bin/bash", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	_, list := e.api(http.MethodPost, "/api/yard/people/scan", nil)
	if got := flagCodes(findPerson(t, list, "sam")); len(got) != 1 || got[0] != "shell" {
		t.Fatalf("flags = %v", got)
	}
	if rec, _ := e.api(http.MethodPost, "/api/yard/people/"+id+"/accept", nil); rec.Code != http.StatusOK || !e.called("usermod -s /usr/sbin/nologin sam") {
		t.Errorf("accept: %d, calls %q", rec.Code, e.calls())
	}
	// A person whose Linux user is gone can't be "accepted".
	e.acc.RemoveUserOutside("sam")
	if rec, _ := e.api(http.MethodPost, "/api/yard/people/"+id+"/accept", nil); rec.Code != http.StatusConflict {
		t.Errorf("accept of a missing user: %d", rec.Code)
	}
}

func TestSSHKeysAndSudo(t *testing.T) {
	e := newEnv(t, true)
	e.signInFirstAdmin("jelle")
	_, list := e.api(http.MethodGet, "/api/yard/people", nil)
	id := findPerson(t, list, "jelle")["id"].(string)
	keysFile := filepath.Join(e.root, "home", "jelle", ".ssh", "authorized_keys")
	if err := os.MkdirAll(filepath.Dir(keysFile), 0o700); err != nil {
		t.Fatal(err)
	}
	own := "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAAAgQC0 own@elsewhere\n"
	if err := os.WriteFile(keysFile, []byte(own), 0o600); err != nil {
		t.Fatal(err)
	}
	key := "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIGVyZGVyZGVyZGVyZGVyZGVyZGVyZGVyZGVyZGVyZGVy jelle@phone"
	rec, _ := e.api(http.MethodPatch, "/api/yard/people/"+id, map[string]any{"sshKeys": []string{key, key}, "sshEnabled": true, "login": "sudo"})
	if rec.Code != http.StatusOK {
		t.Fatalf("patch: %d %s", rec.Code, rec.Body)
	}
	b, _ := os.ReadFile(keysFile)
	if want := own + "# BEGIN yard\n" + key + "\n# END yard\n"; string(b) != want {
		t.Errorf("authorized_keys = %q, want %q", b, want)
	}
	if !e.called("usermod -aG sudo jelle") {
		t.Errorf("calls: %q", e.calls())
	}
	// Turning SSH off empties the block and leaves the person's own key.
	e.api(http.MethodPatch, "/api/yard/people/"+id, map[string]any{"sshEnabled": false})
	b, _ = os.ReadFile(keysFile)
	if want := own + "# BEGIN yard\n# END yard\n"; string(b) != want {
		t.Errorf("after turning off: %q", b)
	}
	// Sudo off rewrites the group list without sudo.
	e.api(http.MethodPatch, "/api/yard/people/"+id, map[string]any{"login": "shell"})
	if !e.called("usermod -G  jelle") && !e.called("usermod -G jelle") {
		t.Errorf("calls: %q", e.calls())
	}
	// Anything but a plain public key is refused.
	for _, bad := range []string{"not a key", `command="rm -rf /" ` + key, "ssh-ed25519 !!!notbase64 x"} {
		if rec, _ := e.api(http.MethodPatch, "/api/yard/people/"+id, map[string]any{"sshKeys": []string{bad}}); rec.Code != http.StatusBadRequest {
			t.Errorf("key %q: %d", bad, rec.Code)
		}
	}
	// Members get no login, no sudo and no keys, however it is asked.
	sam := e.addShares("sam")
	for _, patch := range []map[string]any{{"login": "shell"}, {"login": "sudo"}, {"sshKeys": []string{key}}} {
		if rec, _ := e.api(http.MethodPatch, "/api/yard/people/"+sam, patch); rec.Code != http.StatusBadRequest {
			t.Errorf("%v for a member: %d", patch, rec.Code)
		}
	}
}

func TestRemoveNeedsTheTypedNameAndKeepsFiles(t *testing.T) {
	e := newEnv(t, true)
	e.signInFirstAdmin("jelle")
	id := e.addShares("sam")
	if rec, _ := e.api(http.MethodPost, "/api/yard/people/"+id+"/remove", map[string]string{"confirm": "Sam"}); rec.Code != http.StatusBadRequest {
		t.Fatalf("wrong confirmation: %d", rec.Code)
	}
	if e.called("userdel") {
		t.Fatal("userdel ran without the typed name")
	}
	rec, out := e.api(http.MethodPost, "/api/yard/people/"+id+"/remove", map[string]string{"confirm": "sam"})
	if rec.Code != http.StatusOK {
		t.Fatalf("remove: %d %s", rec.Code, rec.Body)
	}
	if !e.called("userdel sam") || e.called("userdel -r") || !e.called("pdbedit -x -u sam") {
		t.Errorf("calls: %q", e.calls())
	}
	for _, c := range e.exec.Calls() {
		if c.Name == "userdel" && c.Confirm == "" {
			t.Error("userdel carried no confirmation token")
		}
	}
	_ = out
	if strings.Contains(rec.Body.String(), "could not be removed") {
		t.Errorf("the Samba user stayed: %s", rec.Body)
	}
	if _, err := e.srv.App.FindRecordById("users", id); err == nil {
		t.Error("record still exists")
	}
	if b, _ := os.ReadFile(filepath.Join(e.root, "etc", "passwd")); strings.Contains(string(b), "sam:") {
		t.Error("sam is still in passwd")
	}
}

func TestRemoveGuards(t *testing.T) {
	e := newEnv(t, true)
	e.signInFirstAdmin("jelle")
	_, list := e.api(http.MethodGet, "/api/yard/people", nil)
	me := findPerson(t, list, "jelle")["id"].(string)
	if rec, _ := e.api(http.MethodPost, "/api/yard/people/"+me+"/remove", map[string]string{"confirm": "jelle"}); rec.Code != http.StatusConflict {
		t.Errorf("removing yourself: %d", rec.Code)
	}
	if rec, _ := e.api(http.MethodPost, "/api/yard/people/nope/remove", map[string]string{"confirm": "x"}); rec.Code != http.StatusNotFound {
		t.Errorf("unknown person: %d", rec.Code)
	}
	if e.called("userdel") {
		t.Error("userdel ran")
	}
}

func TestRemoveCanMoveTheHome(t *testing.T) {
	e := newEnv(t, true)
	e.signInFirstAdmin("jelle")
	rec, out := e.api(http.MethodPost, "/api/yard/people", map[string]any{"linuxName": "anna", "email": "anna@example.com", "role": "admin", "login": "shell", "password": goodPassword})
	if rec.Code != http.StatusCreated {
		t.Fatal(rec.Body)
	}
	id := out["person"].(map[string]any)["id"].(string)
	if err := os.WriteFile(filepath.Join(e.root, "home", "anna", "notes.txt"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(e.root, "srv", "archive"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"/etc", "/srv/missing", "relative"} {
		if rec, _ := e.api(http.MethodPost, "/api/yard/people/"+id+"/remove", map[string]string{"confirm": "anna", "moveHomeTo": bad}); rec.Code != http.StatusBadRequest {
			t.Errorf("move to %q: %d", bad, rec.Code)
		}
	}
	if e.called("userdel") {
		t.Fatal("a refused move still removed the user")
	}
	rec, out = e.api(http.MethodPost, "/api/yard/people/"+id+"/remove", map[string]string{"confirm": "anna", "moveHomeTo": "/srv/archive"})
	if rec.Code != http.StatusOK || out["filesAt"] != "/srv/archive/anna" {
		t.Fatalf("remove: %d %s", rec.Code, rec.Body)
	}
	if b, err := os.ReadFile(filepath.Join(e.root, "srv", "archive", "anna", "notes.txt")); err != nil || string(b) != "keep" {
		t.Errorf("moved file: %q, %v", b, err)
	}
}

func TestOwnPasswordPage(t *testing.T) {
	e := newEnv(t, true)
	secret := e.signInFirstAdmin("jelle")
	e.addShares("sam")
	change := func(remote string, body map[string]string) (int, map[string]any) {
		rec, out := e.doFrom(remote, http.MethodPost, "/api/yard/me/password", body, "")
		return rec.Code, out
	}
	good := map[string]string{"name": "sam", "currentPassword": goodPassword, "newPassword": "a brand new password"}

	if code, _ := change("203.0.113.9:4000", good); code != http.StatusForbidden {
		t.Errorf("from the internet: %d", code)
	}
	if code, _ := change("100.64.1.2:4000", map[string]string{"name": "sam", "currentPassword": "nope nope nope", "newPassword": "a brand new password"}); code != http.StatusBadRequest {
		t.Errorf("wrong password: %d", code)
	}
	if code, out := change("192.168.1.9:4000", map[string]string{"name": "ghost", "currentPassword": "x", "newPassword": "a brand new password"}); code != http.StatusBadRequest || out["message"] != wrongCredentials {
		t.Errorf("unknown name: %d %v", code, out)
	}
	if code, _ := change("192.168.1.9:4000", map[string]string{"name": "sam", "currentPassword": goodPassword, "newPassword": "short"}); code != http.StatusBadRequest {
		t.Errorf("short new password: %d", code)
	}
	if code, out := change("192.168.1.9:4000", good); code != http.StatusOK {
		t.Fatalf("change: %d %v", code, out)
	}
	if s := e.stdinOf("chpasswd"); s != "sam:a brand new password\n" {
		t.Errorf("chpasswd stdin = %q", s)
	}
	if !strings.Contains(e.stdinOf("smbpasswd -s -a sam"), "a brand new password") {
		t.Error("Samba did not get the new password")
	}
	e.noSecretsInAudit("a brand new password", goodPassword)

	// An admin must also give a code from the authenticator.
	e.now = e.now.Add(time.Minute)
	adminBody := map[string]string{"name": "jelle", "currentPassword": goodPassword, "newPassword": "admins new password"}
	if code, _ := change("192.168.1.9:4000", adminBody); code != http.StatusBadRequest {
		t.Errorf("admin without a code: %d", code)
	}
	adminBody["code"] = e.code(secret)
	if code, out := change("192.168.1.9:4000", adminBody); code != http.StatusOK {
		t.Fatalf("admin change: %d %v", code, out)
	}
	if rec, _ := e.api(http.MethodGet, "/api/yard/people", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("the admin's old session survived a password change: %d", rec.Code)
	}
}

func TestOwnPasswordPageIsRateLimited(t *testing.T) {
	e := newEnv(t, true)
	e.signInFirstAdmin("jelle")
	body := map[string]string{"name": "jelle", "currentPassword": "wrong wrong wrong", "newPassword": "a brand new password"}
	last := 0
	for i := 0; i < 7; i++ {
		rec, _ := e.doFrom("192.168.1.9:4000", http.MethodPost, "/api/yard/me/password", body, "")
		last = rec.Code
	}
	if last != http.StatusTooManyRequests {
		t.Errorf("seventh attempt: %d", last)
	}
}

// With the shares collections present (migration 016), a person's access is listed and removing the person drops it.
func TestRemovingAPersonDropsTheirShareAccess(t *testing.T) {
	e := newEnv(t, true)
	e.signInFirstAdmin("jelle")
	id := e.addShares("sam")
	app := e.srv.App
	// A folder-less share cannot be saved (relation), so make the folder and its disk first.
	dcol, _ := app.FindCollectionByNameOrId("disks")
	disk := core.NewRecord(dcol)
	disk.Set("serial", "s1")
	disk.Set("role", "data")
	disk.Set("mount", "/mnt/data")
	if err := app.Save(disk); err != nil {
		t.Fatal(err)
	}
	fcol, _ := app.FindCollectionByNameOrId("folders")
	folder := core.NewRecord(fcol)
	folder.Set("name", "Media")
	folder.Set("disk", disk.Id)
	folder.Set("path", "Media")
	if err := app.Save(folder); err != nil {
		t.Fatal(err)
	}
	scol, _ := app.FindCollectionByNameOrId("shares")
	share := core.NewRecord(scol)
	share.Set("name", "Media")
	share.Set("folder", folder.Id)
	if err := app.Save(share); err != nil {
		t.Fatal(err)
	}
	acol, _ := app.FindCollectionByNameOrId("share_access")
	grant := core.NewRecord(acol)
	grant.Set("share", share.Id)
	grant.Set("user", id)
	grant.Set("level", "write")
	if err := app.Save(grant); err != nil {
		t.Fatal(err)
	}

	_, list := e.api(http.MethodGet, "/api/yard/people", nil)
	if sh, _ := findPerson(t, list, "sam")["shares"].([]any); len(sh) != 2 {
		t.Fatalf("sam's shares in the list: %v", findPerson(t, list, "sam")["shares"])
	}
	if rec, _ := e.api(http.MethodPost, "/api/yard/people/"+id+"/remove", map[string]string{"confirm": "sam"}); rec.Code != http.StatusOK {
		t.Fatalf("remove: %d %s", rec.Code, rec.Body)
	}
	if _, err := app.FindRecordById("share_access", grant.Id); err == nil {
		t.Error("the access row survived the person")
	}
	if _, err := app.FindRecordById("shares", share.Id); err != nil {
		t.Error("the share itself must stay")
	}
}

// A removed person's UID is never given to the next person, whose account would own the old files.
func TestANewPersonNeverGetsARemovedPersonsUID(t *testing.T) {
	e := newEnv(t, true)
	e.signInFirstAdmin("jelle")
	sam := e.addAdmin("sam") // uid 1001, the highest
	if rec, _ := e.api(http.MethodPost, "/api/yard/people/"+sam+"/remove", map[string]string{"confirm": "sam"}); rec.Code != http.StatusOK {
		t.Fatalf("remove: %d %s", rec.Code, rec.Body)
	}
	// Without the mark, useradd (and the fake) would hand 1001 out again.
	e.addAdmin("kim")
	if !e.called("useradd -m -s /bin/bash -U -c Kim --uid 1002 kim") {
		t.Errorf("calls: %q", e.calls())
	}
}

// UID_MAX from the host's login.defs bounds the choice; past it useradd is left to pick.
func TestNextUIDStaysWithinLoginDefs(t *testing.T) {
	e := newEnv(t, true)
	if err := os.WriteFile(filepath.Join(e.root, "etc", "login.defs"), []byte("# comment\nUID_MIN\t\t\t 2000\nUID_MAX\t\t\t 2001\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	e.signInFirstAdmin("jelle")
	e.addAdmin("sam")
	if !e.called("useradd -m -s /bin/bash -U --uid 2000 jelle") || !e.called("useradd -m -s /bin/bash -U -c Sam --uid 2001 sam") {
		t.Errorf("calls: %q", e.calls())
	}
	e.addAdmin("kim") // 2002 is past UID_MAX
	if !e.called("useradd -m -s /bin/bash -U -c Kim kim") {
		t.Errorf("calls: %q", e.calls())
	}
}

// The shares follow a change of someone's Samba user straight away (the 60 s loop is only the safety net).
func TestSambaChangesNotifyTheShares(t *testing.T) {
	e := newEnv(t, true)
	var n int
	e.svc.OnSambaChange(func() { n++ })
	e.signInFirstAdmin("jelle")
	n = 0
	sam := e.addShares("sam")
	if n != 1 {
		t.Errorf("after create: %d notifications", n)
	}
	if rec, _ := e.api(http.MethodPost, "/api/yard/people/"+sam+"/password", map[string]string{"password": goodPassword + "x"}); rec.Code != http.StatusNoContent && rec.Code != http.StatusOK {
		t.Fatalf("password: %d %s", rec.Code, rec.Body)
	}
	if n != 2 {
		t.Errorf("after password: %d notifications", n)
	}
	if rec, _ := e.api(http.MethodPost, "/api/yard/people/"+sam+"/remove", map[string]string{"confirm": "sam"}); rec.Code != http.StatusOK {
		t.Fatalf("remove: %d", rec.Code)
	}
	if n != 3 {
		t.Errorf("after remove: %d notifications", n)
	}
}
