// @file suggest.go
// @description What Yard suggests a disk is for: apps (databases and app state), files (media, downloads, documents), both, or backups, from what lsblk shows. Pure: no I/O, so golden tests pin it. The person always decides; this is the default the screens preselect and the one sentence they show beside it.
// Used by: View (disks list and detail), internal/firstrun's disks step through the API.
package disks

import (
	"regexp"
	"strings"
)

// Uses of a disk, as stored in disks.use.
const (
	UseApps  = "apps"
	UseFiles = "files"
	// UseBackup appears only in a Suggestion, never in a record: a backup disk has role "backup" instead.
	UseBackup = "backup"
)

// Suggestion is what Yard proposes for one disk.
type Suggestion struct {
	// Use is a subset of apps and files; empty when Backup is set.
	Use []string
	// Backup: the disk is best used to receive backups (role backup), not for apps or files.
	Backup bool
	// Hint is one plain sentence for the screen.
	Hint string
}

// Values is Use as the API returns it: ["backup"] for a backup suggestion.
func (s Suggestion) Values() []string {
	if s.Backup {
		return []string{UseBackup}
	}
	return append([]string{}, s.Use...)
}

// WithApps makes sure the suggestion includes apps: the system disk always holds Yard's own state and the apps', so it is always an Apps disk.
func (s Suggestion) WithApps() Suggestion {
	if s.Backup || contains(s.Use, UseApps) {
		return s
	}
	s.Use = append([]string{UseApps}, s.Use...)
	return s
}

var virtioName = regexp.MustCompile(`^vd[a-z]+$`)

// virtualModels are substrings (upper case) of the model strings hypervisors give their disks.
var virtualModels = []string{"QEMU", "VIRTUAL DISK", "VMWARE", "MSFT"}

func isVirtual(d Device) bool {
	if virtioName.MatchString(d.Name) {
		return true
	}
	m := strings.ToUpper(d.Model)
	for _, v := range virtualModels {
		if strings.Contains(m, v) {
			return true
		}
	}
	return false
}

func isNVMe(d Device) bool { return d.Transport == "nvme" || strings.HasPrefix(d.Name, "nvme") }

// SuggestUse proposes a use for d among all, the box's physical disks (d included). First matching rule wins.
func SuggestUse(d Device, all []Device) Suggestion {
	if d.Transport == "usb" {
		return Suggestion{Backup: true, Hint: "Removable. Best for backups."}
	}
	internal, nvme := 0, false
	for _, o := range all {
		if o.Transport == "usb" {
			continue
		}
		internal++
		nvme = nvme || isNVMe(o)
	}
	switch {
	case internal <= 1:
		return Suggestion{Use: []string{UseApps, UseFiles}, Hint: "Everything lives here. Add a disk later and Yard can move the files over."}
	case isVirtual(d):
		return Suggestion{Use: []string{UseApps}, Hint: "A virtual disk: its speed is the host's. Pass a whole disk or its controller through to give Yard health readings."}
	case isNVMe(d):
		return Suggestion{Use: []string{UseApps}, Hint: "Fast. Best for app databases."}
	case d.Rotational:
		return Suggestion{Use: []string{UseFiles}, Hint: "Large and slower. Best for media, downloads and backups of files."}
	case nvme:
		return Suggestion{Use: []string{UseFiles}, Hint: "Fast enough for anything. Good for files when an NVMe holds the apps."}
	}
	return Suggestion{Use: []string{UseApps, UseFiles}, Hint: "Fast enough for anything. Good for files when an NVMe holds the apps."}
}
