// @file rsync_test.go
// @description Golden argv tests for rsync and for the move unit: the exact argv the moves send is allowed, and every other shape is refused.
package hostexec

import (
	"slices"
	"strings"
	"testing"
)

func TestRsyncArgvIsExact(t *testing.T) {
	cases := []struct {
		name string
		got  []string
		want string
	}{
		{"copy", CopyArgs("/mnt/usb/Photos", "/mnt/data1/Media", false), "-aHAX --numeric-ids --info=progress2 --partial --no-inc-recursive --stats /mnt/usb/Photos/ /mnt/data1/Media/"},
		{"copy delete", CopyArgs("/mnt/data1/apps/x/data", "/mnt/data2/apps/x/data", true), "-aHAX --numeric-ids --info=progress2 --partial --no-inc-recursive --stats --delete /mnt/data1/apps/x/data/ /mnt/data2/apps/x/data/"},
		{"plan", PlanArgs("/mnt/usb/a/", "/mnt/data1/b/"), "-aHAX --numeric-ids --dry-run --stats /mnt/usb/a/ /mnt/data1/b/"},
		{"repair files", RepairArgs("abcde0123456789", "/mnt/a", "/mnt/b", true), "-aHAX --numeric-ids --checksum --files-from=/srv/yard/moves/abcde0123456789/repair.list --info=progress2 --partial --no-inc-recursive --stats /mnt/a/ /mnt/b/"},
		{"repair all", RepairArgs("abcde0123456789", "/mnt/a", "/mnt/b", false), "-aHAX --numeric-ids --checksum --info=progress2 --partial --no-inc-recursive --stats /mnt/a/ /mnt/b/"},
		{"verify checksum", VerifyArgs("/mnt/a", "/mnt/b", true), "-aHAX --numeric-ids --checksum --dry-run --itemize-changes --stats /mnt/a/ /mnt/b/"},
		{"verify quick", VerifyArgs("/mnt/a", "/mnt/b", false), "-aHAX --numeric-ids --dry-run --itemize-changes --stats /mnt/a/ /mnt/b/"},
	}
	for _, c := range cases {
		if got := strings.Join(c.got, " "); got != c.want {
			t.Errorf("%s argv = %q, want %q", c.name, got, c.want)
		}
		if err := rsyncMoves(c.got); err != nil {
			t.Errorf("%s refused: %v", c.name, err)
		}
	}
	if bin := Default()["rsync"]; bin.Path != "/usr/bin/rsync" || bin.Destructive || bin.Check == nil {
		t.Errorf("entry = %+v", bin)
	}
}

func TestRsyncRefusals(t *testing.T) {
	copyA := CopyArgs("/mnt/a", "/mnt/b", false)
	with := func(flag string) []string { return slices.Insert(slices.Clone(copyA), 6, flag) }
	bad := map[string][]string{
		"none":                      nil,
		"only paths":                {"/mnt/a/", "/mnt/b/"},
		"remove source":             with("--remove-source-files"),
		"rsh":                       with("--rsh=ssh"),
		"e":                         with("-e"),
		"delete into folder":        CopyArgs("/mnt/a", "/mnt/b/Media", true),
		"delete into srv state":     CopyArgs("/mnt/a", "/srv/yard/pb_data", true),
		"delete-before":             with("--delete-before"),
		"relative source":           CopyArgs("mnt/a", "/mnt/b", false),
		"climbing":                  CopyArgs("/mnt/a/../../etc", "/mnt/b", false),
		"climbing dest":             CopyArgs("/mnt/a", "/mnt/b/../../etc", false),
		"etc":                       CopyArgs("/etc", "/mnt/b", false),
		"into etc":                  CopyArgs("/mnt/a", "/etc/x", false),
		"root of mnt":               CopyArgs("/mnt", "/mnt/b", false),
		"yard state":                CopyArgs("/srv/yard/pb_data", "/mnt/b", false),
		"yard secret":               CopyArgs("/mnt/a", "/srv/yard", false),
		"remote":                    {"-aHAX", "--numeric-ids", "--info=progress2", "--partial", "--no-inc-recursive", "--stats", "root@host:/mnt/a/", "/mnt/b/"},
		"same place":                CopyArgs("/mnt/a", "/mnt/a/", false),
		"newline":                   CopyArgs("/mnt/a\n", "/mnt/b", false),
		"extra flag in plan":        {"-aHAX", "--numeric-ids", "--dry-run", "--stats", "--delete", "/mnt/a/", "/mnt/b/"},
		"verify with delete":        slices.Insert(VerifyArgs("/mnt/a", "/mnt/b", true), 3, "--delete"),
		"verify out-format":         {"-aHAX", "--numeric-ids", "--dry-run", "--out-format=%n", "/mnt/a/", "/mnt/b/"},
		"plain -a":                  {"-a", "/mnt/a/", "/mnt/b/"},
		"files-from elsewhere":      slices.Insert(RepairArgs("abcde0123456789", "/mnt/a", "/mnt/b", true)[:0:0], 0, "-aHAX", "--numeric-ids", "--checksum", "--files-from=/etc/passwd", "--info=progress2", "--partial", "--no-inc-recursive", "--stats", "/mnt/a/", "/mnt/b/"),
		"files-from on plain copy":  slices.Insert(slices.Clone(copyA), 2, "--files-from=/srv/yard/moves/abcde0123456789/repair.list"),
		"files-from traversal":      {"-aHAX", "--numeric-ids", "--checksum", "--files-from=/srv/yard/moves/abcde0123456789/../x/repair.list", "--info=progress2", "--partial", "--no-inc-recursive", "--stats", "/mnt/a/", "/mnt/b/"},
		"checksum delete elsewhere": slices.Insert(RepairArgs("abcde0123456789", "/mnt/a", "/mnt/b/Media", false), 8, "--delete"),
		"inplace":                   with("--inplace"),
		"order swapped":             {"--numeric-ids", "-aHAX", "--info=progress2", "--partial", "--no-inc-recursive", "--stats", "/mnt/a/", "/mnt/b/"},
	}
	for name, a := range bad {
		if err := rsyncMoves(a); err == nil {
			t.Errorf("%s accepted: %v", name, a)
		}
	}
	for _, ok := range [][]string{
		CopyArgs("/media/jelle/usb/Backup", "/mnt/data1/Media", false),
		CopyArgs("/srv/files", "/mnt/data1/Media", false),
		CopyArgs("/mnt/data1/apps/x/d", "/srv/yard/apps/x/d", true),
	} {
		if err := rsyncMoves(ok); err != nil {
			t.Errorf("%v refused: %v", ok, err)
		}
	}
}

func TestRepairListIsTheUnitsOwn(t *testing.T) {
	mine := RepairArgs("abcde0123456789", "/mnt/a", "/mnt/b", true)
	if err := rsyncMovesFor("abcde0123456789", mine); err != nil {
		t.Fatalf("own list refused: %v", err)
	}
	if err := rsyncMovesFor("zzzzz0123456789", mine); err == nil {
		t.Fatal("another move's list accepted")
	}
	argv := MoveUnitArgs("abcde0123456789", true, mine)
	if err := systemdRunMove(argv); err != nil {
		t.Fatalf("unit argv refused: %v", err)
	}
	other := MoveUnitArgs("zzzzz0123456789", true, mine)
	if err := systemdRunMove(other); err == nil {
		t.Fatal("unit read another move's list")
	}
}
