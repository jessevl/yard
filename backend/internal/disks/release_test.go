// @file release_test.go
// @description Tests the release plan on golden lsblk files (where each comes from: testdata/README.md): a used Synology disk, a clean disk, LVM without RAID, sets that span two disks, a mounted logical volume, swap on an array, an open encrypted mapping, hyphenated LVM names and the system disk with an LVM root; and the LVM name parser.
package disks

import (
	"reflect"
	"strings"
	"testing"
)

func planOf(t *testing.T, file, disk string) (ReleasePlan, string) {
	t.Helper()
	all, err := ParseLsblk(golden(t, file))
	if err != nil {
		t.Fatal(err)
	}
	d, ok := byName(all)[disk]
	if !ok {
		t.Fatalf("%s has no %s", file, disk)
	}
	return PlanRelease(d, all, nil)
}

func TestVGOfMapperName(t *testing.T) {
	cases := []struct{ in, vg, lv string }{
		{"ubuntu--vg-ubuntu--lv", "ubuntu-vg", "ubuntu-lv"},
		{"vg1-volume_1", "vg1", "volume_1"},
		{"vg1-syno_vg_reserved_area", "vg1", "syno_vg_reserved_area"},
		{"my--vg-a--b", "my-vg", "a-b"},
		{"a--b--c-d", "a-b-c", "d"},
		{"vg-lv-real", "vg", "lv-real"},
	}
	for _, c := range cases {
		vg, lv, ok := VGOfMapperName(c.in)
		if !ok || vg != c.vg || lv != c.lv {
			t.Errorf("%q: vg %q lv %q ok %v, want %q %q", c.in, vg, lv, ok, c.vg, c.lv)
		}
	}
	for _, in := range []string{"", "novg", "-lv", "vg-", "a--b", "--"} {
		if vg, _, ok := VGOfMapperName(in); ok {
			t.Errorf("%q: accepted as group %q", in, vg)
		}
	}
}

func TestSynologyDiskPlan(t *testing.T) {
	plan, refuse := planOf(t, "lsblk-synology.json", "sdb")
	if refuse != "" {
		t.Fatalf("refused: %s", refuse)
	}
	// Leaf first within the tree order: sdb1 (md125), sdb2 (md127), sdb3 (md126).
	if want := []string{"/dev/md125", "/dev/md127", "/dev/md126"}; !reflect.DeepEqual(plan.Arrays, want) {
		t.Errorf("arrays %v, want %v", plan.Arrays, want)
	}
	if !reflect.DeepEqual(plan.Groups, []string{"vg1"}) {
		t.Errorf("groups %v", plan.Groups)
	}
	if plan.GroupBytes < 7*1024*1024*1024*1024 {
		t.Errorf("group size %d", plan.GroupBytes)
	}
	info := plan.Info("")
	if !reflect.DeepEqual(info.Arrays, []string{"md125", "md127", "md126"}) || info.Blocker != "" {
		t.Errorf("info %+v", info)
	}
}

func TestSystemDiskWithLVMRootIsStillPlanned(t *testing.T) {
	// PlanRelease does not judge the system disk (its callers refuse it first), but must see the group.
	plan, _ := planOf(t, "lsblk-synology.json", "sda")
	if !reflect.DeepEqual(plan.Groups, []string{"ubuntu-vg"}) {
		t.Errorf("groups %v", plan.Groups)
	}
	all, _ := ParseLsblk(golden(t, "lsblk-synology.json"))
	if !isSystemDisk(byName(all)["sda"]) || isSystemDisk(byName(all)["sdb"]) {
		t.Error("the LVM root must make sda the system disk, not sdb")
	}
}

func TestCleanDiskHasNothingToRelease(t *testing.T) {
	plan, refuse := planOf(t, "lsblk-release-clean.json", "sdb")
	if refuse != "" || !plan.Empty() || plan.Info("") != nil {
		t.Errorf("plan %+v refuse %q", plan, refuse)
	}
}

func TestLVMWithoutRAID(t *testing.T) {
	plan, refuse := planOf(t, "lsblk-release-lvm-single.json", "sdb")
	if refuse != "" || len(plan.Arrays) != 0 || !reflect.DeepEqual(plan.Groups, []string{"data-vg"}) {
		t.Errorf("plan %+v refuse %q", plan, refuse)
	}
}

func TestHyphenatedNames(t *testing.T) {
	plan, refuse := planOf(t, "lsblk-release-hyphens.json", "sdb")
	if refuse != "" || !reflect.DeepEqual(plan.Groups, []string{"my-vg"}) || plan.GroupBytes != 3*1024*1024*1024 {
		t.Errorf("plan %+v refuse %q", plan, refuse)
	}
}

