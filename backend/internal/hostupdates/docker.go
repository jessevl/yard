// @file docker.go
// @description Updating the Docker engine: a resumable procedure that stops apps, releases the apt hold, upgrades the Docker packages, holds them again, starts the apps and checks each one's health.
// Used by: api.go (start), scheduler.go (resume at start).
//
// Yard runs in a container, so the engine restarting during the upgrade stops Yard too. The package step runs in a host transient unit (upgradeunit.go) so the stop cannot cut apt off. Each finished step is written
// to the `docker_updates` record before the next begins, and at start `Resume` continues from the last finished one.
// Every step is safe to run twice: stopping a stopped app, unholding an unheld package, `apt-get -f install` followed
// by an `--only-upgrade` install on an up-to-date system, and starting a running app all do nothing. The job ignores
// cancellation (a half-done engine upgrade is worse than a finished one) and a run that was started three times
// without finishing is stopped, with the apps started again and an alert, rather than looped.
package hostupdates

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/types"

	"yard/internal/activity"
	"yard/internal/alerts"
	"yard/internal/audit"
	"yard/internal/jobs"
)

// Steps, in order. A run's step field is the last one finished.
var dockerSteps = []string{"planned", "apps-stopped", "unheld", "upgraded", "held", "engine-up", "apps-started", "verified"}

// maxAttempts is how many times Yard starts one run, counting resumes after a restart.
const maxAttempts = 3

// ErrNoDocker: Docker is not installed from apt on this host, so there is nothing for Yard to upgrade.
var ErrNoDocker = errors.New("Docker is not installed from apt on this host")

