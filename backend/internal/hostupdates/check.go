// @file check.go
// @description Listing pending updates and detecting a needed restart: `apt-get update`, a simulated `apt-get -s dist-upgrade`, the reboot-required marker and a newer installed kernel, stored in the state record.
// Used by: api.go (check now), scheduler.go (daily), install.go (after an install).
package hostupdates

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/types"

	"yard/internal/activity"
	"yard/internal/jobs"
)

// Kernel says which kernel runs and which is the newest installed of its flavour.
type Kernel struct {
	Running string `json:"running"`
	Newest  string `json:"newest"`
}

// Restart is the restart-required state.
type Restart struct {
	Required bool     `json:"required"`
	Reasons  []string `json:"reasons"`
	Kernel   Kernel   `json:"kernel"`
}

// StartCheck runs a check as a job.
func (s *Service) StartCheck(actor string) (*jobs.Job, error) {
	return s.start(actor, KindCheck, func(ctx context.Context, j *jobs.Job) error { return s.check(ctx, j, actor, true) })
}

// check refreshes the stored list. withUpdate runs `apt-get update` first; an install that just ran it skips that.
func (s *Service) check(ctx context.Context, j *jobs.Job, actor string, withUpdate bool) error {
	if err := s.ensureDockerHeld(ctx, j, actor); err != nil {
		return s.checkFailed(j, err)
	}
	if withUpdate {
		j.Progress(10, "Refreshing package lists")
		if _, err := s.run(ctx, j, actor, "apt-get", "update"); err != nil {
			return s.checkFailed(j, fmt.Errorf("apt-get update: %w", err))
		}
	}
	j.Progress(50, "Working out what would change")
	res, err := s.run(ctx, nil, actor, "apt-get", "-s", "dist-upgrade")
	if err != nil {
		return s.checkFailed(j, fmt.Errorf("apt-get -s dist-upgrade: %w", err))
	}
	sim := ParseSimulation(res.Stdout)
	counts := Count(sim.Packages)
	j.Logf("%s waiting (%d security).", plural(counts.Total, "package", "packages"), counts.Security)
	for _, rm := range sim.Removals {
		j.Logf("The upgrade would remove %s.", rm)
	}
	restart := s.restartState()
	docker := s.dockerPending(ctx, actor)
	err = s.update(func(rec *core.Record) {
		rec.Set("checkedAt", types.NowDateTime())
		rec.Set("checkError", "")
		rec.Set("packages", sim.Packages)
		rec.Set("removals", sim.Removals)
		rec.Set("kernel", restart.Kernel)
		rec.Set("restartRequired", restart.Required)
		rec.Set("restartReasons", restart.Reasons)
		rec.Set("docker", docker)
	})
	if err != nil {
		return err
	}
	if counts.Security > 0 {
		s.note("host.updates.waiting", activity.Watch, fmt.Sprintf("%s waiting", plural(counts.Security, "security update", "security updates")), "", actor)
	}
	return nil
}

// checkFailed stores why the check failed, keeping the previous list, and returns the error.
func (s *Service) checkFailed(j *jobs.Job, err error) error {
	j.Logf("Check failed: %v", err)
	msg := err.Error()
	if uerr := s.update(func(rec *core.Record) { rec.Set("checkError", msg) }); uerr != nil {
		return errors.Join(err, uerr)
	}
	return err
}

// dockerPending lists the Docker packages apt would upgrade. They are held, so the simulation must allow changing held
// packages; nothing is changed by a simulation.
func (s *Service) dockerPending(ctx context.Context, actor string) []Package {
	inst, err := s.installed()
	if err != nil {
		return []Package{}
	}
	have := names(dockerInstalled(inst))
	if len(have) == 0 {
		return []Package{}
	}
	args := append([]string{"-s", "install", "--only-upgrade", "--allow-change-held-packages"}, have...)
	res, err := s.run(ctx, nil, actor, "apt-get", args...)
	if err != nil {
		return []Package{}
	}
	return ParseSimulation(res.Stdout).Packages
}

// restartState reads the marker file and compares kernels. A host without either reports no restart.
func (s *Service) restartState() Restart {
	r := Restart{Reasons: []string{}}
	if _, err := s.o.FS.Stat(rebootRequired); err == nil {
		r.Required = true
		if data, err := s.o.FS.ReadFile(rebootRequiredPkgs); err == nil {
			for _, p := range strings.Fields(string(data)) {
				if !slices.Contains(r.Reasons, p) {
					r.Reasons = append(r.Reasons, p)
				}
			}
		}
		if len(r.Reasons) == 0 {
			r.Reasons = append(r.Reasons, "system")
		}
	}
	if data, err := s.o.FS.ReadFile(runningKernel); err == nil {
		r.Kernel.Running = strings.TrimSpace(string(data))
		if inst, err := s.installed(); err == nil {
			r.Kernel.Newest = NewestKernel(inst, r.Kernel.Running)
		}
		if r.Kernel.Newest != "" && r.Kernel.Newest != r.Kernel.Running {
			r.Required = true
			if !slices.Contains(r.Reasons, "linux-image-"+r.Kernel.Newest) {
				r.Reasons = append(r.Reasons, "linux-image-"+r.Kernel.Newest)
			}
		}
	}
	return r
}

// note puts a line in the activity feed.
func (s *Service) note(kind string, level activity.Level, title, detail, actor string) {
	if _, err := activity.Record(s.o.App, activity.Event{Kind: kind, Level: level, Title: title, Detail: detail, Link: "/host", Actor: actor, Key: kind}); err != nil {
		s.o.App.Logger().Warn("record host update activity", "kind", kind, "error", err)
	}
}

// Status is what GET /api/yard/host/updates answers.
type Status struct {
	CheckedAt  *string    `json:"checkedAt"`
	CheckError string     `json:"checkError,omitempty"`
	Packages   []Package  `json:"packages"`
	Removals   []string   `json:"removals"`
	Counts     Counts     `json:"counts"`
	Restart    Restart    `json:"restart"`
	Settings   Settings   `json:"settings"`
	Unattended Unattended `json:"unattended"`
	Docker     DockerInfo `json:"docker"`
	// Busy is true while a host update job runs; JobID is its id when this process knows it.
	Busy bool `json:"busy"`
}

// Status reads the stored state. It never runs apt.
func (s *Service) Status(ctx context.Context) (Status, error) {
	rec, err := s.state()
	if err != nil {
		return Status{}, err
	}
	st := Status{Packages: []Package{}, Removals: []string{}, CheckError: rec.GetString("checkError"), Settings: settingsOf(rec), Busy: s.busy()}
	if at := rec.GetDateTime("checkedAt"); !at.IsZero() {
		v := at.String()
		st.CheckedAt = &v
	}
	jsonField(rec, "packages", &st.Packages)
	jsonField(rec, "removals", &st.Removals)
	st.Counts = Count(st.Packages)
	st.Restart = Restart{Required: rec.GetBool("restartRequired"), Reasons: []string{}}
	jsonField(rec, "restartReasons", &st.Restart.Reasons)
	jsonField(rec, "kernel", &st.Restart.Kernel)
	st.Unattended = s.unattendedStatus(ctx, st.Settings.Unattended)
	st.Docker = s.dockerInfo(rec)
	return st, nil
}
