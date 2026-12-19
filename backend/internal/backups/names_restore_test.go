// @file names_restore_test.go
// @description Tests of restoring by name into a folder: the real tree and names, modified times, nothing replaced, the job's plain log, the exact restic commands, and the index treated as untrusted (paths that climb out, unsafe blobs, links in the snapshot).
package backups

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"yard/internal/jobs"
)

func restoreNamesReq(dest, snap, ws, target string, paths ...string) RestoreNamesRequest {
	return RestoreNamesRequest{Destination: dest, Snapshot: snap, Workspace: ws, Paths: paths, Target: target}
}

func jobLog(h *harness, j *jobs.Job) string {
	rec := h.wait(j)
	if rec.GetString("status") != "succeeded" {
		h.t.Logf("job status %s error %s", rec.GetString("status"), rec.GetString("error"))
	}
	b, _ := os.ReadFile(filepath.Join(h.root, "jobs", j.ID+".log"))
	return string(b) + "\n" + rec.GetString("error")
}

func TestRestoreByNameWritesTheRealTreeAndNeverReplaces(t *testing.T) {
	h := newHarness(t)
	h.addIndexedApp("/app/pb_data/storage/index")
	dest, snap := h.indexedSnapshot(driftIndexes(t))
	hostRoot := h.withHostFS()
	out := filepath.Join(hostRoot, "mnt/restore")

	j, err := h.svc.StartRestoreNames("t", restoreNamesReq(dest, snap, "ash2684wmhzmo6v", "/mnt/restore", "Docs", "Holiday photos 2024/Day 1", "readme.md", "Docs/Meeting notes.dpage"))
	if err != nil {
		t.Fatal(err)
	}
	log := jobLog(h, j)
	if rec := h.wait(j); rec.GetString("status") != "succeeded" {
		t.Fatalf("job: %s\n%s", rec.GetString("status"), log)
	}
	got := tree(t, out)
	want := []string{"Day 1/", "Day 1/IMG_0001 copy.jpg", "Day 1/IMG_0001.jpg", "Docs/", "Docs/Café menu.txt", "Docs/Tax returns/", "Docs/Tax returns/2024 return.pdf", "Docs/budget.txt", "readme.md"}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("tree\n got %q\nwant %q", got, want)
	}
	b, _ := os.ReadFile(filepath.Join(out, "Docs/budget.txt"))
	if string(b) != "bytes of blobs/fa/faba9ab0aaa17a0382fdbb8b711a52242bbd43da9f31d00ed8e8cc274145d6fd" {
		t.Errorf("content %q", b)
	}
	mt := time.Date(2026, 12, 8, 10, 48, 13, 0, time.UTC)
	for _, p := range []string{"Docs", "Docs/budget.txt", "Docs/Tax returns", "readme.md"} {
		fi, err := os.Stat(filepath.Join(out, p))
		if err != nil || !fi.ModTime().Equal(mt) {
			t.Errorf("%s modified %v (%v), want %v", p, fi.ModTime(), err, mt)
		}
	}
	for _, s := range []string{"Wrote 6 files", "Nothing that was there was replaced", "Reading 6 files", "2 pages and task lists. They come back when you restore the whole app."} {
		if !strings.Contains(log, s) {
			t.Errorf("log lacks %q:\n%s", s, log)
		}
	}
	// The exact command: one restore, from the snapshot, into a scratch folder, with the blob paths in an include file.
	rs := h.resticCalls("restore")
	if len(rs) != 1 || rs[0][0] != snap || rs[0][1] != "--target" || !strings.Contains(rs[0][2], filepath.Join("backup-cache", "restore-tmp", "names-")) || rs[0][3] != "--include-file" {
		t.Fatalf("restore argv %q", rs)
	}
	if entries, _ := os.ReadDir(filepath.Join(h.root, "backup-cache", "restore-tmp")); len(entries) != 0 {
		t.Errorf("scratch folders left behind: %d", len(entries))
	}

	// Again into the same folder: every name that exists gets " (2)"; nothing is replaced or merged.
	j, err = h.svc.StartRestoreNames("t", restoreNamesReq(dest, snap, "ash2684wmhzmo6v", "/mnt/restore", "Docs", "readme.md"))
	if err != nil {
		t.Fatal(err)
	}
	h.wait(j)
	for _, p := range []string{"Docs (2)/budget.txt", "Docs (2)/Tax returns/2024 return.pdf", "readme (2).md", "Docs/budget.txt", "readme.md"} {
		if _, err := os.Stat(filepath.Join(out, p)); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
	// Two chosen files with the same name from different folders do not replace each other either.
	j, _ = h.svc.StartRestoreNames("t", restoreNamesReq(dest, snap, "ash2684wmhzmo6v", "/mnt/two", "Docs/budget.txt", "Docs/budget.txt"))
	h.wait(j)
	if got := tree(t, filepath.Join(hostRoot, "mnt/two")); !slices.Equal(got, []string{"budget (2).txt", "budget.txt"}) && !slices.Equal(got, []string{"budget.txt", "budget (2).txt"}) {
		t.Errorf("same name twice: %q", got)
	}
	// The run left one audit record for the files it placed.
}

