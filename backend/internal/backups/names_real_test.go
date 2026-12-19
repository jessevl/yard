//go:build realrestic

// @file names_real_test.go
// @description A run against a real restic and a real repository (not part of `make check`): a real Drift data folder backed up with restic, then every code path of restore by name run for real, with hashes, trees, dates and timings compared. Run with `go test -tags realrestic -run TestRealRestic -v` and the variables below.
package backups

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"yard/internal/hostexec"
)

// YARD_REAL_RESTIC is the restic binary, YARD_REAL_DATA a Drift data folder (with storage/index), YARD_REAL_BOX an empty folder
// that plays the box's root.
func realEnv(t *testing.T) (restic, data, box string) {
	restic, data, box = os.Getenv("YARD_REAL_RESTIC"), os.Getenv("YARD_REAL_DATA"), os.Getenv("YARD_REAL_BOX")
	if restic == "" || data == "" || box == "" {
		t.Skip("YARD_REAL_RESTIC, YARD_REAL_DATA and YARD_REAL_BOX are not set")
	}
	return
}

func copyTree(t *testing.T, from, to string) {
	t.Helper()
	err := filepath.WalkDir(from, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, p)
		dst := filepath.Join(to, rel)
		if d.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(dst, b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func sum(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

func TestRealRestic(t *testing.T) {
	bin, data, box := realEnv(t)
	h := newHarness(t)
	h.addIndexedApp("/app/pb_data/storage/index")
	var lines []string
	local := hostexec.NewLocal(hostexec.Options{Allow: hostexec.Allowlist{"restic": {Path: bin}}, Audit: func(r hostexec.AuditRecord) { lines = append(lines, r.Line) }})
	h.svc.o.Local, h.svc.restic.Run, h.svc.o.HostRoot = local, local, box
	outRoot := h.withHostFS()
	ctx := context.Background()

	dataOnBox := filepath.Join(box, driftData)
	copyTree(t, data, dataOnBox)
	dest := h.localDest("real", "/mnt/b")
	_, r, err := h.svc.destRepo(ctx, dest)
	if err != nil {
		t.Fatal(err)
	}
	// Snapshot 1: the data as Drift left it. Snapshot 2: the same with a 400,000-row index added to the index folder.
	res, err := h.svc.restic.Backup(ctx, r.Repo, "t", BackupSpec{Paths: []string{dataOnBox}, Tags: []string{"app:drift"}})
	if err != nil {
		t.Fatal(err)
	}
	snap := res.Summary.SnapshotID
	t.Logf("snapshot %s", snap)
	for _, c := range []struct{ name string }{{"names"}} {
		_ = c
	}
	start := time.Now()
	ans, err := h.svc.Names(ctx, "t", dest, snap)
	if err != nil || !ans.Available {
		t.Fatalf("names: %v %+v", err, ans)
	}
	t.Logf("NAMES cold: %s, %+v", time.Since(start).Round(time.Millisecond), ans.Workspaces)
	start = time.Now()
	_, _ = h.svc.Names(ctx, "t", dest, snap)
	t.Logf("NAMES warm: %s", time.Since(start).Round(time.Microsecond))

	// Every live file of the Personal workspace by name: the hash of what comes out is the blob's name.
	es, _, _ := h.svc.ListNames(ctx, "t", dest, snap, "ash2684wmhzmo6v", "", false)
	t.Logf("root entries: %d", len(es))
	files := map[string]string{} // path -> expected sha256 (the blob's name)
	rows, _ := os.ReadFile(filepath.Join(data, "storage/index/ash2684wmhzmo6v.tsv"))
	_, _, _ = ParseIndex(bytes.NewReader(rows), func(row IndexRow) bool {
		if row.State == IdxLive && row.Kind == IdxFile {
			files[row.Path] = path.Base(row.Blob)
		}
		return true
	})
	for p, want := range files {
		var buf bytes.Buffer
		var name string
		if err := h.svc.DownloadNames(ctx, "t", dest, snap, "ash2684wmhzmo6v", p, false, func(n, c string) io.Writer { name = n; return &buf }); err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		if got := sum(buf.Bytes()); got != want || name != path.Base(p) {
			t.Errorf("%s: sha %s want %s name %q", p, got, want, name)
		}
	}
	t.Logf("FILE downloads: %d files, every SHA-256 equals the original blob's", len(files))

	// A trashed file.
	var buf bytes.Buffer
	if err := h.svc.DownloadNames(ctx, "t", dest, snap, "ash2684wmhzmo6v", "Docs/old notes.txt", true, func(n, c string) io.Writer { return &buf }); err != nil || buf.String() != "old notes, deleted later\n" {
		t.Errorf("trash: %v %q", err, buf.String())
	}

	// A folder as a zip, compared with the tree the index describes.
	buf.Reset()
	start = time.Now()
	if err := h.svc.DownloadNames(ctx, "t", dest, snap, "ash2684wmhzmo6v", "Holiday photos 2024", false, func(n, c string) io.Writer { return &buf }); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, f := range zr.File {
		if strings.HasSuffix(f.Name, "/") {
			got[f.Name] = "dir"
			continue
		}
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		rc.Close()
		got[f.Name] = sum(b)
	}
	want := map[string]string{"Holiday photos 2024/": "dir", "Holiday photos 2024/Day 1/": "dir"}
	for p, s := range files {
		if strings.HasPrefix(p, "Holiday photos 2024/") {
			want[p] = s
		}
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("zip tree\n got %v\nwant %v", got, want)
	}
	t.Logf("ZIP of a folder: %d entries, %s, tree and hashes equal", len(got), time.Since(start).Round(time.Millisecond))

	// Two folders restored to a target; names, bytes and dates compared with the index.
	start = time.Now()
	j, err := h.svc.StartRestoreNames("t", restoreNamesReq(dest, snap, "ash2684wmhzmo6v", "/mnt/restored", "Docs", "Holiday photos 2024"))
	if err != nil {
		t.Fatal(err)
	}
	log := jobLog(h, j)
	t.Logf("RESTORE job (%s):\n%s", time.Since(start).Round(time.Millisecond), log)
	var rowsAll []IndexRow
	_, _, _ = ParseIndex(bytes.NewReader(rows), func(row IndexRow) bool { rowsAll = append(rowsAll, row); return true })
	n := 0
	for _, row := range rowsAll {
		if row.State != IdxLive || !(strings.HasPrefix(row.Path, "Docs") || strings.HasPrefix(row.Path, "Holiday photos 2024")) || row.Kind == IdxNative {
			continue
		}
		p := filepath.Join(outRoot, "mnt/restored", filepath.FromSlash(row.Path))
		st, err := os.Stat(p)
		if err != nil {
			t.Errorf("%s: %v", row.Path, err)
			continue
		}
		if !st.ModTime().Equal(row.Modified) {
			t.Errorf("%s: modified %v want %v", row.Path, st.ModTime(), row.Modified)
		}
		if row.Kind == IdxFile {
			b, _ := os.ReadFile(p)
			if sum(b) != path.Base(row.Blob) {
				t.Errorf("%s: wrong bytes", row.Path)
			}
		}
		n++
	}
	t.Logf("RESTORE compared %d entries (names, bytes, modified times) with the index", n)
	t.Logf("restored tree: %q", tree(t, filepath.Join(outRoot, "mnt/restored")))

	// The same again: nothing replaced.
	j, _ = h.svc.StartRestoreNames("t", restoreNamesReq(dest, snap, "ash2684wmhzmo6v", "/mnt/restored", "Docs"))
	h.wait(j)
	if _, err := os.Stat(filepath.Join(outRoot, "mnt/restored/Docs (2)/budget.txt")); err != nil {
		t.Errorf("second restore: %v", err)
	}

	// 400,000 rows: through real restic into the cache, then listings.
	var big bytes.Buffer
	bigIndex(&big, 400_000)
	if err := os.WriteFile(filepath.Join(dataOnBox, "storage/index/bigws.tsv"), big.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("synthetic index: %d rows, %.1f MB", 400_000, float64(big.Len())/1e6)
	res2, err := h.svc.restic.Backup(ctx, r.Repo, "t", BackupSpec{Paths: []string{dataOnBox}, Tags: []string{"app:drift"}})
	if err != nil {
		t.Fatal(err)
	}
	start = time.Now()
	ans, err = h.svc.Names(ctx, "t", dest, res2.Summary.SnapshotID)
	if err != nil || len(ans.Workspaces) != 3 {
		t.Fatalf("big names: %v %+v", err, ans)
	}
	t.Logf("BIG cold read through restic dump + summary pass: %s", time.Since(start).Round(time.Millisecond))
	for _, dir := range []string{"", "Folder 0042", "Folder 9999"} {
		best := time.Hour
		for i := 0; i < 5; i++ {
			start = time.Now()
			es, total, err := h.svc.ListNames(ctx, "t", dest, res2.Summary.SnapshotID, "bigws", dir, false)
			if err != nil {
				t.Fatal(err)
			}
			if d := time.Since(start); d < best {
				best = d
			}
			if i == 0 {
				t.Logf("BIG list dir=%q: %d entries (total %d)", dir, len(es), total)
			}
		}
		t.Logf("BIG list dir=%q best of 5: %s", dir, best.Round(time.Millisecond))
	}
	start = time.Now()
	rowsSel, _ := func() ([]SelectedRow, error) {
		f, _ := os.Open(filepath.Join(h.root, "backup-cache", "names", dest, res2.Summary.SnapshotID, "bigws.tsv"))
		defer f.Close()
		return SelectRows(f, IdxLive, []string{"Folder 0042"})
	}()
	t.Logf("BIG select one folder: %d rows in %s", len(rowsSel), time.Since(start).Round(time.Millisecond))

	slices.Sort(lines)
	seen := map[string]bool{}
	for _, l := range lines {
		// Passwords travel in the environment, never in argv; print each distinct command shape once.
		shape := l
		if i := strings.Index(shape, "--retry-lock"); i > 0 {
			shape = shape[i:]
		}
		sub := strings.Fields(shape)
		key := strings.Join(sub[:min(4, len(sub))], " ")
		if !seen[key] {
			seen[key] = true
			t.Logf("CMD %s", strings.ReplaceAll(l, box, "<box>"))
		}
	}
}
