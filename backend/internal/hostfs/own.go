// @file own.go
// @description Ownership of share folders under the host root: read who owns a folder, give one folder to an account (top level only), or give a whole tree to it as one explicit, audited job. Chown and chmod are not host binaries Yard may run (hostexec allowlist), so this is the only place they happen.
// Used by: internal/shares (the share account owns share folders; "make this folder writable for the share").
//
// Only places Yard itself puts data may be owned: under /mnt, /srv and /media, never Yard's own data in /srv/yard, and
// never a mount point (the first level of /mnt and /media). Links are never followed. Modes are only widened (bits are
// added, none removed), so a private folder never becomes readable by everyone through this.
package hostfs

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"time"
)

// Audit actions for ownership changes.
const (
	ActionOwn     = "dir.own"
	ActionOwnTree = "tree.own"
)

// ErrNotOwnable: the path is not a place Yard hands to another account.
var ErrNotOwnable = errors.New("not a folder Yard may change the owner of")

// ownable checks that hostPath is a folder on a data disk or under /srv, and not a mount point or Yard's own data.
func ownable(hostPath string) error {
	els := splitPath(path.Clean("/" + hostPath))
	if len(els) < 2 {
		return fmt.Errorf("%s: %w", hostPath, ErrNotOwnable)
	}
	switch els[0] {
	case "mnt", "media":
		if len(els) < 3 {
			return fmt.Errorf("%s: %w (it is the top of a disk)", hostPath, ErrNotOwnable)
		}
	case "srv":
		if els[1] == "yard" {
			return fmt.Errorf("%s: %w (it is Yard's own data)", hostPath, ErrNotOwnable)
		}
	default:
		return fmt.Errorf("%s: %w", hostPath, ErrNotOwnable)
	}
	return nil
}

// OwnerOf reports who owns the file or directory (links are not followed). ok is false where the host has no numeric
// owners (development on Windows) or the path does not exist.
func (f *FS) OwnerOf(hostPath string) (owner Owner, ok bool, err error) {
	p, err := f.resolveEntry(hostPath)
	if err != nil {
		return Owner{}, false, err
	}
	fi, err := os.Lstat(p)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return Owner{}, false, nil
		}
		return Owner{}, false, fmt.Errorf("stat %s: %w", hostPath, err)
	}
	owner, ok = fileOwner(fi)
	return owner, ok, nil
}

// Own gives one directory (not what is inside it) to owner and adds the mode bits in add. It reports whether
// anything was changed; a directory that already has the owner and the bits is not a change and is not audited.
func (f *FS) Own(actor, hostPath string, owner Owner, add fs.FileMode) (bool, error) {
	if err := ownable(hostPath); err != nil {
		return false, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	p, err := f.Resolve(hostPath)
	if err != nil {
		return false, err
	}
	fi, err := os.Stat(p)
	if err != nil {
		return false, fmt.Errorf("stat %s: %w", hostPath, err)
	}
	if !fi.IsDir() {
		return false, fmt.Errorf("%s: not a directory", hostPath)
	}
	cur, known := fileOwner(fi)
	wantMode := fi.Mode().Perm() | add.Perm()
	if known && cur == owner && wantMode == fi.Mode().Perm() {
		return false, nil
	}
	started := time.Now()
	err = f.lchown(p, owner.UID, owner.GID)
	if err == nil && wantMode != fi.Mode().Perm() {
		err = os.Chmod(p, wantMode|fi.Mode()&(fs.ModeSetgid|fs.ModeSticky|fs.ModeSetuid))
	}
	f.record(actor, ActionOwn, hostPath, fmt.Appendf(nil, "%d:%d %o", owner.UID, owner.GID, wantMode), started, err)
	if err != nil {
		return false, fmt.Errorf("own %s: %w", hostPath, err)
	}
	return true, nil
}

// OwnResult counts what OwnTree looked at and changed.
type OwnResult struct {
	Files, Dirs int
	Changed     int
	// Links were skipped: a link is never followed and its target is never touched.
	Links int
	// OtherFS counts folders on another filesystem (a disk mounted inside the share) that were left out, as find -xdev does.
	OtherFS int
}

// OwnTree gives every file and directory under hostPath (and hostPath itself) to owner and adds addDir to directories
// and addFile to regular files. It never follows a link, never crosses into another filesystem (find -xdev), and it stops when ctx ends. It is meant for the explicit
// "make this folder writable" job, never run on its own. One audit record covers the whole run.
func (f *FS) OwnTree(ctx context.Context, actor, hostPath string, owner Owner, addDir, addFile fs.FileMode) (OwnResult, error) {
	var res OwnResult
	if err := ownable(hostPath); err != nil {
		return res, err
	}
	root, err := f.Resolve(hostPath)
	if err != nil {
		return res, err
	}
	rootInfo, err := os.Lstat(root)
	if err != nil {
		return res, fmt.Errorf("own %s: %w", hostPath, err)
	}
	rootDev, devKnown := deviceOf(rootInfo)
	started := time.Now()
	walkErr := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		if d.Type()&fs.ModeSymlink != 0 {
			res.Links++
			return nil
		}
		// A disk mounted inside the share is not the share: its owners stay as they are.
		if dev, ok := deviceOf(fi); devKnown && ok && dev != rootDev {
			res.OtherFS++
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		add := addFile
		if d.IsDir() {
			res.Dirs++
			add = addDir
		} else if fi.Mode().IsRegular() {
			res.Files++
		} else {
			return nil // sockets, devices and the like are left alone
		}
		cur, known := fileOwner(fi)
		want := fi.Mode().Perm() | add.Perm()
		if known && cur == owner && want == fi.Mode().Perm() {
			return nil
		}
		if err := f.lchown(p, owner.UID, owner.GID); err != nil {
			return err
		}
		if want != fi.Mode().Perm() {
			if err := os.Chmod(p, want|fi.Mode()&(fs.ModeSetgid|fs.ModeSticky|fs.ModeSetuid)); err != nil {
				return err
			}
		}
		res.Changed++
		return nil
	})
	f.record(actor, ActionOwnTree, hostPath, fmt.Appendf(nil, "%d:%d files=%d dirs=%d changed=%d", owner.UID, owner.GID, res.Files, res.Dirs, res.Changed), started, walkErr)
	if walkErr != nil {
		return res, fmt.Errorf("own %s: %w", hostPath, walkErr)
	}
	return res, nil
}