// AppResult is one app's outcome of the verify step.
type AppResult struct {
	Slug   string `json:"slug"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
}

// DockerRun is one run of the procedure.
type DockerRun struct {
	ID          string      `json:"id"`
	Status      string      `json:"status"`
	Step        string      `json:"step"`
	FromVersion string      `json:"fromVersion"`
	ToVersion   string      `json:"toVersion"`
	Error       string      `json:"error,omitempty"`
	Apps        []string    `json:"apps"`
	Results     []AppResult `json:"results"`
	Attempts    int         `json:"attempts"`
	StartedAt   string      `json:"startedAt"`
	FinishedAt  string      `json:"finishedAt,omitempty"`
}

// DockerInfo is the Docker section of the status.
type DockerInfo struct {
	Installed bool `json:"installed"`
	// Version is the installed docker-ce package version.
	Version string `json:"version"`
	// Pending are the Docker packages apt would upgrade; empty when Docker is current.
	Pending   []Package  `json:"pending"`
	Available bool       `json:"available"`
	Last      *DockerRun `json:"last"`
}

func runOf(rec *core.Record) DockerRun {
	r := DockerRun{ID: rec.Id, Status: rec.GetString("status"), Step: rec.GetString("step"), FromVersion: rec.GetString("fromVersion"),
		ToVersion: rec.GetString("toVersion"), Error: rec.GetString("error"), Attempts: rec.GetInt("attempts"),
		StartedAt: rec.GetDateTime("startedAt").String(), Apps: []string{}, Results: []AppResult{}}
	if f := rec.GetDateTime("finishedAt"); !f.IsZero() {
		r.FinishedAt = f.String()
	}
	jsonField(rec, "apps", &r.Apps)
	jsonField(rec, "results", &r.Results)
	return r
}

func (s *Service) lastRun() (*core.Record, error) {
	recs, err := s.o.App.FindRecordsByFilter(ColDocker, "id != ''", "-created", 1, 0)
	if err != nil || len(recs) == 0 {
		return nil, err
	}
	return recs[0], nil
}

func (s *Service) dockerInfo(state *core.Record) DockerInfo {
	d := DockerInfo{Pending: []Package{}}
	jsonField(state, "docker", &d.Pending)
	if inst, err := s.installed(); err == nil {
		for _, p := range dockerInstalled(inst) {
			d.Installed = true
			if p.Name == "docker-ce" {
				d.Version = p.Version
			}
		}
	}
	d.Available = len(d.Pending) > 0
	if rec, err := s.lastRun(); err == nil && rec != nil {
		r := runOf(rec)
		d.Last = &r
	}
	return d
}

// StartDockerUpdate begins the procedure as a job.
func (s *Service) StartDockerUpdate(actor string) (*jobs.Job, error) {
	inst, err := s.installed()
	if err != nil {
		return nil, err
	}
	if len(dockerInstalled(inst)) == 0 {
		return nil, ErrNoDocker
	}
	if rec, err := s.lastRun(); err == nil && rec != nil && rec.GetString("status") == "running" {
		return nil, ErrBusy
	}
	if s.busy() {
		return nil, ErrBusy
	}
	col, err := s.o.App.FindCachedCollectionByNameOrId(ColDocker)
	if err != nil {
		return nil, fmt.Errorf("docker updates: %w", err)
	}
	rec := core.NewRecord(col)
	rec.Set("status", "running")
	rec.Set("actor", actor)
	rec.Set("startedAt", types.NowDateTime())
	rec.Set("attempts", 1)
	rec.Set("apps", []string{})
	rec.Set("results", []AppResult{})
	if err := s.o.App.Save(rec); err != nil {
		return nil, fmt.Errorf("save docker update: %w", err)
	}
	return s.o.Jobs.Start(actor, KindDocker, Lane, func(ctx context.Context, j *jobs.Job) error { return s.dockerRun(ctx, j, rec.Id) })
}

func stepIndex(step string) int {
	for i, n := range dockerSteps {
		if n == step {
			return i
		}
	}
	return -1
}

func (s *Service) dockerRun(ctx context.Context, j *jobs.Job, id string) error {
	// A half-finished engine upgrade is worse than a finished one: this job ignores Cancel.
	ctx = context.WithoutCancel(ctx)
	rec, err := s.o.App.FindRecordById(ColDocker, id)
	if err != nil {
		return fmt.Errorf("find docker update: %w", err)
	}
	actor := rec.GetString("actor")
	for i, name := range dockerSteps {
		if stepIndex(rec.GetString("step")) >= i {
			continue
		}
		j.Progress(float64(i)/float64(len(dockerSteps))*100, name)
		j.Logf("Step %d of %d: %s", i+1, len(dockerSteps), name)
		if err := s.dockerStep(ctx, j, rec, name, actor); err != nil {
			return s.dockerFailed(ctx, j, rec, actor, err)
		}
		rec.Set("step", name)
		if err := s.o.App.Save(rec); err != nil {
			return fmt.Errorf("save step %s: %w", name, err)
		}
	}
	return s.dockerFinish(ctx, j, rec, actor)
}

func (s *Service) dockerPackagesNow() ([]string, error) {
	inst, err := s.installed()
	if err != nil {
		return nil, err
	}
	pkgs := names(dockerInstalled(inst))
	if len(pkgs) == 0 {
		return nil, ErrNoDocker
	}
	return pkgs, nil
}

func (s *Service) dockerStep(ctx context.Context, j *jobs.Job, rec *core.Record, step, actor string) error {
	var apps []string
	jsonField(rec, "apps", &apps)
	switch step {
	case "planned":
		if _, err := s.dockerPackagesNow(); err != nil {
			return err
		}
		running, err := s.runningApps(ctx)
		if err != nil {
			return err
		}
		inst, _ := s.installed()
		for _, p := range inst {
			if p.Name == "docker-ce" {
				rec.Set("fromVersion", p.Version)
			}
		}
		rec.Set("apps", running)
		j.Logf("%s will be stopped and started again.", plural(len(running), "app", "apps"))
	case "apps-stopped":
		s.stopApps(ctx, j, actor, apps)
	case "unheld":
		pkgs, err := s.dockerPackagesNow()
		if err != nil {
			return err
		}
		_, err = s.run(ctx, j, actor, "apt-mark", append([]string{"unhold"}, pkgs...)...)
		return err
	case "upgraded":
		pkgs, err := s.dockerPackagesNow()
		if err != nil {
			return err
		}
		if _, err := s.run(ctx, j, actor, "apt-get", "update"); err != nil {
			j.Logf("apt-get update failed (%v); upgrading from the lists on the box.", err)
		}
		return s.upgradeInUnit(ctx, j, actor, pkgs)
	case "held":
		pkgs, err := s.dockerPackagesNow()
		if err != nil {
			return err
		}
		_, err = s.run(ctx, j, actor, "apt-mark", append([]string{"hold"}, pkgs...)...)
		return err
	case "engine-up":
		if !s.waitEngine(ctx, j) {
			return errors.New("the Docker engine did not come back after the upgrade")
		}
	case "apps-started":
		var failed []string
		for _, slug := range apps {
			j.Logf("Starting %s", slug)
			if err := s.o.Apps.Start(ctx, slug, actor); err != nil {
				j.Logf("Could not start %s: %v", slug, err)
				failed = append(failed, slug)
			}
		}
		// A start that failed is reported by the verify step; the other apps still get checked.
		_ = failed
	case "verified":
		results := make([]AppResult, 0, len(apps))
		for _, slug := range apps {
			ok := s.waitHealthy(ctx, j, slug)
			r := AppResult{Slug: slug, OK: ok}
			if !ok {
				r.Detail = "did not become healthy"
			}
			results = append(results, r)
		}
		rec.Set("results", results)
	}
	return nil
}

// dockerFinish records the outcome after the last step: succeeded when every app is healthy.
func (s *Service) dockerFinish(ctx context.Context, j *jobs.Job, rec *core.Record, actor string) error {
	var results []AppResult
	jsonField(rec, "results", &results)
	var down []string
	for _, r := range results {
		if !r.OK {
			down = append(down, r.Slug)
		}
	}
	if inst, err := s.installed(); err == nil {
		for _, p := range inst {
			if p.Name == "docker-ce" {
				rec.Set("toVersion", p.Version)
			}
		}
	}
	rec.Set("finishedAt", types.NowDateTime())
	// The stored list still names the packages that were just installed; without this the page offers the update again until the
	// next daily check. A failed re-check must not fail an update that worked.
	if cerr := s.check(ctx, j, actor, false); cerr != nil {
		j.Logf("Docker is updated, but the list of updates could not be refreshed: %v", cerr)
	}
	if len(down) > 0 {
		msg := "These apps did not come back healthy: " + strings.Join(down, ", ")
		rec.Set("status", "failed")
		rec.Set("error", msg)
		_ = s.o.App.Save(rec)
		s.note("host.docker.apps", activity.Failed, "Docker was updated, but some apps did not come back", strings.Join(down, ", "), actor)
		return errors.New(msg)
	}
	rec.Set("status", "succeeded")
	rec.Set("error", "")
	if err := s.o.App.Save(rec); err != nil {
		return err
	}
	s.note("host.docker.updated", activity.Info, fmt.Sprintf("Docker updated to %s", rec.GetString("toVersion")), "", actor)
	j.Logf("Docker is updated and every app is healthy.")
	return nil
}

// dockerFailed puts the host back as far as it can (packages held, apps started) and records the failure. The apps
// are started without waiting and there is no retry: an alert tells the person.
func (s *Service) dockerFailed(ctx context.Context, j *jobs.Job, rec *core.Record, actor string, cause error) error {
	j.Logf("Failed: %v", cause)
	step := stepIndex(rec.GetString("step"))
	if pkgs, err := s.dockerPackagesNow(); err == nil && step >= stepIndex("unheld") {
		if _, err := s.run(ctx, j, actor, "apt-mark", append([]string{"hold"}, pkgs...)...); err != nil {
			j.Logf("Could not hold the Docker packages again: %v", err)
		}
	}
	if step >= stepIndex("apps-stopped") {
		var apps []string
		jsonField(rec, "apps", &apps)
		if s.waitEngine(ctx, j) {
			for _, slug := range apps {
				if err := s.o.Apps.Start(ctx, slug, actor); err != nil {
					j.Logf("Could not start %s: %v", slug, err)
				}
			}
		}
	}
	rec.Set("status", "failed")
	rec.Set("error", cause.Error())
	rec.Set("finishedAt", types.NowDateTime())
	_ = s.o.App.Save(rec)
	s.note("host.docker.failed", activity.Failed, "The Docker update failed", cause.Error(), actor)
	return cause
}

// resumeDocker continues a run that Yard's own restart interrupted. It returns true when it took over.
func (s *Service) resumeDocker(ctx context.Context) bool {
	rec, err := s.lastRun()
	if err != nil || rec == nil || rec.GetString("status") != "running" {
		return false
	}
	attempts := rec.GetInt("attempts") + 1
	rec.Set("attempts", attempts)
	if err := s.o.App.Save(rec); err != nil {
		s.o.App.Logger().Warn("resume docker update", "error", err)
		return true
	}
	id, actor := rec.Id, rec.GetString("actor")
	if actor == "" {
		actor = "system"
	}
	_ = audit.Log(s.o.App, audit.Entry{Actor: "system", Action: "host.docker.resume", Target: id, Detail: map[string]any{"step": rec.GetString("step"), "attempt": attempts}})
	_, err = s.o.Jobs.Start(actor, KindDocker, Lane, func(ctx context.Context, j *jobs.Job) error {
		if attempts > maxAttempts {
			return s.dockerFailed(context.WithoutCancel(ctx), j, rec, actor, fmt.Errorf("Yard restarted %d times during the update and stopped trying", maxAttempts))
		}
		j.Logf("Continuing the Docker update after Yard restarted (after step %q, attempt %d).", rec.GetString("step"), attempts)
		return s.dockerRun(ctx, j, id)
	})
	if err != nil {
		s.o.App.Logger().Warn("resume docker update", "error", err)
	}
	return true
}

// Resume continues an interrupted Docker update at Yard's start. Apps a restart stopped are started by internal/power's own Resume, the only resume path for restarts.
func (s *Service) Resume(ctx context.Context) {
	s.resumeDocker(ctx)
}

// UpdateIssues implements alerts.UpdatesSource: security updates still waiting after the rule's duration, a restart
// needed, and apps that did not come back after a Docker update or a restart.
func (s *Service) UpdateIssues() ([]alerts.UpdateIssue, error) {
	rec, err := s.state()
	if err != nil {
		return nil, err
	}
	var out []alerts.UpdateIssue
	var pkgs []Package
	jsonField(rec, "packages", &pkgs)
	if c := Count(pkgs); c.Security > 0 {
		out = append(out, alerts.UpdateIssue{Key: "host-updates:security", Level: alerts.LevelWatch, Link: "/host",
			Title:  fmt.Sprintf("%s waiting", plural(c.Security, "security update", "security updates")),
			Detail: "Install them from Host, or leave them to automatic security updates."})
	}
	if rec.GetBool("restartRequired") {
		var why []string
		jsonField(rec, "restartReasons", &why)
		out = append(out, alerts.UpdateIssue{Key: "host-updates:restart", Level: alerts.LevelWatch, Link: "/host",
			Title: "The server needs a restart", Detail: "An update needs a restart to take effect: " + strings.Join(why, ", ")})
	}
	down, err := s.appsDown()
	if err != nil {
		return nil, err
	}
	if len(down.slugs) > 0 {
		out = append(out, alerts.UpdateIssue{Key: down.key, Level: alerts.LevelFailed, Link: "/apps", Immediate: true,
			Title: down.title, Detail: strings.Join(down.slugs, ", ")})
	}
	if last, err := s.lastRun(); err == nil && last != nil && last.GetString("status") == "failed" {
		if msg := last.GetString("error"); msg != "" && !strings.HasPrefix(msg, "These apps") {
			out = append(out, alerts.UpdateIssue{Key: "docker-update:failed", Level: alerts.LevelWatch, Link: "/host", Immediate: true,
				Title: "The Docker update failed", Detail: msg})
		}
	}
	return out, nil
}

type downApps struct {
	key, title string
	slugs      []string
}

// appsDown lists the apps a failed Docker update left down, that are still not running healthy.
func (s *Service) appsDown() (downApps, error) {
	var candidates []string
	d := downApps{}
	if last, err := s.lastRun(); err == nil && last != nil && last.GetString("status") == "failed" {
		var res []AppResult
		jsonField(last, "results", &res)
		for _, r := range res {
			if !r.OK {
				candidates = append(candidates, r.Slug)
			}
		}
		d.key, d.title = "docker-update:apps", "Apps did not come back after the Docker update"
	}
	if len(candidates) == 0 || s.o.Apps == nil {
		return downApps{}, nil
	}
	list, err := s.o.Apps.List(context.Background())
	if err != nil {
		return downApps{}, err
	}
	healthy := map[string]bool{}
	for _, a := range list {
		healthy[a.Slug] = a.Running && a.Healthy
	}
	for _, slug := range candidates {
		if !healthy[slug] {
			d.slugs = append(d.slugs, slug)
		}
	}
	return d, nil
}
