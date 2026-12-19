// @file hostshell_test.go
// @description The host shell's check that an admin's Linux user exists reads /etc/passwd through hostfs.
package server

import (
	"os"
	"path/filepath"
	"testing"

	"yard/internal/hostfs"
)

func TestHostUserExistsReadsPasswd(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "etc"), 0o755); err != nil {
		t.Fatal(err)
	}
	passwd := "root:x:0:0:root:/root:/bin/bash\njelle:x:1000:1000:Jelle:/home/jelle:/bin/bash\njellep:x:1001:1001::/home/jellep:/bin/bash\n"
	if err := os.WriteFile(filepath.Join(root, "etc/passwd"), []byte(passwd), 0o644); err != nil {
		t.Fatal(err)
	}
	fs, err := hostfs.New(hostfs.Options{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	exists := hostUserExists(fs)
	if !exists("jelle") || !exists("jellep") {
		t.Fatal("a user in /etc/passwd was not found")
	}
	if exists("smoke") || exists("jess") {
		t.Fatal("a name that is only a prefix of another user, or absent, was found")
	}
	if hostUserExists(nil) != nil {
		t.Fatal("without hostfs every user is taken to exist")
	}
	if err := os.Remove(filepath.Join(root, "etc/passwd")); err != nil {
		t.Fatal(err)
	}
	if !exists("smoke") {
		t.Fatal("an unreadable /etc/passwd refused everyone")
	}
}
