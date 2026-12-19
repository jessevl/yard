// @file guard.go
// @description Which recorded disks hold given host paths and are not mounted now.
// Used by: internal/server (wires it into deploy, updates, backups, apps and suite as a diskguard.Func).
//
// An unmounted disk's mount point stays behind as an empty folder on the root filesystem, so the check uses the
// mount paths Yard recorded, not what the host shows. The disk with the longest mount that is a prefix of a path owns
// it, so a disk mounted inside another is not blamed for what the outer one holds.
package disks

import (
	"path"
	"slices"
	"sort"
	"strings"

	"yard/internal/diskguard"
)

// Missing returns the data and backup disks, by name, that own any of paths and are not mounted. A path under /srv/yard/apps
// belongs to the Apps disk while the bind is configured: that disk counts as missing when it is not mounted, and when
// /srv/yard/apps itself is not a mount point, because writing there would fill the system disk underneath.
func (s *Service) Missing(paths []string) []string {
	var recorded []View
	for _, v := range s.Views() {
		if v.ID == "" || v.Mount == "" || v.Mount == "/" || (v.Role != RoleData && v.Role != RoleBackup) {
			continue
		}
		recorded = append(recorded, v)
	}
	bind := s.currentBind()
	if bind == nil {
		return MissingOf(recorded, paths)
	}
	// Paths under the bind live on the bound disk: look them up there.
	mapped := make([]string, 0, len(paths))
	underBind := false
	for _, p := range paths {
		p = path.Clean(p)
		if p == AppsDir || strings.HasPrefix(p, AppsDir+"/") {
			underBind = true
			p = bind.Source + strings.TrimPrefix(p, AppsDir)
		}
		mapped = append(mapped, p)
	}
	names := MissingOf(recorded, mapped)
	if underBind && !s.bindMounted() {
		name := "Apps"
		for _, v := range recorded {
			if v.Mount == bind.Mount {
				name = v.Name
			}
		}
		// A disk that is away is simply not mounted; one that is mounted while the bind is not seen needs Yard restarted.
		if !slices.Contains(names, name) {
			names = append(names, diskguard.UnseenPrefix+name)
			sort.Strings(names)
		}
	}
	return names
}

// MissingOf is Missing over a given list of recorded disks.
func MissingOf(recorded []View, paths []string) []string {
	seen := map[string]bool{}
	var names []string
	for _, p := range paths {
		p = path.Clean(p)
		var best *View
		for i := range recorded {
			m := strings.TrimSuffix(recorded[i].Mount, "/")
			if p != m && !strings.HasPrefix(p, m+"/") {
				continue
			}
			if best == nil || len(recorded[i].Mount) > len(best.Mount) {
				best = &recorded[i]
			}
		}
		if best != nil && (!best.Mounted || best.Ejected) && !seen[best.Name] {
			seen[best.Name] = true
			names = append(names, best.Name)
		}
	}
	sort.Strings(names)
	return names
}
