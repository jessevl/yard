// @file parse_test.go
// @description Golden-file tests for the restic JSON parsers. The fixtures in testdata are representative restic 0.19 output written for these tests (not captured from a live run); `go test -update` rewrites the .golden files.
package backups

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"
)

var update = flag.Bool("update", false, "rewrite golden files")

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// golden compares v, as indented JSON, with testdata/<name>.golden.
func golden(t *testing.T, name string, v any) {
	t.Helper()
	got, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	path := filepath.Join("testdata", name+".golden")
	if *update {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Errorf("%s differs from its golden file:\n%s", name, got)
	}
}

func TestParseBackup(t *testing.T) {
	res, err := ParseBackup(fixture(t, "backup.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "backup", res)
	if res.Summary.SnapshotID == "" || len(res.Errors) != 1 {
		t.Errorf("summary %+v errors %v", res.Summary, res.Errors)
	}
	if _, err := ParseBackup([]byte("Fatal: unable to open repository\n")); err == nil {
		t.Error("output without a summary must be an error")
	}
}

func TestParseProgress(t *testing.T) {
	p, ok := ParseProgress([]byte(`{"message_type":"status","percent_done":0.5,"total_bytes":10,"bytes_done":5}`))
	if !ok || p.Percent != 50 || p.BytesDone != 5 {
		t.Errorf("progress %+v %v", p, ok)
	}
	if _, ok := ParseProgress([]byte(`{"message_type":"summary"}`)); ok {
		t.Error("a summary is not progress")
	}
}

func TestParseSnapshots(t *testing.T) {
	snaps, err := ParseSnapshots(fixture(t, "snapshots.json"))
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "snapshots", snaps)
	if snaps[0].ShortID != "a1b2c3d4" || snaps[1].Added != 148897792 {
		t.Errorf("oldest first with sizes: %+v", snaps)
	}
	if s, err := ParseSnapshots([]byte("  ")); err != nil || len(s) != 0 {
		t.Errorf("empty output = %v %v", s, err)
	}
}

func TestParseLs(t *testing.T) {
	nodes := ParseLs(fixture(t, "ls.jsonl"), "/host/mnt/data/photos")
	golden(t, "ls", nodes)
	if len(nodes) != 4 || nodes[0].Type != "dir" {
		t.Errorf("direct children, directories first: %+v", nodes)
	}
}

func TestParseCheck(t *testing.T) {
	ok := ParseCheck(fixture(t, "check_ok.jsonl"), 0)
	bad := ParseCheck(fixture(t, "check_broken.jsonl"), 1)
	golden(t, "check", map[string]CheckResult{"ok": ok, "broken": bad})
	if !ok.OK || bad.OK || bad.Errors != 2 {
		t.Errorf("ok %+v broken %+v", ok, bad)
	}
	if r := ParseCheck([]byte("Fatal: wrong password"), 1); r.OK || r.Errors != 1 {
		t.Errorf("a failure without JSON still counts: %+v", r)
	}
}

func TestParseForget(t *testing.T) {
	res, err := ParseForget(fixture(t, "forget.json"))
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "forget", res)
	if res.Kept != 3 || res.Removed != 1 || res.Freed != 52428800 {
		t.Errorf("forget %+v", res)
	}
}

func TestParseStats(t *testing.T) {
	s, err := ParseStats(fixture(t, "stats.json"))
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "stats", s)
	if _, err := ParseStats([]byte("nope")); err == nil {
		t.Error("garbage accepted")
	}
}

func TestParseRestore(t *testing.T) {
	res := ParseRestore(fixture(t, "restore.jsonl"))
	golden(t, "restore", res)
	if res.FilesRestored != 412 {
		t.Errorf("restore %+v", res)
	}
	// An older restic without a summary line: the last progress stands in.
	if r := ParseRestore([]byte(`{"message_type":"status","files_restored":7,"bytes_restored":70}`)); r.FilesRestored != 7 {
		t.Errorf("progress only: %+v", r)
	}
}
