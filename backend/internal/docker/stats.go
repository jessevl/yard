// @file stats.go
// @description Pure helpers that turn raw stats samples into the numbers people see: CPU %, memory without page cache, block and network I/O.
// Used by: internal/metrics (container collector), the Apps and App detail screens, internal/fakehost tests.
//
// The formulas are the ones `docker stats` uses (docker/cli cli/command/container/stats_helpers.go), so the numbers in
// Yard match what a person sees in a terminal on the same box.
package docker

import "strings"

// CPUPercent is the CPU use between two samples the way `docker stats` shows it: 100% is one full core, so a
// container can reach NCPU×100%. It returns 0 when either counter went backwards (a restart resets them).
func CPUPercent(prev, cur CPUStats) float64 {
	if cur.CPUUsage.TotalUsage <= prev.CPUUsage.TotalUsage || cur.SystemCPUUsage <= prev.SystemCPUUsage {
		return 0
	}
	cpuDelta := float64(cur.CPUUsage.TotalUsage - prev.CPUUsage.TotalUsage)
	systemDelta := float64(cur.SystemCPUUsage - prev.SystemCPUUsage)
	return cpuDelta / systemDelta * float64(OnlineCPUs(cur)) * 100
}

// OnlineCPUs is the number of CPUs the sample covers. Engines before API 1.27 and some cgroup v1 hosts leave
// online_cpus at 0; docker stats then counts the per-CPU counters, and so does Yard.
func OnlineCPUs(s CPUStats) int {
	if s.OnlineCPUs > 0 {
		return int(s.OnlineCPUs)
	}
	return len(s.CPUUsage.PercpuUsage)
}

// SharePercent is CPUPercent as a share of the whole machine (0–100), which is how the Overview and Apps screens
// show it: on a 4-core box a container using one full core is at 25%.
func SharePercent(prev, cur CPUStats) float64 {
	n := OnlineCPUs(cur)
	if n == 0 {
		return 0
	}
	return CPUPercent(prev, cur) / float64(n)
}

// MemoryUsed is the container's memory without reclaimable page cache, as docker stats shows it. On cgroup v1 that
// subtracts total_inactive_file (what docker stats uses since 19.03), or cache when an older kernel lacks it; on
// cgroup v2 it subtracts inactive_file. Without the subtraction a database that reads a lot looks like it leaks.
func MemoryUsed(m MemoryStats) uint64 {
	for _, key := range []string{"total_inactive_file", "cache", "inactive_file"} {
		if v, ok := m.Stats[key]; ok {
			if v < m.Usage {
				return m.Usage - v
			}
			return m.Usage
		}
	}
	return m.Usage
}

// BlockIO sums bytes read and written across all devices. cgroup v1 also reports Sync, Async and Total rows, which
// would count the same bytes twice, so only read and write rows count.
func BlockIO(b BlkioStats) (read, write uint64) {
	for _, e := range b.IOServiceBytesRecursive {
		switch strings.ToLower(e.Op) {
		case "read":
			read += e.Value
		case "write":
			write += e.Value
		}
	}
	return read, write
}

// NetworkIO sums bytes received and sent across the container's interfaces.
func NetworkIO(nets map[string]NetworkStats) (rx, tx uint64) {
	for _, n := range nets {
		rx += n.RxBytes
		tx += n.TxBytes
	}
	return rx, tx
}

// Usage is one stats sample reduced to what Yard stores and shows.
type Usage struct {
	CPUPercent   float64 `json:"cpuPercent"`   // docker stats style, 100 = one core
	SharePercent float64 `json:"sharePercent"` // share of the whole machine, 0–100
	MemoryUsed   uint64  `json:"memoryUsed"`   // bytes, without page cache
	MemoryLimit  uint64  `json:"memoryLimit"`  // bytes; the host's memory when the container has no limit
	BlockRead    uint64  `json:"blockRead"`
	BlockWrite   uint64  `json:"blockWrite"`
	NetRx        uint64  `json:"netRx"`
	NetTx        uint64  `json:"netTx"`
	PIDs         uint64  `json:"pids"`
}

// Summarize reduces a sample, using its own PreCPU as the previous CPU sample.
func Summarize(s Stats) Usage {
	u := Usage{
		CPUPercent:   CPUPercent(s.PreCPU, s.CPU),
		SharePercent: SharePercent(s.PreCPU, s.CPU),
		MemoryUsed:   MemoryUsed(s.Memory),
		MemoryLimit:  s.Memory.Limit,
		PIDs:         s.PIDs.Current,
	}
	u.BlockRead, u.BlockWrite = BlockIO(s.BlkIO)
	u.NetRx, u.NetTx = NetworkIO(s.Networks)
	return u
}
