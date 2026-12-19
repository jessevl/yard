// @file use.go
// @description What a disk is for: validating and changing disks.use, refusing a change that would leave an app's files on a disk without that use, and answering where new app state and new app files go (storage places).
// Used by: api.go (PUT /disks/{serial}/use); StoragePlaces by internal/suite and internal/media.
package disks

import (
	"context"
	"sort"
	"strings"
)

// ValidUse reports why use is not a valid set of uses, or "": non-empty, apps and files only, no repeats.
func ValidUse(use []string) string {
	if len(use) == 0 {
		return "Choose what the disk is for: apps, files, or both."
	}
	seen := map[string]bool{}
	for _, u := range use {
		if u != UseApps && u != UseFiles {
			return "A disk's use is apps, files, or both."
		}
		if seen[u] {
			return "Each use can be named once."
		}
		seen[u] = true
	}
	return ""
}

// normalizeUse puts a valid use in the stored order, apps first.
func normalizeUse(use []string) []string {
	out := []string{}
	for _, u := range []string{UseApps, UseFiles} {
		if contains(use, u) {
			out = append(out, u)
		}
	}
	return out
}

// UseResult says what a use change did to the box-wide Apps bind (bind.go): Bind is "bound", "unbound", "pending" or empty when
// the change did not concern it; Note is the plain sentence for the person when something is not as they might expect.
type UseResult struct {
	Bind string `json:"appsBind,omitempty"`
	Note string `json:"note,omitempty"`
}

// mountOf is the mount point of a disk record, from the live view when it has one.
func (s *Service) mountOf(key string, rec interface{ GetString(string) string }) string {
	mount := rec.GetString("mount")
	if v, ok := s.ViewOf(key); ok && v.Mount != "" {
		mount = v.Mount
	}
	return mount
}

// SetUse changes what a system or data disk is for and returns the use before and after. The system disk keeps apps.
//
// Files: taking them away from a data disk that an app still keeps files on is a conflict that names the apps, and so is taking
// apps away from a data disk that holds an app's state: a move plan is the way out, not a label change.
//
// Apps: giving a data disk the apps binds /srv/yard/apps onto it while no app is installed (bind.go). With apps installed the use
// is accepted and nothing is rebound: each app's state moves on its own. Taking the apps away again unbinds while none is installed.
func (s *Service) SetUse(ctx context.Context, actor, key string, use []string) (before, after []string, res UseResult, err error) {
	rec := s.record(key)
	if rec == nil {
		if _, ok := s.deviceOf(key); ok {
			return nil, nil, res, invalid("Set this disk up first; only a system or data disk has a use.")
		}
		return nil, nil, res, ErrNotFound
	}
	role := rec.GetString("role")
	if role != RoleSystem && role != RoleData {
		return nil, nil, res, invalid("Only a system or data disk has a use.")
	}
	if err := s.moveBusy(key); err != nil {
		return nil, nil, res, err
	}
	if msg := ValidUse(use); msg != "" {
		return nil, nil, res, invalid("%s", msg)
	}
	after = normalizeUse(use)
	if role == RoleSystem && !contains(after, UseApps) {
		return nil, nil, res, invalid("The system disk always holds the apps' state; it keeps apps.")
	}
	before = append([]string{}, rec.GetStringSlice("use")...)
	if role == RoleData && contains(before, UseFiles) && !contains(after, UseFiles) && s.opts.Apps != nil {
		if mount := s.mountOf(key, rec); mount != "" {
			apps, aerr := s.opts.Apps.AppMounts(ctx)
			if aerr != nil {
				return nil, nil, res, conflict("Yard could not ask Docker which apps keep files on this disk, so it leaves its use as it is.")
			}
			if names := appsUsing(apps, []string{mount}); len(names) > 0 {
				return nil, nil, res, conflict("%s keep%s files on this disk. Move them to another disk before it stops being used for files.", joinNames(names), plural(len(names)))
			}
		}
	}
	if role == RoleData && contains(before, UseApps) && !contains(after, UseApps) {
		if res, err = s.takeApps(ctx, actor, key, rec); err != nil {
			return nil, nil, res, err
		}
	}
	if role == RoleData && !contains(before, UseApps) && contains(after, UseApps) {
		if res, err = s.giveApps(ctx, actor, key); err != nil {
			return nil, nil, res, err
		}
	}
	rec.Set("use", after)
	if err := s.app.Save(rec); err != nil {
		return nil, nil, res, err
	}
	s.forgetBind()
	s.publish()
	return before, after, res, nil
}

// giveApps is a data disk becoming an Apps disk: the bind while no app is installed, the plain sentence otherwise.
func (s *Service) giveApps(ctx context.Context, actor, key string) (UseResult, error) {
	installed, err := s.appsInstalled(ctx)
	if err != nil {
		return UseResult{}, conflict("Yard could not tell whether apps are installed, so it leaves this disk's use as it is.")
	}
	if installed {
		if s.opts.AppsInstalled == nil {
			return UseResult{}, nil
		}
		return UseResult{Bind: BindPending, Note: pendingNote}, nil
	}
	v, ok := s.ViewOf(key)
	if !ok {
		return UseResult{}, ErrNotFound
	}
	if err := s.enableAppsBind(ctx, actor, v); err != nil {
		return UseResult{}, err
	}
	return UseResult{Bind: BindMade, Note: "/srv/yard/apps now comes from " + v.Name + ". New apps keep their app data there."}, nil
}

