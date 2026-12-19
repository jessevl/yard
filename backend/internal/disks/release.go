// @file release.go
// @description What the kernel assembled on a disk someone chose to erase: the md RAID arrays built on its partitions and the LVM groups on the disk or on those arrays, read from the lsblk tree Yard already has. Pure functions: no I/O, so golden lsblk files pin them. Also the refusals (in use, swap, an open encrypted mapping, a set that spans another disk) and the plain-words summary.
// Used by: setup.go (EraseToken, Setup, format) and View (the release field the screens read).
//
// Ubuntu assembles a used NAS disk's arrays and activates its LVM group at once, so wiping the partitions fails with "device busy".
// Releasing means `vgchange -an <group>` for each group, then `mdadm --stop /dev/mdN` for each array; the wipe then clears the members' signatures.
package disks

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// ReleasePlan is what erasing a disk releases first. The zero value means nothing to release.
type ReleasePlan struct {
	// Arrays are the md devices (/dev/md126), leaf first: an array built on another array stops first.
	Arrays []string
	// Groups are the LVM volume group names, to deactivate before the arrays stop.
	Groups []string
	// GroupBytes is the size of the logical volumes in the groups.
	GroupBytes uint64
}

// Empty is true when nothing needs releasing.
func (p ReleasePlan) Empty() bool { return len(p.Arrays) == 0 && len(p.Groups) == 0 }

// Names are the arrays and groups, for the confirm store.
func (p ReleasePlan) Names() []string { return append(append([]string{}, p.Arrays...), p.Groups...) }

// ReleaseInfo is the plan as the API shows it to the screens.
type ReleaseInfo struct {
	// Arrays are the md names (md126); Groups the LVM group names.
	Arrays     []string `json:"arrays"`
	Groups     []string `json:"groups"`
	GroupBytes uint64   `json:"groupBytes"`
	// Blocker is why the disk cannot be erased now, in plain words; empty when it can.
	Blocker string `json:"blocker"`
}

var mdPath = regexp.MustCompile(`^/dev/md[0-9]+$`)

func isArray(x Device) bool {
	return strings.HasPrefix(x.Type, "raid") || x.Type == "linear" || mdPath.MatchString(x.Path)
}

// walk calls fn for d and everything under it, children before parents.
func walk(d Device, fn func(Device)) {
	for _, c := range d.Children {
		walk(c, fn)
	}
	fn(d)
}

// VGOfMapperName returns the volume group of a device-mapper name. LVM joins the group and the logical volume with a hyphen and
// doubles every hyphen inside either name, so "ubuntu--vg-ubuntu--lv" is group "ubuntu-vg", volume "ubuntu-lv". The first single
// hyphen ends the group name (an LV's own suffixes such as "-real" come after it).
func VGOfMapperName(name string) (vg, lv string, ok bool) {
	var b strings.Builder
	for i := 0; i < len(name); i++ {
		if name[i] != '-' {
			b.WriteByte(name[i])
			continue
		}
		if i+1 < len(name) && name[i+1] == '-' {
			b.WriteByte('-')
			i++
			continue
		}
		if b.Len() == 0 || i+1 >= len(name) {
			return "", "", false
		}
		return b.String(), strings.ReplaceAll(name[i+1:], "--", "-"), true
	}
	return "", "", false
}

// otherDisks names the top-level devices other than d that carry a node matching pick.
func otherDisks(d Device, all []Device, match func(Device) bool) []string {
	var out []string
	for _, o := range all {
		if o.Path == d.Path {
			continue
		}
		found := false
		walk(o, func(x Device) { found = found || match(x) })
		if found {
			out = append(out, o.Name)
		}
	}
	sort.Strings(out)
	return out
}

// holds is true when d or something under it is the device at path.
func holds(d Device, path string) bool {
	found := false
	walk(d, func(x Device) { found = found || x.Path == path })
	return found
}

func detachAdvice(names []string) string {
	list := strings.Join(names, " and ")
	return fmt.Sprintf("Detach %s, or remove it from the set, first.", list)
}

