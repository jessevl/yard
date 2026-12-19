// @file lsblk.go
// @description The block device inventory: runs lsblk through hostexec and parses its JSON into devices.
// Used by: internal/disks (inventory, setup of new disks), the Disks screen.
//
// lsblk 2.33 and later print typed JSON (numbers, booleans, null); older versions print every value as a string.
// The flexible types below accept both, so a field that changes type never breaks the inventory.
package disks

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"yard/internal/hostexec"
)

// lsblkArgs are the exact arguments Yard runs lsblk with. Tests assert them through the fake runner.
var lsblkArgs = []string{
	"--json", "--bytes", "--tree",
	"--output", "NAME,PATH,TYPE,SIZE,MODEL,SERIAL,TRAN,ROTA,FSTYPE,UUID,LABEL,MOUNTPOINTS",
}

// LsblkArgs returns a copy of lsblkArgs, so the fake host (internal/fakehost) answers the exact command Yard runs.
func LsblkArgs() []string { return append([]string(nil), lsblkArgs...) }

// Device is one block device: a disk, or a partition in Children.
type Device struct {
	Name        string
	Path        string
	Type        string // disk, part, loop, rom, lvm, crypt…
	Size        uint64 // bytes
	Model       string
	Serial      string
	Transport   string // sata, nvme, usb…; empty for partitions
	Rotational  bool
	FSType      string
	UUID        string
	Label       string
	Mountpoints []string
	Children    []Device
}

// Kind is how the Disks screen labels the device: NVMe, USB, HDD or SSD.
func (d Device) Kind() string {
	switch {
	case d.Transport == "nvme" || strings.HasPrefix(d.Name, "nvme"):
		return "NVMe"
	case d.Transport == "usb":
		return "USB"
	case d.Rotational:
		return "HDD"
	default:
		return "SSD"
	}
}

// Inventory lists the host's block devices.
func Inventory(ctx context.Context, r hostexec.Runner, actor string) ([]Device, error) {
	res, err := r.Run(ctx, hostexec.Cmd{Name: "lsblk", Args: lsblkArgs, Actor: actor})
	if err != nil {
		return nil, fmt.Errorf("list block devices: %w", err)
	}
	devs, err := ParseLsblk(res.Stdout)
	if err != nil {
		return nil, fmt.Errorf("list block devices: %w", err)
	}
	return devs, nil
}

// notADisk matches the kernel names of block devices that lsblk types as "disk" but nobody keeps files on: memory, loop
// and floppy devices, and the small boot and key areas of an eMMC chip.
var notADisk = regexp.MustCompile(`^(zram|ram|loop|fd)[0-9]+$|^mmcblk[0-9]+(boot[0-9]+|rpmb)$`)

// PhysicalDisks keeps whole disks that can hold data: no loop, RAM, zram, floppy or optical devices, nothing empty, and
// no image a hypervisor attached (see attachedImage).
func PhysicalDisks(devs []Device) []Device {
	var out []Device
	for _, d := range devs {
		if d.Type != "disk" || d.Size == 0 || notADisk.MatchString(d.Name) || attachedImage(d) {
			continue
		}
		out = append(out, d)
	}
	return out
}

// seedLabels are the labels cloud-init looks for on the small drive that carries a virtual server's first settings.
var seedLabels = []string{"cidata", "config-2"}

// attachedImage tells a read-only CD image or a cloud-init drive that a hypervisor attached as an ordinary disk. Counting
// one as a disk would offer it for files and take the system disk for a server with several disks. A USB stick that
// holds an installer is a real disk: erasing it makes it useful again.
func attachedImage(d Device) bool {
	if d.Transport == "usb" {
		return false
	}
	if d.FSType == "iso9660" {
		return true
	}
	for _, l := range seedLabels {
		if strings.EqualFold(d.Label, l) {
			return true
		}
	}
	return false
}

// PhysicalDisksOrLoop is PhysicalDisks, plus loop devices that carry something other than a snap (squashfs), for the VM suite where
// the disks are sparse files.
func PhysicalDisksOrLoop(devs []Device) []Device {
	out := PhysicalDisks(devs)
	for _, d := range devs {
		if d.Type == "loop" && d.Size > 0 && d.FSType != "squashfs" {
			out = append(out, d)
		}
	}
	return out
}

// ParseLsblk parses `lsblk --json --bytes --tree` output.
func ParseLsblk(data []byte) ([]Device, error) {
	var doc struct {
		Blockdevices []rawDevice `json:"blockdevices"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("parse lsblk output: %w", err)
	}
	out := make([]Device, 0, len(doc.Blockdevices))
	for _, r := range doc.Blockdevices {
		out = append(out, r.device())
	}
	return out, nil
}

type rawDevice struct {
	Name        flexString   `json:"name"`
	Path        flexString   `json:"path"`
	Type        flexString   `json:"type"`
	Size        flexUint     `json:"size"`
	Model       flexString   `json:"model"`
	Serial      flexString   `json:"serial"`
	Tran        flexString   `json:"tran"`
	Rota        flexBool     `json:"rota"`
	FSType      flexString   `json:"fstype"`
	UUID        flexString   `json:"uuid"`
	Label       flexString   `json:"label"`
	Mountpoints []flexString `json:"mountpoints"`
	Children    []rawDevice  `json:"children"`
}

func (r rawDevice) device() Device {
	d := Device{
		Name:       string(r.Name),
		Path:       string(r.Path),
		Type:       string(r.Type),
		Size:       uint64(r.Size),
		Model:      strings.TrimSpace(string(r.Model)),
		Serial:     strings.TrimSpace(string(r.Serial)),
		Transport:  string(r.Tran),
		Rotational: bool(r.Rota),
		FSType:     string(r.FSType),
		UUID:       string(r.UUID),
		Label:      string(r.Label),
	}
	for _, m := range r.Mountpoints {
		if m != "" {
			d.Mountpoints = append(d.Mountpoints, string(m))
		}
	}
	for _, c := range r.Children {
		d.Children = append(d.Children, c.device())
	}
	return d
}

// flexString accepts a string or null.
type flexString string

func (s *flexString) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		*s = ""
		return nil
	}
	var v string
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	*s = flexString(v)
	return nil
}

// flexUint accepts a number, a numeric string, or null.
type flexUint uint64

func (u *flexUint) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "null" || s == "" {
		*u = 0
		return nil
	}
	v, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return fmt.Errorf("size %q: %w", s, err)
	}
	*u = flexUint(v)
	return nil
}

// flexBool accepts true/false, "1"/"0", or null.
type flexBool bool

func (f *flexBool) UnmarshalJSON(b []byte) error {
	switch strings.Trim(string(b), `"`) {
	case "true", "1":
		*f = true
	case "false", "0", "null", "":
		*f = false
	default:
		return fmt.Errorf("boolean %s", b)
	}
	return nil
}
