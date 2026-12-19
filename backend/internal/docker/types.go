// @file types.go
// @description The Engine API answers Yard reads, decoded straight from the API's JSON (field names as in the API).
// Used by: internal/docker (Client), internal/fakehost, and every package that reads containers through Engine.
//
// Only the fields Yard uses are declared; the decoder ignores the rest, so newer engines that add fields never break
// decoding. Environment variables (Config.Env) hold app secrets, so they decode into Env, which drops secret-looking
// values in the decoder (env.go): no Yard type can carry them into a log or an API answer.
package docker

import (
	"strings"
	"time"
)

// Version is GET /version.
type Version struct {
	Version       string `json:"Version"`
	APIVersion    string `json:"ApiVersion"`
	MinAPIVersion string `json:"MinAPIVersion"`
	GitCommit     string `json:"GitCommit"`
	GoVersion     string `json:"GoVersion"`
	Os            string `json:"Os"`
	Arch          string `json:"Arch"`
	KernelVersion string `json:"KernelVersion"`
	BuildTime     string `json:"BuildTime"`
}

// Info is GET /info: the host as the engine sees it (the Overview header) and the engine's own counts.
type Info struct {
	ID                string `json:"ID"`
	Name              string `json:"Name"` // the host name
	ServerVersion     string `json:"ServerVersion"`
	OperatingSystem   string `json:"OperatingSystem"` // "Ubuntu 24.04.3 LTS"
	OSType            string `json:"OSType"`
	OSVersion         string `json:"OSVersion"`
	KernelVersion     string `json:"KernelVersion"`
	Architecture      string `json:"Architecture"`
	NCPU              int    `json:"NCPU"`
	MemTotal          int64  `json:"MemTotal"` // bytes
	Containers        int    `json:"Containers"`
	ContainersRunning int    `json:"ContainersRunning"`
	ContainersPaused  int    `json:"ContainersPaused"`
	ContainersStopped int    `json:"ContainersStopped"`
	Images            int    `json:"Images"`
	Driver            string `json:"Driver"`
	DockerRootDir     string `json:"DockerRootDir"`
	CgroupDriver      string `json:"CgroupDriver"`
	CgroupVersion     string `json:"CgroupVersion"`
	// Runtimes are the container runtimes the engine knows by name ("runc", and "nvidia" once the NVIDIA container
	// toolkit is configured); only the names are read.
	Runtimes map[string]struct{} `json:"Runtimes,omitempty"`
}

// Port is a published or exposed port in a container summary.
type Port struct {
	IP          string `json:"IP,omitempty"`
	PrivatePort uint16 `json:"PrivatePort"`
	PublicPort  uint16 `json:"PublicPort,omitempty"`
	Type        string `json:"Type"` // tcp, udp, sctp
}

// Mount is a bind mount, volume or tmpfs in a container.
type Mount struct {
	Type        string `json:"Type"` // bind, volume, tmpfs, npipe, cluster
	Name        string `json:"Name,omitempty"`
	Source      string `json:"Source"`
	Destination string `json:"Destination"`
	Driver      string `json:"Driver,omitempty"`
	Mode        string `json:"Mode"`
	RW          bool   `json:"RW"`
	Propagation string `json:"Propagation"`
}

// EndpointSettings is a container's attachment to one network.
type EndpointSettings struct {
	NetworkID   string   `json:"NetworkID"`
	EndpointID  string   `json:"EndpointID"`
	Gateway     string   `json:"Gateway"`
	IPAddress   string   `json:"IPAddress"`
	IPPrefixLen int      `json:"IPPrefixLen"`
	MacAddress  string   `json:"MacAddress"`
	Aliases     []string `json:"Aliases"`
	DNSNames    []string `json:"DNSNames"`
}

