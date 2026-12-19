//go:build !linux

// @file freebytes_other.go
// @description Free space is only known on Linux; elsewhere (development on another system) it is unknown and the check is skipped.
// Used by: service.go.
package backups

import "errors"

func freeBytes(string) (uint64, error) { return 0, errors.New("free space: only on Linux") }
