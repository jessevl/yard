// @file disks.go
// @description The example box's disks: a system NVMe, two data HDDs, a blank disk waiting to be set up and a USB backup disk, as a small state machine behind the fake host runner. lsblk, smartctl, blkid, wipefs, parted, mkfs, mount, umount and apt-get answer from and change that state, so formatting, mounting, ejecting and self-tests can be tried in development.
// Used by: fakehost.New (Exec), internal/server (seeds the records that match these disks), tests of the disks service.
//
// Mounting reads Yard's block in /etc/fstab (through the file reader), as the real mount does, so a missing or wrong
// line shows up here as the same "can't find in /etc/fstab" failure.
package fakehost

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"yard/internal/disks"
	"yard/internal/hostexec"
)

// The example disks' identities. internal/server seeds the matching records.
const (
	SerialSystem = "S64DNXEXAMPLE"
	SerialData1  = "WD-EXAMPLE0001"
	SerialData2  = "ZW6EXAMPLE"
	SerialNew    = "X1EXAMPLE"
	SerialBackup = "575845EXAMPLE"

	UUIDData1  = "3f6b2c1e-8a4d-4c1b-9e2f-0a1b2c3d4e5f"
	UUIDData2  = "9a8b7c6d-5e4f-4a3b-8c2d-1e0f9a8b7c6d"
	UUIDBackup = "5b0e7a41-62c3-4d3e-9a57-8c1f2d3e4f50"
)

type fakePart struct {
	name, fs, uuid, label string
	size                  uint64
	mounts                []string
}

type fakeTest struct {
	kind  string
	start time.Time
}

type fakeDisk struct {
	name, model, serial, tran string
	rota                      bool
	size                      uint64
	parts                     []*fakePart
	temp, hours               int
	reallocated, crc          int
	nvme                      bool
	wear                      int
	tests                     []fakeTest
	asleep                    bool // in standby: `smartctl -n standby` skips it
	// nas is set on a disk that came out of a NAS: its arrays and LVM group are assembled until Yard releases them.
	nas *nasSet
}

// nasSet is a used NAS disk's storage set as the host assembled it: three arrays on the three partitions, a group on the biggest.
type nasSet struct {
	running  map[string]bool // md name -> still assembled
	vgActive bool
}

// nasArrays maps a partition of the NAS disk to its array.
var nasArrays = map[string]string{"1": "md125", "2": "md127", "3": "md126"}

// UsedNASEnv, when set to anything, turns the example box's blank disk into one that came out of a NAS, with its RAID arrays and
// LVM group assembled, so the release step of erasing can be tried in development.
const UsedNASEnv = "YARD_FAKE_NAS_DISK"

// DiskBox is the box's disks.
type DiskBox struct {
	now   func() time.Time
	files FileReader
	mu    sync.Mutex
	disks []*fakeDisk
	next  int
	// smartInstalled flips when `apt-get install smartmontools` runs; until then smartctl is "missing".
	smartInstalled bool
}

func newDiskBox(now func() time.Time) *DiskBox {
	b := &DiskBox{now: now, smartInstalled: true}
	b.disks = []*fakeDisk{
		{name: "sda", model: "WDC WD80EFZZ-68BTXN0", serial: SerialData1, tran: "sata", rota: true, size: 8001563222016, temp: 34, hours: 27250,
			parts: []*fakePart{{name: "sda1", fs: "ext4", uuid: UUIDData1, label: "data1", size: 8001561124864, mounts: []string{"/mnt/data1"}}}},
		{name: "sdb", model: "ST4000VN006-3CW104", serial: SerialData2, tran: "sata", rota: true, size: 4000787030016, temp: 37, hours: 47310, reallocated: 8, crc: 0,
			parts: []*fakePart{{name: "sdb1", fs: "ext4", uuid: UUIDData2, label: "data2", size: 4000785104896, mounts: []string{"/mnt/data2"}}}},
		{name: "sdc", model: "TOSHIBA HDWG480", serial: SerialNew, tran: "sata", rota: true, size: 8001563222016, temp: 33, hours: 120},
		{name: "sdd", model: "Elements 25A3", serial: SerialBackup, tran: "usb", rota: true, size: 5000947302400, temp: 31, hours: 1530,
			parts: []*fakePart{{name: "sdd1", fs: "ext4", uuid: UUIDBackup, label: "backup-usb", size: 5000945205248}}},
		{name: "nvme0n1", model: "Samsung SSD 980 500GB", serial: SerialSystem, tran: "nvme", size: 500107862016, temp: 41, hours: 12044, nvme: true, wear: 4,
			parts: []*fakePart{
				{name: "nvme0n1p1", fs: "vfat", uuid: "7C2A-EXAM", size: 1127219200, mounts: []string{"/boot/efi"}},
				{name: "nvme0n1p2", fs: "ext4", uuid: "c1d2e3f4-a5b6-4c7d-8e9f-0a1b2c3d4e5f", size: 498978619392, mounts: []string{"/var/snap/firefox/common/host-hunspell", "/"}},
			}},
	}
	if os.Getenv(UsedNASEnv) != "" {
		for _, d := range b.disks {
			if d.serial == SerialNew {
				d.nas = &nasSet{running: map[string]bool{"md125": true, "md126": true, "md127": true}, vgActive: true}
				d.parts = []*fakePart{
					{name: d.name + "1", fs: "linux_raid_member", uuid: "11111111-2222-3333-4444-555555555501", size: 8 << 30},
					{name: d.name + "2", fs: "linux_raid_member", uuid: "11111111-2222-3333-4444-555555555502", size: 2 << 30},
					{name: d.name + "3", fs: "linux_raid_member", uuid: "11111111-2222-3333-4444-555555555503", size: d.size - 10<<30 - 2<<20},
				}
			}
		}
	}
	return b
}

