// @file diskguard.go
// @description The check that stops Yard from deploying, recreating, updating or restoring an app whose data lives on a disk that is not ready: the shape of the check and the one error everything answers 409 with.
// Used by: internal/deploy, internal/updates, internal/backups, internal/apps, internal/suite and internal/server (wiring).
//
// An unmounted disk leaves its mount point as an empty folder on the system disk. Docker's bind option
// create_host_path false refuses to start a container onto it, but Yard's own compose up, an image pull or a restore
// would still write there, so Yard checks first. Packages take a Func and never import the disks package.
package diskguard

import (
	"errors"
	"strings"
)

// Func returns the names of the disks, recorded as data or backup disks, that hold any of the host paths and are not
// mounted now. A name that starts with UnseenPrefix is a disk that is mounted whose apps folder Yard's own container cannot
// see (/srv/yard/apps is not a mount point inside it). Nil means no check (tests, the fake host).
type Func func(paths []string) []string

// UnseenPrefix marks a disk that is mounted while the bind of /srv/yard/apps from it is not visible to Yard.
const UnseenPrefix = "unseen:"

// Plain drops the UnseenPrefix of each name.
func Plain(names []string) []string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = strings.TrimPrefix(n, UnseenPrefix)
	}
	return out
}

// Error says which disks are missing. Callers answer 409 with Error(). Names are plain disk names; Unseen are the ones among
// them that are mounted but whose apps folder Yard cannot see.
type Error struct{ Names, Unseen []string }

// Error is the sentence the person reads.
func (e *Error) Error() string {
	var gone []string
	for _, n := range e.Names {
		if !contains(e.Unseen, n) {
			gone = append(gone, n)
		}
	}
	var parts []string
	switch len(gone) {
	case 0:
	case 1:
		parts = append(parts, "Disk "+gone[0]+" is not ready. Connect it, then try again.")
	case 2:
		parts = append(parts, "Disks "+gone[0]+" and "+gone[1]+" are not ready. Connect them, then try again.")
	default:
		n := len(gone)
		parts = append(parts, "Disks "+strings.Join(gone[:n-1], ", ")+" and "+gone[n-1]+" are not ready. Connect them, then try again.")
	}
	for _, n := range e.Unseen {
		parts = append(parts, "Disk "+n+" is ready, but Yard cannot see its apps folder. Restart Yard.")
	}
	return strings.Join(parts, " ")
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// Check runs f over paths and returns an *Error when a disk is missing.
func (f Func) Check(paths []string) error {
	if f == nil || len(paths) == 0 {
		return nil
	}
	names := f(paths)
	if len(names) == 0 {
		return nil
	}
	e := &Error{Names: Plain(names)}
	for _, n := range names {
		if strings.HasPrefix(n, UnseenPrefix) {
			e.Unseen = append(e.Unseen, strings.TrimPrefix(n, UnseenPrefix))
		}
	}
	return e
}

// As reports whether err is, or wraps, a missing-disk error.
func As(err error) (*Error, bool) {
	var e *Error
	if errors.As(err, &e) {
		return e, true
	}
	return nil, false
}
