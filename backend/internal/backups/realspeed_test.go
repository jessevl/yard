//go:build realrestic

// @file realspeed_test.go
// @description Speed of restore by name and "Back into <app>" with the real restic and a real Drift (not part of `make check`): names fetch cold and warm for indexes of 10,000 and 400,000 rows, restore to a folder, back into Drift, a big file (memory sampled: the Go heap of the test process and the resident size of the process itself and of Drift), and a folder as a zip. Same variables as realdrift_test.go (YARD_REAL_DRIFT_BEFORE is a dump of the filled Drift, used to check the bytes), plus YARD_REAL_SPEED, a comma-separated list of cases: names, folder, into, huge, zip. Restore points are picked by tag (e2e:base, e2e:10k, e2e:400k), see the recipe in testdata/realdrift/main.go.
package backups

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// peaks samples memory while a case runs.
type peaks struct {
	stop           chan struct{}
	wg             sync.WaitGroup
	heap, rss, drf uint64 // bytes
	baseHeap       uint64
	pid            string
}

func vmKB(file, key string) uint64 {
	b, err := os.ReadFile(file)
	if err != nil {
		return 0
	}
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(l, key) {
			var n uint64
			fmt.Sscanf(strings.Fields(l)[1], "%d", &n)
			return n << 10
		}
	}
	return 0
}

func startPeaks() *peaks {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	p := &peaks{stop: make(chan struct{}), baseHeap: m.HeapInuse, pid: os.Getenv("YARD_REAL_DRIFT_PID")}
	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		for {
			var m runtime.MemStats
			runtime.ReadMemStats(&m)
			p.heap = max(p.heap, m.HeapInuse)
			p.rss = max(p.rss, vmKB("/proc/self/status", "VmRSS"))
			if p.pid != "" {
				p.drf = max(p.drf, vmKB("/proc/"+p.pid+"/status", "VmRSS"))
			}
			select {
			case <-p.stop:
				return
			case <-time.After(25 * time.Millisecond):
			}
		}
	}()
	return p
}

func (p *peaks) String() string {
	p.wg.Wait()
	mb := func(b uint64) string { return fmt.Sprintf("%.0f MB", float64(b)/(1<<20)) }
	return fmt.Sprintf("Go heap peak %s (+%s over the start), test process RSS peak %s, Drift RSS peak %s", mb(p.heap), mb(p.heap-min(p.heap, p.baseHeap)), mb(p.rss), mb(p.drf))
}

func (p *peaks) end() string { close(p.stop); return p.String() }

func speedCase(t *testing.T, name string) bool {
	for _, c := range strings.Split(os.Getenv("YARD_REAL_SPEED"), ",") {
		if strings.TrimSpace(c) == name {
			return true
		}
	}
	return false
}

func TestRealSpeedNames(t *testing.T) {
	if !speedCase(t, "names") {
		t.Skip("YARD_REAL_SPEED lacks names")
	}
	for _, tag := range []string{"e2e:10k", "e2e:400k"} {
		r := newRealDriftAt(t, tag)
		ctx := context.Background()
		pk := startPeaks()
		start := time.Now()
		ans, err := r.h.svc.Names(ctx, "t", r.dest, r.snap)
		cold := time.Since(start)
		if err != nil || !ans.Available {
			t.Fatalf("%s: names %v %+v", tag, err, ans)
		}
		var rows int64
		for _, w := range ans.Workspaces {
			rows += w.Files
		}
		start = time.Now()
		_, _ = r.h.svc.Names(ctx, "t", r.dest, r.snap)
		warm := time.Since(start)
		t.Logf("NAMES %s: cold %s (%d workspaces, %d files in the index), warm %s; %s", tag, cold.Round(time.Millisecond), len(ans.Workspaces), rows, warm.Round(time.Microsecond), pk.end())
		ws := "synth10k"
		if tag == "e2e:400k" {
			ws = "synth400k"
		}
		for _, dir := range []string{"", "Folder 0042"} {
			best := time.Hour
			var n int
			for i := 0; i < 5; i++ {
				start = time.Now()
				es, _, err := r.h.svc.ListNames(ctx, "t", r.dest, r.snap, ws, dir, false)
				if err != nil {
					t.Fatal(err)
				}
				n = len(es)
				best = min(best, time.Since(start))
			}
			t.Logf("LIST %s dir=%q: %d entries, best of 5 %s", tag, dir, n, best.Round(time.Microsecond))
		}
	}
}

func TestRealSpeedFolder(t *testing.T) {
	if !speedCase(t, "folder") && !speedCase(t, "huge") {
		t.Skip("YARD_REAL_SPEED lacks folder or huge")
	}
	r := newRealDriftAt(t, "e2e:base")
	bulk := "Bulk"
	if d := os.Getenv("YARD_REAL_SPEED_DIR"); d != "" {
		bulk = d
	}
	for _, c := range []struct{ name, dir string }{{"folder", bulk}, {"huge", "Huge"}} {
		if !speedCase(t, c.name) {
			continue
		}
		target := "/mnt/r-" + strings.NewReplacer("/", "-", ",", "+").Replace(c.dir)
		pk := startPeaks()
		start := time.Now()
		log, st := r.run(r.h.svc.StartRestoreNames("t", restoreNamesReq(r.dest, r.snap, r.ws, target, strings.Split(c.dir, ",")...)))
		d := time.Since(start)
		n, bytes := 0, int64(0)
		out := filepath.Join(r.outDir, target)
		_ = filepath.WalkDir(out, func(p string, e os.DirEntry, err error) error {
			if err == nil && e.Type().IsRegular() {
				n++
				if fi, err := e.Info(); err == nil {
					bytes += fi.Size()
				}
			}
			return nil
		})
		t.Logf("RESTORE TO FOLDER %s: %s, %s; %d files %.0f MB: %.1f files/s, %.0f MB/s; %s\n%s", c.dir, d.Round(time.Millisecond), st, n, float64(bytes)/1e6, float64(n)/d.Seconds(), float64(bytes)/1e6/d.Seconds(), pk.end(), log)
		verifyFolder(t, r, out, c.dir)
		_ = os.RemoveAll(out)
	}
}

