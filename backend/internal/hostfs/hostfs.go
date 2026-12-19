// @file hostfs.go
// @description The only package that writes under /host (AGENTS.md, Host Safety): host paths resolved inside the mounted root, atomic writes of Yard's own files, marked blocks and include lines in shared files, every write audited.
// Used by: every package that changes a file on the host (disks for /etc/fstab, shares for Samba, hostupdates for apt.conf.d…).
//
// The host's root filesystem is mounted at Options.Root (/host in the container). Callers always speak in host
// paths ("/etc/fstab"); FS maps them into the root and refuses anything that would leave it, so a crafted name or a
// symlink on the host can never make Yard write into its own container or elsewhere.
package hostfs

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var (
	// ErrOutsideRoot: the path, or a symlink on the way to it, leads outside the host root.
	ErrOutsideRoot = errors.New("path leads outside the host root")
	// ErrBrokenBlock: the file's "# BEGIN yard" / "# END yard" markers are unbalanced or repeated.
	ErrBrokenBlock = errors.New("broken yard block markers")
	// ErrNoSection: the section an include line belongs in is not in the file.
	ErrNoSection = errors.New("section not found")
)

// Audit actions, one per kind of write.
const (
	ActionWrite = "file.write"
	ActionBlock = "file.block"
	ActionLine  = "file.line"
)

// Record describes one write, for the audit log. It never holds the content, only a short hash of it, so a
// sealed secret or a password hash in a written file never reaches the log.
type Record struct {
	Actor  string
	Action string
	// Path is the host path ("/etc/fstab"), not the container path.
	Path string
	// Hash is the first 12 hex digits of the SHA-256 of the file content written.
	Hash    string
	Err     string
	Started time.Time
}

// Owner is the numeric owner a written file gets, as seen on the host.
type Owner struct {
	UID int
	GID int
}

// Options configure an FS.
type Options struct {
	// Root is where the host's / is mounted (config.HostRoot, /host in production, a temp dir in tests).
	Root string
	// Audit receives a record of every write, successful or not. Nil discards them.
	Audit func(Record)
}

// FS reads and writes host files under the root.
type FS struct {
	root  string
	audit func(Record)
	// lchown changes an owner without following links; os.Lchown, replaced in tests (an unprivileged test cannot give files away).
	lchown func(path string, uid, gid int) error
	// mu serialises read-modify-write edits, so two edits of /etc/fstab in one process never lose each other.
	mu sync.Mutex
}

// New returns an FS for opts.Root, which must be an existing directory.
func New(opts Options) (*FS, error) {
	if opts.Root == "" {
		return nil, errors.New("hostfs: no root")
	}
	root, err := filepath.Abs(opts.Root)
	if err != nil {
		return nil, fmt.Errorf("hostfs root %s: %w", opts.Root, err)
	}
	fi, err := os.Stat(root)
	if err != nil {
		return nil, fmt.Errorf("hostfs root: %w", err)
	}
	if !fi.IsDir() {
		return nil, fmt.Errorf("hostfs root %s: not a directory", root)
	}
	return &FS{root: root, audit: opts.Audit, lchown: os.Lchown}, nil
}

// Root is the container path of the host's /.
func (f *FS) Root() string { return f.root }

// ReadFile reads a host file.
func (f *FS) ReadFile(hostPath string) ([]byte, error) {
	p, err := f.Resolve(hostPath)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", hostPath, err)
	}
	return b, nil
}

