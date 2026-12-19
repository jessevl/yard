// @file place.go
// @description Places many new files and folders under one host folder in one operation (a restore by name): never replaces, copies from Yard's own scratch folder, sets modified times, gives what it creates the owner and group of the folder it lands in, one audit record for the whole run.
// Used by: internal/backups (restore by name).
//
// The files of a restore by name arrive under hash names in Yard's scratch folder and must land under their real
// names, so restic cannot write them where they belong. This is the one place that does it: every path is resolved
// inside the host root like any other write, a name that exists is refused (the caller picks another), and a run of
// thousands of files leaves one audit record instead of thousands.
//
// Containment: Resolve checks symlinks, but a path string checked once and used later can be swapped in between, and
// once a folder the run made belongs to the share's owner, that person could swap it for a link while root is still
// writing. So the run opens one os.Root on the nearest folder that existed before it (resolved with FS.Resolve), and every
// create, chown, chtimes and lookup goes through it, addressed relative to that folder: a component that is, or becomes, a
// link leaving that folder makes the call fail instead of being followed. Links that stay inside that folder are followed
// by os.Root (the person owns that folder anyway); the Placer itself refuses a link as a path it is asked to create
// below, because it looks every level up with Lstat. Nothing of the run is path-based any more except finding that first
// folder, which happens once, before anything is written.
//
// Ownership: Yard runs as root, so a new file would belong to root and a person on the network could not open it in a
// shared folder. Everything the run creates therefore takes the owner and group of the nearest folder that existed
// before the run (the folder it lands in, or its nearest existing parent). Files are given as they are written; the
// folders the run made are given only at the end (Done, deepest first), so the tree stays root-owned while it is being
// filled and nothing is handed over before it is finished. A failed run hands over what it made all the same: a half
// tree with some owners and some not is worse than one the person can open and delete. What existed before is never
// changed. The change is best effort: where it is refused (not root, a filesystem without owners) the files are kept as written and
// the audit record says how many were left as they were.
package hostfs

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// ActionPlace is the audit action of a placed run.
const ActionPlace = "file.place"

// Placer writes new files and folders for one run.
type Placer struct {
	fs      *FS
	actor   string
	root    string
	started time.Time
	files   int
	dirs    int

	// base is the container path of the nearest folder that existed before the run, rt an os.Root opened on it.
	base string
	// cand is that folder as a host path, as named (links not resolved).
	cand    string
	rt      *os.Root
	opened  bool
	openErr error

	// owner is who the new files and folders are given to: the owner of base.
	owner *Owner
	// made are the folders this run created (relative to base), given at the end.
	made    []string
	chown   func(rel string, uid, gid int) error
	unowned int
}

// NewPlacer starts a run below the host folder root.
func (f *FS) NewPlacer(actor, root string) *Placer {
	return &Placer{fs: f, actor: actor, root: root, started: time.Now()}
}

// open finds, once and before the run creates anything, the nearest existing folder at or above the run's root (looked up
// by name, links not followed: a root that is itself a link is refused), resolves it with FS.Resolve, opens an os.Root on
// it and reads its owner (where there are no numeric owners nothing is given away).
func (p *Placer) open() error {
	if p.opened {
		return p.openErr
	}
	p.opened = true
	fail := func(err error) error { p.openErr = err; return err }
	cand := path.Clean(p.root)
	for first := true; ; first = false {
		fi, err := os.Lstat(p.fs.container(cand))
		if err == nil {
			if first && fi.Mode()&fs.ModeSymlink != 0 {
				return fail(fmt.Errorf("%s is a link; Yard does not restore through links", p.root))
			}
			break
		}
		up := path.Dir(cand)
		if up == cand {
			return fail(fmt.Errorf("%s: no folder to start from", p.root))
		}
		cand = up
	}
	c, err := p.fs.Resolve(cand)
	if err != nil {
		return fail(err)
	}
	fi, err := os.Stat(c)
	if err != nil || !fi.IsDir() {
		return fail(fmt.Errorf("%s: not a folder", cand))
	}
	if o, ok := fileOwner(fi); ok {
		p.owner = &o
	}
	rt, err := os.OpenRoot(c)
	if err != nil {
		return fail(fmt.Errorf("open %s: %w", cand, err))
	}
	p.cand, p.base, p.rt = cand, c, rt
	return nil
}

// rel returns hostPath relative to the run's folder. A path outside that folder, or one that only gets there by
// following a link (Resolve would have followed it; the Placer never creates below a link), is refused.
func (p *Placer) rel(hostPath string) (string, error) {
	if err := p.open(); err != nil {
		return "", err
	}
	clean := path.Clean(hostPath)
	suffix, ok := "", clean == p.cand
	if !ok && (p.cand == "/" || strings.HasPrefix(clean, p.cand+"/")) {
		suffix, ok = strings.TrimPrefix(strings.TrimPrefix(clean, p.cand), "/"), true
	}
	if !ok || slices.Contains(strings.Split(hostPath, "/"), "..") {
		return "", fmt.Errorf("%s: %w", hostPath, ErrOutsideRoot)
	}
	c, err := p.fs.Resolve(hostPath)
	if err != nil {
		return "", err
	}
	if c != filepath.Join(p.base, filepath.FromSlash(suffix)) {
		return "", fmt.Errorf("%s: a link in the path; Yard does not write through links", hostPath)
	}
	if suffix == "" {
		return ".", nil
	}
	return filepath.FromSlash(suffix), nil
}

