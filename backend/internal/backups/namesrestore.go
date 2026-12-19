// @file namesrestore.go
// @description Restore by name to a folder: puts the chosen files and folders of a restore point under their real names and tree into a folder on the box, never replacing what is there, with the modified times of the index.
// Used by: api_names.go.
//
// There is no "back in place": the files' place is inside the app's own storage under hash names, and putting a file
// back there needs the app (the person restores to a folder and adds it to the app, or restores the whole app). Names
// come from an index nobody vouches for, so every path part is checked (SafeRel) before it is used, the files are
// written through hostfs (never replacing, inside the host root), and only blob values that passed SafeBlob are asked
// of restic.
package backups

import (
	"context"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"yard/internal/hostfs"
	"yard/internal/jobs"
)

// RestoreNamesRequest says which files and folders (paths inside one workspace) to write into which folder.
type RestoreNamesRequest struct {
	Destination string   `json:"destination"`
	Snapshot    string   `json:"snapshot"`
	Workspace   string   `json:"workspace"`
	Paths       []string `json:"paths"`
	// Trash reads the paths from the trash instead of the live files.
	Trash  bool   `json:"trash,omitempty"`
	Target string `json:"target"`
	// AppName is the app's name as the person knows it, for the job's log only ("restore all of Drift"); optional.
	AppName string `json:"appName,omitempty"`
}

// plural picks "1 file" or "3 files".
func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

// logName makes the app name from the request safe for a log line: one line, no control characters, short.
func logName(name string) string {
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, strings.TrimSpace(name))
	if r := []rune(name); len(r) > 60 {
		name = string(r[:60])
	}
	return name
}

// StartRestoreNames queues the restore.
func (s *Service) StartRestoreNames(actor string, req RestoreNamesRequest) (*jobs.Job, error) {
	if s.o.HostFS == nil {
		return nil, invalid("Restoring by name is not available on this box.")
	}
	if _, err := s.o.App.FindRecordById(ColDestinations, req.Destination); err != nil {
		return nil, ErrNotFound
	}
	if !wsIDRe.MatchString(req.Workspace) {
		return nil, invalid("Choose a workspace.")
	}
	if len(req.Paths) == 0 || len(req.Paths) > 1000 {
		return nil, invalid("Choose between 1 and 1000 files or folders.")
	}
	for _, p := range req.Paths {
		if _, ok := SafeRel(p); !ok {
			return nil, invalid("%q is not a file or folder in this backup.", p)
		}
	}
	if err := checkTarget(req.Target); err != nil {
		return nil, err
	}
	return s.o.Jobs.Start(s.actorFor(actor), KindRestore, "backup-restore:"+req.Destination, func(ctx context.Context, j *jobs.Job) error {
		return s.restoreNames(ctx, j, req)
	})
}

// freeName returns name, or "name (2)", "name (3)" and so on (before the extension of a file), until taken says no.
func freeName(taken func(string) bool, dir, name string, isDir bool) string {
	if !taken(path.Join(dir, name)) {
		return name
	}
	stem, ext := name, ""
	if !isDir {
		ext = path.Ext(name)
		if ext != "" && ext != name {
			stem = strings.TrimSuffix(name, ext)
		} else {
			ext = ""
		}
	}
	for i := 2; ; i++ {
		n := stem + " (" + strconv.Itoa(i) + ")" + ext
		if !taken(path.Join(dir, n)) {
			return n
		}
	}
}

type placedDir struct {
	path string
	mod  time.Time
}