// install answers the disk commands on ex.
func (b *DiskBox) install(ex *hostexec.Fake) {
	ex.Chain(func(c hostexec.Cmd) (hostexec.Answer, bool) {
		b.mu.Lock()
		defer b.mu.Unlock()
		switch c.Name {
		case "lsblk":
			return hostexec.Answer{Stdout: b.lsblk()}, true
		case "smartctl":
			return b.smartctl(c.Args)
		case "blkid":
			if p := b.part(last(c.Args)); p != nil {
				return hostexec.Answer{Stdout: p.uuid + "\n"}, true
			}
			return hostexec.Answer{ExitCode: 2}, true
		case "wipefs":
			return b.wipe(last(c.Args)), true
		case "mdadm":
			return b.mdadmStop(last(c.Args)), true
		case "vgchange":
			return b.vgchange(last(c.Args)), true
		case "parted":
			return b.parted(c.Args), true
		case "mkfs.ext4", "mkfs.xfs":
			return b.mkfs(c), true
		case "mount":
			return b.mount(last(c.Args)), true
		case "umount":
			return b.umount(last(c.Args)), true
		case "apt-get":
			// Only `install` is the disk box's, but not the graphics card's; update, simulations and upgrades belong to the apt handler behind it
			// (answering them here hid the pending updates on the example box).
			if len(c.Args) > 0 && c.Args[0] == "install" && !strings.Contains(c.Line(), "nvidia") {
				b.smartInstalled = true
				return hostexec.Answer{Stdout: "done\n"}, true
			}
			return hostexec.Answer{}, false
		}
		return hostexec.Answer{}, false
	})
}

func last(a []string) string {
	if len(a) == 0 {
		return ""
	}
	return a[len(a)-1]
}

func (b *DiskBox) disk(path string) *fakeDisk {
	for _, d := range b.disks {
		if path == "/dev/"+d.name {
			return d
		}
	}
	return nil
}

func (b *DiskBox) part(path string) *fakePart {
	for _, d := range b.disks {
		for _, p := range d.parts {
			if path == "/dev/"+p.name {
				return p
			}
		}
	}
	return nil
}

// busy says whether a partition of a NAS disk is held by a running array, as the kernel holds it.
func (d *fakeDisk) busy(p *fakePart) bool {
	return d.nas != nil && d.nas.running[nasArrays[strings.TrimPrefix(p.name, d.name)]]
}

func (b *DiskBox) wipe(path string) hostexec.Answer {
	busy := hostexec.Answer{ExitCode: 1, Stderr: "wipefs: error: " + path + ": probing initialization failed: Device or resource busy\n"}
	if d := b.disk(path); d != nil {
		for _, p := range d.parts {
			if d.busy(p) {
				return busy
			}
		}
		d.parts = nil
		return hostexec.Answer{}
	}
	for _, d := range b.disks {
		for i, p := range d.parts {
			if path == "/dev/"+p.name {
				if d.busy(p) {
					return busy
				}
				d.parts = append(d.parts[:i:i], d.parts[i+1:]...)
				return hostexec.Answer{}
			}
		}
	}
	return hostexec.Answer{}
}

// nasDisk finds the disk whose array is md.
func (b *DiskBox) nasDisk(md string) *fakeDisk {
	for _, d := range b.disks {
		if d.nas != nil {
			if _, ok := d.nas.running[md]; ok {
				return d
			}
		}
	}
	return nil
}

