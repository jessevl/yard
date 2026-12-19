// @file moveunit.go
// @description The second argv shape `systemd-run` may start: a mass move's rsync as the transient unit yard-move-<id>, logging to /srv/yard/moves/<id>/log.
// Used by: systemdrun.go (the check); internal/moves builds the argv with MoveUnitArgs.
//
// Why a unit: a move copies terabytes and must outlive a Yard restart or update, exactly as Docker's package
// upgrade must outlive the engine. Yard's data directory is the same path in its container and on the host,
// so the log the unit appends to is the file Yard reads. The id is the move's own 15-character record id.
// Without `--wait`, systemd-run returns at once and Yard follows the unit through sysbus.
package hostexec

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// MoveUnitPrefix starts the name of every move's unit.
const MoveUnitPrefix = "yard-move-"

// MovesDir is where each move keeps its log, at the same path in Yard's container and on the host.
const MovesDir = "/srv/yard/moves"

var moveID = regexp.MustCompile(`^[a-z0-9]{15}$`)

// MoveUnit is the unit's name without the .service suffix.
func MoveUnit(id string) string { return MoveUnitPrefix + id }

// MoveLog is the file the unit's output is appended to.
func MoveLog(id string) string { return MovesDir + "/" + id + "/log" }

// lowPriority are the two properties that keep a move from starving the box's other work.
var lowPriority = []string{"--property=Nice=10", "--property=IOSchedulingClass=idle"}

// MoveUnitArgs returns the allowed `systemd-run` argv that runs rsync with rsyncArgs (from CopyArgs or VerifyArgs) as the unit for move id.
func MoveUnitArgs(id string, low bool, rsyncArgs []string) []string {
	a := []string{"--unit=" + MoveUnit(id), "--collect"}
	if low {
		a = append(a, lowPriority...)
	}
	a = append(a, "--property=StandardOutput=append:"+MoveLog(id), "--property=StandardError=append:"+MoveLog(id), "--", "/usr/bin/rsync")
	return append(a, rsyncArgs...)
}

// systemdRunMove allows only the shape MoveUnitArgs builds, with rsync's arguments passing rsyncMoves.
func systemdRunMove(args []string) error {
	id, ok := strings.CutPrefix(args[0], "--unit="+MoveUnitPrefix)
	if !ok || !moveID.MatchString(id) {
		return errors.New("a move's unit is named yard-move- and the move's 15-character id")
	}
	log := "append:" + MoveLog(id)
	rest := args[1:]
	if len(rest) == 0 || rest[0] != "--collect" {
		return errors.New("a move's unit runs with --collect")
	}
	rest = rest[1:]
	if len(rest) >= len(lowPriority) && slices.Equal(rest[:len(lowPriority)], lowPriority) {
		rest = rest[len(lowPriority):]
	}
	want := []string{"--property=StandardOutput=" + log, "--property=StandardError=" + log, "--", "/usr/bin/rsync"}
	if len(rest) < len(want) || !slices.Equal(rest[:len(want)], want) {
		return fmt.Errorf("a move's unit logs to %s and runs /usr/bin/rsync", MoveLog(id))
	}
	return rsyncMovesFor(id, rest[len(want):])
}
