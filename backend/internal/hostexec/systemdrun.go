// @file systemdrun.go
// @description The argv check for `systemd-run`: it may start exactly two kinds of transient unit, Yard's Docker package upgrade and a mass move's rsync (yard-move-<id>), and nothing else.
// Used by: allowlist.go; internal/hostupdates builds the argv with UpgradeArgs.
//
// Why: the Docker engine restarting during Yard's Docker update stops Yard's own container, which would kill an apt
// child started through nsenter in the middle of dpkg. A transient unit belongs to the host's systemd, so it keeps
// running. The allowlist pins every argument: the unit name, the flags, apt-get's absolute path and its options, and
// only Docker packages. There is no shell and no other command. A move's unit (moves.go) is pinned the same
// way: its name, its flags, its log file under /srv/yard/moves/<id>/, rsync's absolute path and rsync's own check.
package hostexec

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// DockerUpgradeUnit is the one transient unit Yard may start.
const DockerUpgradeUnit = "yard-docker-upgrade"

// dockerUpgradeHead is every argument before the apt-get options, in the order they must appear.
var dockerUpgradeHead = []string{
	"--unit=" + DockerUpgradeUnit, "--collect", "--wait", "--pipe", "--quiet",
	"--setenv=DEBIAN_FRONTEND=noninteractive", "--",
	"/usr/bin/apt-get", "-y", "-o", "Dpkg::Options::=--force-confold",
}

// UpgradeArgs returns the allowed argv that runs `apt-get -f install` (repair, no packages) when repair is true, or
// `apt-get install --only-upgrade <packages>` otherwise.
func UpgradeArgs(repair bool, pkgs ...string) []string {
	args := slices.Clone(dockerUpgradeHead)
	if repair {
		return append(args, "-f", "install")
	}
	return append(append(args, "install", "--only-upgrade"), pkgs...)
}

// systemdRun dispatches on the unit name to the check for that unit's one shape.
func systemdRun(args []string) error {
	if len(args) > 0 && strings.HasPrefix(args[0], "--unit="+MoveUnitPrefix) {
		return systemdRunMove(args)
	}
	return systemdRunDockerUpgrade(args)
}

// systemdRunDockerUpgrade allows only the two argv shapes UpgradeArgs builds.
func systemdRunDockerUpgrade(args []string) error {
	n := len(dockerUpgradeHead)
	if len(args) < n+2 || !slices.Equal(args[:n], dockerUpgradeHead) {
		return errors.New("systemd-run may only start the Docker upgrade unit")
	}
	rest := args[n:]
	if slices.Equal(rest, []string{"-f", "install"}) {
		return nil
	}
	if len(rest) < 3 || rest[0] != "install" || rest[1] != "--only-upgrade" {
		return errors.New("the Docker upgrade unit runs `apt-get -f install` or `apt-get install --only-upgrade` only")
	}
	for _, p := range rest[2:] {
		if !slices.Contains(DockerPackages, p) {
			return fmt.Errorf("the upgrade may only name Docker packages, not %q", p)
		}
	}
	return nil
}