func (b *DiskBox) mdadmStop(path string) hostexec.Answer {
	md := strings.TrimPrefix(path, "/dev/")
	d := b.nasDisk(md)
	if d == nil || !d.nas.running[md] {
		return hostexec.Answer{ExitCode: 1, Stderr: "mdadm: error opening " + path + ": No such file or directory\n"}
	}
	if md == "md126" && d.nas.vgActive {
		return hostexec.Answer{ExitCode: 1, Stderr: "mdadm: Cannot get exclusive access to " + path + ":Perhaps a running process, mounted filesystem or member of an array?\n"}
	}
	d.nas.running[md] = false
	return hostexec.Answer{Stdout: "mdadm: stopped " + path + "\n"}
}

func (b *DiskBox) vgchange(group string) hostexec.Answer {
	for _, d := range b.disks {
		if d.nas != nil && group == "vg1" {
			d.nas.vgActive = false
			return hostexec.Answer{Stdout: "  0 logical volume(s) in volume group \"vg1\" now active\n"}
		}
	}
	return hostexec.Answer{ExitCode: 5, Stderr: "  Volume group \"" + group + "\" not found\n"}
}

func (b *DiskBox) parted(args []string) hostexec.Answer {
	d := b.disk(args[1])
	if d == nil {
		return hostexec.Answer{ExitCode: 1, Stderr: "Error: Could not stat device " + args[1] + " - No such file or directory.\n"}
	}
	name := d.name + "1"
	if d.tran == "nvme" {
		name = d.name + "p1"
	}
	d.parts = []*fakePart{{name: name, size: d.size - 2<<20}}
	return hostexec.Answer{}
}

func (b *DiskBox) mkfs(c hostexec.Cmd) hostexec.Answer {
	p := b.part(last(c.Args))
	if p == nil {
		return hostexec.Answer{ExitCode: 1, Stderr: "mkfs: " + last(c.Args) + ": No such file or directory\n"}
	}
	p.fs = strings.TrimPrefix(c.Name, "mkfs.")
	for i, a := range c.Args {
		if a == "-L" && i+1 < len(c.Args) {
			p.label = c.Args[i+1]
		}
	}
	b.next++
	p.uuid = fmt.Sprintf("00000000-0000-4000-8000-%012d", b.next)
	return hostexec.Answer{Stdout: "Creating filesystem… done\n"}
}

// fstabUUID finds the UUID Yard's fstab block mounts at mount.
func (b *DiskBox) fstabUUID(mount string) string {
	if b.files == nil {
		return ""
	}
	raw, err := b.files("/etc/fstab")
	if err != nil {
		return ""
	}
	for _, e := range disks.BlockEntries(raw) {
		if e.Mount == mount {
			return e.UUID
		}
	}
	return ""
}

// fstabBound says Yard's block binds /srv/yard/apps from a folder. The example box keeps no mount table for the bind: mounting it
// succeeds whenever the line is there, unmounting it always does, and nothing else changes.
func (b *DiskBox) fstabBound() bool {
	if b.files == nil {
		return false
	}
	raw, err := b.files("/etc/fstab")
	return err == nil && disks.BlockBind(raw) != nil
}

func (b *DiskBox) mount(mount string) hostexec.Answer {
	if mount == disks.AppsDir {
		if !b.fstabBound() {
			return hostexec.Answer{ExitCode: 32, Stderr: "mount: " + mount + ": can't find in /etc/fstab.\n"}
		}
		return hostexec.Answer{}
	}
	uuid := b.fstabUUID(mount)
	if uuid == "" {
		return hostexec.Answer{ExitCode: 32, Stderr: "mount: " + mount + ": can't find in /etc/fstab.\n"}
	}
	for _, d := range b.disks {
		for _, p := range d.parts {
			if p.uuid == uuid {
				if len(p.mounts) > 0 {
					return hostexec.Answer{ExitCode: 32, Stderr: "mount: " + mount + ": already mounted.\n"}
				}
				p.mounts = []string{mount}
				return hostexec.Answer{}
			}
		}
	}
	return hostexec.Answer{ExitCode: 32, Stderr: "mount: " + mount + ": special device UUID=" + uuid + " does not exist.\n"}
}

func (b *DiskBox) umount(mount string) hostexec.Answer {
	if mount == disks.AppsDir {
		return hostexec.Answer{}
	}
	for _, d := range b.disks {
		for _, p := range d.parts {
			for i, m := range p.mounts {
				if m == mount {
					p.mounts = append(p.mounts[:i:i], p.mounts[i+1:]...)
					return hostexec.Answer{}
				}
			}
		}
	}
	return hostexec.Answer{ExitCode: 32, Stderr: "umount: " + mount + ": not mounted.\n"}
}