// takeApps is a data disk ceasing to be an Apps disk. Its bind goes while no app is installed; with apps installed, or when an app
// keeps state in a folder on the disk, the change is a conflict that names them.
func (s *Service) takeApps(ctx context.Context, actor, key string, rec interface{ GetString(string) string }) (UseResult, error) {
	mount := s.mountOf(key, rec)
	if b := s.freshBind(); b != nil && mount != "" && b.Mount == mount {
		installed, err := s.appsInstalled(ctx)
		if err != nil || installed {
			names := s.appNamesUnder(ctx, []string{AppsDir})
			if len(names) > 0 {
				return UseResult{}, conflict("%s keep%s app data on this disk. Move each app's data to another disk first (Move app data), then take the apps away from it.", joinNames(names), plural(len(names)))
			}
			return UseResult{}, conflict("Apps are installed and /srv/yard/apps comes from this disk. Move each app's data to another disk first (Move app data), then take the apps away from it.")
		}
		if err := s.disableAppsBind(ctx, actor); err != nil {
			return UseResult{}, err
		}
		return UseResult{Bind: BindRemoved, Note: "/srv/yard/apps is on the system disk again."}, nil
	}
	if mount == "" || s.opts.Apps == nil {
		return UseResult{}, nil
	}
	apps, err := s.opts.Apps.AppMounts(ctx)
	if err != nil {
		return UseResult{}, conflict("Yard could not ask Docker which apps keep app data on this disk, so it leaves its use as it is.")
	}
	if names := appsKeepingState(apps, []string{mount}); len(names) > 0 {
		return UseResult{}, conflict("%s keep%s app data on this disk. Move it to another disk (Move app data) before it stops being used for apps.", joinNames(names), plural(len(names)))
	}
	return UseResult{}, nil
}

// appNamesUnder names the apps with a bind mount at or under one of the paths, or nil when Docker cannot be asked.
func (s *Service) appNamesUnder(ctx context.Context, paths []string) []string {
	if s.opts.Apps == nil {
		return nil
	}
	apps, err := s.opts.Apps.AppMounts(ctx)
	if err != nil {
		return nil
	}
	return appsUsing(apps, paths)
}

func plural(n int) string {
	if n == 1 {
		return "s"
	}
	return ""
}

// joinNames reads "Drift", "Drift and Harbour", "Drift, Harbour and Lighthouse".
func joinNames(names []string) string {
	switch len(names) {
	case 0:
		return ""
	case 1:
		return names[0]
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// Place is a disk new app data goes to.
type Place struct {
	Serial string `json:"serial"`
	Name   string `json:"name"`
	// Free is the free bytes on the disk's filesystem.
	Free uint64 `json:"free"`
}

// Places is where new app state and new app files go.
type Places struct {
	Apps  *Place `json:"apps"`
	Files *Place `json:"files"`
	// Reason says in plain words why Apps or Files is null; empty when both are set.
	Reason string `json:"reason"`
}

func placeOf(v View) *Place {
	p := &Place{Serial: v.Serial, Name: v.Name}
	if v.Usage != nil && v.Usage.Size > v.Usage.Used {
		p.Free = v.Usage.Size - v.Usage.Used
	}
	return p
}

// StoragePlaces picks the disks. Apps: the disk /srv/yard/apps is bound from when there is one, else the system disk when it has apps, else the mounted Apps disk with the most free
// space. Files: the mounted, not ejected Files disk with the most free space, a disk other than the system disk first.
func (s *Service) StoragePlaces() Places {
	var system, bound *View
	var apps, files, systemFiles []View
	boundAway := ""
	for _, v := range s.Views() {
		if v.AppsBound && (!v.Attached || !v.Mounted || v.Ejected) {
			boundAway = v.Name
		}
		if (v.Role != RoleSystem && v.Role != RoleData) || !v.Attached || !v.Mounted || v.Ejected {
			continue
		}
		if v.Role == RoleSystem {
			vv := v
			system = &vv
		}
		if v.AppsBound {
			vv := v
			bound = &vv
		}
		if contains(v.Use, UseApps) {
			apps = append(apps, v)
		}
		if contains(v.Use, UseFiles) {
			if v.Role == RoleSystem {
				systemFiles = append(systemFiles, v)
			} else {
				files = append(files, v)
			}
		}
	}
	free := func(l []View) *View {
		if len(l) == 0 {
			return nil
		}
		sort.SliceStable(l, func(i, j int) bool { return placeOf(l[i]).Free > placeOf(l[j]).Free })
		return &l[0]
	}
	var out Places
	var reasons []string
	switch {
	case boundAway != "":
		// /srv/yard/apps comes from a disk that is away: nothing can be deployed, and nothing falls back to the system disk.
		reasons = append(reasons, "Disk "+boundAway+", which holds the apps' data, is not ready, so app databases have nowhere to go.")
	case bound != nil:
		out.Apps = placeOf(*bound) // a bound /srv/yard/apps means the state is on that disk
	case system != nil && contains(system.Use, UseApps):
		out.Apps = placeOf(*system)
	case free(apps) != nil:
		out.Apps = placeOf(*free(apps))
	default:
		reasons = append(reasons, "No disk that is in use for apps is ready, so app databases have nowhere to go.")
	}
	switch {
	case free(files) != nil:
		out.Files = placeOf(*free(files))
	case free(systemFiles) != nil:
		out.Files = placeOf(*free(systemFiles))
	default:
		reasons = append(reasons, "No disk that is in use for files is ready, so app files have nowhere to go.")
	}
	out.Reason = strings.Join(reasons, " ")
	return out
}
