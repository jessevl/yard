// @file procfs.go
// @description Pure parsers for the /proc files the host collector reads: CPU, load, memory, disk and network counters, PSI, uptime, CPU model and the default route.
//
// Every parser takes the file's bytes and returns plain values, so each one has a golden test built from real output
// (testdata/). Yard reads /proc itself instead of using gopsutil.
package metrics

import (
	"bufio"
	"bytes"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// CPUTimes is one cpu line of /proc/stat, in USER_HZ ticks.
type CPUTimes struct {
	User, Nice, System, Idle, IOWait, IRQ, SoftIRQ, Steal uint64
}

// total leaves out guest and guest_nice: the kernel already counts them in user and nice.
func (c CPUTimes) total() uint64 {
	return c.User + c.Nice + c.System + c.Idle + c.IOWait + c.IRQ + c.SoftIRQ + c.Steal
}

func (c CPUTimes) idle() uint64 { return c.Idle + c.IOWait }

// Stat is what Yard reads from /proc/stat: the machine total and one entry per core.
type Stat struct {
	Total CPUTimes
	Cores []CPUTimes
}

// ParseStat parses /proc/stat.
func ParseStat(data []byte) (Stat, error) {
	var st Stat
	found := false
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 5 || !strings.HasPrefix(f[0], "cpu") {
			continue
		}
		var v [8]uint64
		for i := 0; i < len(v) && i+1 < len(f); i++ {
			n, err := strconv.ParseUint(f[i+1], 10, 64)
			if err != nil {
				return Stat{}, fmt.Errorf("parse /proc/stat %s: %w", f[0], err)
			}
			v[i] = n
		}
		t := CPUTimes{User: v[0], Nice: v[1], System: v[2], Idle: v[3], IOWait: v[4], IRQ: v[5], SoftIRQ: v[6], Steal: v[7]}
		if f[0] == "cpu" {
			st.Total, found = t, true
		} else {
			st.Cores = append(st.Cores, t)
		}
	}
	if !found {
		return Stat{}, fmt.Errorf("parse /proc/stat: no cpu line")
	}
	return st, nil
}

// CPUPercent is the busy share (0–100) between two readings. Time spent waiting for I/O counts as idle, as top shows
// it. It returns 0 when no time passed or a counter went backwards (a CPU going offline resets its line).
func CPUPercent(prev, cur CPUTimes) float64 {
	tp, tc := prev.total(), cur.total()
	ip, ic := prev.idle(), cur.idle()
	if tc <= tp || ic < ip {
		return 0
	}
	busy := float64(tc-tp) - float64(ic-ip)
	return clamp(busy/float64(tc-tp)*100, 0, 100)
}

// Load is /proc/loadavg.
type Load struct {
	One     float64 `json:"one"`
	Five    float64 `json:"five"`
	Fifteen float64 `json:"fifteen"`
}

// ParseLoadavg parses /proc/loadavg.
func ParseLoadavg(data []byte) (Load, error) {
	f := strings.Fields(string(data))
	if len(f) < 3 {
		return Load{}, fmt.Errorf("parse /proc/loadavg: %q", data)
	}
	var v [3]float64
	for i := range v {
		n, err := strconv.ParseFloat(f[i], 64)
		if err != nil {
			return Load{}, fmt.Errorf("parse /proc/loadavg: %w", err)
		}
		v[i] = n
	}
	return Load{One: v[0], Five: v[1], Fifteen: v[2]}, nil
}

// MemInfo is the part of /proc/meminfo Yard uses, in bytes.
type MemInfo struct {
	Total, Free, Available, Buffers, Cached, SReclaimable, Shmem, SwapTotal, SwapFree uint64
}

// ParseMeminfo parses /proc/meminfo. Values are in kB (KiB) there.
func ParseMeminfo(data []byte) (MemInfo, error) {
	var m MemInfo
	fields := map[string]*uint64{
		"MemTotal": &m.Total, "MemFree": &m.Free, "MemAvailable": &m.Available, "Buffers": &m.Buffers,
		"Cached": &m.Cached, "SReclaimable": &m.SReclaimable, "Shmem": &m.Shmem, "SwapTotal": &m.SwapTotal,
		"SwapFree": &m.SwapFree,
	}
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		key, rest, ok := strings.Cut(sc.Text(), ":")
		dst, want := fields[key]
		if !ok || !want {
			continue
		}
		f := strings.Fields(rest)
		if len(f) == 0 {
			continue
		}
		n, err := strconv.ParseUint(f[0], 10, 64)
		if err != nil {
			return MemInfo{}, fmt.Errorf("parse /proc/meminfo %s: %w", key, err)
		}
		if len(f) > 1 && f[1] == "kB" {
			n *= 1024
		}
		*dst = n
	}
	if m.Total == 0 {
		return MemInfo{}, fmt.Errorf("parse /proc/meminfo: no MemTotal")
	}
	return m, nil
}

