// @file names_test.go
// @description Tests of restore by name against a temporary app and the fake restic: the label, which restore points have names, the cache, the listing, downloads of a file and a folder, and the exact restic commands.
package backups

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"yard/internal/docker"
)

func driftIndexes(t *testing.T) map[string][]byte {
	return map[string][]byte{"ash2684wmhzmo6v.tsv": sampleBytes(t, "ash2684wmhzmo6v.tsv"), "bg5is3ocm0py146.tsv": sampleBytes(t, "bg5is3ocm0py146.tsv")}
}

func TestIndexLabelIsValidatedAndMappedThroughTheMounts(t *testing.T) {
	d := docker.ContainerDetails{Mounts: []docker.Mount{
		{Type: "bind", Source: "/mnt/data1/apps/drift/data", Destination: "/app/pb_data"},
		{Type: "bind", Source: "/mnt/files", Destination: "/app/pb_data/storage"},
		{Type: "bind", Source: "/var/run/docker.sock", Destination: "/var/run/docker.sock"},
	}}
	for label, want := range map[string]string{
		"/app/pb_data/storage/index": "/mnt/files/index", // the deepest mount wins, as after a move of the files
		"/app/pb_data/other/index":   "/mnt/data1/apps/drift/data/other/index",
		"/nowhere/index":             "",
		"app/pb_data/storage/index":  "",
		"/app/pb_data/storage/../x":  "",
		"/":                          "",
		"/index":                     "",
		"":                           "",
		"/app/pb_data/a\x00b/index":  "",
	} {
		if got := indexDirFor(d, label); got != want {
			t.Errorf("label %q -> %q, want %q", label, got, want)
		}
	}
}

func TestNamesAnswersWithWorkspacesAndReadsTheIndexOnce(t *testing.T) {
	h := newHarness(t)
	h.addIndexedApp("/app/pb_data/storage/index")
	dest, snap := h.indexedSnapshot(driftIndexes(t))
	ctx := context.Background()

	ans, err := h.svc.Names(ctx, "t", dest, snap)
	if err != nil || !ans.Available || len(ans.Workspaces) != 2 {
		t.Fatalf("%v %+v", err, ans)
	}
	byName := map[string]WorkspaceInfo{}
	for _, w := range ans.Workspaces {
		byName[w.Name] = w
	}
	p := byName["Personal"]
	if p.ID != "ash2684wmhzmo6v" || p.Files != 8 || p.Bytes != 482113+30+11+150000*2+30000+90000+6 || p.Written != "2026-12-08T10:48:24Z" {
		t.Errorf("Personal %+v", p)
	}
	if f := byName["Family"]; f.Files != 1 || f.Bytes != 16 {
		t.Errorf("Family %+v", f)
	}

	// The exact commands: the index folder is listed, then each of its files is dumped, and nothing else is read.
	if ls := h.resticCalls("ls"); len(ls) != 1 || !hasArg(ls[0], snap, driftStorage+"/index") {
		t.Errorf("ls %q", ls)
	}
	dumps := h.resticCalls("dump")
	if len(dumps) != 2 || !hasArg(dumps[0], snap, driftStorage+"/index/ash2684wmhzmo6v.tsv") || !hasArg(dumps[1], snap, driftStorage+"/index/bg5is3ocm0py146.tsv") {
		t.Errorf("dump %q", dumps)
	}
	for _, c := range h.local.Calls() {
		if c.Name == "restic" && (slices.Contains(c.Args, "restore") || slices.Contains(c.Args, "backup")) {
			t.Errorf("reading names ran %v", c.Args)
		}
	}

	// A restore point never changes: the second answer comes from the cache and runs no command at all.
	before := len(h.local.Calls())
	if _, err := h.svc.Names(ctx, "t", dest, snap); err != nil || len(h.local.Calls()) != before {
		t.Errorf("second answer ran commands: %v %d", err, len(h.local.Calls())-before)
	}
	if _, err := os.Stat(filepath.Join(h.root, "backup-cache", "names", dest, snap, "ash2684wmhzmo6v.tsv")); err != nil {
		t.Errorf("not cached: %v", err)
	}
}

