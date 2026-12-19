// @file nameindex.go
// @description Reads an app's index of file names ("drift index v1", the `yard.backup.index` contract): a streaming, pure parser with the unescaping, the version check and the row checks, and the safety checks for the paths and blob names it holds.
// Used by: namelist.go, namecache.go, names.go.
//
// The index is plain text, UTF-8, one row per line of seven TAB-separated fields: state kind path blob size modified
// note. Lines that start with "#" are headers; a reader ignores the ones it does not know. In path and note a backslash,
// TAB, LF and CR are written as \\, \t, \n and \r. A restore point's index is untrusted input: a damaged or
// hostile file must never crash a read, escape a folder or reach a file outside the app's storage, so every name and
// blob taken from it goes through SafeRel and SafeBlob before it is used.
package backups

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"time"
)

// Index row states and kinds.
const (
	IdxLive    = "live"
	IdxTrash   = "trash"
	IdxVersion = "version"

	IdxFile   = "file"
	IdxDir    = "dir"
	IdxNative = "native"
)

// Errors a reader of the index tells apart.
var (
	// ErrIndexVersion: the index was written in a format version this Yard does not know.
	ErrIndexVersion = errors.New("the list of names is in a newer format than this Yard reads")
	// ErrNotIndex: the file does not start with the index header.
	ErrNotIndex = errors.New("that is not a list of names")
)

const (
	// indexHeaderPrefix starts the first line of every index.
	indexHeaderPrefix = "# drift index v"
	// maxIndexLine is the longest line read; a longer one is counted as malformed and skipped, so one hostile line
	// cannot make the reader allocate without bound.
	maxIndexLine = 1 << 20
)

// IndexHeader is what the header lines say.
type IndexHeader struct {
	Version   int
	Workspace string
	ID        string
	Written   time.Time
}

// IndexRow is one row, unescaped.
type IndexRow struct {
	State    string
	Kind     string
	Path     string
	Blob     string
	Size     int64
	Modified time.Time
	Note     string
}

// IndexStats counts what a parse saw.
type IndexStats struct {
	Rows      int
	Malformed int
}

