// @file moveunit_test.go
// @description Tests that systemd-run starts a move's rsync only in the exact argv MoveUnitArgs builds, and refuses every other shape.
package hostexec

import (
	"slices"
	"strings"
	"testing"
)

func TestMoveUnitArgv(t *testing.T) {
	rs := CopyArgs("/mnt/usb/a", "/mnt/data1/b", false)
	got := strings.Join(MoveUnitArgs(testID, true, rs), " ")
	want := "--unit=yard-move-abcde12345fghij --collect --property=Nice=10 --property=IOSchedulingClass=idle " +
		"--property=StandardOutput=append:/srv/yard/moves/abcde12345fghij/log --property=StandardError=append:/srv/yard/moves/abcde12345fghij/log " +
		"-- /usr/bin/rsync -aHAX --numeric-ids --info=progress2 --partial --no-inc-recursive --stats /mnt/usb/a/ /mnt/data1/b/"
	if got != want {
		t.Errorf("argv = %q\nwant   %q", got, want)
	}
	if strings.Contains(strings.Join(MoveUnitArgs(testID, false, rs), " "), "Nice") {
		t.Error("low priority off still sets Nice")
	}
	bin := Default()["systemd-run"]
	for _, low := range []bool{true, false} {
		for _, r := range [][]string{rs, VerifyArgs("/mnt/a", "/mnt/b", true), CopyArgs("/mnt/a/apps/x", "/mnt/b/apps/x", true)} {
			if err := bin.Check(MoveUnitArgs(testID, low, r)); err != nil {
				t.Errorf("low=%v %v refused: %v", low, r, err)
			}
		}
	}
	// the Docker upgrade is still allowed
	if err := bin.Check(UpgradeArgs(true)); err != nil {
		t.Error(err)
	}

	good := MoveUnitArgs(testID, true, rs)
	mut := func(f func([]string) []string) []string { return f(slices.Clone(good)) }
	bad := map[string][]string{
		"short id":      MoveUnitArgs("abc", true, rs),
		"upper id":      MoveUnitArgs("ABCDE12345FGHIJ", true, rs),
		"log elsewhere": mut(func(a []string) []string { a[5] = "--property=StandardOutput=append:/etc/passwd"; return a }),
		"log of another": mut(func(a []string) []string {
			a[6] = "--property=StandardError=append:/srv/yard/moves/zzzzzzzzzzzzzzz/log"
			return a
		}),
		"other command": mut(func(a []string) []string { a[8] = "/bin/sh"; return a }),
		"no collect":    slices.Delete(slices.Clone(good), 1, 2),
		"uid":           slices.Insert(slices.Clone(good), 2, "--uid=0"),
		"setenv":        slices.Insert(slices.Clone(good), 2, "--setenv=LD_PRELOAD=/x"),
		"bad rsync":     MoveUnitArgs(testID, true, []string{"-aHAX", "--remove-source-files", "/mnt/a/", "/mnt/b/"}),
		"no rsync args": MoveUnitArgs(testID, true, nil),
		"nice other":    mut(func(a []string) []string { a[3] = "--property=Nice=-20"; return a }),
	}
	for name, a := range bad {
		if err := bin.Check(a); err == nil {
			t.Errorf("%s accepted: %v", name, a)
		}
	}
}

func TestMoveUnitThroughTheFakeIsGuarded(t *testing.T) {
	f := NewFake(Options{})
	args := MoveUnitArgs(testID, true, CopyArgs("/mnt/a", "/mnt/b", false))
	f.On(Answer{}, "systemd-run", args...)
	if _, err := f.Run(t.Context(), Cmd{Name: "systemd-run", Args: args}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Run(t.Context(), Cmd{Name: "rsync", Args: []string{"-a", "--delete", "/", "/mnt/x/"}}); err == nil {
		t.Error("an unlisted rsync ran")
	}
}

const testID = "abcde12345fghij"
