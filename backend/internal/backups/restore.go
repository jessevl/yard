// @file restore.go
// @description Restore points, browsing and restoring files: list a destination's snapshots, browse one, put files back in their place or into another folder, or download them as a zip.
// Used by: api.go, restore_app.go.
//
// A snapshot keeps absolute paths as this container saw them (/host/mnt/data/photos, /srv/yard/apps/immich), so
// restoring to "/" puts files back where they were, and restoring into another folder keeps the original structure
// below it. Putting files back over existing ones is destructive and needs the person to type "overwrite".
package backups

import (
	"context"
	"fmt"
	"io"
	"path"
	"slices"
	"strings"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/jobs"
)

// RestorePoint is one snapshot as the restore panel shows it.
type RestorePoint struct {
	Snapshot
	// Source is "app:immich", "folder:/mnt/data/photos" or "settings".
	Source string `json:"source"`
	Job    string `json:"job,omitempty"`
	// PreUpdate marks the restore point an update took before it ran.
	PreUpdate bool `json:"preUpdate,omitempty"`
}

func tagValue(tags []string, prefix string) string {
	for _, t := range tags {
		if v, ok := strings.CutPrefix(t, prefix); ok {
			return v
		}
	}
	return ""
}

func (s *Service) pointOf(sn Snapshot) RestorePoint {
	p := RestorePoint{Snapshot: sn, Job: tagValue(sn.Tags, "job:"), PreUpdate: slices.Contains(sn.Tags, "pre-update")}
	for i, path := range p.Paths {
		p.Paths[i] = s.hostPathBack(path)
	}
	switch {
	case tagValue(sn.Tags, "app:") != "":
		p.Source = "app:" + tagValue(sn.Tags, "app:")
	case tagValue(sn.Tags, "folder:") != "":
		p.Source = "folder:" + tagValue(sn.Tags, "folder:")
	case slices.Contains(sn.Tags, "settings"):
		p.Source = "settings"
	}
	return p
}

func (s *Service) destRepo(ctx context.Context, destID string) (*core.Record, resolved, error) {
	rec, err := s.o.App.FindRecordById(ColDestinations, destID)
	if err != nil {
		return nil, resolved{}, ErrNotFound
	}
	r, err := s.open(ctx, rec)
	return rec, r, err
}

// RestorePoints lists the snapshots in a destination, newest first. source filters ("app:immich"); empty lists all.
func (s *Service) RestorePoints(ctx context.Context, actor, destID, source string) ([]RestorePoint, error) {
	_, r, err := s.destRepo(ctx, destID)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	var tags []string
	if source != "" {
		tags = []string{source}
	}
	snaps, err := s.restic.Snapshots(ctx, r.Repo, s.actorFor(actor), tags...)
	if err != nil {
		return nil, err
	}
	out := make([]RestorePoint, 0, len(snaps))
	for i := len(snaps) - 1; i >= 0; i-- {
		out = append(out, s.pointOf(snaps[i]))
	}
	return out, nil
}

func (s *Service) snapshot(ctx context.Context, r resolved, actor, id string) (Snapshot, error) {
	if id == "" || strings.ContainsAny(id, " /\x00") || strings.HasPrefix(id, "-") {
		return Snapshot{}, invalid("That is not a restore point.")
	}
	snaps, err := s.restic.Snapshots(ctx, r.Repo, actor)
	if err != nil {
		return Snapshot{}, err
	}
	for _, sn := range snaps {
		if sn.ID == id || (len(id) >= 6 && strings.HasPrefix(sn.ID, id)) {
			return sn, nil
		}
	}
	return Snapshot{}, fmt.Errorf("restore point %s: %w", id, ErrNotFound)
}

// Browse lists the folder dir (as the box knows it) inside a restore point. An empty dir lists the snapshot's top folders.
func (s *Service) Browse(ctx context.Context, actor, destID, snapID, dir string) ([]Node, error) {
	_, r, err := s.destRepo(ctx, destID)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	actor = s.actorFor(actor)
	sn, err := s.snapshot(ctx, r, actor, snapID)
	if err != nil {
		return nil, err
	}
	if dir == "" || dir == "/" {
		nodes := make([]Node, 0, len(sn.Paths))
		for _, p := range sn.Paths {
			nodes = append(nodes, Node{Name: s.hostPathBack(p), Type: "dir", Path: s.hostPathBack(p)})
		}
		return nodes, nil
	}
	if !path.IsAbs(dir) || path.Clean(dir) != dir {
		return nil, invalid("Give the folder as a full path.")
	}
	nodes, err := s.restic.Ls(ctx, r.Repo, actor, sn.ID, s.hostPath(dir))
	if err != nil {
		return nil, err
	}
	for i := range nodes {
		nodes[i].Path = s.hostPathBack(nodes[i].Path)
	}
	return nodes, nil
}

// RestoreRequest says which files to put back and where.
type RestoreRequest struct {
	Destination string `json:"destination"`
	Snapshot    string `json:"snapshot"`
	// Paths are files or folders as the box knows them; empty restores everything the snapshot holds.
	Paths []string `json:"paths"`
	// Target is another folder to restore into; empty puts the files back in their place and needs Confirm "overwrite".
	Target  string `json:"target,omitempty"`
	Confirm string `json:"confirm,omitempty"`
}

