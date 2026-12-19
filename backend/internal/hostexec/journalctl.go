// @file journalctl.go
// @description The argument check for `journalctl`: read options only, so the binary can never rotate, vacuum, flush or follow.
// Used by: allowlist.go; internal/hostsys (journal viewer).
//
// The check is a whitelist of flags with their value shapes, not a blacklist: anything not named here is refused,
// including `--vacuum-*`, `--rotate`, `--flush`, `--relinquish-var`, `--sync`, `--setup-keys` and `-f` (the live tail
// polls with --after-cursor instead of following, so a request always ends). Positional arguments (journal field
// matches) are refused too. Values are consumed by their flag, so a `-g` pattern that starts with "-" is data.
package hostexec

import (
	"fmt"
	"regexp"
	"strconv"
)

var (
	journalUnit   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9:_.\@-]{0,240}\.(service|socket|timer|mount|target|path)$`)
	journalCursor = regexp.MustCompile(`^[A-Za-z0-9=;_.-]{1,512}$`)
	// A time as Yard sends it and nothing looser: "2026-10-30 12:00:00" with an optional " UTC", RFC 3339 ("2026-10-30T12:00:00+01:00", "...Z"), or the relative "24 hours ago" / "7 days ago" that bounds a search. No free text.
	journalTime = regexp.MustCompile(`^(\d{4}-\d\d-\d\d[ T]\d\d:\d\d:\d\d(\.\d{1,9})?( UTC|Z|[+-]\d\d:\d\d)?|[1-9]\d{0,3} (hours|days) ago)$`)
)

// journalctlRead allows only the read-only options Yard's journal viewer uses.
func journalctlRead(args []string) error {
	for i := 0; i < len(args); i++ {
		switch a := args[i]; a {
		case "--no-pager", "-b", "-r":
			// flags without a value
		case "-o":
			if i++; i >= len(args) || args[i] != "json" {
				return fmt.Errorf("journalctl -o allows only json")
			}
		case "-n":
			i++
			n, err := 0, error(nil)
			if i < len(args) {
				n, err = strconv.Atoi(args[i])
			}
			if i >= len(args) || err != nil || n < 1 || n > 5000 {
				return fmt.Errorf("journalctl -n takes a number from 1 to 5000")
			}
		case "-u":
			if i++; i >= len(args) || !journalUnit.MatchString(args[i]) {
				return fmt.Errorf("journalctl -u takes a unit name")
			}
		case "-g":
			if i++; i >= len(args) || len(args[i]) == 0 || len(args[i]) > 200 {
				return fmt.Errorf("journalctl -g takes a pattern of 1 to 200 characters")
			}
		case "--since", "--until":
			if i++; i >= len(args) || !journalTime.MatchString(args[i]) {
				return fmt.Errorf("journalctl %s takes a time", a)
			}
		case "--after-cursor":
			if i++; i >= len(args) || !journalCursor.MatchString(args[i]) {
				return fmt.Errorf("journalctl --after-cursor takes a cursor")
			}
		default:
			return fmt.Errorf("journalctl option %q is not allowed (read options only)", a)
		}
	}
	return nil
}
