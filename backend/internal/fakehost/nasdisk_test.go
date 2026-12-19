// @file nasdisk_test.go
// @description Tests the example box's used NAS disk (YARD_FAKE_NAS_DISK): it shows its arrays and group, refuses the wipe while they are assembled, and releases in the order the real tools demand (group first).
package fakehost

import (
	"context"
	"strings"
	"testing"

	"yard/internal/disks"
	"yard/internal/hostexec"
)

func TestUsedNASDiskMustBeReleasedBeforeTheWipe(t *testing.T) {
	t.Setenv(UsedNASEnv, "1")
	b := New(fixed, hostexec.Options{Confirm: func(string, hostexec.Cmd) bool { return true }})
	ctx := context.Background()
	run := func(name string, args ...string) error {
		_, err := b.Exec.Run(ctx, hostexec.Cmd{Name: name, Args: args, Confirm: "t"})
		return err
	}
	inventory := func() []disks.Device {
		res, err := b.Exec.Run(ctx, hostexec.Cmd{Name: "lsblk", Args: disks.LsblkArgs()})
		if err != nil {
			t.Fatal(err)
		}
		devs, err := disks.ParseLsblk(res.Stdout)
		if err != nil {
			t.Fatal(err)
		}
		return devs
	}
	find := func(name string) disks.Device {
		for _, d := range inventory() {
			if d.Name == name {
				return d
			}
		}
		t.Fatalf("no %s", name)
		return disks.Device{}
	}
	plan, refuse := disks.PlanRelease(find("sdc"), inventory(), nil)
	if refuse != "" || len(plan.Arrays) != 3 || len(plan.Groups) != 1 {
		t.Fatalf("plan %+v refuse %q", plan, refuse)
	}
	if err := run("wipefs", "--all", "/dev/sdc1"); err == nil || !strings.Contains(err.Error(), "busy") {
		t.Errorf("wipe while assembled: %v", err)
	}
	if err := run("mdadm", "--stop", "/dev/md126"); err == nil {
		t.Error("an array under an active group stopped")
	}
	for _, c := range [][]string{{"vgchange", "-an", "vg1"}, {"mdadm", "--stop", "/dev/md125"}, {"mdadm", "--stop", "/dev/md127"}, {"mdadm", "--stop", "/dev/md126"}} {
		if err := run(c[0], c[1:]...); err != nil {
			t.Fatalf("%v: %v", c, err)
		}
	}
	if plan, _ := disks.PlanRelease(find("sdc"), inventory(), nil); !plan.Empty() {
		t.Errorf("still assembled: %+v", plan)
	}
	for _, p := range []string{"/dev/sdc1", "/dev/sdc2", "/dev/sdc3", "/dev/sdc"} {
		if err := run("wipefs", "--all", p); err != nil {
			t.Errorf("wipe %s: %v", p, err)
		}
	}
	if len(find("sdc").Children) != 0 {
		t.Error("the disk still has partitions")
	}
}
