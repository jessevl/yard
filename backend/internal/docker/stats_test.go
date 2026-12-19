// @file stats_test.go
// @description Golden tests for the stats helpers: CPU %, memory without cache and I/O totals from real-shaped samples.
package docker

import (
	"bytes"
	"encoding/json"
	"flag"
	"math"
	"os"
	"path/filepath"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the .golden.json files from the current output")

// golden compares got, as indented JSON, with testdata/<name>.golden.json.
func golden(t *testing.T, name string, got any) {
	t.Helper()
	b, err := json.MarshalIndent(got, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	b = append(b, '\n')
	path := filepath.Join("testdata", name+".golden.json")
	if *update {
		if err := os.WriteFile(path, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(bytes.ReplaceAll(want, []byte("\r\n"), []byte("\n")), b) {
		t.Errorf("%s differs from golden file:\n got: %s\nwant: %s", name, b, want)
	}
}

func loadStats(t *testing.T, name string) Stats {
	t.Helper()
	var s Stats
	if err := json.Unmarshal(fixture(t, name), &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSummarizeGolden(t *testing.T) {
	for _, name := range []string{"stats-cgroup2", "stats-cgroup1", "stats-stopped"} {
		t.Run(name, func(t *testing.T) {
			golden(t, name, Summarize(loadStats(t, name+".json")))
		})
	}
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestCPUPercent(t *testing.T) {
	// cgroup v2: 0.128 s of CPU over 1 s on 4 online CPUs is 12.8% docker-style, 3.2% of the machine.
	v2 := loadStats(t, "stats-cgroup2.json")
	if got := CPUPercent(v2.PreCPU, v2.CPU); !near(got, 12.8) {
		t.Errorf("v2 CPUPercent = %v, want 12.8", got)
	}
	if got := SharePercent(v2.PreCPU, v2.CPU); !near(got, 3.2) {
		t.Errorf("v2 SharePercent = %v, want 3.2", got)
	}
	// cgroup v1 with online_cpus 0: the four per-CPU counters stand in. 0.4 s over 8 CPU-seconds × 4 = 20%.
	v1 := loadStats(t, "stats-cgroup1.json")
	if OnlineCPUs(v1.CPU) != 4 {
		t.Fatalf("OnlineCPUs fallback = %d", OnlineCPUs(v1.CPU))
	}
	if got := CPUPercent(v1.PreCPU, v1.CPU); !near(got, 20) {
		t.Errorf("v1 CPUPercent = %v, want 20", got)
	}
	// A restart resets the counters; that reads as idle, not as a huge negative number.
	if got := CPUPercent(v2.CPU, v2.PreCPU); got != 0 {
		t.Errorf("backwards CPUPercent = %v, want 0", got)
	}
}

func TestMemoryUsed(t *testing.T) {
	cases := []struct {
		name string
		m    MemoryStats
		want uint64
	}{
		{"v2 inactive_file", loadStats(t, "stats-cgroup2.json").Memory, 536870912},
		{"v1 total_inactive_file", loadStats(t, "stats-cgroup1.json").Memory, 240000000},
		{"v1 old kernel, cache only", MemoryStats{Usage: 300, Stats: map[string]uint64{"cache": 100}}, 200},
		{"cache larger than usage", MemoryStats{Usage: 50, Stats: map[string]uint64{"inactive_file": 80}}, 50},
		{"no stats", MemoryStats{Usage: 70}, 70},
	}
	for _, tc := range cases {
		if got := MemoryUsed(tc.m); got != tc.want {
			t.Errorf("%s: MemoryUsed = %d, want %d", tc.name, got, tc.want)
		}
	}
}

func TestIOTotals(t *testing.T) {
	v2 := loadStats(t, "stats-cgroup2.json")
	if r, w := BlockIO(v2.BlkIO); r != 105906176 || w != 20971520 {
		t.Errorf("v2 BlockIO = %d, %d", r, w)
	}
	// v1 also reports Sync/Async/Total rows for the same bytes; only Read and Write count.
	v1 := loadStats(t, "stats-cgroup1.json")
	if r, w := BlockIO(v1.BlkIO); r != 8192 || w != 8192 {
		t.Errorf("v1 BlockIO = %d, %d", r, w)
	}
	if rx, tx := NetworkIO(v2.Networks); rx != 1234567900 || tx != 98765452 {
		t.Errorf("NetworkIO = %d, %d", rx, tx)
	}
}
