//go:build linux

// @file statfs_linux.go
// @description Filesystem size and usage through statfs(2), which only Linux has in this form.
package metrics

import (
	"fmt"
	"syscall"
)

// statfs reports size, used and free bytes of the filesystem at path. Free is what a normal user can still write
// (f_bavail): the blocks reserved for root are neither used nor free, as df shows them.
func statfs(path string) (size, used, free uint64, err error) {
	var s syscall.Statfs_t
	if err := syscall.Statfs(path, &s); err != nil {
		return 0, 0, 0, fmt.Errorf("statfs %s: %w", path, err)
	}
	bs := uint64(s.Bsize)
	return s.Blocks * bs, (s.Blocks - s.Bfree) * bs, s.Bavail * bs, nil
}
