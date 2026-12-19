// @file nameindex_test.go
// @description Tests of the index parser and the folder listing against real and hand-written samples (testdata/names): golden output, the escapes, the version refusal, damaged rows, unsafe names and blobs, and a speed check on a large synthetic index.
package backups

import (
	"bytes"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func sample(t *testing.T, name string) *bytes.Reader {
	t.Helper()
	return bytes.NewReader(fixture(t, filepath.Join("names", name)))
}

func TestParseIndexRealSample(t *testing.T) {
	var rows []IndexRow
	h, st, err := ParseIndex(sample(t, "ash2684wmhzmo6v.tsv"), func(r IndexRow) bool { rows = append(rows, r); return true })
	if err != nil {
		t.Fatal(err)
	}
	if h.Version != 1 || h.Workspace != "Personal" || h.ID != "ash2684wmhzmo6v" || h.Written.IsZero() || st.Malformed != 0 {
		t.Fatalf("header %+v stats %+v", h, st)
	}
	golden(t, "names/ash2684wmhzmo6v.rows", rows)
}

func TestParseIndexHostileSample(t *testing.T) {
	var rows []IndexRow
	h, st, err := ParseIndex(sample(t, "hostile.tsv"), func(r IndexRow) bool { rows = append(rows, r); return true })
	if err != nil {
		t.Fatal(err)
	}
	if h.Workspace != "Odd \\ names\tand tabs" {
		t.Fatalf("workspace %q", h.Workspace)
	}
	// Five damaged lines: not a row, too few fields, bad size, bad time, unknown kind. The row with a NUL in its blob is
	// a row (its blob is refused later, by SafeBlob).
	if st.Malformed != 5 {
		t.Fatalf("malformed %d, want 5", st.Malformed)
	}
	var tab, back, note IndexRow
	for _, r := range rows {
		switch r.Path {
		case "Tabs and slashes/a\tb.txt":
			if r.State == IdxLive {
				tab = r
			}
		case `Tabs and slashes/back\slash.txt`:
			back = r
		}
	}
	note = tab
	if tab.Path == "" || back.Path == "" || note.Note != "note with \\ and \n newline" {
		t.Fatalf("escapes not undone: %+v %+v", tab, back)
	}
	golden(t, "names/hostile.rows", rows)
}

func TestParseIndexRefusals(t *testing.T) {
	_, _, err := ParseIndex(sample(t, "future.tsv"), func(IndexRow) bool { t.Fatal("a row of a newer format was read"); return true })
	if !errors.Is(err, ErrIndexVersion) || !strings.Contains(err.Error(), "version 2") {
		t.Fatalf("v2: %v", err)
	}
	if _, _, err := ParseIndex(sample(t, "notindex.tsv"), func(IndexRow) bool { return true }); !errors.Is(err, ErrNotIndex) {
		t.Fatalf("not an index: %v", err)
	}
	if _, _, err := ParseIndex(strings.NewReader(""), func(IndexRow) bool { return true }); !errors.Is(err, ErrNotIndex) {
		t.Fatalf("empty: %v", err)
	}
}

func TestParseIndexStopsEarlyAndSurvivesLongLines(t *testing.T) {
	long := strings.Repeat("x", maxIndexLine+10)
	in := "# drift index v1\nlive\tdir\ta\t\t0\t2026-01-01T00:00:00Z\t\nlive\tfile\t" + long + "\tb\t1\t2026-01-01T00:00:00Z\t\nlive\tdir\tb\t\t0\t2026-01-01T00:00:00Z\t\n"
	var got []string
	_, st, err := ParseIndex(strings.NewReader(in), func(r IndexRow) bool { got = append(got, r.Path); return true })
	if err != nil || strings.Join(got, ",") != "a,b" || st.Malformed != 1 {
		t.Fatalf("got %v stats %+v err %v", got, st, err)
	}
	n := 0
	_, _, _ = ParseIndex(strings.NewReader(in), func(IndexRow) bool { n++; return false })
	if n != 1 {
		t.Fatalf("did not stop: %d", n)
	}
}

func TestEscapeRoundTrip(t *testing.T) {
	for _, s := range []string{"plain", "a\tb", `back\slash`, "line\nbreak\r", `trailing\`, `\t literal`, "ünï/cödé"} {
		if got := UnescapeIndex(EscapeIndex(s)); got != s {
			t.Errorf("%q -> %q", s, got)
		}
	}
}

func TestSafeRelAndSafeBlob(t *testing.T) {
	for _, p := range []string{"a", "a/b c/d.txt", "..a/b", "a/.hidden"} {
		if _, ok := SafeRel(p); !ok {
			t.Errorf("SafeRel(%q) refused", p)
		}
	}
	for _, p := range []string{"", "/a", "a/", "a//b", "../x", "a/../b", "a/..", "./a", "a\x00b"} {
		if _, ok := SafeRel(p); ok {
			t.Errorf("SafeRel(%q) accepted", p)
		}
	}
	for _, b := range []string{"blobs/3f/3f9a", "blobs/x y/z", "index/a.tsv"} {
		if !SafeBlob(b) {
			t.Errorf("SafeBlob(%q) refused", b)
		}
	}
	for _, b := range []string{"", "/etc/passwd", "../x", "blobs/../../x", "blobs//x", "./x", "blobs/a\x00", "blobs/*", "blobs/a[b]", `blobs/a\b`, ".", "blobs/x/", "blobs/a\nb", "..", "a/..", "a/../b"} {
		if SafeBlob(b) {
			t.Errorf("SafeBlob(%q) accepted", b)
		}
	}
}

func TestListNamesRealSample(t *testing.T) {
	type view struct {
		Dir     string
		Trash   bool
		Entries []NameEntry
	}
	var out []view
	for _, c := range []struct {
		dir   string
		trash bool
	}{{"", false}, {"Docs", false}, {"Docs/Tax returns", false}, {"Holiday photos 2024", false}, {"Empty folder", false}, {"", true}, {"Docs", true}} {
		es, total, err := ListNames(sample(t, "ash2684wmhzmo6v.tsv"), stateOf(c.trash), c.dir)
		if err != nil || total != len(es) {
			t.Fatalf("%q: %v total %d", c.dir, err, total)
		}
		out = append(out, view{c.dir, c.trash, es})
	}
	golden(t, "names/ash2684wmhzmo6v.list", out)
	// Folders first, then by name without regard to case; sizes of folders add up the files below.
	root := out[0].Entries
	if root[0].Kind != IdxDir || root[0].Name != "Bases" {
		t.Fatalf("root order: %+v", root[:2])
	}
	for _, e := range root {
		if e.Name == "Docs" && (e.Size != 482113+30+11 || e.Files != 3) {
			t.Errorf("Docs folder: %+v", e)
		}
		if e.Name == "Docs" && e.Modified == "" {
			t.Errorf("Docs has its row's date: %+v", e)
		}
	}
	for _, e := range out[1].Entries {
		if e.Name == "Meeting notes.dpage" && (e.Restorable || e.Kind != IdxNative) {
			t.Errorf("a page must be listed but not restorable: %+v", e)
		}
	}
	if len(out[5].Entries) != 1 || out[5].Entries[0].Name != "Docs" || out[5].Entries[0].Files != 1 {
		t.Errorf("trash root: %+v", out[5].Entries)
	}
	if len(out[6].Entries) != 1 || out[6].Entries[0].Name != "old notes.txt" || out[6].Entries[0].Note == "" {
		t.Errorf("trash Docs: %+v", out[6].Entries)
	}
	if len(out[4].Entries) != 0 {
		t.Errorf("empty folder lists %+v", out[4].Entries)
	}
}

func TestListNamesHostileSample(t *testing.T) {
	es, _, err := ListNames(sample(t, "hostile.tsv"), IdxLive, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range es {
		if e.Name == ".." || e.Name == "" || strings.Contains(e.Name, "/") {
			t.Errorf("unsafe name listed: %+v", e)
		}
	}
	es, _, _ = ListNames(sample(t, "hostile.tsv"), IdxLive, "Tabs and slashes")
	byName := map[string]NameEntry{}
	for _, e := range es {
		byName[e.Name] = e
	}
	if !byName["a\tb.txt"].Restorable || byName["a\tb.txt"].Path != "Tabs and slashes/a\tb.txt" || !byName[`back\slash.txt`].Restorable {
		t.Errorf("escaped names: %+v", byName)
	}
	bad, _, _ := ListNames(sample(t, "hostile.tsv"), IdxLive, "badblob")
	for _, e := range bad {
		if e.Kind == IdxFile && e.Restorable {
			t.Errorf("a file with an unsafe blob is restorable: %+v", e)
		}
	}
	if _, _, err := ListNames(sample(t, "hostile.tsv"), IdxLive, "../etc"); err == nil {
		t.Error("a folder that climbs out was accepted")
	}
}

func TestSelectRowsPrefixIsAFolderNotAString(t *testing.T) {
	in := "# drift index v1\n" +
		"live\tdir\ta\t\t0\t2026-01-01T00:00:00Z\t\n" +
		"live\tfile\ta b.txt\tblobs/x\t1\t2026-01-01T00:00:00Z\t\n" +
		"live\tfile\ta/c.txt\tblobs/y\t1\t2026-01-01T00:00:00Z\t\n" +
		"live\tfile\tab/c.txt\tblobs/z\t1\t2026-01-01T00:00:00Z\t\n" +
		"trash\tfile\ta/t.txt\tblobs/t\t1\t2026-01-01T00:00:00Z\t\n"
	rows, err := SelectRows(strings.NewReader(in), IdxLive, []string{"a"})
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, r := range rows {
		paths = append(paths, r.Path)
	}
	if strings.Join(paths, "|") != "a|a/c.txt" {
		t.Fatalf("rows %v", paths)
	}
	if _, err := SelectRows(strings.NewReader(in), IdxLive, []string{"../a"}); err == nil {
		t.Fatal("an unsafe selection was accepted")
	}
}

// bigIndex writes an index of n rows, a tenth of them folders, in the sorted layout Drift writes.
func bigIndex(w *bytes.Buffer, n int) {
	w.WriteString("# drift index v1\n# workspace: Big\n# id: big\n# written: 2026-12-08T00:00:00Z\n# columns: state kind path blob size modified note\n")
	for i := 0; i < n; i++ {
		d := i / 40
		if i%40 == 0 {
			fmt.Fprintf(w, "live\tdir\tFolder %04d\t\t0\t2026-01-01T00:00:00Z\t\n", d)
			continue
		}
		fmt.Fprintf(w, "live\tfile\tFolder %04d/photo %06d at the holiday house.jpg\tblobs/%02x/%064x\t%d\t2026-01-01T00:00:00Z\t\n", d, i, i%256, i, 1000+i)
	}
}

func TestListNamesIsFastOnALargeIndex(t *testing.T) {
	var b bytes.Buffer
	bigIndex(&b, 100_000)
	start := time.Now()
	es, _, err := ListNames(bytes.NewReader(b.Bytes()), IdxLive, "")
	if err != nil || len(es) != 2500 {
		t.Fatalf("entries %d err %v", len(es), err)
	}
	// 100,000 rows must answer in a fraction of a second even on a slow runner; the 400,000-row measurement is in names_real_test.go.
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("took %s", d)
	}
}
