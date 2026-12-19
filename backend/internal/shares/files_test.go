// @file files_test.go
// @description Test double for the share folders' owners: the real hostfs for everything else, but ownership is kept in a map, because a test is not root and Windows has no owners.
package shares

import (
	"context"
	"io/fs"

	"yard/internal/hostfs"
)

// ownerFiles wraps hostfs and answers ownership questions from owners (host path -> owner). Unlisted paths are root's.
type ownerFiles struct {
	*hostfs.FS
	owners map[string]hostfs.Owner
	// owned records Own calls; trees records OwnTree calls (host paths).
	owned, trees []string
}

func (o *ownerFiles) OwnerOf(p string) (hostfs.Owner, bool, error) {
	if ow, ok := o.owners[p]; ok {
		return ow, true, nil
	}
	return hostfs.Owner{}, true, nil
}

func (o *ownerFiles) Own(_ string, p string, owner hostfs.Owner, _ fs.FileMode) (bool, error) {
	o.owners[p] = owner
	o.owned = append(o.owned, p)
	return true, nil
}

func (o *ownerFiles) OwnTree(_ context.Context, _ string, p string, owner hostfs.Owner, _, _ fs.FileMode) (hostfs.OwnResult, error) {
	o.owners[p] = owner
	o.trees = append(o.trees, p)
	return hostfs.OwnResult{Files: 3, Dirs: 1, Changed: 4}, nil
}