func TestRefusals(t *testing.T) {
	cases := []struct {
		file, disk string
		want       []string
	}{
		{"lsblk-release-array-two-disks.json", "sdb", []string{"RAID array md0", "disk sdc", "Detach sdc"}},
		{"lsblk-release-array-two-disks.json", "sdc", []string{"RAID array md0", "disk sdb", "Detach sdb"}},
		{"lsblk-release-vg-two-disks.json", "sdb", []string{`LVM group "pool"`, "disk sdc", "Detach sdc"}},
		{"lsblk-release-swap-md.json", "sdb", []string{"/dev/md127", "swap"}},
		{"lsblk-release-crypt.json", "sdb", []string{"encrypted", "open", "luks-5d6e7f80"}},
	}
	for _, c := range cases {
		plan, refuse := planOf(t, c.file, c.disk)
		if refuse == "" || !plan.Empty() {
			t.Errorf("%s %s: refuse %q plan %+v", c.file, c.disk, refuse, plan)
			continue
		}
		for _, w := range c.want {
			if !strings.Contains(refuse, w) {
				t.Errorf("%s %s: %q lacks %q", c.file, c.disk, refuse, w)
			}
		}
		if strings.Contains(strings.ToLower(refuse), "mount") || strings.Contains(strings.ToLower(refuse), "volume") {
			t.Errorf("%s: the words rule forbids mount and volume in %q", c.file, refuse)
		}
	}
}

func TestMountedLogicalVolumeCountsAsMounted(t *testing.T) {
	all, _ := ParseLsblk(golden(t, "lsblk-release-lv-mounted.json"))
	if got := mountpoints(byName(all)["sdb"]); !reflect.DeepEqual(got, []string{"/srv/media"}) {
		t.Errorf("mountpoints %v", got)
	}
}

func TestViewInfoCarriesBlocker(t *testing.T) {
	_, refuse := planOf(t, "lsblk-release-crypt.json", "sdb")
	if info := (ReleasePlan{}).Info(refuse); info == nil || info.Blocker != refuse || len(info.Arrays) != 0 {
		t.Errorf("info %+v", info)
	}
}

// TestCapturedRealKernelLayout pins the plan on lsblk output captured from a QEMU guest (Ubuntu 24.04, util-linux 2.39) with the layout of
// scripts/vm-raid.sh: loop7 holds two one-member RAID1 arrays, the first carrying the LVM group yardvmvg. It is the only golden here that
// is a capture, not hand-written, so it shows the types a real kernel reports (raid1, lvm) and that a loop disk is planned like a sata one.
func TestCapturedRealKernelLayout(t *testing.T) {
	plan, refuse := planOf(t, "lsblk-release-captured-raid-lvm.json", "loop7")
	if refuse != "" {
		t.Fatalf("refused: %s", refuse)
	}
	if want := []string{"/dev/md120", "/dev/md121"}; !reflect.DeepEqual(plan.Arrays, want) {
		t.Errorf("arrays %v, want %v", plan.Arrays, want)
	}
	if !reflect.DeepEqual(plan.Groups, []string{"yardvmvg"}) {
		t.Errorf("groups %v", plan.Groups)
	}
	if plan, refuse := planOf(t, "lsblk-release-captured-raid-lvm.json", "loop8"); !plan.Empty() || refuse != "" {
		t.Errorf("a bare LVM member with no volume is not part of the plan: %+v, %q", plan, refuse)
	}
}

func TestInUseSeesSwapAsWellAsMounts(t *testing.T) {
	all, err := ParseLsblk(golden(t, "lsblk-release-swap-md.json"))
	if err != nil {
		t.Fatal(err)
	}
	by := byName(all)
	// sdb holds only swap on a RAID array built on its partition: nothing is mounted, yet it is in use.
	if len(mountpoints(by["sdb"])) != 0 {
		t.Fatalf("fixture changed: sdb has mounts %v", mountpoints(by["sdb"]))
	}
	if !hasSwap(by["sdb"]) || !inUse(by["sdb"]) {
		t.Error("swap on an array on sdb was not seen")
	}
	if !inUse(by["sda"]) {
		t.Error("a disk with mounted folders must be in use")
	}
	clean, err := ParseLsblk(golden(t, "lsblk-release-clean.json"))
	if err != nil {
		t.Fatal(err)
	}
	for name, d := range byName(clean) {
		if d.Type == "disk" && inUse(d) && len(mountpoints(d)) == 0 {
			t.Errorf("%s: a clean disk is not in use", name)
		}
	}
}

