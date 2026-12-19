// @file uevent.go
// @description Parses kernel uevents (disks are detected when they are plugged in): a message is "action@devpath" followed by NUL-separated KEY=VALUE pairs, and only block-device add, remove and change events matter.
// Used by: watch_linux.go, which reads them from a netlink socket.
package disks

import "strings"

// blockEvent reports whether a raw uevent concerns a whole disk or partition coming, going or changing.
func blockEvent(msg []byte) bool {
	var action, subsystem string
	for i, field := range strings.Split(string(msg), "\x00") {
		if i == 0 {
			continue // "add@/devices/…"
		}
		k, v, ok := strings.Cut(field, "=")
		if !ok {
			continue
		}
		switch k {
		case "ACTION":
			action = v
		case "SUBSYSTEM":
			subsystem = v
		}
	}
	return subsystem == "block" && (action == "add" || action == "remove" || action == "change")
}