func TestNamesWithoutTheLabelOrWithoutAnIndexBehaveAsBefore(t *testing.T) {
	ctx := context.Background()
	// No label: nothing to say, and the repository is never asked for index files.
	h := newHarness(t)
	h.addIndexedApp("")
	dest, snap := h.indexedSnapshot(driftIndexes(t))
	ans, err := h.svc.Names(ctx, "t", dest, snap)
	if err != nil || ans.Available || ans.Reason != "" || len(ans.Workspaces) != 0 {
		t.Fatalf("no label: %v %+v", err, ans)
	}
	if len(h.resticCalls("dump")) != 0 || len(h.resticCalls("ls")) != 0 {
		t.Error("an app without the label had its restore point read")
	}

	// A label but a restore point made before the app wrote an index: one plain sentence, and it is remembered.
	h = newHarness(t)
	h.addIndexedApp("/app/pb_data/storage/index")
	dest, snap = h.indexedSnapshot(map[string][]byte{})
	ans, err = h.svc.Names(ctx, "t", dest, snap)
	if err != nil || ans.Available || !strings.Contains(ans.Reason, "before the app wrote its list of file names") {
		t.Fatalf("no index: %v %+v", err, ans)
	}
	before := len(h.local.Calls())
	if _, err := h.svc.Names(ctx, "t", dest, snap); err != nil || len(h.local.Calls()) != before {
		t.Errorf("the answer was not remembered: %v", err)
	}

	// A folder or settings restore point is not an app's.
	h = newHarness(t)
	h.addIndexedApp("/app/pb_data/storage/index")
	dest = h.localDest("local", "/mnt/b")
	j, _ := h.svc.CreateJob(JobInput{Name: "J", Destinations: []string{dest}, Schedule: Schedule{Kind: "daily", Time: "02:00"}, Sources: Sources{Folders: []string{"/mnt/data/docs"}}})
	job, _ := h.svc.StartRun("t", j.ID, TriggerManual, nil)
	h.wait(job)
	pts, _ := h.svc.RestorePoints(ctx, "t", dest, "")
	ans, err = h.svc.Names(ctx, "t", dest, pts[0].ID)
	if err != nil || ans.Available || ans.Reason != "" {
		t.Fatalf("folder restore point: %v %+v", err, ans)
	}
}

func TestNamesRefuseANewerFormatAndKeepTheReadableWorkspaces(t *testing.T) {
	h := newHarness(t)
	h.addIndexedApp("/app/pb_data/storage/index")
	dest, snap := h.indexedSnapshot(map[string][]byte{"future.tsv": sampleBytes(t, "future.tsv")})
	ans, err := h.svc.Names(context.Background(), "t", dest, snap)
	if err != nil || ans.Available || !strings.Contains(ans.Reason, "newer format") {
		t.Fatalf("%v %+v", err, ans)
	}
	h = newHarness(t)
	h.addIndexedApp("/app/pb_data/storage/index")
	dest, snap = h.indexedSnapshot(map[string][]byte{"future.tsv": sampleBytes(t, "future.tsv"), "bg5is3ocm0py146.tsv": sampleBytes(t, "bg5is3ocm0py146.tsv")})
	ans, err = h.svc.Names(context.Background(), "t", dest, snap)
	if err != nil || !ans.Available || len(ans.Workspaces) != 1 || ans.Workspaces[0].Name != "Family" {
		t.Fatalf("%v %+v", err, ans)
	}
}

func TestIndexFileNamesFromTheRepositoryAreChecked(t *testing.T) {
	// A file in the index folder whose name is not "<id>.tsv" is never opened or used as a cache path.
	for _, n := range []string{"../evil.tsv", "a b.tsv", "x.tsv.attrs", "README.txt", ".tsv", strings.Repeat("a", 70) + ".tsv"} {
		if indexFileRe.MatchString(n) {
			t.Errorf("%q passed as an index file", n)
		}
	}
}

