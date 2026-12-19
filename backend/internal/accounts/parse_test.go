// @file parse_test.go
// @description Golden-file tests of the passwd, shadow, group and pdbedit parsers.
package accounts

import (
	"os"
	"testing"
)

func read(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParsePasswd(t *testing.T) {
	got := ParsePasswd(read(t, "passwd"))
	if len(got) != 11 {
		t.Fatalf("%d entries", len(got))
	}
	sam := got[8]
	if sam != (PasswdEntry{Name: "sam", UID: 1001, GID: 1001, Comment: "Sam", Home: "/home/sam", Shell: "/usr/sbin/nologin"}) {
		t.Fatalf("sam: %+v", sam)
	}
}

func TestParseShadowKeepsNoHash(t *testing.T) {
	got := ParseShadow(read(t, "shadow"))
	byName := map[string]ShadowEntry{}
	for _, s := range got {
		byName[s.Name] = s
	}
	if e := byName["jelle"]; e.Locked || e.LastChange != 20390 {
		t.Fatalf("jelle: %+v", e)
	}
	if e := byName["nina"]; !e.Locked || e.LastChange != 20400 {
		t.Fatalf("nina: %+v", e)
	}
}

func TestParseGroup(t *testing.T) {
	var sudo GroupEntry
	for _, g := range ParseGroup(read(t, "group")) {
		if g.Name == "sudo" {
			sudo = g
		}
	}
	if sudo.GID != 27 || len(sudo.Members) != 1 || sudo.Members[0] != "jelle" {
		t.Fatalf("sudo: %+v", sudo)
	}
}

func TestParsePdbedit(t *testing.T) {
	got := ParsePdbedit(read(t, "pdbedit-v"))
	if len(got) != 3 {
		t.Fatalf("%d users: %+v", len(got), got)
	}
	if got[1].Name != "sam" || got[1].PasswordSet != "Fri, 23 Oct 2026 18:30:00 UTC" || got[1].Disabled {
		t.Fatalf("sam: %+v", got[1])
	}
	if !got[2].Disabled {
		t.Fatalf("nina should be disabled: %+v", got[2])
	}
}
