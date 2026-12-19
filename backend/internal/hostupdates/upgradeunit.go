// @file upgradeunit.go
// @description The package step of the Docker update, run in a host transient systemd unit so it survives the engine stopping Yard's container, and the wait for a unit that an earlier Yard left running.
// Used by: docker.go (the "upgraded" step).
//
// Why: `systemctl restart docker` during the upgrade stops Yard's container, and with it any apt child Yard started
// through nsenter, possibly in the middle of dpkg. A unit started by `systemd-run` belongs to the host's systemd and
// keeps going. `--wait --pipe` only lets Yard follow it; if Yard dies the unit does not. When Yard comes back and
// resumes the step, the unit may still be running, so Resume reads its state over the bus and waits for it to finish
// before anything else: starting apt a second time next to a running dpkg would fail on the dpkg lock or worse. The
// unit is run with --collect, so a finished unit leaves no trace and its result cannot be read; instead both apt
// commands are repeated, which does nothing on a system that is already up to date.
package hostupdates

import (
	"context"
	"fmt"
	"time"

	"yard/internal/hostexec"
	"yard/internal/jobs"
)

// upgradeUnit is the unit's full name as systemd reports it.
const upgradeUnit = hostexec.DockerUpgradeUnit + ".service"

// unitBusy reports whether a systemd active state means the unit's process may still run.
func unitBusy(active string) bool {
	switch active {
	case "active", "activating", "deactivating", "reloading", "refreshing":
		return true
	}
	return false
}

// waitUpgradeUnit blocks while the upgrade unit runs, for up to UpgradeTimeout.
func (s *Service) waitUpgradeUnit(ctx context.Context, j *jobs.Job) error {
	deadline := time.Now().Add(s.o.UpgradeTimeout)
	announced := false
	for {
		st, err := s.o.Bus.UnitStatus(ctx, upgradeUnit)
		if err != nil {
			return fmt.Errorf("read %s: %w", upgradeUnit, err)
		}
		if !unitBusy(st.ActiveState) {
			return nil
		}
		if !announced {
			j.Logf("The Docker upgrade started earlier is still running on the host (%s); waiting for it to finish.", st.ActiveState)
			announced = true
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%s was still running after %s", upgradeUnit, s.o.UpgradeTimeout)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(s.o.Poll):
		}
	}
}

// upgradeInUnit repairs a half-configured dpkg and upgrades the Docker packages, both as the transient unit.
func (s *Service) upgradeInUnit(ctx context.Context, j *jobs.Job, actor string, pkgs []string) error {
	if err := s.waitUpgradeUnit(ctx, j); err != nil {
		return err
	}
	// After a restart in the middle of dpkg, finish what it left half-configured before upgrading again.
	if _, err := s.run(ctx, j, actor, "systemd-run", hostexec.UpgradeArgs(true)...); err != nil {
		return fmt.Errorf("apt-get -f install: %w", err)
	}
	if _, err := s.run(ctx, j, actor, "systemd-run", hostexec.UpgradeArgs(false, pkgs...)...); err != nil {
		return fmt.Errorf("apt-get install: %w", err)
	}
	return nil
}
