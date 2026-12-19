// @file boot.go
// @description The boot marker that goes with the saved app list: kernel boot id plus PID 1's start time, so a new boot is recognised even where one of them survives (a WSL distro restart keeps the boot id).
// Used by: power.go (stopApps stores it, Resume compares it).
package power

import (
	"io/fs"
	"strconv"
	"strings"
)

// bootMarker reads "<boot_id>/<pid 1 start time>" from the host's /proc. An empty string means it could not be read;
// the caller then treats the boot as unknown and behaves as it did before the marker existed.
func bootMarker(proc fs.FS) string {
	if proc == nil {
		return ""
	}
	id, err := fs.ReadFile(proc, "sys/kernel/random/boot_id")
	if err != nil {
		return ""
	}
	stat, err := fs.ReadFile(proc, "1/stat")
	if err != nil {
		return ""
	}
	start, ok := startTime(string(stat))
	if !ok {
		return ""
	}
	return strings.TrimSpace(string(id)) + "/" + strconv.FormatUint(start, 10)
}

// startTime is field 22 of /proc/<pid>/stat. The command name in field 2 may hold spaces and parentheses, so count from the last ')'.
func startTime(stat string) (uint64, bool) {
	i := strings.LastIndexByte(stat, ')')
	if i < 0 {
		return 0, false
	}
	f := strings.Fields(stat[i+1:])
	// f[0] is field 3 (state), so field 22 is f[19].
	if len(f) < 20 {
		return 0, false
	}
	v, err := strconv.ParseUint(f[19], 10, 64)
	return v, err == nil
}

// newBoot reports whether the marker saved with a list differs from the current one in either part. Unknown (either empty) is not a new boot.
func newBoot(saved, now string) bool {
	if saved == "" || now == "" {
		return false
	}
	sa, sb, _ := strings.Cut(saved, "/")
	na, nb, _ := strings.Cut(now, "/")
	return sa != na || sb != nb
}
