// @file hostupdates.go
// @description Wires host updates (apt listing and install, restarts, unattended upgrades, the Docker engine update) into the server, in one place so merges stay small.
// Used by: Setup in server.go.
package server

import (
	"context"
	"sync"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/alerts"
	"yard/internal/apps"
	"yard/internal/host"
	"yard/internal/hostupdates"
	"yard/internal/jobs"
)

// hostUpdateApps adapts the apps package to what the update procedures need.
type hostUpdateApps struct {
	svc     *apps.Service
	actions *apps.Actions
}

func (a hostUpdateApps) List(ctx context.Context) ([]hostupdates.AppInfo, error) {
	list, err := a.svc.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]hostupdates.AppInfo, 0, len(list.Apps))
	for _, app := range list.Apps {
		info := hostupdates.AppInfo{Slug: app.Slug, Name: app.Name}
		starting := false
		for _, c := range app.Containers {
			if c.State == "running" || c.State == "restarting" {
				info.Running = true
			}
			if c.Health == "starting" {
				starting = true
			}
		}
		info.Healthy = info.Running && app.State == apps.Running && !starting
		out = append(out, info)
	}
	return out, nil
}

func (a hostUpdateApps) Stop(ctx context.Context, slug, _ string) error {
	return a.actions.RunApp(ctx, slug, apps.ActionStop)
}

func (a hostUpdateApps) Start(ctx context.Context, slug, _ string) error {
	return a.actions.RunApp(ctx, slug, apps.ActionStart)
}

// hostUpdates is the service, its routes and its loop.
type hostUpdates struct {
	Service   *hostupdates.Service
	scheduler *hostupdates.Scheduler
}

func newHostUpdates(app core.App, h *host.Host, runner *jobs.Runner, svc *apps.Service, actions *apps.Actions) *hostUpdates {
	s := hostupdates.New(hostupdates.Options{App: app, Exec: h.Exec, FS: h.FS, Bus: h.Bus, Docker: h.Docker, Jobs: runner,
		Apps: hostUpdateApps{svc: svc, actions: actions}, Confirm: h.Confirm})
	return &hostUpdates{Service: s, scheduler: hostupdates.NewScheduler(s, hostupdates.SchedulerOptions{})}
}

// Routes registers /api/yard/host/updates.
func (u *hostUpdates) Routes(se *core.ServeEvent) {
	(&hostupdates.API{S: u.Service}).Routes(se.Router)
}

// Run resumes interrupted work and runs the schedule until ctx ends; call it only when Yard really serves.
func (u *hostUpdates) Run(ctx context.Context) { u.scheduler.Run(ctx) }

// updateSources joins the alert findings of host updates and of power (containers that did not come back after a
// restart), so one rule reports both. An error from either leaves the rule unevaluated.
type updateSources []alerts.UpdatesSource

func (u updateSources) UpdateIssues() ([]alerts.UpdateIssue, error) {
	var out []alerts.UpdateIssue
	for _, s := range u {
		is, err := s.UpdateIssues()
		if err != nil {
			return nil, err
		}
		out = append(out, is...)
	}
	return out, nil
}

// lateUpdates is an alerts source that is filled in after the alert engine exists (power is created later).
type lateUpdates struct {
	mu  sync.Mutex
	src alerts.UpdatesSource
}

func (l *lateUpdates) set(s alerts.UpdatesSource) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.src = s
}

func (l *lateUpdates) UpdateIssues() ([]alerts.UpdateIssue, error) {
	l.mu.Lock()
	s := l.src
	l.mu.Unlock()
	if s == nil {
		return nil, nil
	}
	return s.UpdateIssues()
}