// UnescapeIndex reverses the index's escaping. An unknown escape is kept as it is.
func UnescapeIndex(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 == len(s) {
			b.WriteByte(s[i])
			continue
		}
		i++
		switch s[i] {
		case '\\':
			b.WriteByte('\\')
		case 't':
			b.WriteByte('\t')
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		default:
			b.WriteByte('\\')
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

// EscapeIndex writes a path the way the index does, for comparing a path from a request with the raw rows.
func EscapeIndex(s string) string {
	if !strings.ContainsAny(s, "\\\t\n\r") {
		return s
	}
	r := strings.NewReplacer(`\`, `\\`, "\t", `\t`, "\n", `\n`, "\r", `\r`)
	return r.Replace(s)
}

// rawRow is a row's seven fields as slices of the line, escaped as written.
type rawRow [7][]byte

// scanIndex reads an index line by line without copying: hdr gets each header line (the first is the version line),
// row each row, bad counts the lines that are not rows. It checks the version first and fails before any row.
func scanIndex(r io.Reader, hdr func(line []byte), row func(*rawRow) bool, bad func()) (version int, err error) {
	br := bufio.NewReaderSize(r, 256<<10)
	first := true
	for {
		line, rerr := br.ReadSlice('\n')
		if errors.Is(rerr, bufio.ErrBufferFull) {
			// Longer than the buffer: drop the rest of the line. A header or row that long is not valid anyway.
			for errors.Is(rerr, bufio.ErrBufferFull) {
				_, rerr = br.ReadSlice('\n')
			}
			if first {
				return 0, ErrNotIndex
			}
			bad()
			if rerr != nil {
				break
			}
			continue
		}
		if len(line) > 0 {
			line = bytes.TrimRight(line, "\r\n")
			if first {
				first = false
				v, verr := headerVersion(line)
				if verr != nil {
					return v, verr
				}
				version = v
				hdr(line)
			} else if len(line) > 0 && line[0] == '#' {
				hdr(line)
			} else if len(line) > 0 {
				var f rawRow
				if splitRow(line, &f) {
					if !row(&f) {
						return version, nil
					}
				} else {
					bad()
				}
			}
		}
		if rerr != nil {
			if rerr != io.EOF {
				return version, rerr
			}
			break
		}
	}
	if first {
		return 0, ErrNotIndex
	}
	return version, nil
}

// headerVersion reads "# drift index v1".
func headerVersion(line []byte) (int, error) {
	s := string(line)
	if !strings.HasPrefix(s, indexHeaderPrefix) {
		return 0, ErrNotIndex
	}
	v := 0
	digits := strings.TrimPrefix(s, indexHeaderPrefix)
	if digits == "" {
		return 0, ErrNotIndex
	}
	for _, c := range digits {
		if c < '0' || c > '9' || v > 1<<20 {
			return 0, ErrNotIndex
		}
		v = v*10 + int(c-'0')
	}
	if v != 1 {
		return v, fmt.Errorf("%w (version %d)", ErrIndexVersion, v)
	}
	return v, nil
}

// splitRow cuts a line at its TABs; it is false unless there are exactly seven fields.
func splitRow(line []byte, f *rawRow) bool {
	n := 0
	start := 0
	for i, c := range line {
		if c != '\t' {
			continue
		}
		if n == 6 {
			return false
		}
		f[n] = line[start:i]
		n++
		start = i + 1
	}
	if n != 6 {
		return false
	}
	f[6] = line[start:]
	return true
}

// rowState and rowKind accept only the values the format defines; others are skipped as unknown.
func validState(b []byte) bool {
	s := string(b)
	return s == IdxLive || s == IdxTrash || s == IdxVersion
}

func validKind(b []byte) bool {
	s := string(b)
	return s == IdxFile || s == IdxDir || s == IdxNative
}

// parseSize reads a non-negative decimal without allocating.
func parseSize(b []byte) (int64, bool) {
	if len(b) == 0 || len(b) > 18 {
		return 0, false
	}
	var n int64
	for _, c := range b {
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int64(c-'0')
	}
	return n, true
}

// toRow checks and unescapes a raw row.
func toRow(f *rawRow) (IndexRow, bool) {
	if !validState(f[0]) || !validKind(f[1]) {
		return IndexRow{}, false
	}
	size, ok := parseSize(f[4])
	if !ok {
		return IndexRow{}, false
	}
	mod, err := time.Parse(time.RFC3339, string(f[5]))
	if err != nil {
		return IndexRow{}, false
	}
	return IndexRow{State: string(f[0]), Kind: string(f[1]), Path: UnescapeIndex(string(f[2])), Blob: string(f[3]), Size: size,
		Modified: mod.UTC(), Note: UnescapeIndex(string(f[6]))}, true
}

// ParseIndex reads the index in r, calling row for each valid row in file order; row returns false to stop early. A
// version other than 1 is ErrIndexVersion and no row is delivered. Rows that are damaged are counted and skipped.
func ParseIndex(r io.Reader, row func(IndexRow) bool) (IndexHeader, IndexStats, error) {
	var h IndexHeader
	var st IndexStats
	v, err := scanIndex(r,
		func(line []byte) {
			s := string(line)
			switch {
			case strings.HasPrefix(s, "# workspace: "):
				h.Workspace = UnescapeIndex(strings.TrimPrefix(s, "# workspace: "))
			case strings.HasPrefix(s, "# id: "):
				h.ID = strings.TrimPrefix(s, "# id: ")
			case strings.HasPrefix(s, "# written: "):
				if t, err := time.Parse(time.RFC3339, strings.TrimPrefix(s, "# written: ")); err == nil {
					h.Written = t.UTC()
				}
			}
		},
		func(f *rawRow) bool {
			rw, ok := toRow(f)
			if !ok {
				st.Malformed++
				return true
			}
			st.Rows++
			return row(rw)
		},
		func() { st.Malformed++ })
	h.Version = v
	return h, st, err
}

// SafeRel splits a path from the index (or a request) into names and reports whether it is safe to build a path from:
// at least one name, none empty, "." or "..", no NUL. A path that is not safe is never used on the box.
func SafeRel(p string) ([]string, bool) {
	if p == "" || strings.ContainsRune(p, 0) {
		return nil, false
	}
	parts := strings.Split(p, "/")
	for _, c := range parts {
		if c == "" || c == "." || c == ".." {
			return nil, false
		}
	}
	return parts, true
}

// SafeBlob reports whether a blob value can be used below the storage folder: a clean relative path, no ".." and no
// NUL. restic include patterns also read * ? [ and \ as wildcards, so a name with one is not restorable either.
func SafeBlob(b string) bool {
	if b == "" || strings.ContainsAny(b, "\x00*?[\\\n") || strings.HasPrefix(b, "/") {
		return false
	}
	if path.Clean(b) != b {
		return false
	}
	for _, c := range strings.Split(b, "/") {
		if c == "" || c == "." || c == ".." {
			return false
		}
	}
	return true
}
