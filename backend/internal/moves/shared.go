// @file shared.go
// @description Who else uses the paths a move touches: the apps that mount them (Docker is the truth), the folders Yard lists with their shares and backups. It refuses an app move over shared files, plans which apps a folder move repoints, and re-checks before an old copy is removed.
// Used by: plan.go (all four kinds of plan), source.go (remove old copy), switchfolder.go (the late re-check).
//
// A path is used by something when that thing's path is the same, inside it or around it (an ancestor): moving a folder under
// someone who mounts the whole disk leaves them on the old place just as much as moving the folder they mount. The host's own
// root ("/") and Yard's data root (/srv/yard), which Yard itself mounts whole, see every folder but use none, so they never count. Not being able to ask
// Docker is a refusal, never "nobody".
package moves

import (
	"context"
	"fmt"
	"path"
	"slices"
	"strings"

	"yard/internal/folders"
)

// seesAll is a path only Yard itself mounts whole: the host's root and Yard's own data root. A container that mounts one of them
// (Yard, its self-update helper) sees every folder below it but uses none, so it never counts as using a path.
func seesAll(p string) bool {
	p = path.Clean(p)
	return p == "/" || p == "/srv/yard"
}

// overlap says two paths are the same, or one holds the other.
func overlap(a, b string) bool { return within(a, b) || within(b, a) }

// nameList writes names for a sentence: "Radarr", "Radarr and Sonarr", "Radarr, Jellyfin and 4 more".
func nameList(names []string) string {
	switch {
	case len(names) <= 2:
		return strings.Join(names, " and ")
	default:
		return fmt.Sprintf("%s, %s and %d more", names[0], names[1], len(names)-2)
	}
}

// uses is "uses" or "use" for a list of names.
func uses(names []string) string {
	if len(names) == 1 {
		return "uses"
	}
	return "use"
}

// otherApps names the apps other than slug that mount something at, inside or around one of the paths. Without a Docker source
// (tests of kinds that never ask) nothing is known and nothing is refused; a Docker that fails to answer is an error.
func (s *Service) otherApps(ctx context.Context, slug string, srcs []string) ([]string, error) {
	if s.opts.AppMounts == nil {
		return nil, nil
	}
	mounts, err := s.opts.AppMounts.AppMounts(ctx)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, a := range mounts {
		if slug != "" && a.Slug == slug {
			continue
		}
		if slices.ContainsFunc(a.Paths, func(p string) bool { return usesAny(p, srcs) }) && !slices.Contains(names, a.Name) {
			names = append(names, a.Name)
		}
	}
	return names, nil
}

func usesAny(p string, srcs []string) bool {
	if seesAll(p) {
		return false
	}
	return slices.ContainsFunc(srcs, func(src string) bool { return overlap(p, src) })
}

// ownFolder says a folder record is Yard's own placement of the app (apps/<slug>/... on a disk, the "<App> files" folders a
// suite install or a split makes): it moves with the app and is not somebody else's use of the files.
func (s *Service) ownFolder(v folders.View, slug string) bool {
	if slug == "" {
		return false
	}
	for _, d := range s.opts.Disks.Views() {
		if root, ok := appRoot(d, slug); ok && within(v.Abs, root) {
			return true
		}
	}
	return false
}

// otherFolders returns the folder records, other than the app's own and skip, that lie at, inside or around one of the paths.
func (s *Service) otherFolders(ctx context.Context, slug, skip string, srcs []string) ([]folders.View, error) {
	if s.opts.Folders == nil {
		return nil, nil
	}
	all, err := s.opts.Folders.List(ctx)
	if err != nil {
		return nil, err
	}
	var out []folders.View
	for _, v := range all {
		// The app's own folder moves with it, unless a share or a backup uses it: those would stay on the old place.
		if v.ID == skip || v.Abs == "" || (s.ownFolder(v, slug) && len(s.opts.Folders.UsedBy(v.ID)) == 0) {
			continue
		}
		if slices.ContainsFunc(srcs, func(src string) bool { return overlap(v.Abs, src) }) {
			out = append(out, v)
		}
	}
	return out, nil
}

