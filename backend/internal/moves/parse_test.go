// @file parse_test.go
// @description Golden-file tests of the rsync parsers: real rsync 3.4.1 output for the plan, progress and verify cases, the closing line that makes a pass finished, and multi-terabyte numbers in rsync's format.
package moves

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func mb(f float64) int64 { return int64(f * float64(1<<20)) }

func golden(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestParseStats(t *testing.T) {
	s, ok := ParseStats(golden(t, "plan_rsync340.txt"))
	want := Stats{Files: 7, Regular: 4, Dirs: 3, CreatedRegular: 2, Transferred: 3, TotalBytes: 3000012, TransferBytes: 3000009, Conflicts: 1}
	if !ok || s != want {
		t.Errorf("small = %+v, %v; want %+v", s, ok, want)
	}
	s, ok = ParseStats(golden(t, "plan_large_synthetic.txt"))
	want = Stats{Files: 4812903, Regular: 4501220, Dirs: 311683, CreatedRegular: 4501220, Transferred: 4501220, TotalBytes: 7894514327552, TransferBytes: 7894514327552}
	if !ok || s != want {
		t.Errorf("large = %+v, %v; want %+v", s, ok, want)
	}
	if _, ok := ParseStats(golden(t, "error_rsync340.txt")); ok {
		t.Error("an error run parsed as totals")
	}
	// Files that exist and differ: transferred without being created.
	s, _ = ParseStats("Number of files: 3 (reg: 3)\nNumber of created files: 1 (reg: 1)\nNumber of regular files transferred: 3\nTotal file size: 30 bytes\nTotal transferred file size: 30 bytes\n")
	if s.Conflicts != 2 {
		t.Errorf("conflicts = %d", s.Conflicts)
	}
}

func TestParseProgress(t *testing.T) {
	p, ok := ParseProgress(golden(t, "copy_rsync340.txt"))
	want := RsyncProgress{Bytes: 3000009, Percent: 99, Rate: mb(476.84), ETASeconds: 0, Files: 3, Left: 0, Total: 7}
	if !ok || p != want {
		t.Errorf("small = %+v, %v; want %+v", p, ok, want)
	}
	p, ok = ParseProgress(golden(t, "progress_large_synthetic.txt"))
	want = RsyncProgress{Bytes: 7894514327552, Percent: 100, Rate: mb(139.10), ETASeconds: 15*3600 + 44*60 + 15, Files: 4501220, Left: 0, Total: 4812903}
	if !ok || p != want {
		t.Errorf("large = %+v, %v; want %+v", p, ok, want)
	}
	// One line out of the middle, with hours past a day.
	p, _ = ParseProgress("\r  2,345,678,901,234  29%  142.35MB/s  130:21:05 (xfr#1234567, to-chk=3267432/4812903)")
	if p.Bytes != 2345678901234 || p.Percent != 29 || p.ETASeconds != 130*3600+21*60+5 || p.Files != 1234567 || p.Left != 3267432 {
		t.Errorf("middle = %+v", p)
	}
	p, _ = ParseProgress("      1,024  1%  1.50GB/s  0:00:01")
	if p.Rate != int64(1.5*(1<<30)) || p.Total != 0 {
		t.Errorf("no to-chk = %+v", p)
	}
	if _, ok := ParseProgress("sending incremental file list\nrsync: [sender] something\n"); ok {
		t.Error("messages parsed as progress")
	}
}

func TestParseItemize(t *testing.T) {
	if d := ParseItemize(golden(t, "verify_clean_rsync340.txt")); len(d) != 0 {
		t.Errorf("clean verify listed %v", d)
	}
	got := ParseItemize(golden(t, "verify_differs_rsync340.txt"))
	want := []Diff{
		{Path: "big.bin", Flags: ".f..t......", Kind: "metadata"},
		{Path: "newer.txt", Flags: ">f+++++++++", Kind: "missing"},
		{Path: "sub/b.txt", Flags: ">fcst......", Kind: "content"},
		{Path: "sub/hard.txt", Flags: "hf+++++++++", Kind: "missing"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("checksum verify = %+v", got)
	}
	got = ParseItemize(golden(t, "verify_quick_rsync340.txt"))
	if len(got) != 4 || got[2].Kind != "content" || got[0].Kind != "metadata" {
		t.Errorf("quick verify = %+v", got)
	}
	if d := ParseItemize(">f+++++++++ with space/a b.txt\n.d..t...... ./\nsending incremental file list\n"); len(d) != 2 || d[0].Path != "with space/a b.txt" || d[1].Kind != "metadata" {
		t.Errorf("odd lines = %+v", d)
	}
}

// A pass is finished only on rsync's closing line; a pass killed after some progress, and a verify cut off after some
// lines, have none.
func TestFollowerFinishesOnlyOnTheClosingLine(t *testing.T) {
	for _, name := range []string{"copy_rsync340.txt", "copy_uptodate_rsync340.txt", "verify_clean_rsync340.txt", "verify_differs_rsync340.txt", "plan_rsync340.txt"} {
		f := &follower{}
		if f.feed(golden(t, name)); !f.finished {
			t.Errorf("%s not finished", name)
		}
	}
	for _, chunk := range []string{golden(t, "progress_large_synthetic.txt"), ">f+++++++++ a\n>f+++++++++ b\n", "", "a line that says total size is in the middle\n"} {
		f := &follower{}
		if f.feed(chunk); f.finished {
			t.Errorf("a killed pass reads as finished: %.40q", chunk)
		}
	}
	f := &follower{}
	if f.feed("fine\n"); f.code != 0 || len(f.errs) != 0 {
		t.Errorf("a clean log has errors: %+v", f)
	}
}
