// @file source_test.go
// @description Tests for the real source against a captured /proc and /sys tree, and for the fake source against the example box's numbers.
package metrics

import (
	"context"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// copyTree copies testdata/<dir> to a temporary directory the test may change.
func copyTree(t *testing.T, dir string) string {
	t.Helper()
	dst := t.TempDir()
	src := filepath.Join("testdata", dir)
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

func TestRealSource(t *testing.T) {
	root := copyTree(t, "wsl")
	src := NewRealSource(RealPaths{Proc: filepath.Join(root, "proc"), Sys: filepath.Join(root, "sys"), HostRoot: filepath.Join(root, "host")})
	ctx := context.Background()
	t0 := time.Unix(1_792_700_000, 0)
	if _, err := src.Host(ctx, t0); err != nil {
		t.Fatal(err)
	}

	// Ten seconds later: the second /proc/stat capture, and eth0 has received 10 000 bytes and sent 5 000.
	later, err := os.ReadFile(filepath.Join(root, "stat.later"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "proc", "stat"), later, 0o644); err != nil {
		t.Fatal(err)
	}
	dev, _ := os.ReadFile(filepath.Join(root, "proc", "net", "dev"))
	dev = []byte(strings.Replace(string(dev), "  eth0:  157877      34    0    0    0     0          0         0     4746", "  eth0:  167877      44    0    0    0     0          0         0     9746", 1))
	if err := os.WriteFile(filepath.Join(root, "proc", "net", "dev"), dev, 0o644); err != nil {
		t.Fatal(err)
	}
	h, err := src.Host(ctx, t0.Add(10*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if want := 4.0 / 846 * 100; math.Abs(h.CPU-want) > 1e-9 || len(h.Cores) != 8 {
		t.Errorf("CPU %v (%d cores), want %v over 8", h.CPU, len(h.Cores), want)
	}
	if h.Net.Name != "eth0" || h.Net.Speed != 10000 || h.Net.Rx != 1000 || h.Net.Tx != 500 {
		t.Errorf("primary interface: %+v", h.Net)
	}
	if len(h.Interfaces) != 1 {
		t.Errorf("interfaces (lo and docker0 are virtual): %+v", h.Interfaces)
	}
	var names []string
	for _, d := range h.Disks {
		names = append(names, d.Name)
	}
	if strings.Join(names, ",") != "sda,sdb,sdc,sdd" {
		t.Errorf("disks (no loops): %v", names)
	}
	if h.Temp != nil || len(h.Temps) != 0 {
		t.Errorf("WSL has no temperature sensors: %v %v", h.Temp, h.Temps)
	}
	if h.Mem.Total != 7909800*1024 || h.Uptime != 25 || h.Load.One != 0.06 || h.MemPSI == nil {
		t.Errorf("levels: mem %d, uptime %d, load %v, psi %v", h.Mem.Total, h.Uptime, h.Load, h.MemPSI)
	}

	cpu, err := src.CPU(ctx)
	if err != nil || cpu.Model != "Qualcomm Oryon" || cpu.Threads != 8 {
		t.Errorf("CPU: %+v %v", cpu, err)
	}

	// The mount table lists / on /dev/sdd; statfs reaches it through the host root.
	if err := os.MkdirAll(filepath.Join(root, "host"), 0o755); err != nil {
		t.Fatal(err)
	}
	fsu, err := src.Filesystems(ctx)
	if runtime.GOOS != "linux" {
		if err == nil {
			t.Error("statfs off Linux should fail")
		}
		return
	}
	if err != nil || len(fsu) != 1 || fsu[0].Mount != "/" || fsu[0].Size == 0 {
		t.Errorf("filesystems: %+v %v", fsu, err)
	}
}

// TestFakeMatchesExampleBox checks the example box against the Overview's numbers over an hour of samples.
func TestFakeMatchesExampleBox(t *testing.T) {
	start := time.Date(2026, 10, 22, 9, 0, 0, 0, time.UTC)
	f := NewFakeSource(func() time.Time { return start })
	ctx := context.Background()
	var cpu, temp, rx, tx float64
	n := 0
	seen := map[float64]bool{}
	for at := start; at.Before(start.Add(time.Hour)); at = at.Add(10 * time.Second) {
		h, err := f.Host(ctx, at)
		if err != nil {
			t.Fatal(err)
		}
		h.Mem = h.Mem.withApps(7.1e9)
		near(t, "CPU", h.CPU, 18, 3)
		near(t, "temperature", *h.Temp, 52, 1.6)
		near(t, "load 1", h.Load.One, 0.72, 0.06)
		near(t, "load 5", h.Load.Five, 0.65, 0.03)
		near(t, "load 15", h.Load.Fifteen, 0.58, 0.02)
		near(t, "memory GB", float64(h.Mem.Total)/1e9, 16, 0.5)
		near(t, "used GB", float64(h.Mem.Used)/1e9, 9.8, 0.05)
		near(t, "apps GB", float64(h.Mem.Apps)/1e9, 7.1, 0.05)
		near(t, "system GB", float64(h.Mem.System)/1e9, 1.4, 0.05)
		near(t, "cache GB", float64(h.Mem.Cache)/1e9, 1.3, 0.05)
		if h.Net.Name != "enp1s0" || h.Net.Speed != 1000 {
			t.Fatalf("interface %+v", h.Net)
		}
		near(t, "uptime days", float64(h.Uptime)/86400, 23.2, 0.1)
		cpu, temp, rx, tx = cpu+h.CPU, temp+*h.Temp, rx+h.Net.Rx, tx+h.Net.Tx
		seen[h.CPU] = true
		n++
	}
	near(t, "mean CPU", cpu/float64(n), 18, 0.5)
	near(t, "mean temperature", temp/float64(n), 52, 0.3)
	near(t, "mean Mb/s down", rx/float64(n)*8/1e6, 42, 1.5)
	near(t, "mean Mb/s up", tx/float64(n)*8/1e6, 6, 0.3)
	if len(seen) < n/2 {
		t.Errorf("CPU takes %d values in %d samples; live views would stand still", len(seen), n)
	}

	fsu, _ := f.Filesystems(ctx)
	tot := totals(fsu)
	near(t, "storage TB", float64(tot.Size)/1e12, 12.5, 0.05)
	near(t, "used TB", float64(tot.Used)/1e12, 7.4, 0.05)
	near(t, "free TB", float64(tot.Free)/1e12, 5.1, 0.05)
	near(t, "months to full", float64(tot.Free)/(fakeGrowth*86400)/30.44, 9, 0.5)

	again, _ := NewFakeSource(func() time.Time { return start }).Host(ctx, start.Add(time.Minute))
	first, _ := f.Host(ctx, start.Add(time.Minute))
	if again.CPU != first.CPU || *again.Temp != *first.Temp {
		t.Error("the fake is not deterministic")
	}
}

func near(t *testing.T, what string, got, want, tol float64) {
	t.Helper()
	if math.Abs(got-want) > tol {
		t.Fatalf("%s = %v, want %v ± %v", what, got, want, tol)
	}
}
