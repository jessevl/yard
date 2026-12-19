// @file fake.go
// @description The example box's host readings (orchard) for YARD_HOST=fake: steady values with deterministic noise, so live views move and tests can check them.
//
// Every value is a function of the time asked for, so the same function fills the history at startup (backfill.go)
// and answers live samples, and the two join without a seam.
package metrics

import (
	"context"
	"math"
	"time"
)

// The orchard box on "CPU 18% · 52 °C · Load 0.72 0.65 0.58", "16 GB, 9.8 GB used (apps 7.1, system 1.4,
// cache 1.3)", "12.5 TB, 7.4 TB used, 5.1 TB free · about 9 months at this rate", "enp1s0 · 1 Gb/s ↓ 42 Mb/s ↑ 6 Mb/s".
const (
	fakeCPU      = 18.0
	fakeTemp     = 52.0
	fakeMemTotal = 16404975616 // as internal/fakehost reports for Docker's MemTotal
	fakeMemUsed  = 9.8e9
	fakeMemCache = 1.3e9
	fakeIface    = "enp1s0"
	fakeRx       = 42e6 / 8 // bytes/s
	fakeTx       = 6e6 / 8
	// fakeGrowth fills the 5.1 TB that are free in about 9 months (274 days).
	fakeGrowth = 5.1e12 / 274 / 86400 // bytes/s
	fakeUptime = 23*24*time.Hour + 4*time.Hour
)

var fakeLoad = Load{One: 0.72, Five: 0.65, Fifteen: 0.58}

// fakeFS are the box's data filesystems at the moment the source is built (lsblk of internal/fakehost). Their used
// space adds up to the tile's 7.4 TB; the Disks card says 4.9 and 1.8 TB, which add up to less.
var fakeFS = []FSUsage{
	{Mount: "/", Device: "/dev/nvme0n1p2", FSType: "ext4", Size: 0.4996e12, Used: 0.2e12},
	{Mount: "/mnt/data1", Device: "/dev/sda1", FSType: "ext4", Size: 8.0e12, Used: 5.3e12},
	{Mount: "/mnt/data2", Device: "/dev/sdb1", FSType: "ext4", Size: 4.0e12, Used: 1.9e12},
}

// FakeSource is the example box.
type FakeSource struct {
	now   func() time.Time
	start time.Time
	// Extra lists filesystems made since the box started; each is nearly empty.
	Extra func() []FSUsage
}

// NewFakeSource returns the box as it is at now(); storage keeps growing from there at a fixed rate.
func NewFakeSource(now func() time.Time) *FakeSource {
	if now == nil {
		now = time.Now
	}
	return &FakeSource{now: now, start: now()}
}

// noise is a deterministic wobble in [-1, 1]: two sines with periods that never line up, phase-shifted per seed.
// The periods are minutes, not seconds: sampled every 10 s (or 30 s in the seeded history), faster waves alias
// into a jagged band instead of the gentle line a real host draws.
func noise(t time.Time, seed float64) float64 {
	x := float64(t.UnixMilli()) / 1000
	return 0.6*math.Sin(2*math.Pi*x/1170+seed) + 0.4*math.Sin(2*math.Pi*x/290+1.7*seed)
}

// slow is a wobble over hours, for values that drift rather than jitter (memory).
func slow(t time.Time, seed float64) float64 {
	x := float64(t.Unix()) / 3600
	return math.Sin(2*math.Pi*x/5 + seed)
}

// Host implements Source.
func (f *FakeSource) Host(_ context.Context, now time.Time) (HostSample, error) {
	return f.at(now), nil
}

// HostLive implements Source: the example box is a function of time, so a live reading is the same reading.
func (f *FakeSource) HostLive(ctx context.Context, now time.Time) (HostSample, error) {
	return f.Host(ctx, now)
}