func TestListNamesAndNotFoundCases(t *testing.T) {
	h := newHarness(t)
	h.addIndexedApp("/app/pb_data/storage/index")
	dest, snap := h.indexedSnapshot(driftIndexes(t))
	ctx := context.Background()
	es, total, err := h.svc.ListNames(ctx, "t", dest, snap, "ash2684wmhzmo6v", "Docs", false)
	if err != nil || total != len(es) || len(es) != 4 || es[0].Name != "Tax returns" {
		t.Fatalf("%v %+v", err, es)
	}
	if _, _, err := h.svc.ListNames(ctx, "t", dest, snap, "nope", "", false); err == nil {
		t.Error("an unknown workspace was listed")
	}
	if _, _, err := h.svc.ListNames(ctx, "t", dest, snap, "../../etc/passwd", "", false); err == nil {
		t.Error("a workspace id with dots was accepted")
	}
	if _, _, err := h.svc.ListNames(ctx, "t", dest, "not-a-snapshot", "ash2684wmhzmo6v", "", false); err == nil {
		t.Error("an unknown restore point was listed")
	}
}

func TestDownloadAFileUnderItsRealNameAndAFolderAsZip(t *testing.T) {
	h := newHarness(t)
	h.addIndexedApp("/app/pb_data/storage/index")
	dest, snap := h.indexedSnapshot(driftIndexes(t))
	ctx := context.Background()

	var buf bytes.Buffer
	var name, ct string
	w := func(n, c string) io.Writer { name, ct = n, c; return &buf }
	if err := h.svc.DownloadNames(ctx, "t", dest, snap, "ash2684wmhzmo6v", "Docs/Café menu.txt", false, w); err != nil {
		t.Fatal(err)
	}
	if name != "Café menu.txt" || ct != "application/octet-stream" || buf.String() != "bytes of blobs/f4/f4d505bf7a1ad4696471db78fa54fc05752b48b95e3b2e1e244727a4039cc4c2" {
		t.Errorf("file: %q %q %q", name, ct, buf.String())
	}
	dumps := h.resticCalls("dump")
	if last := dumps[len(dumps)-1]; !hasArg(last, snap, driftStorage+"/blobs/f4/f4d505bf7a1ad4696471db78fa54fc05752b48b95e3b2e1e244727a4039cc4c2") {
		t.Errorf("dump argv %q", last)
	}

	// A folder: the real tree in a zip, the blobs read back in one restic call, the scratch folder cleaned up.
	buf.Reset()
	if err := h.svc.DownloadNames(ctx, "t", dest, snap, "ash2684wmhzmo6v", "Docs", false, w); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil || name != "Docs.zip" || ct != "application/zip" {
		t.Fatalf("zip %v %q %q", err, name, ct)
	}
	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
	}
	want := []string{"Docs/", "Docs/Tax returns/", "Docs/Café menu.txt", "Docs/Tax returns/2024 return.pdf", "Docs/budget.txt"}
	for _, n := range want {
		if !slices.Contains(names, n) {
			t.Errorf("zip lacks %q: %q", n, names)
		}
	}
	if slices.Contains(names, "Docs/Meeting notes.dpage") || slices.Contains(names, "Docs/old notes.txt") {
		t.Errorf("a page or a trashed file is in the zip: %q", names)
	}
	rs := h.resticCalls("restore")
	if len(rs) != 1 || !hasArg(rs[0], snap, "--target") || !slices.Contains(rs[0], "--include-file") || slices.Contains(rs[0], "--include") {
		t.Fatalf("restore argv %q", rs)
	}
	if entries, _ := os.ReadDir(filepath.Join(h.root, "backup-cache", "restore-tmp")); len(entries) != 0 {
		t.Errorf("scratch folders left behind: %d", len(entries))
	}

	// A page cannot be downloaded; a path that is not in the restore point is not found; an unsafe path is refused.
	if err := h.svc.DownloadNames(ctx, "t", dest, snap, "ash2684wmhzmo6v", "Docs/Meeting notes.dpage", false, w); err == nil || !strings.Contains(err.Error(), "full restore of the app") {
		t.Errorf("page: %v", err)
	}
	if err := h.svc.DownloadNames(ctx, "t", dest, snap, "ash2684wmhzmo6v", "Docs/nothing.txt", false, w); err == nil {
		t.Error("a missing path downloaded")
	}
	if err := h.svc.DownloadNames(ctx, "t", dest, snap, "ash2684wmhzmo6v", "../../etc/passwd", false, w); err == nil {
		t.Error("an unsafe path downloaded")
	}
	// The trash holds the file under its original path.
	buf.Reset()
	if err := h.svc.DownloadNames(ctx, "t", dest, snap, "ash2684wmhzmo6v", "Docs/old notes.txt", true, w); err != nil || name != "old notes.txt" {
		t.Errorf("trash: %v %q", err, name)
	}
}