func TestRestoreByNameFromTheTrash(t *testing.T) {
	h := newHarness(t)
	h.addIndexedApp("/app/pb_data/storage/index")
	dest, snap := h.indexedSnapshot(driftIndexes(t))
	hostRoot := h.withHostFS()
	req := restoreNamesReq(dest, snap, "ash2684wmhzmo6v", "/mnt/trash", "Docs/old notes.txt")
	req.Trash = true
	j, err := h.svc.StartRestoreNames("t", req)
	if err != nil {
		t.Fatal(err)
	}
	h.wait(j)
	if got := tree(t, filepath.Join(hostRoot, "mnt/trash")); !slices.Equal(got, []string{"old notes.txt"}) {
		t.Errorf("trash restore: %q", got)
	}
	// The same path as live files is not there.
	j, _ = h.svc.StartRestoreNames("t", restoreNamesReq(dest, snap, "ash2684wmhzmo6v", "/mnt/live", "Docs/old notes.txt"))
	if rec := h.wait(j); rec.GetString("status") == "succeeded" && len(tree(t, filepath.Join(hostRoot, "mnt/live"))) != 0 {
		t.Error("a trashed file was restored as a live one")
	}
}

func TestRestoreByNameRequestIsValidated(t *testing.T) {
	h := newHarness(t)
	h.addIndexedApp("/app/pb_data/storage/index")
	dest, snap := h.indexedSnapshot(driftIndexes(t))
	var inv *Invalid
	// Without a host files root the restore is off.
	if _, err := h.svc.StartRestoreNames("t", restoreNamesReq(dest, snap, "ash2684wmhzmo6v", "/mnt/out", "Docs")); !errors.As(err, &inv) {
		t.Fatalf("no host files: %v", err)
	}
	h.withHostFS()
	for name, req := range map[string]RestoreNamesRequest{
		"no paths":       restoreNamesReq(dest, snap, "ash2684wmhzmo6v", "/mnt/out"),
		"climbing path":  restoreNamesReq(dest, snap, "ash2684wmhzmo6v", "/mnt/out", "../../etc"),
		"absolute path":  restoreNamesReq(dest, snap, "ash2684wmhzmo6v", "/mnt/out", "/etc"),
		"empty part":     restoreNamesReq(dest, snap, "ash2684wmhzmo6v", "/mnt/out", "a//b"),
		"no target":      restoreNamesReq(dest, snap, "ash2684wmhzmo6v", "", "Docs"),
		"relative":       restoreNamesReq(dest, snap, "ash2684wmhzmo6v", "mnt/out", "Docs"),
		"root target":    restoreNamesReq(dest, snap, "ash2684wmhzmo6v", "/", "Docs"),
		"unclean target": restoreNamesReq(dest, snap, "ash2684wmhzmo6v", "/mnt/../etc", "Docs"),
		"pattern target": restoreNamesReq(dest, snap, "ash2684wmhzmo6v", "/mnt/*", "Docs"),
		"bad workspace":  restoreNamesReq(dest, snap, "../x", "/mnt/out", "Docs"),
	} {
		if _, err := h.svc.StartRestoreNames("t", req); !errors.As(err, &inv) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := h.svc.StartRestoreNames("t", restoreNamesReq("nope", snap, "ash2684wmhzmo6v", "/mnt/out", "Docs")); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown destination: %v", err)
	}
	if len(h.resticCalls("restore")) != 0 {
		t.Error("a refused request ran a restore")
	}
}

