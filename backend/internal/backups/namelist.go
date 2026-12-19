// @file namelist.go
// @description Answers questions about one workspace's index in a single pass over its file: the direct children of a folder with their sizes, and the rows below the paths a person picked.
// Used by: names.go, namesget.go, namesrestore.go.
//
// A pass over a 400,000-row index (68 MB) reads the file once with no allocation per row, so the answer to "what is in
// this folder" needs no database or offset table (measured in namelist_test.go). The rows are compared in their escaped
// form: escaping is a per-byte mapping, so a prefix of the escaped path is the escaped prefix. Rows are sorted by byte
// order of the path, which does not keep a folder's subtree together ("a b" sorts between "a" and "a/c"), so a pass
// cannot stop early.
package backups

import (
	"bytes"
	"io"
	"path"
	"slices"
	"strings"
)

// MaxListed is the most entries one listing returns; a bigger folder is cut and says so.
const MaxListed = 5000

// NameEntry is one child of a folder in a restore point's list of names.
type NameEntry struct {
	Name string `json:"name"`
	// Kind is file, dir or native (a page, task list and so on, whose content lives in the app's database).
	Kind string `json:"kind"`
	Path string `json:"path"`
	// Size is the file's size, or the sum of the files under a folder.
	Size int64 `json:"size"`
	// Files counts the files under a folder.
	Files    int64  `json:"files,omitempty"`
	Modified string `json:"modified,omitempty"`
	Note     string `json:"note,omitempty"`
	// Restorable is false for items without a stored file (native) and for rows whose blob cannot be used safely.
	Restorable bool `json:"restorable"`
}

type child struct {
	kind     string
	size     int64
	files    int64
	modified string
	note     string
	blobOK   bool
	explicit bool
}

// ListNames returns the direct children of dir in the rows of the given state ("live" or "trash"), folders first, then
// by name without regard to case. dir is "" for the top, else a safe path. total is the number of children before the
// cut at MaxListed.
func ListNames(r io.Reader, state, dir string) (entries []NameEntry, total int, err error) {
	if dir != "" {
		if _, ok := SafeRel(dir); !ok {
			return nil, 0, invalid("That is not a folder in this backup.")
		}
	}
	prefix := []byte(nil)
	if dir != "" {
		prefix = []byte(EscapeIndex(dir) + "/")
	}
	want := []byte(state)
	kids := map[string]*child{}
	_, err = scanIndex(r, func([]byte) {}, func(f *rawRow) bool {
		if !bytes.Equal(f[0], want) || !bytes.HasPrefix(f[2], prefix) {
			return true
		}
		rest := f[2][len(prefix):]
		if len(rest) == 0 {
			return true
		}
		slash := bytes.IndexByte(rest, '/')
		nameRaw := rest
		if slash >= 0 {
			nameRaw = rest[:slash]
		}
		c := kids[string(nameRaw)]
		if c == nil {
			c = &child{kind: IdxDir}
			kids[string(nameRaw)] = c
		}
		if !validKind(f[1]) {
			return true
		}
		if slash >= 0 {
			if string(f[1]) == IdxFile {
				if n, ok := parseSize(f[4]); ok {
					c.size += n
					c.files++
				}
			}
			return true
		}
		if c.explicit {
			return true
		}
		c.explicit = true
		c.kind = string(f[1])
		c.modified = string(f[5])
		c.note = UnescapeIndex(string(f[6]))
		if c.kind == IdxFile {
			n, _ := parseSize(f[4])
			c.size = n
			c.blobOK = SafeBlob(string(f[3]))
		}
		return true
	}, func() {})
	if err != nil {
		return nil, 0, err
	}
	out := make([]NameEntry, 0, len(kids))
	for raw, c := range kids {
		name := UnescapeIndex(raw)
		if _, ok := SafeRel(name); !ok || strings.Contains(name, "/") {
			continue
		}
		e := NameEntry{Name: name, Kind: c.kind, Path: path.Join(dir, name), Size: c.size, Files: c.files,
			Modified: c.modified, Note: c.note, Restorable: c.kind == IdxDir || (c.kind == IdxFile && c.blobOK)}
		out = append(out, e)
	}
	slices.SortFunc(out, func(a, b NameEntry) int {
		if (a.Kind == IdxDir) != (b.Kind == IdxDir) {
			if a.Kind == IdxDir {
				return -1
			}
			return 1
		}
		if c := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
			return c
		}
		return strings.Compare(a.Name, b.Name)
	})
	total = len(out)
	if len(out) > MaxListed {
		out = out[:MaxListed]
	}
	return out, total, nil
}

// SelectedRow is a row below one of the chosen paths.
type SelectedRow struct {
	// Sel is the index of the chosen path in the request.
	Sel int
	IndexRow
}

// SelectRows returns the rows of the given state at or below each of sels (safe paths), unescaped, in file order. A
// row below two chosen paths is returned for each. Damaged rows are skipped.
func SelectRows(r io.Reader, state string, sels []string) ([]SelectedRow, error) {
	esc := make([][]byte, len(sels))
	for i, s := range sels {
		if _, ok := SafeRel(s); !ok {
			return nil, invalid("That is not a file or folder in this backup.")
		}
		esc[i] = []byte(EscapeIndex(s))
	}
	want := []byte(state)
	var out []SelectedRow
	_, err := scanIndex(r, func([]byte) {}, func(f *rawRow) bool {
		if !bytes.Equal(f[0], want) {
			return true
		}
		for i, e := range esc {
			p := f[2]
			if !bytes.HasPrefix(p, e) || (len(p) > len(e) && p[len(e)] != '/') {
				continue
			}
			if row, ok := toRow(f); ok {
				out = append(out, SelectedRow{Sel: i, IndexRow: row})
			}
		}
		return true
	}, func() {})
	return out, err
}
