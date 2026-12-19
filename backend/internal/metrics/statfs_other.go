//go:build !linux

// @file statfs_other.go
// @description Yard only manages Linux hosts; elsewhere (development on Windows or macOS) the fake source is used.
package metrics

import "errors"

func statfs(string) (size, used, free uint64, err error) {
	return 0, 0, 0, errors.New("statfs: only on Linux; use the fake host")
}
