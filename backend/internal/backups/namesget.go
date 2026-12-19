// @file namesget.go
// @description Downloads from a restore point by name: one file streamed straight from the repository under its real name, or a folder as a zip with the real tree, read back in batches into the scratch folder.
// Used by: api_names.go.
package backups

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
)

// wantFile is a file that goes into a folder's zip or a restore.
type wantFile struct {
	Rel  string // path below the chosen folder (or the file's own name)
	Row  IndexRow
	Blob blobRef
}

// pending says what a chosen folder holds: the folders (empty ones too), the files that can be read back, and what is left out.
type pending struct {
	Dirs    []IndexRow
	DirRels []string
	Files   []wantFile
	Natives int
	Unsafe  int
}

// below classifies the rows under (or at) a chosen path. base is the chosen path; rels are made relative to its parent
// so the folder's own name is the first part.
func below(rows []SelectedRow, sel int, base string) pending {
	var p pending
	parent := path.Dir(base)
	if parent == "." {
		parent = ""
	}
	for _, r := range rows {
		if r.Sel != sel {
			continue
		}
		rel := r.Path
		if parent != "" {
			rel = strings.TrimPrefix(r.Path, parent+"/")
		}
		if _, ok := SafeRel(rel); !ok {
			p.Unsafe++
			continue
		}
		switch r.Kind {
		case IdxDir:
			p.Dirs = append(p.Dirs, r.IndexRow)
			p.DirRels = append(p.DirRels, rel)
		case IdxNative:
			p.Natives++
		case IdxFile:
			if !SafeBlob(r.Blob) {
				p.Unsafe++
				continue
			}
			p.Files = append(p.Files, wantFile{Rel: rel, Row: r.IndexRow, Blob: blobRef{Blob: r.Blob, Size: r.Size}})
		}
	}
	return p
}

// DownloadNames streams one file of a restore point under its real name, or a folder as a zip. w is called once, with
// the name and content type, just before the first byte, so a failure before that is still an ordinary error answer.
func (s *Service) DownloadNames(ctx context.Context, actor, destID, snapID, ws, p string, trash bool, w func(name, contentType string) io.Writer) error {
	ns, rows, err := s.namesRows(ctx, actor, destID, snapID, ws, p, trash)
	if err != nil {
		return err
	}
	_, r, err := s.destRepo(ctx, destID)
	if err != nil {
		return err
	}
	defer r.Close()
	actor = s.actorFor(actor)
	for _, row := range rows {
		if row.Path != p {
			continue
		}
		switch row.Kind {
		case IdxNative:
			return invalid("Pages and task lists come back with a full restore of the app; they are not stored as files.")
		case IdxFile:
			if !SafeBlob(row.Blob) {
				return invalid("This file cannot be read back from the restore point.")
			}
			return s.dumpBlob(ctx, r, actor, ns, row, w)
		}
	}
	return s.zipFolder(ctx, r, actor, ns, p, rows, w)
}

// namesRows reads the rows at and below p from the restore point's name index.
func (s *Service) namesRows(ctx context.Context, actor, destID, snapID, ws, p string, trash bool) (*nameSet, []SelectedRow, error) {
	if _, ok := SafeRel(p); !ok {
		return nil, nil, invalid("Choose a file or a folder.")
	}
	ns, _, err := s.nameSet(ctx, actor, destID, snapID)
	if err != nil {
		return nil, nil, err
	}
	if ns == nil {
		return nil, nil, fmt.Errorf("restore point has no names: %w", ErrNotFound)
	}
	f, _, err := ns.open(s, ws)
	if err != nil {
		return nil, nil, err
	}
	rows, err := SelectRows(f, stateOf(trash), []string{p})
	f.Close()
	if err != nil {
		return nil, nil, err
	}
	if len(rows) == 0 {
		return nil, nil, fmt.Errorf("%s is not in this restore point: %w", p, ErrNotFound)
	}
	return ns, rows, nil
}

// dumpBlob streams the stored file of row to the answer. The headers are set when the first byte arrives, so a file
// restic cannot find is still an error answer and not a cut download.
func (s *Service) dumpBlob(ctx context.Context, r resolved, actor string, ns *nameSet, row SelectedRow, w func(name, contentType string) io.Writer) error {
	lw := &lazyWriter{open: func() io.Writer { return w(path.Base(row.Path), "application/octet-stream") }}
	err := s.restic.Dump(ctx, r.Repo, actor, ns.snap, path.Join(ns.meta.Storage, row.Blob), lw)
	if err == nil {
		lw.start() // an empty file still gets its headers
	}
	return err
}

// lazyWriter opens its destination at the first write.
type lazyWriter struct {
	open func() io.Writer
	w    io.Writer
}

func (l *lazyWriter) start() {
	if l.w == nil {
		l.w = l.open()
	}
}

func (l *lazyWriter) Write(p []byte) (int, error) {
	l.start()
	return l.w.Write(p)
}

// zipFolder writes the folder as a zip: its name first, then the tree as the index names it.
func (s *Service) zipFolder(ctx context.Context, r resolved, actor string, ns *nameSet, p string, rows []SelectedRow, w func(name, contentType string) io.Writer) error {
	pd := below(rows, 0, p)
	if len(pd.Files) == 0 && len(pd.Dirs) == 0 {
		return invalid("There is nothing in that folder that can be read back as files.")
	}
	var zw *zip.Writer
	begin := func() {
		if zw == nil {
			zw = zip.NewWriter(w(path.Base(p)+".zip", "application/zip"))
			for i, d := range pd.Dirs {
				h := &zip.FileHeader{Name: pd.DirRels[i] + "/", Method: zip.Store, Modified: d.Modified}
				_, _ = zw.CreateHeader(h)
			}
		}
	}
	blobs := make([]blobRef, 0, len(pd.Files))
	byBlob := map[string][]wantFile{}
	for _, f := range pd.Files {
		blobs = append(blobs, f.Blob)
		byBlob[f.Blob.Blob] = append(byBlob[f.Blob.Blob], f)
	}
	if len(blobs) == 0 {
		begin()
		return zw.Close()
	}
	var missing []string
	err := s.forBatches(ctx, r, actor, ns.snap, ns.meta.Storage, blobs, func(batch []blobRef, local func(string) (string, error)) error {
		begin()
		for _, b := range batch {
			lp, lerr := local(b.Blob)
			for _, f := range byBlob[b.Blob] {
				if lerr != nil {
					missing = append(missing, f.Rel)
				} else if err := zipOne(zw, f, lp); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if len(missing) > 0 {
		// Better a zip that says what it lacks than a download that fails for one file.
		out, err := zw.CreateHeader(&zip.FileHeader{Name: "Could not be read back.txt", Method: zip.Deflate})
		if err != nil {
			return err
		}
		_, _ = io.WriteString(out, "These files are in the list of names but their stored files could not be read from the restore point:\n\n"+strings.Join(missing, "\n")+"\n")
	}
	return zw.Close()
}

func zipOne(zw *zip.Writer, f wantFile, local string) error {
	in, err := os.Open(local)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := zw.CreateHeader(&zip.FileHeader{Name: f.Rel, Method: zip.Deflate, Modified: f.Row.Modified})
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return err
}
