// @file sample.go
// @description The samples the collector produces and the API returns: the host every 10 s, each running container every 30 s, and filesystem usage.
// Used by: internal/metrics, and through Collector's accessors the alerts, disks and overview packages.
package metrics

import (
	"context"
	"time"
)

// HostSample is one reading of the whole box. Rates are bytes per second over the time since the previous sample.
type HostSample struct {
	Time   time.Time `json:"time"`
	CPU    float64   `json:"cpu"`   // busy share of the whole machine, 0–100
	Cores  []float64 `json:"cores"` // the same per logical CPU
	Temp   *float64  `json:"temp"`  // CPU package °C; null when the hardware reports none
	Load   Load      `json:"load"`
	Mem    Memory    `json:"mem"`
	MemPSI *PSI      `json:"memPressure"` // null on kernels without PSI
	Net    NetRate   `json:"net"`         // the primary interface (the default route's)
	// Interfaces are the physical interfaces and the primary one.
	Interfaces []NetRate  `json:"interfaces"`
	Disks      []DiskRate `json:"disks"` // whole physical disks
	Temps      []Sensor   `json:"temps"`
	Fans       []Sensor   `json:"fans"`
	Uptime     int64      `json:"uptime"` // seconds
	// Graphics is the NVIDIA card; null without one, or while its driver does not run it.
	Graphics *GraphicsUse `json:"graphics"`
}

// GraphicsUse is what a graphics card does. A value the card does not report is null.
type GraphicsUse struct {
	Use        *float64 `json:"use"`     // share of time the card computed, 0–100
	MemUsed    *float64 `json:"memUsed"` // bytes
	MemTotal   *float64 `json:"memTotal"`
	Temp       *float64 `json:"temp"`  // °C
	Power      *float64 `json:"power"` // watts drawn by the whole card
	PowerLimit *float64 `json:"powerLimit"`
}

// NetRate is one interface's traffic.
type NetRate struct {
	Name  string  `json:"name"`
	Speed int     `json:"speed"` // link speed in Mb/s; 0 when unknown (bridges, Wi-Fi, link down)
	Rx    float64 `json:"rx"`    // bytes/s received
	Tx    float64 `json:"tx"`    // bytes/s sent
}

// DiskRate is one disk's I/O.
type DiskRate struct {
	Name  string  `json:"name"`
	Read  float64 `json:"read"`  // bytes/s
	Write float64 `json:"write"` // bytes/s
	Busy  float64 `json:"busy"`  // share of time with I/O in flight, 0–100
}

// FSUsage is one filesystem that holds data, with what lsblk knows about its disk where Yard could match it.
type FSUsage struct {
	Mount  string `json:"mount"`
	Device string `json:"device"`
	FSType string `json:"fsType"`
	Size   uint64 `json:"size"`
	Used   uint64 `json:"used"`
	Free   uint64 `json:"free"`            // what a normal user can still write; reserved blocks are in neither Used nor Free
	Disk   string `json:"disk,omitempty"`  // the whole disk it lives on: sda, nvme0n1
	Model  string `json:"model,omitempty"` // that disk's model
	Label  string `json:"label,omitempty"` // the filesystem label
}

// ContainerSample is one running container's use, from Docker's stats.
type ContainerSample struct {
	ID       string    `json:"id"` // the full container ID
	Name     string    `json:"name"`
	Project  string    `json:"project"` // compose project; "" for a standalone container
	Service  string    `json:"service"`
	Time     time.Time `json:"time"`
	CPU      float64   `json:"cpu"`      // share of the whole machine, 0–100 (docker stats ÷ cores)
	Mem      uint64    `json:"mem"`      // bytes, without page cache, as docker stats shows it
	MemLimit uint64    `json:"memLimit"` // bytes; the host's memory when the container has no limit
	NetRx    float64   `json:"netRx"`    // bytes/s since the previous round
	NetTx    float64   `json:"netTx"`
	PIDs     uint64    `json:"pids"`
}

// Source reads the host: the real box's /proc and /sys, or the example box.
type Source interface {
	// Host reads one sample at now. Rates cover the time since the previous call. Mem.Apps is 0: the collector fills
	// it from the containers.
	Host(ctx context.Context, now time.Time) (HostSample, error)
	// HostLive reads a sample for the live view only (never stored): rates since the newest reading, and no sensors,
	// which the collector carries over from the last stored sample.
	HostLive(ctx context.Context, now time.Time) (HostSample, error)
	// Filesystems reports the data filesystems' usage, without the disk fields.
	Filesystems(ctx context.Context) ([]FSUsage, error)
	// CPU names the processor.
	CPU(ctx context.Context) (CPUInfo, error)
}

// FSTotals sums filesystems.
type FSTotals struct {
	Size uint64 `json:"size"`
	Used uint64 `json:"used"`
	Free uint64 `json:"free"`
}

func totals(fs []FSUsage) FSTotals {
	var t FSTotals
	for _, f := range fs {
		t.Size, t.Used, t.Free = t.Size+f.Size, t.Used+f.Used, t.Free+f.Free
	}
	return t
}