// lsblk renders the state in the typed JSON of util-linux 2.37+.
func (b *DiskBox) lsblk() string {
	type dev = map[string]any
	mps := func(m []string) []any {
		if len(m) == 0 {
			return []any{nil}
		}
		out := make([]any, len(m))
		for i, s := range m {
			out[i] = s
		}
		return out
	}
	nullable := func(s string) any {
		if s == "" {
			return nil
		}
		return s
	}
	out := []dev{{"name": "loop0", "path": "/dev/loop0", "type": "loop", "size": 77365248, "model": nil, "serial": nil, "tran": nil, "rota": false,
		"fstype": "squashfs", "uuid": nil, "label": nil, "mountpoints": []any{"/snap/core22/1621"}}}
	for _, d := range b.disks {
		node := dev{"name": d.name, "path": "/dev/" + d.name, "type": "disk", "size": d.size, "model": d.model, "serial": d.serial,
			"tran": d.tran, "rota": d.rota, "fstype": nil, "uuid": nil, "label": nil, "mountpoints": []any{nil}}
		var kids []dev
		for _, p := range d.parts {
			kid := dev{"name": p.name, "path": "/dev/" + p.name, "type": "part", "size": p.size, "model": nil, "serial": nil,
				"tran": nullable(d.tran), "rota": d.rota, "fstype": nullable(p.fs), "uuid": nullable(p.uuid), "label": nullable(p.label), "mountpoints": mps(p.mounts)}
			if md := nasArrays[strings.TrimPrefix(p.name, d.name)]; d.nas != nil && d.nas.running[md] {
				kid["children"] = []dev{d.nasArray(md, p.size)}
			}
			kids = append(kids, kid)
		}
		if kids != nil {
			node["children"] = kids
		}
		out = append(out, node)
	}
	raw, _ := json.Marshal(map[string]any{"blockdevices": out})
	return string(raw)
}

// nasArray renders an assembled array of the NAS disk; the big one carries the LVM group's two logical volumes while it is active.
func (d *fakeDisk) nasArray(md string, size uint64) map[string]any {
	node := map[string]any{"name": md, "path": "/dev/" + md, "type": "raid1", "size": size, "model": nil, "serial": nil, "tran": nil, "rota": d.rota,
		"fstype": "btrfs", "uuid": nil, "label": nil, "mountpoints": []any{nil}}
	switch md {
	case "md127":
		node["fstype"] = "swap"
	case "md126":
		node["fstype"] = "LVM2_member"
		if d.nas.vgActive {
			lv := func(name string, size uint64, fs any) map[string]any {
				return map[string]any{"name": name, "path": "/dev/mapper/" + name, "type": "lvm", "size": size, "model": nil, "serial": nil, "tran": nil, "rota": d.rota,
					"fstype": fs, "uuid": nil, "label": nil, "mountpoints": []any{nil}}
			}
			node["children"] = []map[string]any{lv("vg1-syno_vg_reserved_area", 12<<20, nil), lv("vg1-volume_1", size-12<<20, "btrfs")}
		}
	}
	return node
}

// smartctl answers `-j -a [-d sat] path` and `-t kind [-d sat] path`.
func (b *DiskBox) smartctl(args []string) (hostexec.Answer, bool) {
	if !b.smartInstalled {
		return hostexec.Answer{ExitCode: 127, Stderr: "nsenter: failed to execute /usr/sbin/smartctl: No such file or directory\n"}, true
	}
	d := b.disk(last(args))
	if d == nil {
		return hostexec.Answer{ExitCode: 2, Stdout: `{"smartctl":{"exit_status":2,"messages":[{"string":"Smartctl open device: failed: No such device","severity":"error"}]}}`}, true
	}
	sat := false
	for _, a := range args {
		if a == "sat" {
			sat = true
		}
	}
	if len(args) > 0 && args[0] == "-t" {
		d.tests = append(d.tests, fakeTest{kind: args[1], start: b.now()})
		return hostexec.Answer{Stdout: `{"smartctl":{"exit_status":0}}`}, true
	}
	if d.asleep && slices.Contains(args, "standby") {
		return hostexec.Answer{ExitCode: 2, Stdout: `{"smartctl":{"exit_status":2,"messages":[{"string":"Device is in STANDBY mode, exit(2)","severity":"information"}]},"device":{"type":"sat","protocol":"ATA"}}`}, true
	}
	if d.tran == "usb" && !sat {
		return hostexec.Answer{ExitCode: 1, Stdout: `{"smartctl":{"exit_status":1,"messages":[{"string":"` + "/dev/" + d.name +
			`: Unknown USB bridge [0x1058:0x25a3 (0x1030)]","severity":"error"},{"string":"Please specify device type with the -d option.","severity":"information"}]},"device":{"type":"scsi","protocol":"SCSI"}}`}, true
	}
	return hostexec.Answer{Stdout: b.smartJSON(d)}, true
}

