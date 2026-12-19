// @file namesfetch.go
// @description Reads stored files of a restore point back into Yard's scratch folder in as few restic calls as the free space allows (one `restore --include-file` per batch), and hands each batch to the caller before it is removed.
// Used by: namesget.go, namesrestore.go.
//
// restic restores each file at its full snapshot path below the target, so a blob lands at
// <scratch>/<batch>/<storage folder in the snapshot>/<blob>. A name from the index is never part of that path: only
// the blob value is, and only after SafeBlob. The restored file is opened without following links and must be a
// regular file inside the scratch folder, so a snapshot that holds a link where a blob should be reads nothing.
package backups

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// scratchReserve is left free on the scratch disk, and scratchBatchMax caps one batch so a huge restore is read in steps.
const (
	scratchReserve  int64 = 64 << 20
	scratchBatchMax int64 = 8 << 30
)

// blobRef is one stored file wanted from a restore point.
type blobRef struct {
	Blob string
	Size int64
}

// scratchBase is the folder temporary restores are made in, as the download of a plain path uses.
func (s *Service) scratchBase() (string, error) {
	base := filepath.Join(s.o.DataRoot, "backup-cache", "restore-tmp")
	return base, os.MkdirAll(base, 0o700)
}

// uniqueBlobs lists each blob once, in first-seen order.
func uniqueBlobs(refs []blobRef) []blobRef {
	seen := map[string]bool{}
	var out []blobRef
	for _, r := range refs {
		if !seen[r.Blob] {
			seen[r.Blob] = true
			out = append(out, r)
		}
	}
	return out
}

// planBatches splits blobs into groups that each fit the budget; a blob bigger than the budget is a plain refusal.
func planBatches(blobs []blobRef, budget int64) ([][]blobRef, error) {
	var out [][]blobRef
	var cur []blobRef
	var curSize int64
	for _, b := range blobs {
		if b.Size > budget {
			return nil, invalid("There is not enough free space on the disk Yard keeps its temporary files on to read a %s file back. Free some space and try again.", humanBytes(b.Size))
		}
		if curSize+b.Size > budget && len(cur) > 0 {
			out = append(out, cur)
			cur, curSize = nil, 0
		}
		cur = append(cur, b)
		curSize += b.Size
	}
	if len(cur) > 0 {
		out = append(out, cur)
	}
	return out, nil
}

// forBatches restores the blobs of a restore point batch by batch and calls use with the batch and a function that gives
// the local path of one of its blobs (or an error when it did not come back as a regular file). The batch is removed after use.
func (s *Service) forBatches(ctx context.Context, r resolved, actor, snap, storage string, blobs []blobRef, use func(batch []blobRef, local func(blob string) (string, error)) error) error {
	if strings.ContainsAny(storage, "*?[\\\n") {
		return invalid("This backup's files are in a folder whose name Yard cannot read them from.")
	}
	base, err := s.scratchBase()
	if err != nil {
		return err
	}
	budget := scratchBatchMax
	if free, ferr := s.o.FreeBytes(base); ferr == nil {
		if f := int64(free) - scratchReserve; f < budget {
			budget = f
		}
	}
	if budget <= 0 {
		return invalid("There is not enough free space on the disk Yard keeps its temporary files on. Free some space and try again.")
	}
	batches, err := planBatches(uniqueBlobs(blobs), budget)
	if err != nil {
		return err
	}
	for _, batch := range batches {
		if err := s.oneBatch(ctx, r, actor, snap, storage, base, batch, use); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) oneBatch(ctx context.Context, r resolved, actor, snap, storage, base string, batch []blobRef, use func([]blobRef, func(string) (string, error)) error) error {
	tmp, err := os.MkdirTemp(base, "names-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	var list strings.Builder
	for _, b := range batch {
		list.WriteString(path.Join(storage, b.Blob))
		list.WriteByte('\n')
	}
	incl := filepath.Join(tmp, "include.txt")
	if err := os.WriteFile(incl, []byte(list.String()), 0o600); err != nil {
		return err
	}
	root := filepath.Join(tmp, "files")
	if _, err := s.restic.RestoreIncludeFile(ctx, r.Repo, actor, snap, root, incl); err != nil {
		return err
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		// Nothing came back (none of the files is in the restore point): every blob then reads as missing.
		realRoot = root
	}
	return use(batch, func(blob string) (string, error) {
		return regularInside(realRoot, filepath.Join(realRoot, filepath.FromSlash(path.Join(storage, blob))))
	})
}

// regularInside returns p when it is a regular file that lies inside root once links are resolved.
func regularInside(root, p string) (string, error) {
	real, err := filepath.EvalSymlinks(p)
	if err != nil {
		return "", fmt.Errorf("a stored file is missing from the restore point: %w", fs.ErrNotExist)
	}
	if real != p || !strings.HasPrefix(real, root+string(filepath.Separator)) {
		return "", fmt.Errorf("a stored file in the restore point is a link, not a file")
	}
	st, err := os.Lstat(real)
	if err != nil || !st.Mode().IsRegular() {
		return "", fmt.Errorf("a stored file in the restore point is not a regular file")
	}
	return real, nil
}