// ConfirmOverwrite is what the person types before files are put back over existing ones.
const ConfirmOverwrite = "overwrite"

func badPattern(p string) bool { return strings.ContainsAny(p, "*?[]\\\x00\n") }

// checkTarget refuses a folder to restore into that is not a full, clean path on the box.
func checkTarget(t string) error {
	if !path.IsAbs(t) || path.Clean(t) != t || badPattern(t) || t == "/" {
		return invalid("Choose the folder to restore into by its full path.")
	}
	return nil
}

// StartRestoreFiles queues a restore of files.
func (s *Service) StartRestoreFiles(actor string, req RestoreRequest) (*jobs.Job, error) {
	if _, err := s.o.App.FindRecordById(ColDestinations, req.Destination); err != nil {
		return nil, ErrNotFound
	}
	for _, p := range req.Paths {
		if !path.IsAbs(p) || path.Clean(p) != p || badPattern(p) || p == "/" {
			return nil, invalid("%q is not a file or folder path.", p)
		}
	}
	inPlace := strings.TrimSpace(req.Target) == ""
	if inPlace && req.Confirm != ConfirmOverwrite {
		return nil, invalid("Putting files back in their place replaces what is there now. Type %q to confirm.", ConfirmOverwrite)
	}
	if !inPlace {
		if err := checkTarget(req.Target); err != nil {
			return nil, err
		}
	}
	// Restoring onto a disk that is not mounted would write into the empty mount point on the system disk: refuse up
	// front with the disk's name, and again inside the job over the restore point's own paths (a disk can go meanwhile).
	if err := s.guardRestore(inPlace, req.Paths, req.Target); err != nil {
		return nil, err
	}
	return s.o.Jobs.Start(s.actorFor(actor), KindRestore, "backup-restore:"+req.Destination, func(ctx context.Context, j *jobs.Job) error {
		_, r, err := s.destRepo(ctx, req.Destination)
		if err != nil {
			return err
		}
		defer r.Close()
		sn, err := s.snapshot(ctx, r, "job:"+j.ID, req.Snapshot)
		if err != nil {
			return err
		}
		includes := make([]string, 0, len(req.Paths))
		for _, p := range req.Paths {
			includes = append(includes, s.hostPath(p))
		}
		if len(includes) == 0 {
			includes = sn.Paths
		}
		target := "/"
		if !inPlace {
			target = s.hostPath(req.Target)
		}
		if err := s.guardRestore(inPlace, s.hostPathsBack(includes), req.Target); err != nil {
			return err
		}
		j.Logf("Restoring %d path(s) from %s into %s.", len(includes), shortID(sn.ID), target)
		progress := func(p Progress) { j.Progress(p.Percent, fmt.Sprintf("Restored %s", humanBytes(p.BytesDone))) }
		var res RestoreSummary
		if inPlace {
			if res, err = s.restic.Restore(ctx, r.Repo, "job:"+j.ID, sn.ID, target, includes, progress); err != nil {
				return err
			}
		} else {
			// Into another folder each item lands directly there (target/<name>), not below restic's /host folder.
			for _, inc := range includes {
				part, err := s.restic.RestoreInto(ctx, r.Repo, "job:"+j.ID, sn.ID, target, inc, progress)
				if err != nil {
					return err
				}
				res.FilesRestored += part.FilesRestored
				res.FilesSkipped += part.FilesSkipped
				res.BytesRestored += part.BytesRestored
			}
		}
		j.Logf("Restored %d files (%s).", res.FilesRestored, humanBytes(res.BytesRestored))
		return nil
	})
}

// guardRestore refuses a restore that would write onto a disk that is not mounted: the paths themselves for a restore
// in place, the target folder otherwise. Paths are as the box knows them.
func (s *Service) guardRestore(inPlace bool, paths []string, target string) error {
	if s.o.DiskGuard == nil {
		return nil
	}
	if inPlace {
		return s.o.DiskGuard.Check(paths)
	}
	return s.o.DiskGuard.Check([]string{path.Clean(target)})
}

// Download streams one file or folder of a restore point: a file as it is, a folder as a zip, straight from restic
// without a scratch copy. w is called once with the name and content type before the first byte.
func (s *Service) Download(ctx context.Context, actor, destID, snapID, p string, w func(name, contentType string) io.Writer) error {
	actor = s.actorFor(actor)
	n, snap, err := s.findNode(ctx, actor, destID, snapID, p)
	if err != nil {
		return err
	}
	_, r, err := s.destRepo(ctx, destID)
	if err != nil {
		return err
	}
	defer r.Close()
	folder := n.Type == "dir"
	name, ct := path.Base(p), "application/octet-stream"
	if folder {
		name, ct = name+".zip", "application/zip"
	}
	out := w(name, ct)
	return s.restic.DumpPath(ctx, r.Repo, actor, snap, s.hostPath(p), folder, out)
}
