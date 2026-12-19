// @file dirs.go
// @description Directories, removal, links and stat under the host root: what deploying, removing and adopting an app need beyond writing files. Every change is audited like the other writes.
// Used by: internal/deploy (app folders, app directories, adoption links).
//
// Removal never follows a link at the last path element: removing an adoption link must delete the link and never
// reach into the directory it points at.
package hostfs

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Audit actions for directory work.
const (
	ActionMkdir   = "dir.create"
	ActionRemove  = "file.remove"
	ActionSymlink = "file.link"
)

// Stat describes a host path, following links.
func (f *FS) Stat(hostPath string) (fs.FileInfo, error) {
	p, err := f.Resolve(hostPath)
	if err != nil {
		return nil, err
	}
	fi, err := os.Stat(p)
	if err != nil {
		return nil, fmt.Errorf("stat %s: %w", hostPath, err)
	}
	return fi, nil
}

// MkdirAll creates a directory and its parents. It reports whether anything was created; an existing directory is
// not a change and is not audited.
func (f *FS) MkdirAll(actor, hostPath string, mode fs.FileMode, owner *Owner) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, err := f.Resolve(hostPath)
	if err != nil {
		return false, err
	}
	if fi, statErr := os.Stat(p); statErr == nil {
		if fi.IsDir() {
			return false, nil
		}
		return false, fmt.Errorf("%s: exists and is not a directory", hostPath)
	}
	started := time.Now()
	err = os.MkdirAll(p, mode)
	if err == nil && owner != nil {
		err = os.Chown(p, owner.UID, owner.GID)
	}
	f.record(actor, ActionMkdir, hostPath, nil, started, err)
	if err != nil {
		return false, fmt.Errorf("create %s: %w", hostPath, err)
	}
	return true, nil
}

// Remove deletes a file, a link (not its target) or an empty directory. A missing path is not an error.
func (f *FS) Remove(actor, hostPath string) error {
	return f.remove(actor, hostPath, false)
}

// RemoveAll deletes a directory with everything in it, or a link without touching its target. It refuses the host's
// root and the top two levels (/srv, /srv/yard…), so a bad argument cannot take a whole tree with it; callers pass the
// directory of one app.
func (f *FS) RemoveAll(actor, hostPath string) error {
	if slices.Contains(strings.Split(hostPath, "/"), "..") {
		return fmt.Errorf("%s: %w", hostPath, ErrOutsideRoot)
	}
	if len(splitPath(path.Clean(hostPath))) < 3 {
		return fmt.Errorf("%s: refusing to remove a top-level directory", hostPath)
	}
	return f.remove(actor, hostPath, true)
}

// RemoveContents deletes everything inside a directory and keeps the directory itself, for a folder that is also a mount
// point inside a container (the old copy of files split off ./data: removing the folder would pull the mount point from under
// the running app). The path must be a real directory, not a link; it has the same refusals as RemoveAll. One audit record.
func (f *FS) RemoveContents(actor, hostPath string) error {
	if slices.Contains(strings.Split(hostPath, "/"), "..") {
		return fmt.Errorf("%s: %w", hostPath, ErrOutsideRoot)
	}
	if len(splitPath(path.Clean(hostPath))) < 3 {
		return fmt.Errorf("%s: refusing to empty a top-level directory", hostPath)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	p, err := f.resolveEntry(hostPath)
	if err != nil {
		return err
	}
	fi, err := os.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("empty %s: %w", hostPath, err)
	}
	if !fi.IsDir() {
		return fmt.Errorf("empty %s: not a directory", hostPath)
	}
	started := time.Now()
	entries, err := os.ReadDir(p)
	for _, e := range entries {
		if err == nil {
			err = os.RemoveAll(filepath.Join(p, e.Name()))
		}
	}
	f.record(actor, ActionRemove, hostPath+"/*", nil, started, err)
	if err != nil {
		return fmt.Errorf("empty %s: %w", hostPath, err)
	}
	return nil
}

func (f *FS) remove(actor, hostPath string, all bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, err := f.resolveEntry(hostPath)
	if err != nil {
		return err
	}
	if _, statErr := os.Lstat(p); errors.Is(statErr, fs.ErrNotExist) {
		return nil
	}
	started := time.Now()
	if all {
		err = os.RemoveAll(p)
	} else {
		err = os.Remove(p)
	}
	f.record(actor, ActionRemove, hostPath, nil, started, err)
	if err != nil {
		return fmt.Errorf("remove %s: %w", hostPath, err)
	}
	return nil
}

// Symlink makes hostPath a link to target (a host path). The link must not exist.
func (f *FS) Symlink(actor, target, hostPath string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !strings.HasPrefix(target, "/") {
		return fmt.Errorf("%q: link targets are absolute host paths", target)
	}
	p, err := f.resolveEntry(hostPath)
	if err != nil {
		return err
	}
	started := time.Now()
	// The link holds the host path as written: it is resolved by the host (and by this FS) later, never by the container.
	err = os.Symlink(target, p)
	f.record(actor, ActionSymlink, hostPath, []byte(target), started, err)
	if err != nil {
		return fmt.Errorf("link %s: %w", hostPath, err)
	}
	return nil
}

// Lstat describes a host path without following a link at its last element.
func (f *FS) Lstat(hostPath string) (fs.FileInfo, error) {
	p, err := f.resolveEntry(hostPath)
	if err != nil {
		return nil, err
	}
	fi, err := os.Lstat(p)
	if err != nil {
		return nil, fmt.Errorf("stat %s: %w", hostPath, err)
	}
	return fi, nil
}

// resolveEntry resolves the directory part of hostPath and keeps its last element as it is, so a link there stays a link.
func (f *FS) resolveEntry(hostPath string) (string, error) {
	if !strings.HasPrefix(hostPath, "/") || slices.Contains(strings.Split(hostPath, "/"), "..") {
		return "", fmt.Errorf("%s: %w", hostPath, ErrOutsideRoot)
	}
	clean := path.Clean(hostPath)
	if clean == "/" {
		return "", fmt.Errorf("%s: refusing the host's root", hostPath)
	}
	dir, err := f.Resolve(path.Dir(clean))
	if err != nil {
		return "", err
	}
	return dir + string(os.PathSeparator) + path.Base(clean), nil
}

// ActionMove is the audit action of Move.
const ActionMove = "file.move"

// Move renames a directory to a new path on the same filesystem, for handing a removed person's home to someone who
// asked for it. The destination must not exist (nothing is overwritten) and its parent must. A move across
// filesystems fails with the operating system's error, because copying a tree is a different, much longer job.
func (f *FS) Move(actor, from, to string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	src, err := f.resolveEntry(from)
	if err != nil {
		return err
	}
	dst, err := f.resolveEntry(to)
	if err != nil {
		return err
	}
	if len(splitPath(path.Clean(from))) < 2 {
		return fmt.Errorf("%s: refusing to move a top-level directory", from)
	}
	if _, err := os.Lstat(dst); err == nil {
		return fmt.Errorf("%s already exists", to)
	}
	started := time.Now()
	err = os.Rename(src, dst)
	f.record(actor, ActionMove, from, []byte(to), started, err)
	if err != nil {
		return fmt.Errorf("move %s to %s: %w", from, to, err)
	}
	return nil
}