// verifyFolder compares a restored folder with the dump of the filled Drift (YARD_REAL_DRIFT_BEFORE), by SHA-256.
func verifyFolder(t *testing.T, r *realDrift, out, dirs string) {
	if len(r.before.Live) == 0 {
		return
	}
	bad, n := 0, 0
	for _, row := range r.before.Live {
		rel := ""
		for _, dir := range strings.Split(dirs, ",") {
			if row.Type == "file" && strings.HasPrefix(row.Path, dir+"/") {
				// A chosen folder lands under its own name at the target.
				rel = strings.TrimPrefix(row.Path, strings.TrimSuffix(dir, path.Base(dir)))
			}
		}
		if rel == "" {
			continue
		}
		n++
		f, err := os.Open(filepath.Join(out, filepath.FromSlash(rel)))
		if err != nil {
			bad++
			continue
		}
		h := sha256.New()
		_, _ = io.Copy(h, f)
		f.Close()
		if hex.EncodeToString(h.Sum(nil)) != row.SHA {
			bad++
		}
	}
	if bad > 0 || n == 0 {
		t.Errorf("%s: %d of %d files differ from what Drift showed", dirs, bad, n)
	}
	t.Logf("VERIFIED %d files of %s against the SHA-256 Drift showed before the backup", n, dirs)
}

func TestRealSpeedInto(t *testing.T) {
	if !speedCase(t, "into") && !speedCase(t, "huge") {
		t.Skip("YARD_REAL_SPEED lacks into or huge")
	}
	r := newRealDriftAt(t, "e2e:base")
	bulk := "Bulk"
	if d := os.Getenv("YARD_REAL_SPEED_DIR"); d != "" {
		bulk = d // a part of the folder, for slow runs
	}
	for _, c := range []struct{ name, dir string }{{"into", bulk}, {"huge", "Huge"}} {
		if !speedCase(t, c.name) {
			continue
		}
		pk := startPeaks()
		start := time.Now()
		log, st := r.run(r.h.svc.StartRestoreIntoApp("t", intoReq(r.dest, r.snap, r.ws, strings.Split(c.dir, ",")...)))
		d := time.Since(start)
		peak := pk.end()
		tree := r.dev.tree()
		n, bytes := 0, int64(0)
		bad := 0
		want := map[string]string{}
		for _, row := range r.before.Live {
			if row.Type == "file" {
				want[row.Path] = row.SHA
			}
		}
		for _, row := range tree.Live {
			in := false
			for _, d := range strings.Split(c.dir, ",") {
				in = in || strings.HasPrefix(row.Path, d+"/")
			}
			if row.Type == "file" && in {
				n++
				bytes += row.Size
				if w, ok := want[row.Path]; ok && w != row.SHA {
					bad++
				}
			}
		}
		t.Logf("INTO DRIFT %s: %s, %s; %d files %.0f MB: %.1f files/s, %.0f MB/s; %s; %d differ from the SHA-256 Drift showed before the backup; log tail: %s", c.dir, d.Round(time.Millisecond), st, n, float64(bytes)/1e6, float64(n)/d.Seconds(), float64(bytes)/1e6/d.Seconds(), peak, bad, lastLines(log, 3))
		if bad > 0 || n == 0 {
			t.Errorf("%s: %d files wrong, %d present", c.dir, bad, n)
		}
	}
}

func lastLines(s string, n int) string {
	l := strings.Split(strings.TrimSpace(s), "\n")
	return strings.Join(l[max(0, len(l)-n):], " | ")
}

func TestRealSpeedZip(t *testing.T) {
	if !speedCase(t, "zip") {
		t.Skip("YARD_REAL_SPEED lacks zip")
	}
	r := newRealDriftAt(t, "e2e:base")
	out := filepath.Join(r.outDir, "download.zip")
	f, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	pk := startPeaks()
	start := time.Now()
	err = r.h.svc.DownloadNames(context.Background(), "t", r.dest, r.snap, r.ws, "Bulk", false, func(name, ct string) io.Writer { return f })
	d := time.Since(start)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Stat(out)
	t.Logf("ZIP of the folder Bulk: %s, %.0f MB: %.0f MB/s; %s", d.Round(time.Millisecond), float64(fi.Size())/1e6, float64(fi.Size())/1e6/d.Seconds(), pk.end())
	zr, err := zip.OpenReader(out)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	n := 0
	for _, e := range zr.File {
		if !strings.HasSuffix(e.Name, "/") {
			n++
		}
	}
	if n != 2000 {
		t.Errorf("zip holds %d files", n)
	}
	_ = os.Remove(out)
	_ = path.Base
}
