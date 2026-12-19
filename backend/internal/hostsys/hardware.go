// @file hardware.go
// @description Hardware: CPU, memory, disks, GPUs that can be passed to apps, and sensors. Read only: /proc, /sys, /dev and the disks package's inventory, no new host binary.
// Used by: hostsys.go routes.
//
// A GPU is a PCI device of display class (0x03xxxx). To pass one to an app the person needs its render node
// (/dev/dri/renderD128) for `devices:` in compose, so each GPU carries the DRM nodes found for it. The link goes
// through the card's `device/uevent` (PCI_SLOT_NAME), which works on os.DirFS without resolving symlinks by hand.
package hostsys

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"slices"
	"strings"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/auth"
	"yard/internal/disks"
	"yard/internal/metrics"
)

// Hardware is GET /api/yard/host/hardware.
type Hardware struct {
	CPU     metrics.CPUInfo `json:"cpu"`
	Memory  MemoryInfo      `json:"memory"`
	Disks   []DiskInfo      `json:"disks"`
	GPUs    []GPU           `json:"gpus"`
	Sensors Sensors         `json:"sensors"`
}

// MemoryInfo is installed memory in bytes.
type MemoryInfo struct {
	Total     uint64 `json:"total"`
	SwapTotal uint64 `json:"swapTotal"`
}

// DiskInfo is one physical disk.
type DiskInfo struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	Model  string `json:"model"`
	Serial string `json:"serial"`
	Size   uint64 `json:"size"`
	Kind   string `json:"kind"`
}

// GPU is a display-class PCI device and the device nodes an app can be given.
type GPU struct {
	Slot     string `json:"slot"`   // PCI address, "0000:00:02.0"
	Vendor   string `json:"vendor"` // "Intel", or the vendor ID when unknown
	VendorID string `json:"vendorId"`
	DeviceID string `json:"deviceId"`
	Class    string `json:"class"`  // "VGA", "3D", "Display"
	Driver   string `json:"driver"` // "i915", "amdgpu", "nvidia"; empty when none is bound
	// Nodes are the /dev/dri entries of this GPU: render node (renderD128) first, then card.
	Nodes []string `json:"nodes"`
}

// Sensors are the hwmon readings: temperatures in °C and fans in RPM.
type Sensors struct {
	Temps []metrics.Sensor `json:"temps"`
	Fans  []metrics.Sensor `json:"fans"`
}

func (s *Service) getHardware(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	hw, err := s.hardware(e.Request.Context())
	if err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusOK, hw)
}