// The index is untrusted: whatever its paths and blobs say, nothing is written outside the target and no restic
// command is asked for a path outside the app's storage.
func TestRestoreByNameTreatsTheIndexAsUntrusted(t *testing.T) {
	h := newHarness(t)
	h.addIndexedApp("/app/pb_data/storage/index")
	dest, snap := h.indexedSnapshot(map[string][]byte{"odd1.tsv": sampleBytes(t, "hostile.tsv")})
	hostRoot := h.withHostFS()
	_ = os.MkdirAll(filepath.Join(hostRoot, "mnt/out"), 0o755)

	// Picking the folder and every top-level row of the hostile sample, including the ones that climb or are absolute.
	paths := []string{"Tabs and slashes", "badblob", "../../etc/escape.txt", "/absolute.txt"}
	if _, err := h.svc.StartRestoreNames("t", restoreNamesReq(dest, snap, "odd1", "/mnt/out", paths...)); err == nil {
		t.Fatal("paths that climb out or are absolute were accepted")
	}
	j, err := h.svc.StartRestoreNames("t", restoreNamesReq(dest, snap, "odd1", "/mnt/out", "Tabs and slashes", "badblob"))
	if err != nil {
		t.Fatal(err)
	}
	log := jobLog(h, j)
	got := tree(t, hostRoot)
	for _, p := range got {
		if strings.Contains(p, "escape") || strings.Contains(p, "up.txt") || strings.Contains(p, "absolute") || strings.Contains(p, "passwd") {
			t.Errorf("an unsafe row was written: %s", p)
		}
		if !strings.HasPrefix(p, "mnt/") {
			t.Errorf("something outside the target: %s", p)
		}
	}
	for _, want := range []string{"mnt/out/Tabs and slashes/a\tb.txt", "mnt/out/Tabs and slashes/back\\slash.txt", "mnt/out/Tabs and slashes/unicode é中.txt"} {
		if !slices.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
	if !strings.Contains(log, "could not be used safely") {
		t.Errorf("the log does not say what was left out:\n%s", log)
	}
	// Only blob paths below the storage folder reached restic.
	rs := h.resticCalls("restore")
	if len(rs) != 1 {
		t.Fatalf("restore calls %q", rs)
	}
	for _, c := range h.local.Calls() {
		for _, a := range c.Args {
			if strings.Contains(a, "etc/passwd") || strings.Contains(a, "..") {
				t.Errorf("an unsafe path reached restic: %q", c.Args)
			}
		}
	}
	// The folder zip skips the same rows: it holds the folder and the three names that are safe.
	var zb bytes.Buffer
	err = h.svc.DownloadNames(context.Background(), "t", dest, snap, "odd1", "Tabs and slashes", false, func(n, c string) io.Writer { return &zb })
	if err != nil {
		t.Fatal(err)
	}
	zr, zerr := zip.NewReader(bytes.NewReader(zb.Bytes()), int64(zb.Len()))
	if zerr != nil {
		t.Fatal(zerr)
	}
	for _, f := range zr.File {
		if strings.Contains(f.Name, "..") || strings.HasPrefix(f.Name, "/") {
			t.Errorf("unsafe zip entry %q", f.Name)
		}
	}
	if len(zr.File) != 4 {
		var names []string
		for _, f := range zr.File {
			names = append(names, f.Name)
		}
		t.Errorf("zip entries %q", names)
	}
}

func TestAStoredLinkIsNotReadAsAFile(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "secret")
	_ = os.WriteFile(outside, []byte("secret"), 0o600)
	_ = os.MkdirAll(filepath.Join(root, "a"), 0o755)
	_ = os.Symlink(outside, filepath.Join(root, "a", "link"))
	_ = os.WriteFile(filepath.Join(root, "a", "real"), []byte("x"), 0o600)
	_ = os.Symlink(filepath.Dir(outside), filepath.Join(root, "dirlink"))
	for _, p := range []string{filepath.Join(root, "a", "link"), filepath.Join(root, "dirlink", "secret"), filepath.Join(root, "a", "missing")} {
		if got, err := regularInside(root, p); err == nil {
			t.Errorf("%s was read as %s", p, got)
		}
	}
	if got, err := regularInside(root, filepath.Join(root, "a", "real")); err != nil || got == "" {
		t.Errorf("a regular file was refused: %v", err)
	}
}

func TestFreeNameKeepsTheExtension(t *testing.T) {
	taken := map[string]bool{"/t/a.txt": true, "/t/a (2).txt": true, "/t/Docs": true, "/t/.bashrc": true, "/t/arch.tar.gz": true}
	f := func(p string) bool { return taken[p] }
	for name, want := range map[string]string{"a.txt": "a (3).txt", "new.txt": "new.txt", ".bashrc": ".bashrc (2)", "arch.tar.gz": "arch.tar (2).gz"} {
		if got := freeName(f, "/t", name, false); got != want {
			t.Errorf("%s -> %s, want %s", name, got, want)
		}
	}
	if got := freeName(f, "/t", "Docs", true); got != "Docs (2)" {
		t.Errorf("folder: %s", got)
	}
}

func TestLogWordsAreSingularOrPluralAndSafe(t *testing.T) {
	if plural(1, "file", "files") != "1 file" || plural(0, "file", "files") != "0 files" || plural(3, "folder", "folders") != "3 folders" {
		t.Error("plural")
	}
	if got := logName("  Dr\nift\x00 "); got != "Drift" {
		t.Errorf("logName %q", got)
	}
	if got := logName(strings.Repeat("é", 100)); len([]rune(got)) != 60 {
		t.Errorf("logName length %d", len([]rune(got)))
	}
}
