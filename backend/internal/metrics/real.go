// @file real.go
// @description The real host source: reads the host's /proc and /sys (shared with Yard's container through the host PID namespace) and statfs's data filesystems through /host.
//
// Reads only: nothing here changes the host, so no gateway is involved: the collectors read /proc and /sys
// directly. The roots are configurable so tests point them at fixture trees.
package metrics

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// RealPaths are where the real source looks. Empty fields take the defaults.
type RealPaths struct {
	Proc     string // default /proc
	Sys      string // default /sys
	HostRoot string // the host's / inside the container; default /host
}

// RealSource reads a Linux host. It keeps the previous counters to turn them into rates: one baseline for the
// stored samples and one for the live ones, so a live tick never shortens the window a stored sample covers.
type RealSource struct {
	proc, sys, hostRoot string

	mu     sync.Mutex
	stored baseline
	live   baseline
	cpu    *CPUInfo
}

// baseline is the counters of one earlier reading.
type baseline struct {
	at   time.Time
	stat Stat
	disk map[string]DiskStat
	net  map[string]NetStat
}

// NewRealSource returns a source for the host at p.
func NewRealSource(p RealPaths) *RealSource {
	s := &RealSource{proc: p.Proc, sys: p.Sys, hostRoot: p.HostRoot}
	if s.proc == "" {
		s.proc = "/proc"
	}
	if s.sys == "" {
		s.sys = "/sys"
	}
	if s.hostRoot == "" {
		s.hostRoot = "/host"
	}
	return s
}

func (s *RealSource) read(rel string) ([]byte, error) {
	b, err := os.ReadFile(filepath.Join(s.proc, rel))
	if err != nil {
		return nil, fmt.Errorf("read /proc/%s: %w", rel, err)
	}
	return b, nil
}

func (s *RealSource) exists(rel string) bool {
	_, err := os.Stat(filepath.Join(s.sys, rel))
	return err == nil
}

// counters is one reading of everything that becomes a rate.
type counters struct {
	stat Stat
	disk []DiskStat
	net  []NetStat
}

func (s *RealSource) counters() (counters, error) {
	var c counters
	b, err := s.read("stat")
	if err != nil {
		return c, err
	}
	if c.stat, err = ParseStat(b); err != nil {
		return c, err
	}
	if b, err = s.read("diskstats"); err != nil {
		return c, err
	}
	if c.disk, err = ParseDiskstats(b); err != nil {
		return c, err
	}
	if b, err = s.read("net/dev"); err != nil {
		return c, err
	}
	c.net, err = ParseNetDev(b)
	return c, err
}

// Host implements Source. The first call reads the counters twice, a second apart, so the first sample already has
// rates instead of zeros.
func (s *RealSource) Host(ctx context.Context, now time.Time) (HostSample, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sample(ctx, now, &s.stored, true)
}

// HostLive implements Source. It measures from the newest reading, live or stored, so its rates cover the last tick,
// and it skips hwmon: some drivers (drivetemp) send the disk a command, and reading every 2 s could keep a
// spun-down disk awake.
func (s *RealSource) HostLive(ctx context.Context, now time.Time) (HostSample, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.live.at.Before(s.stored.at) {
		s.live = s.stored
	}
	return s.sample(ctx, now, &s.live, false)
}

func (s *RealSource) sample(ctx context.Context, now time.Time, b *baseline, sensors bool) (HostSample, error) {
	if b.at.IsZero() {
		c, err := s.counters()
		if err != nil {
			return HostSample{}, err
		}
		b.remember(c, now.Add(-time.Second))
		select {
		case <-time.After(time.Second):
		case <-ctx.Done():
			return HostSample{}, ctx.Err()
		}
	}
	c, err := s.counters()
	if err != nil {
		return HostSample{}, err
	}
	dt := now.Sub(b.at).Seconds()
	if dt <= 0 {
		dt = 1
	}
	h := HostSample{Time: now, CPU: CPUPercent(b.stat.Total, c.stat.Total)}
	for i, core := range c.stat.Cores {
		var prev CPUTimes
		if i < len(b.stat.Cores) {
			prev = b.stat.Cores[i]
		}
		h.Cores = append(h.Cores, CPUPercent(prev, core))
	}
	h.Disks = s.diskRates(b, c.disk, dt)
	h.Net, h.Interfaces = s.netRates(b, c.net, dt)
	b.remember(c, now)

	if err := s.slowParts(&h, sensors); err != nil {
		return HostSample{}, err
	}
	return h, nil
}

