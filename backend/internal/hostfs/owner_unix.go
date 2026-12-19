//go:build unix

// @file owner_unix.go
// @description File ownership and directory sync on Unix, where Yard runs: an edited shared file keeps its owner, and a rename is made durable.
package hostfs

import (
	"fmt"
	"io/fs"
	"os"
	"syscall"
)

// fileOwner returns the numeric owner of fi.
func fileOwner(fi fs.FileInfo) (Owner, bool) {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return Owner{}, false
	}
	return Owner{UID: int(st.Uid), GID: int(st.Gid)}, true
}

// deviceOf returns the id of the filesystem fi lives on (st_dev). It is a variable so tests can simulate a mount.
var deviceOf = func(fi fs.FileInfo) (uint64, bool) {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	return uint64(st.Dev), true //nolint:unconvert // Dev is 32 or 64 bits by platform
}

// syncDir flushes a directory's entries, so a rename into it survives a power cut.
func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return fmt.Errorf("open %s: %w", dir, err)
	}
	defer d.Close()
	if err := d.Sync(); err != nil {
		return fmt.Errorf("sync %s: %w", dir, err)
	}
	return nil
}
