// @file lsblk_test.go
// @description Tests the lsblk parser on golden output (typed and legacy formats) and the inventory's exact command.
package disks

import (
	"context"
	"os"
	"reflect"
	"strings"
	"testing"

	"yard/internal/hostexec"
)

func golden(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func byName(devs []Device) map[string]Device {
	out := map[string]Device{}
	for _, d := range devs {
		out[d.Name] = d
	}
	return out
}

func TestParseTyped(t *testing.T) {
	devs, err := ParseLsblk(golden(t, "lsblk-orchard.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(devs) != 6 {
		t.Fatalf("got %d devices, want 6", len(devs))
	}
	d := byName(devs)

	sda := d["sda"]
	if sda.Size != 8001563222016 || !sda.Rotational || sda.Model != "WDC WD80EFZZ-68BTXN0" || sda.Kind() != "HDD" {
		t.Errorf("sda: %+v", sda)
	}
	if len(sda.Mountpoints) != 0 {
		t.Errorf("sda: a [null] mountpoint list must be empty, got %q", sda.Mountpoints)
	}
	if len(sda.Children) != 1 || sda.Children[0].Label != "data1" || !reflect.DeepEqual(sda.Children[0].Mountpoints, []string{"/mnt/data1"}) {
		t.Errorf("sda1: %+v", sda.Children)
	}

	if sdc := d["sdc"]; len(sdc.Children) != 0 || sdc.FSType != "" {
		t.Errorf("sdc should be blank: %+v", sdc)
	}
	if d["sdd"].Kind() != "USB" || d["nvme0n1"].Kind() != "NVMe" {
		t.Errorf("kinds: sdd %s, nvme0n1 %s", d["sdd"].Kind(), d["nvme0n1"].Kind())
	}
	root := d["nvme0n1"].Children[1]
	if !reflect.DeepEqual(root.Mountpoints, []string{"/var/snap/firefox/common/host-hunspell", "/"}) {
		t.Errorf("a partition can be mounted in several places: %q", root.Mountpoints)
	}
}

func TestParseLegacyStrings(t *testing.T) {
	devs, err := ParseLsblk(golden(t, "lsblk-legacy.json"))
	if err != nil {
		t.Fatal(err)
	}
	d := byName(devs)
	if d["sda"].Size != 4000787030016 || !d["sda"].Rotational || d["zram0"].Rotational {
		t.Fatalf("legacy values: sda %+v zram0 %+v", d["sda"], d["zram0"])
	}
}

func TestPhysicalDisks(t *testing.T) {
	devs, err := ParseLsblk(golden(t, "lsblk-orchard.json"))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, d := range PhysicalDisks(devs) {
		names = append(names, d.Name)
	}
	if want := []string{"sda", "sdb", "sdc", "sdd", "nvme0n1"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("physical disks %v, want %v", names, want)
	}

	legacy, _ := ParseLsblk(golden(t, "lsblk-legacy.json"))
	if got := PhysicalDisks(legacy); len(got) != 1 || got[0].Name != "sda" {
		t.Fatalf("zram must not count as a disk: %+v", got)
	}
}

// A virtual server from a cloud image: one real disk, beside the floppy drive and the cloud-init image the hypervisor adds.
func TestPhysicalDisksLeavesOutWhatAHypervisorAdds(t *testing.T) {
	devs, err := ParseLsblk(golden(t, "lsblk-cloud-image.json"))
	if err != nil {
		t.Fatal(err)
	}
	got := PhysicalDisks(devs)
	if len(got) != 1 || got[0].Name != "vda" {
		t.Fatalf("physical disks %+v, want only vda", got)
	}
	if use := SuggestUse(got[0], got).Values(); !reflect.DeepEqual(use, []string{"apps", "files"}) {
		t.Errorf("the only disk is suggested for %v", use)
	}
	for _, c := range []struct {
		d    Device
		kept bool
	}{
		{Device{Name: "sdb", Label: "CIDATA", FSType: "vfat"}, false},
		{Device{Name: "sdb", Label: "config-2", FSType: "vfat"}, false},
		{Device{Name: "mmcblk0boot0"}, false},
		{Device{Name: "mmcblk0"}, true},
		{Device{Name: "sdb", FSType: "iso9660", Transport: "usb"}, true}, // a stick with an installer can be erased
		{Device{Name: "sdb", Label: "photos", FSType: "ext4"}, true},
	} {
		c.d.Type, c.d.Size = "disk", 1<<30
		if got := len(PhysicalDisks([]Device{c.d})) == 1; got != c.kept {
			t.Errorf("%+v kept: %v, want %v", c.d, got, c.kept)
		}
	}
}

func TestParseRejectsGarbage(t *testing.T) {
	for _, in := range []string{"", "not json", `{"blockdevices":[{"size":"12x"}]}`, `{"blockdevices":[{"rota":"maybe"}]}`} {
		if _, err := ParseLsblk([]byte(in)); err == nil {
			t.Errorf("%q: expected an error", in)
		}
	}
}

func TestInventoryRunsExactCommand(t *testing.T) {
	f := hostexec.NewFake(hostexec.Options{})
	f.On(hostexec.Answer{Stdout: string(golden(t, "lsblk-orchard.json"))}, "lsblk", lsblkArgs...)

	devs, err := Inventory(context.Background(), f, "system")
	if err != nil {
		t.Fatal(err)
	}
	if len(devs) != 6 {
		t.Fatalf("got %d devices", len(devs))
	}
	calls := f.Calls()
	want := "lsblk --json --bytes --tree --output NAME,PATH,TYPE,SIZE,MODEL,SERIAL,TRAN,ROTA,FSTYPE,UUID,LABEL,MOUNTPOINTS"
	if len(calls) != 1 || calls[0].Line() != want || calls[0].Actor != "system" {
		t.Fatalf("calls %+v", calls)
	}
}

func TestInventoryWrapsErrors(t *testing.T) {
	f := hostexec.NewFake(hostexec.Options{})
	f.On(hostexec.Answer{Stderr: "lsblk: failed to access sysfs", ExitCode: 1}, "lsblk", lsblkArgs...)
	_, err := Inventory(context.Background(), f, "system")
	if err == nil || !strings.Contains(err.Error(), "list block devices") || !strings.Contains(err.Error(), "sysfs") {
		t.Fatalf("err %v", err)
	}
}