// Container is one entry of GET /containers/json (and of GET /system/df, which adds the sizes).
type Container struct {
	ID      string            `json:"Id"`
	Names   []string          `json:"Names"`
	Image   string            `json:"Image"`
	ImageID string            `json:"ImageID"`
	Command string            `json:"Command"`
	Created int64             `json:"Created"` // unix seconds
	Ports   []Port            `json:"Ports"`
	Labels  map[string]string `json:"Labels"`
	// State is one of created, running, paused, restarting, removing, exited, dead.
	State string `json:"State"`
	// Status is the engine's human summary: "Up 6 days (healthy)", "Restarting (137) 12 seconds ago".
	Status     string `json:"Status"`
	HostConfig struct {
		NetworkMode string `json:"NetworkMode"`
	} `json:"HostConfig"`
	NetworkSettings struct {
		Networks map[string]EndpointSettings `json:"Networks"`
	} `json:"NetworkSettings"`
	Mounts     []Mount `json:"Mounts"`
	SizeRw     int64   `json:"SizeRw,omitempty"`     // only from /system/df
	SizeRootFs int64   `json:"SizeRootFs,omitempty"` // only from /system/df
}

// Name is the container's name without the leading slash the API puts on it.
func (c Container) Name() string {
	if len(c.Names) == 0 {
		return ""
	}
	return strings.TrimPrefix(c.Names[0], "/")
}

// Health states, as Inspect reports them and as Container.Health reads them from the status line.
const (
	HealthNone      = ""
	HealthStarting  = "starting"
	HealthHealthy   = "healthy"
	HealthUnhealthy = "unhealthy"
)

// Health reads the health state from the status line. API 1.44 has no structured health in the list (it arrived in
// 1.52), and inspecting every container on each refresh would cost one request per container.
func (c Container) Health() string {
	switch {
	case strings.HasSuffix(c.Status, "(healthy)"):
		return HealthHealthy
	case strings.HasSuffix(c.Status, "(unhealthy)"):
		return HealthUnhealthy
	case strings.HasSuffix(c.Status, "(health: starting)"):
		return HealthStarting
	}
	return HealthNone
}

// HealthResult is one run of a container's health check.
type HealthResult struct {
	Start    time.Time `json:"Start"`
	End      time.Time `json:"End"`
	ExitCode int       `json:"ExitCode"`
	Output   string    `json:"Output"`
}

// Health is a container's health check state: status, failing streak and the last few runs.
type Health struct {
	Status        string         `json:"Status"` // starting, healthy, unhealthy
	FailingStreak int            `json:"FailingStreak"`
	Log           []HealthResult `json:"Log"`
}

// ContainerState is the State block of an inspect answer.
type ContainerState struct {
	Status     string    `json:"Status"`
	Running    bool      `json:"Running"`
	Paused     bool      `json:"Paused"`
	Restarting bool      `json:"Restarting"`
	OOMKilled  bool      `json:"OOMKilled"`
	Dead       bool      `json:"Dead"`
	Pid        int       `json:"Pid"`
	ExitCode   int       `json:"ExitCode"`
	Error      string    `json:"Error"`
	StartedAt  time.Time `json:"StartedAt"`
	FinishedAt time.Time `json:"FinishedAt"`
	Health     *Health   `json:"Health,omitempty"` // nil when the image has no health check
}

// Healthcheck is the health check a container was created with; durations are in nanoseconds, as in the API.
type Healthcheck struct {
	Test        []string `json:"Test"`
	Interval    int64    `json:"Interval,omitempty"`
	Timeout     int64    `json:"Timeout,omitempty"`
	StartPeriod int64    `json:"StartPeriod,omitempty"`
	Retries     int      `json:"Retries,omitempty"`
}