// slowParts reads the values that are levels rather than counters; sensors adds the hwmon temperatures and fans.
func (s *RealSource) slowParts(h *HostSample, sensors bool) error {
	b, err := s.read("loadavg")
	if err != nil {
		return err
	}
	if h.Load, err = ParseLoadavg(b); err != nil {
		return err
	}
	if b, err = s.read("meminfo"); err != nil {
		return err
	}
	mi, err := ParseMeminfo(b)
	if err != nil {
		return err
	}
	h.Mem = SplitMemory(mi, 0)
	if b, err = s.read("uptime"); err != nil {
		return err
	}
	up, err := ParseUptime(b)
	if err != nil {
		return err
	}
	h.Uptime = int64(up.Seconds())
	// PSI needs CONFIG_PSI and can be off at boot (psi=0); its absence is normal.
	if b, err = s.read("pressure/memory"); err == nil {
		if p, err := ParsePSI(b); err == nil {
			h.MemPSI = &p
		}
	}
	if !sensors {
		return nil
	}
	h.Temps, h.Fans = ReadHwmon(os.DirFS(filepath.Join(s.sys, "class", "hwmon")))
	if t, ok := CPUTemp(h.Temps); ok {
		h.Temp = &t
	}
	return nil
}

func (b *baseline) remember(c counters, at time.Time) {
	b.at, b.stat = at, c.stat
	b.disk = map[string]DiskStat{}
	for _, d := range c.disk {
		b.disk[d.Name] = d
	}
	b.net = map[string]NetStat{}
	for _, n := range c.net {
		b.net[n.Name] = n
	}
}

// diskRates keeps whole physical disks: those with a device link in /sys/block. Partitions, loop devices, device
// mapper and md arrays would count the same bytes twice.
func (s *RealSource) diskRates(b *baseline, cur []DiskStat, dt float64) []DiskRate {
	out := []DiskRate{}
	for _, d := range cur {
		if !s.exists(filepath.Join("block", d.Name, "device")) {
			continue
		}
		p, ok := b.disk[d.Name]
		if !ok {
			p = d
		}
		out = append(out, DiskRate{
			Name:  d.Name,
			Read:  rate(p.ReadSectors*512, d.ReadSectors*512, dt),
			Write: rate(p.WriteSectors*512, d.WriteSectors*512, dt),
			Busy:  clamp(rate(p.IOMs, d.IOMs, dt)/10, 0, 100), // ms of I/O per second ÷ 1000 ms × 100 %
		})
	}
	return out
}

// netRates reports the physical interfaces (a device link in /sys/class/net) and the primary one, which is often a
// bridge or bond without one.
func (s *RealSource) netRates(b *baseline, cur []NetStat, dt float64) (NetRate, []NetRate) {
	primary := ""
	if b, err := s.read("net/route"); err == nil {
		primary = ParseRoute(b)
	}
	var prim NetRate
	out := []NetRate{}
	for _, n := range cur {
		if n.Name != primary && !s.exists(filepath.Join("class", "net", n.Name, "device")) {
			continue
		}
		p, ok := b.net[n.Name]
		if !ok {
			p = n
		}
		speed, _ := os.ReadFile(filepath.Join(s.sys, "class", "net", n.Name, "speed"))
		r := NetRate{Name: n.Name, Speed: ParseSpeed(speed), Rx: rate(p.RxBytes, n.RxBytes, dt), Tx: rate(p.TxBytes, n.TxBytes, dt)}
		if n.Name == primary {
			prim = r
		}
		out = append(out, r)
	}
	return prim, out
}

// rate is a counter's change per second; a counter that went backwards (a reset or wrap) gives 0.
func rate(prev, cur uint64, dt float64) float64 {
	if cur < prev || dt <= 0 {
		return 0
	}
	return float64(cur-prev) / dt
}

// Filesystems implements Source.
func (s *RealSource) Filesystems(context.Context) ([]FSUsage, error) {
	b, err := s.read("1/mounts")
	if err != nil {
		return nil, err
	}
	out := []FSUsage{}
	var errs []error
	for _, m := range DataFilesystems(ParseMounts(b)) {
		size, used, free, err := statfs(filepath.Join(s.hostRoot, m.Point))
		if err != nil {
			// A disk that went away keeps its line in the mount table until it is unmounted; the rest still counts.
			errs = append(errs, err)
			continue
		}
		out = append(out, FSUsage{Mount: m.Point, Device: m.Device, FSType: m.FSType, Size: size, Used: used, Free: free})
	}
	if len(out) == 0 && len(errs) > 0 {
		return nil, fmt.Errorf("filesystems: %w", errors.Join(errs...))
	}
	return out, nil
}

// CPU implements Source; the processor does not change while Yard runs, so it is read once.
func (s *RealSource) CPU(context.Context) (CPUInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cpu != nil {
		return *s.cpu, nil
	}
	b, err := s.read("cpuinfo")
	if err != nil {
		return CPUInfo{}, err
	}
	info := ParseCPUInfo(b)
	if info.Model == "" {
		// Device-tree boards without a model line name themselves here, NUL-terminated.
		info.Model = strings.Trim(readTrim(os.DirFS(s.sys), "firmware/devicetree/base/model"), "\x00 ")
	}
	s.cpu = &info
	return info, nil
}
