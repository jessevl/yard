// @file coverage.go
// @description Coverage: the apps and folders that no backup job includes, with "that's fine" to dismiss one and "add" to put one into a job. Each app also says which Yard folders it keeps its own files in (backed up with the app unless the job leaves them out) and which other folders it uses (backed up only as folders), and an app's own files folder counts as covered by the jobs that back up the app with its files.
// Used by: api.go.
package backups

import (
	"context"
	"path"
	"slices"
	"strings"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/docker"
)

// FolderInfo is a folder Yard knows: a record of the folders collection, with its place on the host (the disk's mount
// joined with the folder's path on the disk, see folders.HostPath).
type FolderInfo struct {
	// ID is the folder record's id; empty for a folder that is only a path.
	ID   string `json:"id,omitempty"`
	Name string `json:"name"`
	Path string `json:"path"`
	// Available is false while the folder's disk is not mounted.
	Available bool `json:"available"`
}

// FolderSource lists the known folders.
type FolderSource interface {
	Folders(ctx context.Context) ([]FolderInfo, error)
}

// FolderRef names a Yard folder by its place on the host and its name.
type FolderRef struct {
	Path string `json:"path"`
	Name string `json:"name"`
}

// CoverageItem is one app or folder and the jobs that include it.
type CoverageItem struct {
	// Files (apps only) are the Yard folders that are the app's own files: part of the app's backup unless a job says
	// skipFiles. Uses (apps only) are the other Yard folders the app reads or writes: never part of its backup.
	Files []FolderRef `json:"files,omitempty"`
	Uses  []FolderRef `json:"uses,omitempty"`
	// Owner (folders only) is the slug of the app whose own files the folder holds; the folder is then offered with
	// that app, not on its own.
	Owner string   `json:"owner,omitempty"`
	Kind  string   `json:"kind"` // app, folder
	Ref   string   `json:"ref"`  // the app's slug or the folder's path
	Name  string   `json:"name"`
	Jobs  []string `json:"jobs"`
	// JobIDs are the same jobs' record ids, in the same order, so the storage map can look up their state.
	JobIDs  []string `json:"jobIds"`
	Covered bool     `json:"covered"`
	// Ignored is true after "that's fine".
	Ignored bool `json:"ignored"`
}

// Coverage is the answer of the coverage view.
type Coverage struct {
	Items []CoverageItem `json:"items"`
	// Uncovered counts items that are neither covered nor ignored: the number the UI warns about.
	Uncovered int `json:"uncovered"`
}

func covers(folder, root string) bool {
	return folder == root || strings.HasPrefix(folder, strings.TrimSuffix(root, "/")+"/")
}

// Coverage compares the box's apps and folders with the jobs.
func (s *Service) Coverage(ctx context.Context) (Coverage, error) {
	jobsRecs, err := s.o.App.FindAllRecords(ColJobs)
	if err != nil {
		return Coverage{}, err
	}
	ignored := map[string]bool{}
	if recs, err := s.o.App.FindAllRecords(ColIgnored); err == nil {
		for _, r := range recs {
			ignored[r.GetString("kind")+":"+r.GetString("ref")] = true
		}
	}
	views := make([]BackupJob, 0, len(jobsRecs))
	for _, r := range jobsRecs {
		if v := s.jobView(r); v.Enabled {
			views = append(views, v)
		}
	}

	names := map[string]string{}
	if recs, err := s.o.App.FindAllRecords("apps"); err == nil {
		for _, r := range recs {
			names[r.GetString("slug")] = firstNonEmpty(r.GetString("name"), r.GetString("slug"))
		}
	}
	if cs, err := s.o.Docker.Containers(ctx); err == nil {
		for _, p := range docker.Group(cs).Managed() {
			if _, ok := names[p.Slug()]; !ok {
				names[p.Slug()] = p.Slug()
			}
		}
	}
	slugs := make([]string, 0, len(names))
	for slug := range names {
		slugs = append(slugs, slug)
	}
	slices.Sort(slugs)

	var folders []FolderInfo
	if s.o.Folders != nil {
		if folders, err = s.o.Folders.Folders(ctx); err != nil {
			return Coverage{}, err
		}
	}
	owner := map[string]string{}

	var out Coverage
	add := func(it CoverageItem) {
		it.Covered = len(it.Jobs) > 0
		it.Ignored = ignored[it.Kind+":"+it.Ref]
		// An app's own files folder is counted with its app, not as a second place.
		if !it.Covered && !it.Ignored && it.Owner == "" {
			out.Uncovered++
		}
		out.Items = append(out.Items, it)
	}
	for _, slug := range slugs {
		it := CoverageItem{Kind: "app", Ref: slug, Name: names[slug], Jobs: []string{}, JobIDs: []string{}}
		if len(folders) > 0 {
			it.Files, it.Uses = s.appFolders(ctx, slug, folders)
			for _, f := range it.Files {
				owner[f.Path] = slug
			}
		}
		for _, v := range views {
			for _, a := range v.Sources.Apps {
				if a.Slug == slug {
					it.Jobs, it.JobIDs = append(it.Jobs, v.Name), append(it.JobIDs, v.ID)
				}
			}
		}
		add(it)
	}
	for _, f := range folders {
		it := CoverageItem{Kind: "folder", Ref: path.Clean(f.Path), Name: f.Name, Jobs: []string{}, JobIDs: []string{}, Owner: owner[path.Clean(f.Path)]}
		for _, v := range views {
			in := false
			for _, root := range v.Sources.Folders {
				in = in || covers(it.Ref, root)
			}
			// An app's own files folder is backed up with the app, unless the job leaves the files out.
			for _, a := range v.Sources.Apps {
				in = in || (it.Owner != "" && a.Slug == it.Owner && !a.SkipFiles)
			}
			if in {
				it.Jobs, it.JobIDs = append(it.Jobs, v.Name), append(it.JobIDs, v.ID)
			}
		}
		add(it)
	}
	if out.Items == nil {
		out.Items = []CoverageItem{}
	}
	return out, nil
}

// SetIgnored marks an app or folder as "that's fine" (or takes the mark away).
func (s *Service) SetIgnored(kind, ref string, ignore bool) error {
	if kind != "app" && kind != "folder" || ref == "" || len(ref) > 500 {
		return invalid("Name an app or a folder.")
	}
	existing, _ := s.o.App.FindFirstRecordByFilter(ColIgnored, "kind = {:k} && ref = {:r}", map[string]any{"k": kind, "r": ref})
	if !ignore {
		if existing != nil {
			return s.o.App.Delete(existing)
		}
		return nil
	}
	if existing != nil {
		return nil
	}
	col, err := s.o.App.FindCachedCollectionByNameOrId(ColIgnored)
	if err != nil {
		return err
	}
	rec := core.NewRecord(col)
	rec.Set("kind", kind)
	rec.Set("ref", ref)
	return s.o.App.Save(rec)
}