// Memory is the memory split the Overview shows (apps, system, cache), in bytes. Used is everything not free,
// so Used = Apps + System + Cache.
type Memory struct {
	Total     uint64 `json:"total"`
	Used      uint64 `json:"used"`
	Apps      uint64 `json:"apps"`
	System    uint64 `json:"system"`
	Cache     uint64 `json:"cache"`
	Available uint64 `json:"available"`
	SwapTotal uint64 `json:"swapTotal"`
	SwapUsed  uint64 `json:"swapUsed"`
}

// SplitMemory splits meminfo into apps, system and cache. Cache is what the kernel can drop (buffers, page cache and
// reclaimable slab) minus shared memory, which lives in the page cache but cannot be dropped. apps is what the
// containers use without their own cache (docker stats); the rest of the non-cache memory is the system's.
func SplitMemory(m MemInfo, apps uint64) Memory {
	used := sub(m.Total, m.Free)
	cache := min(sub(m.Buffers+m.Cached+m.SReclaimable, m.Shmem), used)
	rest := used - cache
	apps = min(apps, rest)
	return Memory{
		Total: m.Total, Used: used, Apps: apps, System: rest - apps, Cache: cache, Available: m.Available,
		SwapTotal: m.SwapTotal, SwapUsed: sub(m.SwapTotal, m.SwapFree),
	}
}

// withApps re-splits a memory reading for a new container total.
func (m Memory) withApps(apps uint64) Memory {
	rest := m.Apps + m.System
	m.Apps = min(apps, rest)
	m.System = rest - m.Apps
	return m
}

// DiskStat is one line of /proc/diskstats: completed I/Os, 512-byte sectors and milliseconds spent doing I/O.
type DiskStat struct {
	Name                                           string
	Reads, ReadSectors, Writes, WriteSectors, IOMs uint64
}

// ParseDiskstats parses /proc/diskstats (all lines; the caller picks the disks).
func ParseDiskstats(data []byte) ([]DiskStat, error) {
	var out []DiskStat
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 14 {
			continue
		}
		var v [10]uint64
		for i := range v {
			n, err := strconv.ParseUint(f[i+3], 10, 64)
			if err != nil {
				return nil, fmt.Errorf("parse /proc/diskstats %s: %w", f[2], err)
			}
			v[i] = n
		}
		// Fields after the name: reads, merged, sectors read, ms reading, writes, merged, sectors written, ms
		// writing, in flight, ms doing I/O.
		out = append(out, DiskStat{Name: f[2], Reads: v[0], ReadSectors: v[2], Writes: v[4], WriteSectors: v[6], IOMs: v[9]})
	}
	return out, nil
}

// NetStat is one interface's counters from /proc/net/dev.
type NetStat struct {
	Name                                   string
	RxBytes, RxPackets, TxBytes, TxPackets uint64
}

// ParseNetDev parses /proc/net/dev.
func ParseNetDev(data []byte) ([]NetStat, error) {
	var out []NetStat
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		name, rest, ok := strings.Cut(sc.Text(), ":")
		if !ok {
			continue
		}
		f := strings.Fields(rest)
		if len(f) < 10 {
			continue
		}
		var v [10]uint64
		for i := range v {
			n, err := strconv.ParseUint(f[i], 10, 64)
			if err != nil {
				return nil, fmt.Errorf("parse /proc/net/dev %s: %w", strings.TrimSpace(name), err)
			}
			v[i] = n
		}
		out = append(out, NetStat{Name: strings.TrimSpace(name), RxBytes: v[0], RxPackets: v[1], TxBytes: v[8], TxPackets: v[9]})
	}
	return out, nil
}

// PSILine is one line of a /proc/pressure file: the share of time (percent) tasks stalled, over 10, 60 and 300 s.
type PSILine struct {
	Avg10  float64 `json:"avg10"`
	Avg60  float64 `json:"avg60"`
	Avg300 float64 `json:"avg300"`
}

// PSI is /proc/pressure/memory: "some" (at least one task stalled) and "full" (all stalled).
type PSI struct {
	Some PSILine `json:"some"`
	Full PSILine `json:"full"`
}

// ParsePSI parses a /proc/pressure file.
func ParsePSI(data []byte) (PSI, error) {
	var p PSI
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 4 {
			continue
		}
		var line *PSILine
		switch f[0] {
		case "some":
			line = &p.Some
		case "full":
			line = &p.Full
		default:
			continue
		}
		for _, kv := range f[1:] {
			k, v, _ := strings.Cut(kv, "=")
			n, err := strconv.ParseFloat(v, 64)
			if err != nil {
				return PSI{}, fmt.Errorf("parse pressure %s %s: %w", f[0], k, err)
			}
			switch k {
			case "avg10":
				line.Avg10 = n
			case "avg60":
				line.Avg60 = n
			case "avg300":
				line.Avg300 = n
			}
		}
	}
	return p, nil
}