// WriteFile replaces a file that is Yard's own (/etc/samba/yard.conf, /etc/apt/apt.conf.d/52yard) atomically, with
// mode and owner. A nil owner keeps the current file's owner, or the process's for a new file.
func (f *FS) WriteFile(actor, hostPath string, data []byte, mode fs.FileMode, owner *Owner) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, err := f.Resolve(hostPath)
	if err != nil {
		return err
	}
	if owner == nil {
		// Rewriting a file as root would otherwise hand it to root, even when the host had given it to someone else.
		if fi, statErr := os.Stat(p); statErr == nil {
			if o, ok := fileOwner(fi); ok {
				owner = &o
			}
		}
	}
	started := time.Now()
	err = atomicWrite(p, data, mode, owner)
	f.record(actor, ActionWrite, hostPath, data, started, err)
	if err != nil {
		return fmt.Errorf("write %s: %w", hostPath, err)
	}
	return nil
}

// SetBlock makes the "# BEGIN yard" … "# END yard" block of a shared file (/etc/fstab) hold exactly lines, leaving
// every other byte as it was. A missing file is created with mode 0644. It reports whether the file changed; an
// unchanged file is not written and not audited.
func (f *FS) SetBlock(actor, hostPath string, lines []string) (bool, error) {
	return f.edit(actor, ActionBlock, hostPath, func(old []byte) ([]byte, error) { return ReplaceBlock(old, lines) })
}

// EnsureLine makes sure a shared file holds line, in section when one is given ("global" for smb.conf's [global]).
// It reports whether the file changed.
func (f *FS) EnsureLine(actor, hostPath, section, line string) (bool, error) {
	return f.edit(actor, ActionLine, hostPath, func(old []byte) ([]byte, error) { return EnsureLine(old, section, line) })
}

// edit reads a file, applies change and writes the result atomically with the file's own mode and owner.
func (f *FS) edit(actor, action, hostPath string, change func([]byte) ([]byte, error)) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, err := f.Resolve(hostPath)
	if err != nil {
		return false, err
	}
	mode := fs.FileMode(0o644)
	var owner *Owner
	exists := true
	old, err := os.ReadFile(p)
	switch {
	case err == nil:
		fi, statErr := os.Stat(p)
		if statErr != nil {
			return false, fmt.Errorf("stat %s: %w", hostPath, statErr)
		}
		mode = fi.Mode().Perm()
		if o, ok := fileOwner(fi); ok {
			owner = &o
		}
	case errors.Is(err, fs.ErrNotExist):
		exists, old = false, nil
	default:
		return false, fmt.Errorf("read %s: %w", hostPath, err)
	}
	// A refused edit (broken markers, missing section) is not a write: nothing is audited, as hostexec doesn't audit
	// commands its guard refuses.
	updated, err := change(old)
	if err != nil {
		return false, fmt.Errorf("%s: %w", hostPath, err)
	}
	if exists && string(updated) == string(old) {
		return false, nil
	}
	started := time.Now()
	err = atomicWrite(p, updated, mode, owner)
	f.record(actor, action, hostPath, updated, started, err)
	if err != nil {
		return false, fmt.Errorf("write %s: %w", hostPath, err)
	}
	return true, nil
}

func (f *FS) record(actor, action, hostPath string, data []byte, started time.Time, err error) {
	if f.audit == nil {
		return
	}
	rec := Record{Actor: actor, Action: action, Path: hostPath, Hash: shortHash(data), Started: started}
	if err != nil {
		rec.Err = err.Error()
	}
	f.audit(rec)
}

func shortHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])[:12]
}