func TestZipOfAFolderRefusesWhenTheScratchDiskIsTooSmall(t *testing.T) {
	h := newHarness(t)
	h.addIndexedApp("/app/pb_data/storage/index")
	dest, snap := h.indexedSnapshot(driftIndexes(t))
	h.svc.o.FreeBytes = func(string) (uint64, error) { return uint64(scratchReserve) + 1000, nil }
	var buf bytes.Buffer
	w := func(n, c string) io.Writer { return &buf }
	err := h.svc.DownloadNames(context.Background(), "t", dest, snap, "ash2684wmhzmo6v", "Docs", false, w)
	var inv *Invalid
	if err == nil || !asInvalid(err, &inv) || !strings.Contains(inv.Msg, "not enough free space") || buf.Len() != 0 {
		t.Fatalf("%v (%d bytes written)", err, buf.Len())
	}
	if len(h.resticCalls("restore")) != 0 {
		t.Error("restic was asked to restore into a disk without space")
	}
}

func TestBatchesSplitWhatDoesNotFit(t *testing.T) {
	blobs := []blobRef{{"a", 40}, {"b", 40}, {"c", 40}, {"d", 10}}
	bs, err := planBatches(blobs, 100)
	if err != nil || len(bs) != 2 || len(bs[0]) != 2 || len(bs[1]) != 2 {
		t.Fatalf("%v %v", err, bs)
	}
	if _, err := planBatches([]blobRef{{"big", 101}}, 100); err == nil {
		t.Error("a blob larger than the budget was planned")
	}
	if got := uniqueBlobs([]blobRef{{"a", 1}, {"b", 2}, {"a", 1}}); len(got) != 2 {
		t.Errorf("unique %v", got)
	}
}

// testdata/names/ls_index.jsonl and restore_include.jsonl are real restic 0.19.1 output (an `ls` of an index folder and
// a `restore --include-file`), with the data folder's path and the host's user rewritten to the box's.
func TestParsersReadRealOutputOfTheCommandsRestoreByNameRuns(t *testing.T) {
	nodes := ParseLs(fixture(t, "names/ls_index.jsonl"), "/host/mnt/data1/apps/drift/data/storage/index")
	var tsv []string
	for _, n := range nodes {
		if m := indexFileRe.FindStringSubmatch(n.Name); m != nil && n.Type == "file" {
			tsv = append(tsv, m[1])
		}
	}
	if !slices.Equal(tsv, []string{"ash2684wmhzmo6v", "bg5is3ocm0py146"}) || len(nodes) != 6 {
		t.Errorf("index files %q of %d entries (README and .attrs files are listed but not indexes)", tsv, len(nodes))
	}
	sum := ParseRestore(fixture(t, "names/restore_include.jsonl"))
	if sum.BytesRestored != 41 {
		t.Errorf("%+v", sum)
	}
}