func (b *DiskBox) smartJSON(d *fakeDisk) string {
	doc := map[string]any{
		"smartctl":                          map[string]any{"exit_status": 0},
		"model_name":                        d.model,
		"serial_number":                     d.serial,
		"smart_support":                     map[string]any{"available": true, "enabled": true},
		"smart_status":                      map[string]any{"passed": true},
		"temperature":                       map[string]any{"current": d.temp},
		"power_on_time":                     map[string]any{"hours": d.hours},
		"rotation_rate":                     map[bool]int{true: 5400, false: 0}[d.rota],
		"user_capacity":                     map[string]any{"bytes": d.size},
		"device":                            map[string]any{"type": "sat", "protocol": "ATA"},
		"ata_smart_data":                    map[string]any{"self_test": map[string]any{"status": map[string]any{"value": 0}}},
		"nvme_smart_health_information_log": nil,
	}
	now := b.now()
	var log []map[string]any
	running := false
	for i := len(d.tests) - 1; i >= 0; i-- {
		t := &d.tests[i]
		span := 2 * time.Minute
		name := "Short offline"
		if t.kind == "long" {
			span, name = 6*time.Minute, "Extended offline"
		}
		if now.Sub(t.start) < span {
			running = true
			doc["ata_smart_data"] = map[string]any{"self_test": map[string]any{"status": map[string]any{"value": 249, "remaining_percent": 100 - int(100*now.Sub(t.start)/span)}}}
			continue
		}
		log = append(log, map[string]any{"type": map[string]any{"string": name}, "status": map[string]any{"string": "Completed without error", "passed": true}, "lifetime_hours": d.hours})
	}
	_ = running
	log = append(log, map[string]any{"type": map[string]any{"string": "Short offline"}, "status": map[string]any{"string": "Completed without error", "passed": true}, "lifetime_hours": d.hours - 12})
	doc["ata_smart_self_test_log"] = map[string]any{"standard": map[string]any{"table": log}}
	if d.nvme {
		doc["device"] = map[string]any{"type": "nvme", "protocol": "NVMe"}
		doc["nvme_smart_health_information_log"] = map[string]any{"critical_warning": 0, "temperature": d.temp, "available_spare": 100, "available_spare_threshold": 10,
			"percentage_used": d.wear, "power_on_hours": d.hours, "unsafe_shutdowns": 17, "media_errors": 0}
	} else {
		delete(doc, "nvme_smart_health_information_log")
		attrs := []map[string]any{
			{"id": 5, "raw": map[string]any{"value": d.reallocated}},
			{"id": 197, "raw": map[string]any{"value": 0}},
			{"id": 198, "raw": map[string]any{"value": 0}},
			{"id": 199, "raw": map[string]any{"value": d.crc}},
		}
		doc["ata_smart_attributes"] = map[string]any{"table": attrs}
	}
	raw, _ := json.Marshal(doc)
	return string(raw)
}

// RemoveSmartmontools makes smartctl vanish, as on a host that never installed smartmontools; `apt-get install` brings it back.
func (b *DiskBox) RemoveSmartmontools() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.smartInstalled = false
}

// SetAsleep puts a disk (by serial) into standby or wakes it. A sleeping disk answers `smartctl -n standby` with
// exit status 2 and no data, as a real one does.
func (b *DiskBox) SetAsleep(serial string, asleep bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, d := range b.disks {
		if d.serial == serial {
			d.asleep = asleep
		}
	}
}

// Mounted is a filesystem mounted on the box.
type Mounted struct {
	Mount, Device, FS string
	Size              uint64
}

// MountedData lists the data filesystems under /mnt that a person made or mounted since the box started (the ones the
// box began with are measured by the example metrics), so a disk set up in the first run is counted like the others.
func (b *DiskBox) MountedData() []Mounted {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []Mounted
	for _, d := range b.disks {
		for _, p := range d.parts {
			for _, m := range p.mounts {
				if strings.HasPrefix(m, "/mnt/") && p.uuid != UUIDData1 && p.uuid != UUIDData2 && p.uuid != UUIDBackup {
					out = append(out, Mounted{Mount: m, Device: "/dev/" + p.name, FS: p.fs, Size: p.size})
				}
			}
		}
	}
	return out
}