func (f *FakeSource) at(t time.Time) HostSample {
	cpu := fakeCPU * (1 + 0.15*noise(t, 1))
	temp := fakeTemp + 1.5*noise(t, 2)
	used := fakeMemUsed * (1 + 0.005*slow(t, 3))
	h := HostSample{
		Time: t, CPU: cpu, Temp: &temp,
		Load: Load{One: fakeLoad.One + 0.05*noise(t, 4), Five: fakeLoad.Five + 0.02*slow(t, 4), Fifteen: fakeLoad.Fifteen + 0.01*slow(t, 5)},
		Mem: SplitMemory(MemInfo{
			Total: fakeMemTotal, Free: fakeMemTotal - uint64(used), Cached: fakeMemCache, Available: fakeMemTotal - uint64(used-fakeMemCache),
			SwapTotal: 4 << 30, SwapFree: 4<<30 - 12<<20,
		}, 0),
		MemPSI: &PSI{Some: PSILine{Avg10: 0.1 + 0.1*noise(t, 6), Avg60: 0.08, Avg300: 0.05}},
		Uptime: int64((fakeUptime + t.Sub(f.start)).Seconds()),
	}
	for i := 0; i < 4; i++ {
		h.Cores = append(h.Cores, clamp(cpu*(1+0.4*noise(t, 10+float64(i))), 0, 100))
	}
	h.Net = NetRate{Name: fakeIface, Speed: 1000, Rx: fakeRx * (1 + 0.25*noise(t, 7)), Tx: fakeTx * (1 + 0.25*noise(t, 8))}
	h.Interfaces = []NetRate{h.Net}
	h.Disks = []DiskRate{
		{Name: "nvme0n1", Read: 1.2e6 * (1 + noise(t, 20)*0.8), Write: 2.4e6 * (1 + noise(t, 21)*0.8), Busy: 2 + noise(t, 22)},
		{Name: "sda", Read: 3.1e6 * (1 + noise(t, 23)*0.8), Write: 0.9e6 * (1 + noise(t, 24)*0.8), Busy: 6 + 3*noise(t, 25)},
		{Name: "sdb", Read: 0.4e6 * (1 + noise(t, 26)*0.8), Write: 0.2e6 * (1 + noise(t, 27)*0.8), Busy: 1 + 0.5*noise(t, 28)},
		{Name: "sdc"},
	}
	h.Temps = []Sensor{{Chip: "coretemp", Label: "Package id 0", Value: temp}}
	for i := 0; i < 4; i++ {
		h.Temps = append(h.Temps, Sensor{Chip: "coretemp", Label: "Core " + string(rune('0'+i)), Value: temp - 1 - noise(t, 30+float64(i))})
	}
	h.Temps = append(h.Temps,
		Sensor{Chip: "nvme", Label: "Composite", Value: 41 + 0.5*slow(t, 40)},
		Sensor{Chip: "drivetemp", Label: "sda", Value: 34 + 0.5*slow(t, 41)},
		Sensor{Chip: "drivetemp", Label: "sdb", Value: 37 + 0.5*slow(t, 42)},
	)
	h.Fans = []Sensor{{Chip: "it8613", Label: "fan1", Value: 1150 + 40*noise(t, 50)}}
	return h
}

// Filesystems implements Source: data1 grows at a fixed rate, the rest stays put.
func (f *FakeSource) Filesystems(context.Context) ([]FSUsage, error) {
	return f.filesystemsAt(f.now()), nil
}

func (f *FakeSource) filesystemsAt(t time.Time) []FSUsage {
	out := make([]FSUsage, len(fakeFS))
	copy(out, fakeFS)
	if f.Extra != nil {
		out = append(out, f.Extra()...)
	}
	grown := fakeGrowth * t.Sub(f.start).Seconds()
	for i := range out {
		if out[i].Mount == "/mnt/data1" {
			out[i].Used = uint64(math.Max(0, float64(out[i].Used)+grown))
		}
		out[i].Used = min(out[i].Used, out[i].Size)
		out[i].Free = out[i].Size - out[i].Used
	}
	return out
}

// CPU implements Source.
func (f *FakeSource) CPU(context.Context) (CPUInfo, error) {
	return CPUInfo{Model: "Intel N100", Cores: 4, Threads: 4}, nil
}