func (s *Service) hardware(ctx context.Context) (Hardware, error) {
	hw := Hardware{Disks: []DiskInfo{}, GPUs: []GPU{}, Sensors: Sensors{Temps: []metrics.Sensor{}, Fans: []metrics.Sensor{}}}
	if raw, err := fs.ReadFile(s.opts.Proc, "cpuinfo"); err == nil {
		hw.CPU = metrics.ParseCPUInfo(raw)
	}
	if raw, err := fs.ReadFile(s.opts.Proc, "meminfo"); err == nil {
		if mi, err := metrics.ParseMeminfo(raw); err == nil {
			hw.Memory = MemoryInfo{Total: mi.Total, SwapTotal: mi.SwapTotal}
		}
	}
	if s.opts.Devices != nil {
		devs, err := s.opts.Devices(ctx)
		if err != nil {
			return hw, fmt.Errorf("disks: %w", err)
		}
		for _, d := range disks.PhysicalDisks(devs) {
			hw.Disks = append(hw.Disks, DiskInfo{Name: d.Name, Path: d.Path, Model: d.Model, Serial: d.Serial, Size: d.Size, Kind: d.Kind()})
		}
	}
	if s.opts.Sys != nil {
		hw.GPUs = ReadGPUs(s.opts.Sys, s.opts.Dev)
		if hwmon, err := fs.Sub(s.opts.Sys, "class/hwmon"); err == nil {
			temps, fans := metrics.ReadHwmon(hwmon)
			hw.Sensors = Sensors{Temps: nonNil(temps), Fans: nonNil(fans)}
		}
	}
	return hw, nil
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// pciVendors names the vendors a home server's GPU is likely to have; anything else shows its ID.
var pciVendors = map[string]string{
	"0x8086": "Intel", "0x10de": "NVIDIA", "0x1002": "AMD", "0x1022": "AMD", "0x1a03": "ASPEED", "0x15ad": "VMware",
	"0x1af4": "Virtio", "0x1234": "QEMU", "0x1414": "Microsoft", "0x1ab8": "Parallels",
}

// pciClasses names the display classes (0x0300 VGA, 0x0302 3D controller, 0x0380 other display).
var pciClasses = map[string]string{"0300": "VGA", "0301": "XGA", "0302": "3D", "0380": "Display"}

// ReadGPUs finds the display-class PCI devices in sys (/sys) and the DRM nodes in dev (/dev, may be nil).
func ReadGPUs(sys, dev fs.FS) []GPU {
	devices, err := fs.ReadDir(sys, "bus/pci/devices")
	if err != nil {
		return []GPU{}
	}
	nodes := drmNodes(sys, dev)
	gpus := []GPU{}
	for _, d := range devices {
		slot := d.Name()
		dir := path.Join("bus/pci/devices", slot)
		class := trimFile(sys, path.Join(dir, "class"))
		code, ok := strings.CutPrefix(class, "0x03")
		if !ok || len(code) < 2 {
			continue
		}
		g := GPU{
			Slot:     slot,
			VendorID: trimFile(sys, path.Join(dir, "vendor")),
			DeviceID: trimFile(sys, path.Join(dir, "device")),
			Class:    pciClasses["03"+code[:2]],
			Nodes:    nodes[slot],
		}
		if g.Class == "" {
			g.Class = "Display"
		}
		if g.Vendor = pciVendors[g.VendorID]; g.Vendor == "" {
			g.Vendor = g.VendorID
		}
		g.Driver = ueventValue(sys, path.Join(dir, "uevent"), "DRIVER")
		if g.Nodes == nil {
			g.Nodes = []string{}
		}
		gpus = append(gpus, g)
	}
	slices.SortFunc(gpus, func(a, b GPU) int { return strings.Compare(a.Slot, b.Slot) })
	return gpus
}

// drmNodes maps PCI slots to the /dev/dri nodes of their cards, render nodes first. Nodes that /dev does not have
// (a GPU whose driver exposes none to this container) are left out, because an app could not use them.
func drmNodes(sys, dev fs.FS) map[string][]string {
	out := map[string][]string{}
	entries, err := fs.ReadDir(sys, "class/drm")
	if err != nil {
		return out
	}
	for _, en := range entries {
		name := en.Name()
		if !strings.HasPrefix(name, "renderD") && !(strings.HasPrefix(name, "card") && !strings.Contains(name, "-")) {
			continue
		}
		slot := ueventValue(sys, path.Join("class/drm", name, "device/uevent"), "PCI_SLOT_NAME")
		if slot == "" {
			continue
		}
		if dev != nil {
			if _, err := fs.Stat(dev, path.Join("dri", name)); err != nil {
				continue
			}
		}
		out[slot] = append(out[slot], "/dev/dri/"+name)
	}
	for slot, list := range out {
		slices.SortFunc(list, func(a, b string) int {
			ra, rb := strings.Contains(a, "renderD"), strings.Contains(b, "renderD")
			if ra != rb {
				if ra {
					return -1
				}
				return 1
			}
			return strings.Compare(a, b)
		})
		out[slot] = list
	}
	return out
}

// ueventValue reads KEY=value from a sysfs uevent file; "" when absent.
func ueventValue(fsys fs.FS, name, key string) string {
	raw, err := fs.ReadFile(fsys, name)
	if err != nil {
		return ""
	}
	sc := bufio.NewScanner(bytes.NewReader(raw))
	for sc.Scan() {
		if v, ok := strings.CutPrefix(sc.Text(), key+"="); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func trimFile(fsys fs.FS, name string) string {
	raw, err := fs.ReadFile(fsys, name)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}