// folderUsage says what a folder's shares and backups are, as "the share "Family", the backup "Photos"".
func (s *Service) folderUsage(v folders.View) string {
	if s.opts.Folders == nil {
		return ""
	}
	var parts []string
	for _, u := range s.opts.Folders.UsedBy(v.ID) {
		parts = append(parts, strings.TrimSpace(strings.Replace(u, "The ", "the ", 1)))
	}
	return strings.Join(parts, ", ")
}

// backupJobsOn names the backup jobs that list one of the paths (or a path around or inside it) as a plain path; a folder
// record's backup is found through the folder.
func (s *Service) backupJobsOn(srcs []string) []string {
	recs, err := s.app.FindAllRecords("backup_jobs")
	if err != nil {
		return nil // the feature is not installed yet
	}
	var out []string
	for _, r := range recs {
		var src struct {
			Folders []string `json:"folders"`
		}
		_ = r.UnmarshalJSONField("sources", &src)
		if slices.ContainsFunc(src.Folders, func(p string) bool { return p != "" && usesAny(p, srcs) }) {
			out = append(out, fmt.Sprintf("the backup %q", r.GetString("name")))
		}
	}
	return out
}

// sharedFilesProblems refuses to move files that something else uses too: moving them for one app would leave the others on
// the old place, and removing the old copy would take their files. It returns the problems and the folder whose move is the safe
// way, when there is one.
func (s *Service) sharedFilesProblems(ctx context.Context, slug, appName string, srcs []string) ([]string, *UseFolder, error) {
	names, err := s.otherApps(ctx, slug, srcs)
	if err != nil {
		return nil, nil, conflict("Yard could not ask Docker which apps use these files, so it cannot plan the move.")
	}
	fs, err := s.otherFolders(ctx, slug, "", srcs)
	if err != nil {
		return nil, nil, conflict("Yard could not read the folders, so it cannot plan the move.")
	}
	var probs []string
	var use *UseFolder
	if len(fs) > 0 {
		// The folder that holds the files, or is the files, is the one to move; else the first inside them.
		pick := fs[0]
		for _, v := range fs {
			if slices.ContainsFunc(srcs, func(src string) bool { return within(src, v.Abs) }) {
				pick = v
				break
			}
		}
		use = &UseFolder{ID: pick.ID, Name: pick.Name}
	}
	switch {
	case len(names) > 0 && use != nil:
		probs = append(probs, fmt.Sprintf("%s %s these files too. Move the folder %q instead: Yard points every app that uses it at the new place.", nameList(names), uses(names), use.Name))
	case len(names) > 0:
		probs = append(probs, fmt.Sprintf("%s %s these files too. Moving only the files of %s would leave them on the old place. Stop and remove them, or point them somewhere else first.", nameList(names), uses(names), appName))
	}
	for _, v := range fs {
		if len(names) > 0 && s.folderUsage(v) == "" {
			continue // the apps' problem already points at the folder
		}
		msg := fmt.Sprintf("These files are in the folder %q", v.Name)
		if u := s.folderUsage(v); u != "" {
			msg += " (" + u + ")"
		}
		probs = append(probs, msg+fmt.Sprintf(". Move the folder %q instead: Yard points every app that uses it at the new place.", v.Name))
	}
	if jobs := s.backupJobsOn(srcs); len(jobs) > 0 {
		probs = append(probs, fmt.Sprintf("%s backs up these files by their path, so a move would leave the backup on the old place.", strings.Join(jobs, ", ")))
	}
	return probs, use, nil
}

