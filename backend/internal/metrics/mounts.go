// @file mounts.go
// @description Parses the host's mount table (/proc/1/mounts) and keeps the filesystems that hold data, for storage usage.
//
// The table is PID 1's, so it lists the host's mounts as the host sees them, not Yard's container mounts. What is left
// after filtering is statfs'ed through /host<mount> (statfs_linux.go).
package metrics

import (
	"bufio"
	"bytes"
	"sort"
	"strconv"
	"strings"
)

// Mount is one line of a mounts file.
type Mount struct {
	Device string
	Point  string
	FSType string
}

// ParseMounts parses /proc/<pid>/mounts. Spaces and other special characters in paths are octal escapes (\040).
func ParseMounts(data []byte) []Mount {
	var out []Mount
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024) // overlay lines with many layers are long
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 3 {
			continue
		}
		out = append(out, Mount{Device: unescapeMount(f[0]), Point: unescapeMount(f[1]), FSType: f[2]})
	}
	return out
}

func unescapeMount(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// dataFSTypes are the filesystems that hold a person's data on a block device. An allowlist rather than a list of
// pseudo filesystems: proc, tmpfs, overlay (Docker's and Yard's own), squashfs (snaps), 9p, nsfs and the rest never
// show up as storage. Network filesystems are another box's storage, and mergerfs pools would count their disks twice.
var dataFSTypes = map[string]bool{
	"ext2": true, "ext3": true, "ext4": true, "xfs": true, "btrfs": true, "zfs": true, "f2fs": true, "bcachefs": true,
	"jfs": true, "vfat": true, "exfat": true, "ntfs": true, "ntfs3": true, "fuseblk": true,
}

// skippedPrefixes are places where data filesystems are mounted for the system's own use, not for storage.
var skippedPrefixes = []string{"/boot", "/proc", "/sys", "/dev", "/run", "/snap", "/var/lib/docker", "/var/snap", "/mnt/wsl"}

// DataFilesystems keeps the mounts that hold data, once per filesystem. A device mounted twice (bind mounts, btrfs
// subvolumes) keeps its shortest mount point; ZFS datasets share their pool's space, so a pool counts once.
func DataFilesystems(mounts []Mount) []Mount {
	byKey := map[string]Mount{}
	for _, m := range mounts {
		if !dataFSTypes[m.FSType] || skipped(m.Point) {
			continue
		}
		key := m.Device
		if m.FSType == "zfs" {
			key, _, _ = strings.Cut(m.Device, "/")
		}
		if old, ok := byKey[key]; !ok || len(m.Point) < len(old.Point) {
			byKey[key] = m
		}
	}
	out := make([]Mount, 0, len(byKey))
	for _, m := range byKey {
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Point < out[j].Point })
	return out
}

func skipped(point string) bool {
	for _, p := range skippedPrefixes {
		if point == p || strings.HasPrefix(point, p+"/") {
			return true
		}
	}
	return false
}
