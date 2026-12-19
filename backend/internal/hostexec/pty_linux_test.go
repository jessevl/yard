//go:build linux

// @file pty_linux_test.go
// @description Where a pseudo-terminal is allocated: the host's devpts when Yard's container can see it, otherwise its own.
package hostexec

import (
	"os"
	"testing"
)

func TestPtyLocations(t *testing.T) {
	if ptmx, dir := ptyLocations(t.TempDir()); ptmx != "/dev/ptmx" || dir != "/dev/pts" {
		t.Errorf("no host devpts: %s %s", ptmx, dir)
	}
	// A device node needs root to create, so the real /dev/null stands in for the host's ptmx through a symlink.
	root := t.TempDir()
	if err := os.Symlink("/dev/null", root+"/ptmx"); err != nil {
		t.Fatal(err)
	}
	if ptmx, dir := ptyLocations(root); ptmx != root+"/ptmx" || dir != root {
		t.Errorf("host devpts: %s %s", ptmx, dir)
	}
}
