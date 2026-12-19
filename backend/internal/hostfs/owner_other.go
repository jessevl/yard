//go:build !unix

// @file owner_other.go
// @description Stand-ins for ownership and directory sync where they don't exist (Windows, where tests run during development; Yard itself never runs there).
package hostfs

import "io/fs"

// fileOwner reports no owner: Windows has no numeric owners to keep.
func fileOwner(fs.FileInfo) (Owner, bool) { return Owner{}, false }

// syncDir does nothing: Windows can't open a directory to sync it.
func syncDir(string) error { return nil }

// deviceOf reports no filesystem id: Windows has no st_dev, so nothing is skipped there.
var deviceOf = func(fs.FileInfo) (uint64, bool) { return 0, false }