// PlanRelease reads what must be released before d is erased, or the reason it must not be erased now: anything under the disk is
// mounted or is swap space, an encrypted mapping is open, or a RAID array or LVM group also lives on another disk (releasing it would
// break that disk too). all is every device of the last inventory; pvs is what LVM says (ReadPvs), which also shows a group that has
// no volume or whose volumes are all on other disks. A group that lives only on this disk is released even without a volume
// (`vgchange -an` is then a no-op and the wipe clears the signature), so the person is told about it. The system-disk check is the caller's and comes first.
func PlanRelease(d Device, all []Device, pvs []PV) (ReleasePlan, string) {
	var plan ReleasePlan
	var refuse string
	seenArray, seenGroup, seenLV := map[string]bool{}, map[string]bool{}, map[string]bool{}
	var arrays []Device
	groupDevs := map[string][]Device{}
	walk(d, func(x Device) {
		if refuse != "" {
			return
		}
		for _, m := range x.Mountpoints {
			if m == "[SWAP]" {
				refuse = fmt.Sprintf("%s is in use as swap space. Yard will not erase a disk while the system swaps to it; turn the swap off first.", x.Path)
				return
			}
		}
		switch {
		case x.Type == "crypt":
			refuse = fmt.Sprintf("This disk holds an encrypted storage that is open (%s). Close it first, then erase the disk.", x.Name)
		case isArray(x):
			if !seenArray[x.Path] {
				seenArray[x.Path] = true
				arrays = append(arrays, x)
			}
		case x.Type == "lvm":
			vg, _, ok := VGOfMapperName(x.Name)
			if !ok {
				refuse = fmt.Sprintf("Yard could not tell which LVM group %s belongs to, so it will not erase this disk.", x.Name)
				return
			}
			if !seenGroup[vg] {
				seenGroup[vg] = true
				plan.Groups = append(plan.Groups, vg)
			}
			if !seenLV[x.Path] {
				seenLV[x.Path] = true
				plan.GroupBytes += x.Size
				groupDevs[vg] = append(groupDevs[vg], x)
			}
		}
	})
	if refuse != "" {
		return ReleasePlan{}, refuse
	}
	for _, a := range arrays {
		if names := otherDisks(d, all, func(x Device) bool { return x.Path == a.Path }); len(names) > 0 {
			return ReleasePlan{}, fmt.Sprintf("The RAID array %s on this disk also uses the disk %s, so erasing this disk would break that disk too. %s", a.Name, strings.Join(names, " and "), detachAdvice(names))
		}
		plan.Arrays = append(plan.Arrays, a.Path)
	}
	// Groups LVM reports with a physical volume on this disk, whether or not they have a volume.
	for _, pv := range pvs {
		if pv.VG == "" || !seenGroup[pv.VG] && !holds(d, pv.Name) {
			continue
		}
		if !seenGroup[pv.VG] {
			seenGroup[pv.VG] = true
			plan.Groups = append(plan.Groups, pv.VG)
		}
	}
	for _, vg := range plan.Groups {
		match := func(x Device) bool {
			g, _, ok := VGOfMapperName(x.Name)
			if x.Type == "lvm" && ok && g == vg {
				return true
			}
			for _, pv := range pvs {
				if pv.VG == vg && pv.Name == x.Path {
					return true
				}
			}
			return false
		}
		if names := otherDisks(d, all, match); len(names) > 0 {
			return ReleasePlan{}, fmt.Sprintf("The LVM group %q on this disk also uses the disk %s, so erasing this disk would break that disk too. %s", vg, strings.Join(names, " and "), detachAdvice(names))
		}
	}
	return plan, ""
}

// Info is the plan as the screens read it; nil for a disk with nothing to release and nothing in the way.
func (p ReleasePlan) Info(blocker string) *ReleaseInfo {
	if p.Empty() && blocker == "" {
		return nil
	}
	info := &ReleaseInfo{Arrays: []string{}, Groups: append([]string{}, p.Groups...), GroupBytes: p.GroupBytes, Blocker: blocker}
	if info.Groups == nil {
		info.Groups = []string{}
	}
	for _, a := range p.Arrays {
		info.Arrays = append(info.Arrays, strings.TrimPrefix(a, "/dev/"))
	}
	return info
}