// folderUsers classifies the apps that use a folder at abs for a move to dst: each one that mounts it, or something inside it,
// is repointed; one that mounts something around it, or that Yard does not manage, is a problem.
func (s *Service) folderUsers(ctx context.Context, abs, dst string) ([]Repoint, []string, error) {
	if s.opts.AppMounts == nil {
		return nil, nil, nil
	}
	mounts, err := s.opts.AppMounts.AppMounts(ctx)
	if err != nil {
		return nil, nil, err
	}
	var reps []Repoint
	var probs []string
	for _, a := range mounts {
		inside, around := false, ""
		for _, p := range a.Paths {
			p = path.Clean(p)
			switch {
			case seesAll(p):
			case within(p, abs):
				inside = true
			case within(abs, p):
				around = p
			}
		}
		switch {
		case around != "":
			probs = append(probs, fmt.Sprintf("%s uses %s, which holds this folder, so Yard can't point it at the new place.", a.Name, around))
		case inside:
			rp, problem := s.repointOf(ctx, a.Slug, a.Name, abs, dst)
			if problem != "" {
				probs = append(probs, problem)
				continue
			}
			reps = append(reps, rp)
		}
	}
	return reps, probs, nil
}

// repointOf reads one app's mounts of the folder from its compose file: where each lands after the move.
func (s *Service) repointOf(ctx context.Context, slug, name, abs, dst string) (Repoint, string) {
	if s.opts.Apps == nil || slug == "" {
		return Repoint{}, fmt.Sprintf("%s uses this folder, but Yard does not manage it, so it can't point it at the new place. Stop and remove it first.", name)
	}
	label, err := s.opts.Apps.Name(ctx, slug)
	if err != nil {
		return Repoint{}, fmt.Sprintf("%s uses this folder, but Yard does not manage it, so it can't point it at the new place. Stop and remove it first.", name)
	}
	binds, err := s.opts.Apps.Binds(ctx, slug)
	if err != nil {
		return Repoint{}, fmt.Sprintf("Yard could not read the folders of %s: %v", label, err)
	}
	rp := Repoint{App: slug, Name: label}
	for _, b := range binds {
		if b.Source == "" || !within(b.Source, abs) {
			continue
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(path.Clean(b.Source), path.Clean(abs)), "/")
		rp.Mounts = append(rp.Mounts, RepointMount{Service: b.Service, Target: b.Target, From: path.Clean(b.Source), To: path.Join(dst, rel)})
	}
	if len(rp.Mounts) == 0 {
		return Repoint{}, fmt.Sprintf("%s uses this folder, but its compose file does not say where, so Yard can't point it at the new place.", label)
	}
	return rp, ""
}

// stillInUse is the check at the moment an old copy is removed: nothing may still point at, inside or around the path. The app
// the move switched may hold a folder around it (files that were split off its ./data), which the removal handles; no other
// app, folder record, share or backup may.
func (s *Service) stillInUse(ctx context.Context, m Move, src string) error {
	if s.opts.AppMounts != nil {
		mounts, err := s.opts.AppMounts.AppMounts(ctx)
		if err != nil {
			return conflict("Yard could not ask Docker which apps use %s, so the old files stay.", src)
		}
		var names []string
		for _, a := range mounts {
			own := isApp(m.Kind) && a.Slug == m.App
			for _, p := range a.Paths {
				p = path.Clean(p)
				if seesAll(p) || !overlap(p, src) || (own && within(src, p) && p != path.Clean(src)) {
					continue
				}
				if !slices.Contains(names, a.Name) {
					names = append(names, a.Name)
				}
			}
		}
		if len(names) > 0 {
			return conflict("%s still %s the files at %s, so the old copy stays.", nameList(names), uses(names), src)
		}
	}
	slug := ""
	if isApp(m.Kind) {
		slug = m.App
	}
	fs, err := s.otherFolders(ctx, slug, m.Folder, []string{src})
	if err != nil {
		return conflict("Yard could not read the folders, so the old files stay.")
	}
	for _, v := range fs {
		msg := fmt.Sprintf("The folder %q still lies on %s", v.Name, src)
		if u := s.folderUsage(v); u != "" {
			msg += " (" + u + ")"
		}
		return conflict("%s, so the old copy stays.", msg)
	}
	if jobs := s.backupJobsOn([]string{src}); len(jobs) > 0 {
		return conflict("%s still backs up %s, so the old copy stays.", strings.Join(jobs, ", "), src)
	}
	return nil
}
