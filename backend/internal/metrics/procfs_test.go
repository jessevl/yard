// @file procfs_test.go
// @description Golden tests for the /proc, /sys and mount-table parsers against captured output (testdata/README.md), and the CPU % and memory split maths.
package metrics

import (
	"bytes"
	"encoding/json"
	"flag"
	"math"
	"os"
	"path/filepath"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the golden files in testdata/golden")

// golden compares v, as indented JSON, with testdata/golden/<name>.json.
func golden(t *testing.T, name string, v any) {
	t.Helper()
	got, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	path := filepath.Join("testdata", "golden", name+".json")
	if *update {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run go test -update to create it)", err)
	}
	if !bytes.Equal(bytes.ReplaceAll(want, []byte("\r\n"), []byte("\n")), got) {
		t.Errorf("%s differs from its golden file:\n%s", name, got)
	}
}

func fixture(t *testing.T, rel string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParsersGolden(t *testing.T) {
	stat, err := ParseStat(fixture(t, "wsl/proc/stat"))
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "stat", stat)
	load, err := ParseLoadavg(fixture(t, "wsl/proc/loadavg"))
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "loadavg", load)
	mem, err := ParseMeminfo(fixture(t, "wsl/proc/meminfo"))
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "meminfo", mem)
	ds, err := ParseDiskstats(fixture(t, "wsl/proc/diskstats"))
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "diskstats", ds)
	nd, err := ParseNetDev(fixture(t, "wsl/proc/net/dev"))
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "netdev", nd)
	psi, err := ParsePSI(fixture(t, "wsl/proc/pressure/memory"))
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "psi", psi)
	up, err := ParseUptime(fixture(t, "wsl/proc/uptime"))
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "uptime", up.String())
	golden(t, "cpuinfo", map[string]CPUInfo{
		"wsl-arm64": ParseCPUInfo(fixture(t, "wsl/proc/cpuinfo")),
		"n100":      ParseCPUInfo(fixture(t, "n100/cpuinfo")),
		"rpi4":      ParseCPUInfo(fixture(t, "rpi/cpuinfo")),
	})
	golden(t, "route", ParseRoute(fixture(t, "wsl/proc/net/route")))
	golden(t, "mounts-wsl", DataFilesystems(ParseMounts(fixture(t, "wsl/proc/1/mounts"))))
	golden(t, "mounts-n100", DataFilesystems(ParseMounts(fixture(t, "n100/mounts"))))
}

func TestHwmon(t *testing.T) {
	cases := []struct {
		dir      string
		wantTemp float64
		wantOK   bool
	}{
		{"n100/hwmon", 52, true},
		{"amd/hwmon", 48.375, true},
		{"wsl/sys/class/hwmon", 0, false},
	}
	all := map[string]any{}
	for _, c := range cases {
		temps, fans := ReadHwmon(os.DirFS(filepath.Join("testdata", c.dir)))
		all[c.dir] = map[string][]Sensor{"temps": temps, "fans": fans}
		got, ok := CPUTemp(temps)
		if ok != c.wantOK || got != c.wantTemp {
			t.Errorf("%s: CPU temp %v %v, want %v %v", c.dir, got, ok, c.wantTemp, c.wantOK)
		}
	}
	golden(t, "hwmon", all)
}

func TestParseSpeed(t *testing.T) {
	for in, want := range map[string]int{"1000\n": 1000, "10000": 10000, "-1\n": 0, "": 0, "Invalid argument": 0} {
		if got := ParseSpeed([]byte(in)); got != want {
			t.Errorf("ParseSpeed(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestCPUPercentFromTwoReadings(t *testing.T) {
	a, err := ParseStat(fixture(t, "wsl/proc/stat"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := ParseStat(fixture(t, "wsl/stat.later"))
	if err != nil {
		t.Fatal(err)
	}
	// Between the two captures: user +0, system +4, idle +842, everything else +0 → 4 busy of 846 ticks.
	if got, want := CPUPercent(a.Total, b.Total), 4.0/846*100; math.Abs(got-want) > 1e-9 {
		t.Errorf("CPU %% = %v, want %v", got, want)
	}
	if got := CPUPercent(b.Total, a.Total); got != 0 {
		t.Errorf("counters going backwards give %v, want 0", got)
	}
	if got := CPUPercent(a.Total, a.Total); got != 0 {
		t.Errorf("no time passing gives %v, want 0", got)
	}
	// I/O wait is idle time, as top shows it.
	prev := CPUTimes{User: 100, Idle: 100}
	cur := CPUTimes{User: 150, Idle: 100, IOWait: 50}
	if got := CPUPercent(prev, cur); got != 50 {
		t.Errorf("iowait: %v, want 50", got)
	}
}

func TestSplitMemory(t *testing.T) {
	m, err := ParseMeminfo(fixture(t, "wsl/proc/meminfo"))
	if err != nil {
		t.Fatal(err)
	}
	s := SplitMemory(m, 100<<20)
	if s.Apps+s.System+s.Cache != s.Used || s.Used != m.Total-m.Free {
		t.Errorf("split does not add up: %+v", s)
	}
	// Cache: Buffers 309440 + Cached 726864 + SReclaimable − Shmem 3692 (kB).
	if want := (m.Buffers + m.Cached + m.SReclaimable - m.Shmem); s.Cache != want {
		t.Errorf("cache %d, want %d", s.Cache, want)
	}
	if s.Apps != 100<<20 {
		t.Errorf("apps %d", s.Apps)
	}
	// Containers can't use more than the non-cache memory; the rest is the system's.
	s = SplitMemory(m, 1<<40)
	if s.System != 0 || s.Apps != s.Used-s.Cache {
		t.Errorf("apps capped wrongly: %+v", s)
	}
	if again := s.withApps(0); again.System != s.Used-s.Cache || again.Apps != 0 {
		t.Errorf("withApps: %+v", again)
	}
}

func TestUnescapeMount(t *testing.T) {
	if got := unescapeMount(`/media/jelle/My\040Passport\134x`); got != `/media/jelle/My Passport\x` {
		t.Errorf("got %q", got)
	}
}