func (s *Service) restoreNames(ctx context.Context, j *jobs.Job, req RestoreNamesRequest) error {
	actor := "job:" + j.ID
	ns, _, err := s.nameSet(ctx, actor, req.Destination, req.Snapshot)
	if err != nil {
		return err
	}
	if ns == nil {
		return invalid("This restore point has no list of file names.")
	}
	f, _, err := ns.open(s, req.Workspace)
	if err != nil {
		return err
	}
	rows, err := SelectRows(f, stateOf(req.Trash), req.Paths)
	f.Close()
	if err != nil {
		return err
	}
	_, r, err := s.destRepo(ctx, req.Destination)
	if err != nil {
		return err
	}
	defer r.Close()

	pl := s.o.HostFS.NewPlacer(actor, req.Target)
	var runErr error
	defer func() { pl.Done(runErr) }()
	if runErr = pl.MkdirAll(req.Target); runErr != nil {
		return fmt.Errorf("create %s: %w", req.Target, runErr)
	}
	taken := map[string]bool{}
	isTaken := func(p string) bool { return taken[p] || pl.Exists(p) }
	var dirs []placedDir
	type job struct {
		dest string
		want wantFile
	}
	var files []job
	var natives, unsafe, notFound int
	var blobs []blobRef
	for i, sel := range req.Paths {
		var self *SelectedRow
		for k := range rows {
			if rows[k].Sel == i && rows[k].Path == sel {
				self = &rows[k]
			}
		}
		if self == nil && !slices.ContainsFunc(rows, func(r SelectedRow) bool { return r.Sel == i }) {
			notFound++
			j.Logf("%s is not in this restore point; skipped.", sel)
			continue
		}
		pd := below(rows, i, sel)
		natives += pd.Natives
		unsafe += pd.Unsafe
		top := path.Base(sel)
		isDir := self == nil || self.Kind == IdxDir
		newTop := freeName(isTaken, req.Target, top, isDir)
		taken[path.Join(req.Target, newTop)] = true
		mapDest := func(rel string) string {
			rest := strings.TrimPrefix(strings.TrimPrefix(rel, top), "/")
			return path.Join(req.Target, newTop, rest)
		}
		if isDir {
			if runErr = pl.Dir(path.Join(req.Target, newTop)); runErr != nil {
				return runErr
			}
			for k, d := range pd.Dirs {
				dest := mapDest(pd.DirRels[k])
				if dest != path.Join(req.Target, newTop) {
					if runErr = pl.MkdirAll(dest); runErr != nil {
						return runErr
					}
				}
				dirs = append(dirs, placedDir{dest, d.Modified})
			}
		}
		for _, w := range pd.Files {
			dest := mapDest(w.Rel)
			if isDir {
				if runErr = pl.MkdirAll(path.Dir(dest)); runErr != nil {
					return runErr
				}
			}
			files = append(files, job{dest, w})
			blobs = append(blobs, w.Blob)
		}
		if self != nil && self.Kind == IdxNative {
			// A chosen page or task list: nothing to write, and the name must not stay taken.
			delete(taken, path.Join(req.Target, newTop))
		}
	}
	byBlob := map[string][]job{}
	var total int64
	for _, fj := range files {
		byBlob[fj.want.Blob.Blob] = append(byBlob[fj.want.Blob.Blob], fj)
		total += fj.want.Blob.Size
	}
	var written, writtenBytes, missing int64
	var firstProblems []string
	if len(blobs) > 0 {
		j.Logf("Reading %s (%s) from the restore point.", plural(len(files), "file", "files"), humanBytes(total))
		runErr = s.forBatches(ctx, r, actor, ns.snap, ns.meta.Storage, blobs, func(batch []blobRef, local func(string) (string, error)) error {
			for _, b := range batch {
				lp, lerr := local(b.Blob)
				for _, fj := range byBlob[b.Blob] {
					if lerr != nil {
						missing++
						if len(firstProblems) < 5 {
							firstProblems = append(firstProblems, fj.want.Rel)
						}
						continue
					}
					if err := placeOne(pl, isTaken, fj.dest, lp, fj.want.Row.Modified); err != nil {
						return err
					}
					written++
					writtenBytes += fj.want.Row.Size
					if total > 0 {
						j.Progress(float64(writtenBytes)/float64(total), "Restored "+humanBytes(writtenBytes))
					}
				}
			}
			return ctx.Err()
		})
		if runErr != nil {
			return runErr
		}
	}
	// Folders last and deepest first: writing into a folder changes its time.
	slices.SortFunc(dirs, func(a, b placedDir) int { return len(b.path) - len(a.path) })
	for _, d := range dirs {
		if !d.mod.IsZero() {
			_ = pl.SetTime(d.path, d.mod)
		}
	}
	j.Logf("Wrote %s (%s) and %s into %s. Nothing that was there was replaced.", plural(int(written), "file", "files"), humanBytes(writtenBytes), plural(len(dirs), "folder", "folders"), req.Target)
	logNatives(j, natives, req.AppName)
	if unsafe > 0 {
		if unsafe == 1 {
			j.Logf("Left out 1 entry whose name or stored file could not be used safely.")
		} else {
			j.Logf("Left out %d entries whose names or stored files could not be used safely.", unsafe)
		}
	}
	if missing > 0 {
		j.Logf("Could not read back %s from the restore point (for example %s).", plural(int(missing), "file", "files"), strings.Join(firstProblems, ", "))
		return fmt.Errorf("%s could not be read back from the restore point", plural(int(missing), "file", "files"))
	}
	return nil
}

// placeOne copies one file to dest, or to dest with " (2)" and so on when the name turns out to be taken.
func placeOne(pl *hostfs.Placer, taken func(string) bool, dest, local string, mod time.Time) error {
	for i := 0; i < 50; i++ {
		err := pl.File(dest, local, mod)
		if err == nil {
			return nil
		}
		if !hostfs.IsExist(err) {
			return err
		}
		dest = path.Join(path.Dir(dest), freeName(taken, path.Dir(dest), path.Base(dest), false))
	}
	return fmt.Errorf("no free name for %s", dest)
}

// logNatives says how many pages and task lists were left out and when they come back.
func logNatives(j *jobs.Job, natives int, appName string) {
	if natives == 0 {
		return
	}
	back := "restore the whole app"
	if app := logName(appName); app != "" {
		back = "restore all of " + app
	}
	if natives == 1 {
		j.Logf("Left out 1 page or task list. It comes back when you %s.", back)
	} else {
		j.Logf("Left out %d pages and task lists. They come back when you %s.", natives, back)
	}
}