// Resolve maps a host path to its container path under the root, following symlinks the way the host would: an
// absolute link target is a host path, so it is resolved inside the root again. A ".." element in hostPath, or a link
// that climbs above the host's /, is refused. The last element may not exist yet (a new file).
//
// The check and the later open are separate steps, so a symlink swapped in between could still redirect a write;
// that needs root on the host, which already owns the box. openat2(RESOLVE_IN_ROOT) would close it on Linux later.
func (f *FS) Resolve(hostPath string) (string, error) {
	if !strings.HasPrefix(hostPath, "/") {
		return "", fmt.Errorf("%q: host paths are absolute", hostPath)
	}
	if strings.ContainsRune(hostPath, 0) {
		return "", fmt.Errorf("%q: NUL in path", hostPath)
	}
	for _, el := range strings.Split(hostPath, "/") {
		if el == ".." {
			return "", fmt.Errorf("%s: %w", hostPath, ErrOutsideRoot)
		}
	}

	// pending holds the elements still to walk; done is the resolved host path so far.
	pending := splitPath(hostPath)
	done := "/"
	hops := 0
	for len(pending) > 0 {
		el := pending[0]
		pending = pending[1:]
		next := path.Join(done, el)
		fi, err := os.Lstat(f.container(next))
		if errors.Is(err, fs.ErrNotExist) {
			// Nothing on disk to follow; the rest of the path is new.
			done = path.Join(append([]string{next}, pending...)...)
			break
		}
		if err != nil {
			return "", fmt.Errorf("resolve %s: %w", hostPath, err)
		}
		if fi.Mode()&fs.ModeSymlink == 0 {
			done = next
			continue
		}
		if hops++; hops > 40 {
			return "", fmt.Errorf("resolve %s: too many symlinks", hostPath)
		}
		raw, err := os.Readlink(f.container(next))
		if err != nil {
			return "", fmt.Errorf("resolve %s: %w", hostPath, err)
		}
		target := filepath.ToSlash(raw)
		if !strings.HasPrefix(target, "/") {
			// The host's kernel would stop at / for "../../..", but a link that tries to climb past it was not
			// written for this host's layout, so it is refused rather than guessed at.
			if climbsAboveRoot(done, target) {
				return "", fmt.Errorf("%s: symlink %s: %w", hostPath, next, ErrOutsideRoot)
			}
			target = path.Join(done, target)
		}
		pending = append(splitPath(target), pending...)
		done = "/"
	}
	return f.container(done), nil
}

// container is the container path for a clean, absolute host path.
func (f *FS) container(hostPath string) string {
	return filepath.Join(f.root, filepath.FromSlash(strings.TrimPrefix(hostPath, "/")))
}

func splitPath(p string) []string {
	var out []string
	for _, el := range strings.Split(p, "/") {
		if el != "" && el != "." {
			out = append(out, el)
		}
	}
	return out
}

// climbsAboveRoot reports whether the relative link target, read from directory dir, goes above the host's /.
func climbsAboveRoot(dir, target string) bool {
	depth := len(splitPath(dir))
	for _, el := range strings.Split(target, "/") {
		switch el {
		case "", ".":
		case "..":
			depth--
			if depth < 0 {
				return true
			}
		default:
			depth++
		}
	}
	return false
}

// atomicWrite writes data to a temporary file beside p, syncs it, then renames it over p, so a crash leaves either
// the old file or the new one and never half of each (an empty /etc/fstab would stop the box from booting).
func atomicWrite(p string, data []byte, mode fs.FileMode, owner *Owner) (err error) {
	dir := filepath.Dir(p)
	tmp, err := os.CreateTemp(dir, ".yard-"+filepath.Base(p)+".*")
	if err != nil {
		return fmt.Errorf("create temp: %w", err)
	}
	defer func() {
		if err != nil {
			_ = os.Remove(tmp.Name())
		}
	}()
	if _, err = tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp: %w", err)
	}
	if err = tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod: %w", err)
	}
	if owner != nil {
		if err = tmp.Chown(owner.UID, owner.GID); err != nil {
			_ = tmp.Close()
			return fmt.Errorf("chown: %w", err)
		}
	}
	if err = tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync: %w", err)
	}
	if err = tmp.Close(); err != nil {
		return fmt.Errorf("close temp: %w", err)
	}
	if err = os.Rename(tmp.Name(), p); err != nil {
		return fmt.Errorf("rename: %w", err)
	}
	// The rename is durable only once the directory entry is on disk.
	if err = syncDir(dir); err != nil {
		return fmt.Errorf("sync dir: %w", err)
	}
	return nil
}