// ContainerConfig is the Config block of an inspect answer, with Env masked (see the file comment).
type ContainerConfig struct {
	Hostname     string              `json:"Hostname"`
	User         string              `json:"User"`
	Tty          bool                `json:"Tty"`
	Env          Env                 `json:"Env"`
	Cmd          []string            `json:"Cmd"`
	Entrypoint   []string            `json:"Entrypoint"`
	Image        string              `json:"Image"` // the reference it was created from, "ghcr.io/…:v1.131.3"
	WorkingDir   string              `json:"WorkingDir"`
	Labels       map[string]string   `json:"Labels"`
	ExposedPorts map[string]struct{} `json:"ExposedPorts,omitempty"`
	Healthcheck  *Healthcheck        `json:"Healthcheck,omitempty"`
	StopSignal   string              `json:"StopSignal,omitempty"`
}

// RestartPolicy is how the engine restarts a container that exits.
type RestartPolicy struct {
	Name              string `json:"Name"` // "", no, always, unless-stopped, on-failure
	MaximumRetryCount int    `json:"MaximumRetryCount"`
}

// DeviceMapping is a host device passed into a container (Jellyfin's /dev/dri).
type DeviceMapping struct {
	PathOnHost        string `json:"PathOnHost"`
	PathInContainer   string `json:"PathInContainer"`
	CgroupPermissions string `json:"CgroupPermissions"`
}

// DeviceRequest asks a device driver (nvidia) for devices such as GPUs.
type DeviceRequest struct {
	Driver       string     `json:"Driver"`
	Count        int        `json:"Count"`
	DeviceIDs    []string   `json:"DeviceIDs"`
	Capabilities [][]string `json:"Capabilities"`
}

// PortBinding is one host address a container port is published on.
type PortBinding struct {
	HostIP   string `json:"HostIp"`
	HostPort string `json:"HostPort"`
}

// HostConfig is the HostConfig block of an inspect answer: restart policy, network mode, limits and devices.
type HostConfig struct {
	NetworkMode       string                   `json:"NetworkMode"`
	RestartPolicy     RestartPolicy            `json:"RestartPolicy"`
	Privileged        bool                     `json:"Privileged"`
	Binds             []string                 `json:"Binds"`
	PortBindings      map[string][]PortBinding `json:"PortBindings"`
	Memory            int64                    `json:"Memory"` // bytes, 0 = no limit
	MemoryReservation int64                    `json:"MemoryReservation"`
	MemorySwap        int64                    `json:"MemorySwap"`
	NanoCPUs          int64                    `json:"NanoCpus"` // 1e9 = one CPU, 0 = no limit
	CPUShares         int64                    `json:"CpuShares"`
	CPUQuota          int64                    `json:"CpuQuota"`
	CPUPeriod         int64                    `json:"CpuPeriod"`
	CpusetCpus        string                   `json:"CpusetCpus"`
	PidsLimit         *int64                   `json:"PidsLimit"`
	Devices           []DeviceMapping          `json:"Devices"`
	DeviceRequests    []DeviceRequest          `json:"DeviceRequests"`
}

// ContainerDetails is GET /containers/{id}/json.
type ContainerDetails struct {
	ID              string          `json:"Id"`
	Name            string          `json:"Name"` // with the leading slash, as the API sends it
	Created         time.Time       `json:"Created"`
	Path            string          `json:"Path"`
	Args            []string        `json:"Args"`
	Image           string          `json:"Image"` // the image ID, "sha256:…"
	RestartCount    int             `json:"RestartCount"`
	Platform        string          `json:"Platform"`
	State           ContainerState  `json:"State"`
	Config          ContainerConfig `json:"Config"`
	HostConfig      HostConfig      `json:"HostConfig"`
	Mounts          []Mount         `json:"Mounts"`
	NetworkSettings struct {
		Ports    map[string][]PortBinding    `json:"Ports"`
		Networks map[string]EndpointSettings `json:"Networks"`
	} `json:"NetworkSettings"`
}