func capturedPvs(t *testing.T) []PV {
	t.Helper()
	pvs, err := ParsePvs(golden(t, "pvs-captured-novolume.json"))
	if err != nil {
		t.Fatal(err)
	}
	return pvs
}

func planWithPvs(t *testing.T, file, disk string, pvs []PV) (ReleasePlan, string) {
	t.Helper()
	all, err := ParseLsblk(golden(t, file))
	if err != nil {
		t.Fatal(err)
	}
	d, ok := byName(all)[disk]
	if !ok {
		t.Fatalf("%s has no %s", file, disk)
	}
	return PlanRelease(d, all, pvs)
}

func TestParsePvs(t *testing.T) {
	want := []PV{{"/dev/loop10p1", "yardpvvg"}, {"/dev/loop11p1", "yardpvvg"}, {"/dev/loop8p1", ""}, {"/dev/loop9p1", ""}}
	if got := capturedPvs(t); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if got, err := ParsePvs([]byte(`{"report":[{"pv":[]}]}`)); err != nil || len(got) != 0 {
		t.Errorf("no volumes: %v %v", got, err)
	}
	if got, _ := ParsePvs([]byte(`{"report":[{"pv":[{"pv_name":"[unknown]","vg_name":"g"}]}]}`)); len(got) != 0 {
		t.Errorf("a missing volume has no disk: %v", got)
	}
	if _, err := ParsePvs([]byte("not json")); err == nil {
		t.Error("garbage must be an error")
	}
}

// What lsblk alone cannot show: lsblk shows the two partitions only as LVM2_member, because the group has no logical volume.
func TestAGroupWithAMemberOnAnotherDiskIsRefusedWithoutAVolume(t *testing.T) {
	_, refuse := planWithPvs(t, "lsblk-release-captured-pv-novolume.json", "loop10", capturedPvs(t))
	for _, want := range []string{`LVM group "yardpvvg"`, "disk loop11", "Detach loop11"} {
		if !strings.Contains(refuse, want) {
			t.Errorf("refusal %q lacks %q", refuse, want)
		}
	}
	if _, refuse := planWithPvs(t, "lsblk-release-captured-pv-novolume.json", "loop11", capturedPvs(t)); !strings.Contains(refuse, "disk loop10") {
		t.Errorf("the other member must be refused too: %q", refuse)
	}
	// Without lvm2 on the host (no answer from pvs) nothing is known and nothing is refused.
	if plan, refuse := planWithPvs(t, "lsblk-release-captured-pv-novolume.json", "loop10", nil); refuse != "" || !plan.Empty() {
		t.Errorf("without pvs: plan %+v refuse %q", plan, refuse)
	}
}

func TestAGroupThatOnlyRestsOnTheDiskIsReleasedWithoutAVolume(t *testing.T) {
	alone := []PV{{"/dev/loop10p1", "yardpvvg"}, {"/dev/loop8p1", ""}}
	plan, refuse := planWithPvs(t, "lsblk-release-captured-pv-novolume.json", "loop10", alone)
	if refuse != "" || !reflect.DeepEqual(plan.Groups, []string{"yardpvvg"}) || len(plan.Arrays) != 0 || plan.GroupBytes != 0 {
		t.Errorf("plan %+v refuse %q", plan, refuse)
	}
	// A physical volume that is in no group has nothing to release.
	if plan, refuse := planWithPvs(t, "lsblk-release-captured-pv-novolume.json", "loop8", capturedPvs(t)); refuse != "" || !plan.Empty() {
		t.Errorf("a volume in no group: plan %+v refuse %q", plan, refuse)
	}
	// A group already seen through its volumes is listed once.
	plan, refuse = planWithPvs(t, "lsblk-synology.json", "sdb", []PV{{"/dev/md126", "vg1"}})
	if refuse != "" || !reflect.DeepEqual(plan.Groups, []string{"vg1"}) {
		t.Errorf("synology with pvs: %+v %q", plan, refuse)
	}
}

func TestAGroupOnTheDiskThroughAnArrayThatSpansDisksIsRefused(t *testing.T) {
	// The physical volume is the array md0, which has members on both disks: the array's own refusal comes first.
	_, refuse := planWithPvs(t, "lsblk-release-array-two-disks.json", "sdb", []PV{{"/dev/md0", "pool"}})
	if !strings.Contains(refuse, "RAID array md0") {
		t.Errorf("refusal %q", refuse)
	}
}
