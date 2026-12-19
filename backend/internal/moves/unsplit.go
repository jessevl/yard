// @file unsplit.go
// @description The reverse of the files split for an app-files move: when an app's files go to the disk that holds its state, they land inside the state's folder and the separate files bind leaves the compose file, so a disk never has two mounts for one app.
// Used by: plan.go (the destination of each pair), kinds.go (the switch removes the bind).
//
// The yard.files label stays in the compose file, so a later split still knows the path.
package moves

import (
	"path"
	"slices"
	"strings"

	"yard/internal/disks"
)

// unsplitDest says where a files folder lands when it goes back into the state of its app: the folder its container path maps
// to through a state bind that is on dst, which must be a disk for files. ok is false when the app keeps no such bind.
func (s *Service) unsplitDest(binds []Bind, src string, dst disks.View) (string, bool) {
	if !slices.Contains(dst.Use, disks.UseFiles) {
		return "", false
	}
	for _, fb := range binds {
		if !fb.Files || path.Clean(fb.Source) != path.Clean(src) {
			continue
		}
		if b, ok := s.stateHolder(binds, fb, dst); ok {
			return path.Join(b.Source, strings.TrimPrefix(path.Clean(fb.Target), path.Clean(b.Target))), true
		}
	}
	return "", false
}

// stateHolder is the state bind of the files bind's service that contains the files' container path and sits on disk dst.
func (s *Service) stateHolder(binds []Bind, fb Bind, dst disks.View) (Bind, bool) {
	var best Bind
	found := false
	for _, b := range binds {
		if b.Files || b.Service != fb.Service || b.Source == "" || !within(fb.Target, b.Target) || path.Clean(fb.Target) == path.Clean(b.Target) {
			continue
		}
		if d, ok := s.diskOfPath(path.Clean(b.Source)); !ok || d.Serial != dst.Serial {
			continue
		}
		if !found || len(b.Target) > len(best.Target) {
			best, found = b, true
		}
	}
	return best, found
}

// unsplitBind finds, for a pair, the files bind to take out of the compose file: the bind of the pair's source, when the
// destination lies inside a state bind that maps it to the same container path.
func (s *Service) unsplitBind(binds []Bind, p Pair) (Bind, bool) {
	for _, fb := range binds {
		if !fb.Files || path.Clean(fb.Source) != path.Clean(p.Src) {
			continue
		}
		for _, b := range binds {
			if b.Files || b.Service != fb.Service || b.Source == "" || path.Clean(b.Source) == path.Clean(p.Dst) || !within(p.Dst, b.Source) {
				continue
			}
			if path.Join(b.Target, strings.TrimPrefix(path.Clean(p.Dst), path.Clean(b.Source))) == path.Clean(fb.Target) {
				return fb, true
			}
		}
	}
	return Bind{}, false
}

// alreadyUnsplit says a pair's destination is inside a bind of the app and the app has no files bind of that source any more:
// a resume after the compose file was written and before the move finished.
func alreadyUnsplit(binds []Bind, p Pair) bool {
	for _, b := range binds {
		if path.Clean(b.Source) == path.Clean(p.Src) {
			return false
		}
	}
	for _, b := range binds {
		if b.Source != "" && !b.Files && path.Clean(b.Source) != path.Clean(p.Dst) && within(p.Dst, b.Source) {
			return true
		}
	}
	return false
}