// CPUUsage is cumulative CPU time in nanoseconds.
type CPUUsage struct {
	TotalUsage        uint64   `json:"total_usage"`
	PercpuUsage       []uint64 `json:"percpu_usage,omitempty"` // cgroup v1 only
	UsageInKernelmode uint64   `json:"usage_in_kernelmode"`
	UsageInUsermode   uint64   `json:"usage_in_usermode"`
}

// CPUStats is one CPU sample: the container's usage and the whole host's, both cumulative.
type CPUStats struct {
	CPUUsage       CPUUsage `json:"cpu_usage"`
	SystemCPUUsage uint64   `json:"system_cpu_usage"`
	OnlineCPUs     uint32   `json:"online_cpus"`
}

// MemoryStats is memory use in bytes. Stats holds the cgroup's memory.stat counters, whose names differ between
// cgroup v1 (cache, total_inactive_file, rss…) and v2 (anon, file, inactive_file…).
type MemoryStats struct {
	Usage    uint64            `json:"usage"`
	MaxUsage uint64            `json:"max_usage,omitempty"` // cgroup v1 only
	Limit    uint64            `json:"limit"`
	Stats    map[string]uint64 `json:"stats,omitempty"`
}

// BlkioEntry is one counter of block I/O per device and operation.
type BlkioEntry struct {
	Major uint64 `json:"major"`
	Minor uint64 `json:"minor"`
	Op    string `json:"op"` // "read"/"write" on cgroup v2, "Read"/"Write"/"Sync"/"Async"/"Total" on v1
	Value uint64 `json:"value"`
}

// BlkioStats holds block I/O counters. Only the bytes counters are declared; cgroup v2 fills no other list.
type BlkioStats struct {
	IOServiceBytesRecursive []BlkioEntry `json:"io_service_bytes_recursive"`
}

// NetworkStats is one interface's cumulative counters.
type NetworkStats struct {
	RxBytes   uint64 `json:"rx_bytes"`
	RxPackets uint64 `json:"rx_packets"`
	RxErrors  uint64 `json:"rx_errors"`
	RxDropped uint64 `json:"rx_dropped"`
	TxBytes   uint64 `json:"tx_bytes"`
	TxPackets uint64 `json:"tx_packets"`
	TxErrors  uint64 `json:"tx_errors"`
	TxDropped uint64 `json:"tx_dropped"`
}

// PidsStats counts the processes in the container.
type PidsStats struct {
	Current uint64 `json:"current"`
	Limit   uint64 `json:"limit,omitempty"`
}

// Stats is one sample of GET /containers/{id}/stats. PreCPU is the previous CPU sample, so one answer is enough to
// compute CPU %; it is empty in the first sample of a stream.
type Stats struct {
	Name     string                  `json:"name"`
	ID       string                  `json:"id"`
	Read     time.Time               `json:"read"`
	PreRead  time.Time               `json:"preread"`
	PIDs     PidsStats               `json:"pids_stats"`
	BlkIO    BlkioStats              `json:"blkio_stats"`
	CPU      CPUStats                `json:"cpu_stats"`
	PreCPU   CPUStats                `json:"precpu_stats"`
	Memory   MemoryStats             `json:"memory_stats"`
	Networks map[string]NetworkStats `json:"networks,omitempty"` // absent for containers on the host network
}

// EventActor is what an event is about: a container, image, volume or network, and its attributes.
type EventActor struct {
	ID         string            `json:"ID"`
	Attributes map[string]string `json:"Attributes"`
}

// Event is one message of GET /events.
type Event struct {
	Type     string     `json:"Type"`   // container, image, volume, network, daemon, plugin…
	Action   string     `json:"Action"` // start, die, oom, "health_status: unhealthy", "exec_start: …"
	Actor    EventActor `json:"Actor"`
	Scope    string     `json:"scope"`
	Time     int64      `json:"time"`     // unix seconds
	TimeNano int64      `json:"timeNano"` // unix nanoseconds
}

