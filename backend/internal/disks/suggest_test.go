// @file suggest_test.go
// @description Golden tests for SuggestUse: each case reads an lsblk fixture, takes its physical disks and checks what one of them is suggested.
package disks

import (
	"reflect"
	"testing"
)

func TestSuggestUse(t *testing.T) {
	const (
		single = "Everything lives here. Add a disk later and Yard can move the files over."
		fastOK = "Fast enough for anything. Good for files when an NVMe holds the apps."
	)
	cases := []struct {
		file, disk string
		values     []string
		hint       string
	}{
		{"lsblk-single.json", "nvme0n1", []string{"apps", "files"}, single},
		{"lsblk-qemu.json", "vda", []string{"apps"}, "A virtual disk: its speed is the host's. Pass a whole disk or its controller through to give Yard health readings."},
		{"lsblk-qemu.json", "sda", []string{"files"}, "Large and slower. Best for media, downloads and backups of files."},
		{"lsblk-mixed.json", "nvme0n1", []string{"apps"}, "Fast. Best for app databases."},
		{"lsblk-mixed.json", "sda", []string{"files"}, fastOK},
		{"lsblk-mixed.json", "sdb", []string{"files"}, "Large and slower. Best for media, downloads and backups of files."},
		{"lsblk-mixed.json", "sdc", []string{"backup"}, "Removable. Best for backups."},
		{"lsblk-sata-only.json", "sda", []string{"apps", "files"}, fastOK},
		{"lsblk-sata-only.json", "sdb", []string{"apps", "files"}, fastOK},
		{"lsblk-orchard.json", "nvme0n1", []string{"apps"}, "Fast. Best for app databases."},
		{"lsblk-orchard.json", "sdd", []string{"backup"}, "Removable. Best for backups."},
	}
	for _, c := range cases {
		devs, err := ParseLsblk(golden(t, c.file))
		if err != nil {
			t.Fatal(err)
		}
		all := PhysicalDisks(devs)
		d, ok := byName(all)[c.disk]
		if !ok {
			t.Fatalf("%s has no disk %s", c.file, c.disk)
		}
		got := SuggestUse(d, all)
		if !reflect.DeepEqual(got.Values(), c.values) || got.Hint != c.hint {
			t.Errorf("%s %s: %v %q, want %v %q", c.file, c.disk, got.Values(), got.Hint, c.values, c.hint)
		}
	}
}

func TestSuggestUseSystemDiskAlwaysHasApps(t *testing.T) {
	devs, _ := ParseLsblk(golden(t, "lsblk-sata-only.json"))
	all := PhysicalDisks(devs)
	if got := SuggestUse(byName(all)["sda"], all).WithApps().Values(); !reflect.DeepEqual(got, []string{"apps", "files"}) {
		t.Errorf("both: %v", got)
	}
	files := Suggestion{Use: []string{UseFiles}}
	if got := files.WithApps().Values(); !reflect.DeepEqual(got, []string{"apps", "files"}) {
		t.Errorf("files only: %v", got)
	}
	if got := (Suggestion{Backup: true}).WithApps(); !got.Backup || len(got.Use) != 0 {
		t.Errorf("backup: %+v", got)
	}
}

func TestSuggestUseVirtualModels(t *testing.T) {
	two := []Device{{Name: "sda", Transport: "sata"}, {Name: "sdb", Transport: "sata", Rotational: true}}
	for _, model := range []string{"Msft Virtual Disk", "VMware Virtual S", "QEMU HARDDISK", "qemu harddisk"} {
		d := Device{Name: "sda", Model: model, Transport: "sata"}
		if got := SuggestUse(d, []Device{d, two[1]}).Values(); !reflect.DeepEqual(got, []string{"apps"}) {
			t.Errorf("%s: %v", model, got)
		}
	}
}
