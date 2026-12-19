//go:build linux

// @file freebytes_linux.go
// @description Free space of a filesystem through statfs(2), for the scratch folder of a restore by name.
// Used by: service.go.
package backups

import (
	"fmt"
	"syscall"
)

// freeBytes is what a normal user can still write at path (f_bavail).
func freeBytes(path string) (uint64, error) {
	var s syscall.Statfs_t
	if err := syscall.Statfs(path, &s); err != nil {
		return 0, fmt.Errorf("statfs %s: %w", path, err)
	}
	return s.Bavail * uint64(s.Bsize), nil
}