// When is the event's time with nanosecond precision.
func (e Event) When() time.Time {
	if e.TimeNano != 0 {
		return time.Unix(0, e.TimeNano).UTC()
	}
	return time.Unix(e.Time, 0).UTC()
}

// HealthStatus is the new health state of a health_status event ("healthy", "unhealthy"), or "" for other events.
func (e Event) HealthStatus() string {
	if s, ok := strings.CutPrefix(e.Action, "health_status: "); ok {
		return s
	}
	return ""
}

// EventFilter narrows GET /events. Zero fields filter nothing; values within one field are alternatives.
type EventFilter struct {
	Types []string // container, image, volume, network…
	// Actions are event names: start, die, oom, health_status (which also matches "health_status: unhealthy").
	Actions    []string
	Containers []string // container IDs or names
	Labels     []string // "key" or "key=value", as in docker events --filter label=…
	// Since replays events from that time before streaming new ones; zero streams only new events.
	Since time.Time
}

// Image is one entry of GET /images/json (and of GET /system/df).
type Image struct {
	ID          string            `json:"Id"`
	ParentID    string            `json:"ParentId"`
	RepoTags    []string          `json:"RepoTags"` // empty for dangling images
	RepoDigests []string          `json:"RepoDigests"`
	Created     int64             `json:"Created"` // unix seconds
	Size        int64             `json:"Size"`
	SharedSize  int64             `json:"SharedSize"` // -1 unless computed (system df computes it)
	Labels      map[string]string `json:"Labels"`
	Containers  int64             `json:"Containers"` // -1 unless computed
}

// Dangling is true for an untagged image, the kind "space reclaim" removes first.
func (i Image) Dangling() bool {
	for _, t := range i.RepoTags {
		if t != "<none>:<none>" {
			return false
		}
	}
	return true
}

// VolumeUsage is filled only by GET /system/df; -1 means not computed.
type VolumeUsage struct {
	Size     int64 `json:"Size"`
	RefCount int64 `json:"RefCount"`
}

// Volume is one named or anonymous volume.
type Volume struct {
	Name       string            `json:"Name"`
	Driver     string            `json:"Driver"`
	Mountpoint string            `json:"Mountpoint"`
	CreatedAt  time.Time         `json:"CreatedAt"`
	Labels     map[string]string `json:"Labels"`
	Scope      string            `json:"Scope"`
	Options    map[string]string `json:"Options"`
	UsageData  *VolumeUsage      `json:"UsageData,omitempty"`
}

// IPAMConfig is one subnet of a network.
type IPAMConfig struct {
	Subnet  string `json:"Subnet,omitempty"`
	Gateway string `json:"Gateway,omitempty"`
}

// Network is one entry of GET /networks.
type Network struct {
	Name       string    `json:"Name"`
	ID         string    `json:"Id"`
	Created    time.Time `json:"Created"`
	Scope      string    `json:"Scope"`
	Driver     string    `json:"Driver"`
	EnableIPv6 bool      `json:"EnableIPv6"`
	IPAM       struct {
		Driver string       `json:"Driver"`
		Config []IPAMConfig `json:"Config"`
	} `json:"IPAM"`
	Internal   bool              `json:"Internal"`
	Attachable bool              `json:"Attachable"`
	Options    map[string]string `json:"Options"`
	Labels     map[string]string `json:"Labels"`
}

// BuildCache is one build cache record of GET /system/df.
type BuildCache struct {
	ID          string `json:"ID"`
	Type        string `json:"Type"`
	Description string `json:"Description"`
	InUse       bool   `json:"InUse"`
	Shared      bool   `json:"Shared"`
	Size        int64  `json:"Size"`
}

// DiskUsage is GET /system/df.
type DiskUsage struct {
	LayersSize int64        `json:"LayersSize"`
	Images     []Image      `json:"Images"`
	Containers []Container  `json:"Containers"`
	Volumes    []Volume     `json:"Volumes"`
	BuildCache []BuildCache `json:"BuildCache"`
}
