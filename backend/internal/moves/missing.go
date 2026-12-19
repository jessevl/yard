// @file missing.go
// @description An app move whose source is the app's known files folder, which the app has not made yet (a Lighthouse with no books, a Harbour with no mail): the plan says so instead of failing, the run makes the folder at the destination and switches, and no old copy is left behind.
// Used by: plan.go (the source check and the dry run), run.go (copy passes, the destination folder), kinds.go (verify, the report).
//
// Only a path Yard knows holds files (the app's yard.files label, or the catalogue's split path) and that lies inside a bind
// folder of the app that does exist counts. Any other missing source stays an error.
package moves

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"syscall"

	"yard/internal/hostfs"
)

// knownMissing says a source may be absent: it is a known files path and sits strictly inside a folder the app binds that exists.
func (s *Service) knownMissing(binds []Bind, splitSrc map[string]bool) func(string) bool {
	return func(p string) bool {
		p = path.Clean(p)
		known := splitSrc[p]
		for _, b := range binds {
			known = known || (b.Files && path.Clean(b.Source) == p)
		}
		if !known {
			return false
		}
		for _, b := range binds {
			if b.Source == "" || path.Clean(b.Source) == p || !within(p, b.Source) {
				continue
			}
			if fi, err := s.opts.FS.Stat(path.Clean(b.Source)); err == nil && fi.IsDir() {
				return true
			}
		}
		return false
	}
}

// sourceMissing says the folder does not exist now.
func (s *Service) sourceMissing(p string) bool {
	_, err := s.opts.FS.Stat(p)
	return err != nil && errors.Is(err, fs.ErrNotExist)
}

// planMissing says the plan recorded this source as one the app had not made.
func (m Move) planMissing(src string) bool {
	if m.Plan == nil {
		return false
	}
	for _, it := range m.Plan.Items {
		if it.Missing && path.Clean(it.Source) == path.Clean(src) {
			return true
		}
	}
	return false
}

// skipMissing says a pass has nothing to do for a pair. The copy passes skip a source the plan found missing; the last pass and
// the check skip it only while it is still missing, so a first file the app wrote between the plan and the stop is copied.
func (s *Service) skipMissing(m Move, phase string, p Pair) bool {
	if !m.planMissing(p.Src) {
		return false
	}
	if phase == PhaseCopy || phase == PhaseCopyAgain {
		return true
	}
	return s.sourceMissing(p.Src)
}

// sourceMissingOrEmpty says nothing is left at the source: the folder is gone, or it is an empty folder. Docker makes an empty
// mount point at the old path when the app is recreated with the nested files bind, so "missing" alone is never true by then.
func (s *Service) sourceMissingOrEmpty(p string) bool {
	if s.sourceMissing(p) {
		return true
	}
	host, err := s.opts.FS.Resolve(p)
	if err != nil {
		return false
	}
	entries, err := os.ReadDir(host)
	return err == nil && len(entries) == 0
}

// leftNothingBehind is true when every source was missing in the plan and nothing is left at it now (missing, or the empty mount
// point Docker made): the app now uses an empty folder and no old copy exists.
func (s *Service) leftNothingBehind(m Move) bool {
	if len(m.Pairs) == 0 {
		return false
	}
	for _, p := range m.Pairs {
		if !m.planMissing(p.Src) || !s.sourceMissingOrEmpty(p.Src) {
			return false
		}
	}
	return true
}

// ownerForMissing gives the folder made for a missing source the owner of the folder it would have been made in, which is the
// owner the app writes as; for any other pair the copy sets the owner and nothing is forced.
func (s *Service) ownerForMissing(m Move, p Pair) *hostfs.Owner {
	if !m.planMissing(p.Src) || !s.sourceMissing(p.Src) {
		return nil
	}
	fi, err := s.opts.FS.Stat(path.Dir(path.Clean(p.Src)))
	if err != nil {
		return nil
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return &hostfs.Owner{UID: int(st.Uid), GID: int(st.Gid)}
	}
	return nil
}