// ParseUptime parses /proc/uptime (seconds since boot, then idle seconds).
func ParseUptime(data []byte) (time.Duration, error) {
	f := strings.Fields(string(data))
	if len(f) == 0 {
		return 0, fmt.Errorf("parse /proc/uptime: empty")
	}
	s, err := strconv.ParseFloat(f[0], 64)
	if err != nil {
		return 0, fmt.Errorf("parse /proc/uptime: %w", err)
	}
	return time.Duration(s * float64(time.Second)), nil
}

// CPUInfo is the processor as the header line names it ("Intel N100, 4 cores").
type CPUInfo struct {
	Model   string `json:"model"`
	Cores   int    `json:"cores"`   // physical cores
	Threads int    `json:"threads"` // logical CPUs
}

// armVendors and armParts (by vendor/part) name ARM CPUs, whose /proc/cpuinfo has no model name (from util-linux
// lscpu-arm.c). An unknown part leaves the vendor alone.
var armVendors = map[string]string{"0x41": "ARM", "0x42": "Broadcom", "0x48": "HiSilicon", "0x4e": "NVIDIA", "0x51": "Qualcomm", "0x61": "Apple", "0xc0": "Ampere"}

var armParts = map[string]string{
	"0x41/0xd03": "Cortex-A53", "0x41/0xd04": "Cortex-A35", "0x41/0xd05": "Cortex-A55", "0x41/0xd07": "Cortex-A57", "0x41/0xd08": "Cortex-A72",
	"0x41/0xd09": "Cortex-A73", "0x41/0xd0a": "Cortex-A75", "0x41/0xd0b": "Cortex-A76", "0x41/0xd0c": "Neoverse-N1", "0x41/0xd40": "Neoverse-V1",
	"0x41/0xd41": "Cortex-A78", "0x41/0xd46": "Cortex-A510", "0x41/0xd47": "Cortex-A710", "0x41/0xd49": "Neoverse-N2", "0x41/0xd4f": "Neoverse-V2",
	"0x51/0x001": "Oryon",
}

// ParseCPUInfo parses /proc/cpuinfo. x86 names its model; ARM boards name the board ("Model" on a Raspberry Pi) or
// only vendor and part numbers, which are looked up.
func ParseCPUInfo(data []byte) CPUInfo {
	var info CPUInfo
	var model, board, vendor, part, physID string
	cores := map[string]bool{}
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), ":")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch k {
		case "processor":
			info.Threads++
		case "model name":
			if model == "" {
				model = v
			}
		case "Model":
			board = v
		case "CPU implementer":
			vendor = v
		case "CPU part":
			part = v
		case "physical id":
			physID = v
		case "core id":
			cores[physID+"/"+v] = true
		}
	}
	info.Cores = len(cores)
	if info.Cores == 0 {
		info.Cores = info.Threads
	}
	switch {
	case model != "":
		info.Model = tidyModel(model)
	case board != "":
		info.Model = board
	case vendor != "":
		info.Model = strings.TrimSpace(orRaw(armVendors, vendor) + " " + armParts[vendor+"/"+part])
	}
	return info
}

func orRaw(m map[string]string, k string) string {
	if v, ok := m[k]; ok {
		return v
	}
	return k
}

// tidyModel turns "Intel(R) Core(TM) i5-8500T CPU @ 2.10GHz" into "Intel Core i5-8500T" and
// "AMD Ryzen 5 5600G with Radeon Graphics" into "AMD Ryzen 5 5600G".
func tidyModel(s string) string {
	for _, junk := range []string{"(R)", "(TM)", "(tm)"} {
		s = strings.ReplaceAll(s, junk, "")
	}
	if i := strings.Index(s, " @ "); i >= 0 {
		s = s[:i]
	}
	for _, tail := range []string{" with Radeon Graphics", " CPU", " Processor"} {
		if i := strings.Index(s, tail); i >= 0 {
			s = s[:i]
		}
	}
	s = strings.ReplaceAll(s, "-Core", "-core")
	return strings.Join(strings.Fields(s), " ")
}

// ParseRoute returns the interface of the default IPv4 route in /proc/net/route (lowest metric), or "".
func ParseRoute(data []byte) string {
	best, bestMetric := "", uint64(1<<63)
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 8 || f[1] != "00000000" || f[7] != "00000000" {
			continue
		}
		m, err := strconv.ParseUint(f[6], 10, 64)
		if err != nil {
			continue
		}
		if m < bestMetric {
			best, bestMetric = f[0], m
		}
	}
	return best
}

// ParseSpeed parses /sys/class/net/<if>/speed (Mb/s). Bridges, Wi-Fi and links that are down report -1 or nothing;
// that is 0, unknown.
func ParseSpeed(data []byte) int {
	n, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func sub(a, b uint64) uint64 {
	if b > a {
		return 0
	}
	return a - b
}

func clamp(v, lo, hi float64) float64 { return max(lo, min(hi, v)) }
