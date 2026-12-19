// @file fstab.go
// @description The fstab lines for Yard's disks: one line per disk, by UUID, with nofail so a missing disk never stops the boot, and a reader for what Yard's marked block holds now.
// Used by: internal/disks (setup, mount, eject), through hostfs.SetBlock which owns the "# BEGIN yard" block markers.
//
// Pure functions only: the file is edited by hostfs, which never touches a line outside the block.
package disks

import (
	"bufio"
	"bytes"
	"fmt"
	"sort"
	"strings"

	"yard/internal/hostfs"
)

// FstabPath is the host file Yard keeps a marked block in.
const FstabPath = "/etc/fstab"

// FstabEntry is one disk Yard mounts at boot.
type FstabEntry struct {
	UUID  string
	Mount string
	FS    string
}

// mountOptions: nofail lets the boot go on without the disk; the device timeout keeps a missing disk from holding it
// up for the default 90 seconds. noatime saves a write on every read of a media library.
const mountOptions = "defaults,noatime,nofail,x-systemd.device-timeout=10s"

// FstabLine renders one entry. ext4 is checked after a crash on its own; XFS has no fsck, so its pass is 0.
func FstabLine(e FstabEntry) string {
	pass := 2
	if e.FS == "xfs" || e.FS == "btrfs" {
		pass = 0
	}
	return fmt.Sprintf("UUID=%s %s %s %s 0 %d", e.UUID, e.Mount, e.FS, mountOptions, pass)
}

// FstabBlock renders the body of Yard's block for the given disks, sorted by mount point so the file does not
// reshuffle when the order of records changes.
func FstabBlock(entries []FstabEntry) []string {
	sorted := append([]FstabEntry(nil), entries...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Mount < sorted[j].Mount })
	lines := make([]string, 0, len(sorted))
	for _, e := range sorted {
		lines = append(lines, FstabLine(e))
	}
	return lines
}

// AppsDir is where Yard keeps its apps on the host and in its own container; an Apps disk is bound onto it.
// AppsFolder is the folder on that disk the bind takes its content from.
const (
	AppsDir    = "/srv/yard/apps"
	AppsFolder = "yard-apps"
)

// Bind is the bind mount of the box-wide Apps disk: <Mount>/yard-apps onto /srv/yard/apps. The line names the disk's mount
// in x-systemd.requires-mounts-for so systemd mounts the disk first at boot, and nofail keeps a missing disk from stopping it.
type Bind struct {
	// Mount is the disk's mount point (/mnt/fast); Source is the folder on it that is bound.
	Mount, Source string
}

// BindOf is the bind of the Apps disk mounted at mount.
func BindOf(mount string) Bind {
	mount = strings.TrimSuffix(mount, "/")
	return Bind{Mount: mount, Source: mount + "/" + AppsFolder}
}

// BindLine renders the bind's fstab line.
func BindLine(b Bind) string {
	return fmt.Sprintf("%s %s none bind,nofail,x-systemd.requires-mounts-for=%s 0 0", b.Source, AppsDir, b.Mount)
}

// FstabBlockWith renders the body of Yard's block: the disks (sorted by mount point), then the Apps bind if there is one.
func FstabBlockWith(entries []FstabEntry, bind *Bind) []string {
	lines := FstabBlock(entries)
	if bind != nil {
		lines = append(lines, BindLine(*bind))
	}
	return lines
}

// BlockBind reads the Apps bind inside Yard's block of an fstab, or nil. Only a line that binds onto /srv/yard/apps counts.
func BlockBind(content []byte) *Bind {
	in := false
	sc := bufio.NewScanner(bytes.NewReader(content))
	for sc.Scan() {
		t := strings.TrimSpace(sc.Text())
		switch {
		case t == hostfs.BeginMarker:
			in = true
		case t == hostfs.EndMarker:
			in = false
		case in && t != "" && !strings.HasPrefix(t, "#"):
			f := strings.Fields(t)
			if len(f) >= 4 && f[1] == AppsDir && f[2] == "none" && strings.Contains(","+f[3]+",", ",bind,") {
				src := strings.TrimSuffix(f[0], "/")
				return &Bind{Source: src, Mount: strings.TrimSuffix(src, "/"+AppsFolder)}
			}
		}
	}
	return nil
}

// BlockEntries reads the entries inside Yard's block of an fstab. Lines outside the block are not Yard's and are
// ignored. A line that doesn't have the six fields is skipped.
func BlockEntries(content []byte) []FstabEntry {
	var out []FstabEntry
	in := false
	sc := bufio.NewScanner(bytes.NewReader(content))
	for sc.Scan() {
		t := strings.TrimSpace(sc.Text())
		switch {
		case t == hostfs.BeginMarker:
			in = true
		case t == hostfs.EndMarker:
			in = false
		case in && t != "" && !strings.HasPrefix(t, "#"):
			f := strings.Fields(t)
			if len(f) >= 3 && strings.HasPrefix(f[0], "UUID=") {
				out = append(out, FstabEntry{UUID: strings.TrimPrefix(f[0], "UUID="), Mount: f[1], FS: f[2]})
			}
		}
	}
	return out
}
