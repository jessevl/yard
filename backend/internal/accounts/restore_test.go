// @file restore_test.go
// @description Tests for bringing people back after a settings restore: Linux users recreated with role, sudo and keys, the Linux hash restored from the backup's shadow with `chpasswd -e`, Samba left pending, a user that already exists left alone.
package accounts

import (
	"context"
	"strings"
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/auth"
)

func (e *env) savePerson(name, role string, sudo bool, keys string) *core.Record {
	e.t.Helper()
	users, err := e.srv.App.FindCollectionByNameOrId("users")
	if err != nil {
		e.t.Fatal(err)
	}
	rec := core.NewRecord(users)
	rec.Set("linuxName", name)
	rec.Set("name", strings.ToUpper(name[:1])+name[1:])
	rec.Set("role", role)
	rec.Set("uid", 1234)
	rec.Set("linuxUser", true)
	rec.Set("login", role == auth.RoleAdmin)
	rec.Set("sambaUser", name)
	rec.Set("sudo", sudo)
	rec.Set("sshKeys", keys)
	rec.Set("sshEnabled", keys != "")
	rec.SetPassword(goodPassword)
	rec.SetVerified(true)
	if err := e.srv.App.Save(rec); err != nil {
		e.t.Fatal(err)
	}
	return rec
}

func TestRestorePeopleRecreatesLinuxUsersAndLeavesExistingOnesAlone(t *testing.T) {
	e := newEnv(t, true)
	e.savePerson("ann", auth.RoleAdmin, true, "ssh-ed25519 AAAAC3Nza ann@laptop")
	e.savePerson("bob", auth.RoleMember, false, "")
	e.savePerson("carl", auth.RoleMember, false, "")
	e.acc.AddUserOutside("carl", "/bin/bash")
	shadow := []byte("root:$6$x$y:1:0:99999:7:::\nann:$6$salt$ann-hash/with.chars:19000:0:99999:7:::\nbob:!:19000:0:99999:7:::\ncarl:$6$s$c:19000::::::\n")

	got, err := e.svc.RestorePeople(context.Background(), "system", shadow)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]RestoredPerson{}
	for _, r := range got {
		by[r.LinuxName] = r
	}
	if r := by["ann"]; r.Outcome != RestoredCreated || !r.LinuxPassword || !r.NeedsPassword {
		t.Errorf("ann: %+v", r)
	}
	if r := by["bob"]; r.Outcome != RestoredCreated || r.LinuxPassword || !r.NeedsPassword {
		t.Errorf("bob (locked in the backup): %+v", r)
	}
	if r := by["carl"]; r.Outcome != RestoredPresent || r.NeedsPassword {
		t.Errorf("carl already existed: %+v", r)
	}
	for _, w := range []string{"useradd -m -s /bin/bash -U -c Ann --uid 1235 ann", "useradd -M -s /usr/sbin/nologin -U -c Bob --uid 1236 bob", "usermod -aG sudo ann", "chpasswd -e"} {
		if !e.called(w) {
			t.Errorf("missing command %q in %q", w, e.calls())
		}
	}
	if e.called("useradd -M -s /usr/sbin/nologin -U carl") || e.called("smbpasswd") {
		t.Errorf("carl was touched or Samba was given a password: %q", e.calls())
	}
	if s := e.stdinOf("chpasswd -e"); s != "ann:$6$salt$ann-hash/with.chars\n" {
		t.Errorf("hash stdin = %q", s)
	}
	rec, _ := e.srv.App.FindFirstRecordByData("users", "linuxName", "ann")
	if !rec.GetBool("smbPending") || rec.GetString("externalChange") != "restored" || rec.GetInt("uid") < 1000 || rec.GetInt("uid") == 1234 {
		t.Errorf("ann's record: pending %v flag %q uid %d", rec.GetBool("smbPending"), rec.GetString("externalChange"), rec.GetInt("uid"))
	}
	if carl, _ := e.srv.App.FindFirstRecordByData("users", "linuxName", "carl"); carl.GetString("externalChange") != "" || carl.GetInt("uid") != 1234 {
		t.Errorf("carl's record was changed")
	}
	// Running it again changes nothing: every user exists now.
	n := len(e.calls())
	again, err := e.svc.RestorePeople(context.Background(), "system", shadow)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range again {
		if r.Outcome != RestoredPresent {
			t.Errorf("second run: %+v", r)
		}
	}
	for _, c := range e.calls()[n:] {
		if strings.HasPrefix(c, "useradd") || strings.HasPrefix(c, "chpasswd") {
			t.Errorf("second run changed the host: %q", c)
		}
	}
	e.noSecretsInAudit("$6$salt$ann-hash")
}

func TestHashesOfKeepsOnlyUsableHashes(t *testing.T) {
	got := hashesOf([]byte("a:$y$j9T$abc.def/ghi:1::::::\nb:!$6$x:1:::\nc:*:1:::\nd::1:::\n"))
	if len(got) != 1 || got["a"] != "$y$j9T$abc.def/ghi" {
		t.Errorf("%v", got)
	}
}