// give hands one path this run created to the folder's owner; a refusal is counted, not fatal.
func (p *Placer) give(rel string) {
	if p.owner == nil {
		return
	}
	var err error
	if p.chown != nil {
		err = p.chown(rel, p.owner.UID, p.owner.GID)
	} else {
		err = p.rt.Lchown(rel, p.owner.UID, p.owner.GID)
	}
	if err != nil {
		p.unowned++
	}
}

// Exists reports whether anything, a dangling link included, is at hostPath. A path it cannot check is reported as taken.
func (p *Placer) Exists(hostPath string) bool {
	r, err := p.rel(hostPath)
	if err != nil {
		return true
	}
	_, err = p.rt.Lstat(r)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return true
	}
	return err == nil
}

// MkdirAll makes a folder and its parents; existing folders are fine and keep their owner. A level that is a link, or a
// file, is refused. Every level it makes is given to the owner of the folder above the run at the end of the run.
func (p *Placer) MkdirAll(hostPath string) error {
	r, err := p.rel(hostPath)
	if err != nil {
		return err
	}
	if r == "." {
		return nil
	}
	cur := ""
	for _, el := range strings.Split(r, string(filepath.Separator)) {
		cur = filepath.Join(cur, el)
		fi, err := p.rt.Lstat(cur)
		switch {
		case err == nil:
			if !fi.IsDir() {
				return fmt.Errorf("create %s: %s is not a folder", hostPath, cur)
			}
		case errors.Is(err, fs.ErrNotExist):
			if err := p.rt.Mkdir(cur, 0o755); err != nil {
				return fmt.Errorf("create %s: %w", hostPath, err)
			}
			p.made = append(p.made, cur)
		default:
			return fmt.Errorf("create %s: %w", hostPath, err)
		}
	}
	return nil
}

// Dir creates one new folder (its parent must exist) and fails when something is already there.
func (p *Placer) Dir(hostPath string) error {
	r, err := p.rel(hostPath)
	if err != nil {
		return err
	}
	if err := p.rt.Mkdir(r, 0o755); err != nil {
		return fmt.Errorf("create %s: %w", hostPath, err)
	}
	p.made = append(p.made, r)
	p.dirs++
	return nil
}

// File copies src, a file in Yard's own scratch folder, to a new file at hostPath. It never replaces: an existing
// name is fs.ErrExist. The file is created 0644 and gets mtime when it is not zero.
func (p *Placer) File(hostPath, src string, mtime time.Time) error {
	r, err := p.rel(hostPath)
	if err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("read %s: %w", src, err)
	}
	defer in.Close()
	out, err := p.rt.OpenFile(r, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return fmt.Errorf("create %s: %w", hostPath, err)
	}
	_, err = io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = p.rt.Remove(r)
		return fmt.Errorf("write %s: %w", hostPath, err)
	}
	p.give(r)
	p.files++
	if !mtime.IsZero() {
		_ = p.rt.Chtimes(r, mtime, mtime)
	}
	return nil
}

// SetTime sets the modified time of a folder or file this run made (folders last, after their contents).
func (p *Placer) SetTime(hostPath string, mtime time.Time) error {
	r, err := p.rel(hostPath)
	if err != nil {
		return err
	}
	return p.rt.Chtimes(r, mtime, mtime)
}

func (p *Placer) summary() string {
	s := fmt.Sprintf("%d files, %d folders", p.files, p.dirs)
	if p.unowned > 0 {
		s += fmt.Sprintf(", %d left with the owner Yard gave them", p.unowned)
	}
	return s
}

// finish gives the folders the run made to the folder's owner, deepest first, and closes the root.
func (p *Placer) finish() {
	if p.rt == nil {
		return
	}
	slices.SortFunc(p.made, func(a, b string) int { return len(b) - len(a) })
	for _, d := range p.made {
		p.give(d)
	}
	p.made = nil
	_ = p.rt.Close()
	p.rt = nil
}

// Done ends the run: it gives the folders it made away (also when the run failed) and writes the one audit record; err is how the run ended.
func (p *Placer) Done(err error) {
	p.finish()
	if p.fs.audit == nil {
		return
	}
	rec := Record{Actor: p.actor, Action: ActionPlace, Path: p.root, Hash: p.summary(), Started: p.started}
	if err != nil {
		rec.Err = err.Error()
	}
	p.fs.audit(rec)
}

// IsExist reports whether err means a name is taken.
func IsExist(err error) bool { return errors.Is(err, fs.ErrExist) }
