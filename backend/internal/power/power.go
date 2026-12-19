// @file power.go
// @description Power: restart and shut down the host after stopping apps cleanly (reverse dependency order), remember which containers were running so they start again after boot, and expose RestartCleanly for the host-updates worker.
// Used by: internal/server (wiring); the host updates package calls Restarter.RestartCleanly after an update that needs a restart; docs/api/host.md.
//
// Why Yard records the running containers first: a container stopped with `docker stop` stays stopped after boot when its
// restart policy is `unless-stopped`, so a plain stop-then-reboot would bring the server back with every app down. The
// list is saved before the first stop, survives Yard's own restart, and Resume starts those containers once Docker is
// back, in dependency order, waiting for each to be healthy (health.go). A request that never reached the reboot (the bus refused) resumes at once.
package power

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/activity"
	"yard/internal/apps"
	"yard/internal/audit"
	"yard/internal/confirm"
	"yard/internal/docker"
	"yard/internal/jobs"
	"yard/internal/sysbus"
)

// Restarter is what other packages call to restart the host cleanly. The caller is responsible for being allowed to
// ask (an admin pressed a button, or a setting the admin made says so) and for not running while a backup or an
// update it does not own is in progress: RestartCleanly itself does not check, because the update job that calls it is
// itself a running job. Use Busy to ask what else is running.
type Restarter interface {
	RestartCleanly(ctx context.Context, actor, reason string) error
}

var _ Restarter = (*Service)(nil)

// Job kinds of the power actions; they never count as "busy" for each other's scheduling.
const (
	KindRestart  = "host.restart"
	KindShutdown = "host.shutdown"
	// Resource is the lane power jobs share, so two never run at once.
	Resource = "host:power"
)

// Options are what the service needs.
type Options struct {
	Docker docker.Engine
	Bus    sysbus.Bus
	// Confirm issues the token sysbus requires for a reboot or power-off.
	Confirm *confirm.Store
	Jobs    *jobs.Runner
	// Proc is the host's /proc, for the boot marker saved with the app list; nil means no marker (the boot is unknown).
	Proc fs.FS
	// Now is the clock; nil means time.Now.
	Now func() time.Time
	// ResumeAttempts and ResumeEvery bound how long Resume waits for Docker after boot; zero means 36 attempts, 5 seconds apart.
	ResumeAttempts int
	ResumeEvery    time.Duration
	// HealthTimeout is how long each started container gets to run and pass its health check, HealthPoll the step; zero means 5 minutes and 2 seconds.
	HealthTimeout time.Duration
	HealthPoll    time.Duration
	// SimulateBoot is for the example box: its "reboot" never takes the process down, so Resume would never run. After an accepted restart the
	// service waits BootDelay (zero means 6 seconds) and starts the saved apps again, in order, as the real boot would.
	SimulateBoot bool
	BootDelay    time.Duration
	// OnBoot runs at that moment, before the apps start again: what else a boot changes on the example box.
	OnBoot func()
}

// Service is the power service.
type Service struct {
	app  core.App
	opts Options
	mu   sync.Mutex // guards the power field of the settings record
}

// New returns the service.
func New(app core.App, opts Options) *Service {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.ResumeAttempts <= 0 {
		opts.ResumeAttempts = 36
	}
	if opts.ResumeEvery <= 0 {
		opts.ResumeEvery = 5 * time.Second
	}
	if opts.HealthTimeout <= 0 {
		opts.HealthTimeout = 5 * time.Minute
	}
	if opts.HealthPoll <= 0 {
		opts.HealthPoll = 2 * time.Second
	}
	return &Service{app: app, opts: opts}
}

// Schedule is the scheduled restart.
type Schedule struct {
	Enabled bool `json:"enabled"`
	// Time is the local time of day on the host ("04:00"), in the host's time zone.
	Time string `json:"time"`
	// Days are the weekdays it runs on, 0 (Sunday) to 6; empty means every day.
	Days []int `json:"days"`
	// LastRun is the date (host time) of the last scheduled attempt, so one day never restarts twice.
	LastRun string `json:"lastRun"`
}

// Pending is a restart in progress whose stopped apps must be started again.
type Pending struct {
	At         time.Time   `json:"at"`
	Reason     string      `json:"reason"`
	Action     string      `json:"action"` // restart or shutdown
	Containers []Container `json:"containers"`
	// Boot is the boot marker when the list was saved; Resume uses it to tell an earlier boot from the same one.
	Boot string `json:"boot,omitempty"`
}

// Container is a container that was running when apps were stopped; the order is the start order.
type Container struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type state struct {
	Schedule Schedule `json:"schedule"`
	Pending  *Pending `json:"pending,omitempty"`
	// NotBack are the containers the last restart did not bring back; the alert stays open while they are down.
	NotBack []NotBack `json:"notBack,omitempty"`
}

func (s *Service) load() (state, *core.Record, error) {
	rec, err := s.app.FindFirstRecordByFilter("settings", "id != ''")
	if err != nil {
		return state{}, nil, fmt.Errorf("settings: %w", err)
	}
	var st state
	if raw := rec.GetString("power"); raw != "" && raw != "null" {
		if err := json.Unmarshal([]byte(raw), &st); err != nil {
			return state{}, nil, fmt.Errorf("power settings: %w", err)
		}
	}
	if st.Schedule.Time == "" {
		st.Schedule.Time = "04:00"
	}
	if st.Schedule.Days == nil {
		st.Schedule.Days = []int{}
	}
	return st, rec, nil
}

// update loads the state, lets fn change it and saves it.
func (s *Service) update(fn func(*state)) (state, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, rec, err := s.load()
	if err != nil {
		return st, err
	}
	fn(&st)
	rec.Set("power", st)
	if err := s.app.Save(rec); err != nil {
		return st, fmt.Errorf("save power settings: %w", err)
	}
	return st, nil
}

func (s *Service) read() (state, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, _, err := s.load()
	return st, err
}

// Busy lists what is running that a restart would cut off: every queued or running job except power's own, as
// "kind resource". Empty means the host is free to restart.
func (s *Service) Busy() []string {
	recs, err := s.app.FindAllRecords(jobs.Collection, dbx.In("status", string(jobs.Queued), string(jobs.Running)))
	if err != nil {
		s.app.Logger().Error("power: list running jobs", "error", err)
		return []string{"unknown (the job list could not be read)"}
	}
	var out []string
	for _, r := range recs {
		if k := r.GetString("kind"); k != KindRestart && k != KindShutdown {
			out = append(out, strings.TrimSpace(k+" "+r.GetString("resource")))
		}
	}
	sort.Strings(out)
	return out
}

// cycling is true while a restart or shut down job of power's own is queued or running, or its saved list is still waiting for the boot.
func (s *Service) cycling() bool {
	recs, err := s.app.FindAllRecords(jobs.Collection, dbx.In("status", string(jobs.Queued), string(jobs.Running)))
	if err != nil {
		return false
	}
	for _, r := range recs {
		if k := r.GetString("kind"); k == KindRestart || k == KindShutdown {
			return true
		}
	}
	st, err := s.read()
	return err == nil && st.Pending != nil
}

// stopOrder returns the running user containers in the order to stop them: per compose project the reverse of the
// dependency order, projects by name, containers outside any project last. Yard's own containers stay up.
func stopOrder(cs []docker.Container) []docker.Container {
	groups := map[string][]docker.Container{}
	for _, c := range cs {
		if c.State != "running" || apps.IsSystem(c) {
			continue
		}
		groups[c.Labels[docker.LabelProject]] = append(groups[c.Labels[docker.LabelProject]], c)
	}
	names := make([]string, 0, len(groups))
	for n := range groups {
		if n != "" {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	var out []docker.Container
	for _, n := range names {
		g := apps.StartOrder(groups[n])
		slices.Reverse(g)
		out = append(out, g...)
	}
	loose := groups[""]
	sort.Slice(loose, func(i, j int) bool { return loose[i].Name() < loose[j].Name() })
	return append(out, loose...)
}

// stopApps stops every running app container, recording first which ones so they can be started again. A container
// that will not stop is logged and skipped: the host is going down anyway and Docker will end it.
func (s *Service) stopApps(ctx context.Context, action, reason string, logf func(string, ...any)) (Pending, error) {
	cs, err := s.opts.Docker.Containers(ctx)
	if err != nil {
		return Pending{}, fmt.Errorf("list containers: %w", err)
	}
	order := stopOrder(cs)
	p := Pending{At: s.opts.Now().UTC(), Reason: reason, Action: action, Boot: bootMarker(s.opts.Proc)}
	// Start order is the reverse of stop order.
	for i := len(order) - 1; i >= 0; i-- {
		p.Containers = append(p.Containers, Container{ID: order[i].ID, Name: order[i].Name()})
	}
	if _, err := s.update(func(st *state) { st.Pending, st.NotBack = &p, nil }); err != nil {
		return p, err
	}
	for _, c := range order {
		if err := ctx.Err(); err != nil {
			return p, err
		}
		logf("Stopping %s", c.Name())
		if err := s.opts.Docker.StopContainer(ctx, c.ID, 0); err != nil && !errors.Is(err, docker.ErrNotFound) {
			logf("%s did not stop cleanly: %v", c.Name(), err)
		}
	}
	return p, nil
}

// RestartCleanly stops apps in reverse dependency order, then restarts the host through logind. Apps that were running
// start again after boot (Resume). It returns once the restart was accepted; the host goes down a moment later.
func (s *Service) RestartCleanly(ctx context.Context, actor, reason string) error {
	return s.powerCycle(ctx, actor, reason, "restart", nil)
}

// RestartCleanlyLogged is RestartCleanly that writes each step (which app it stops, that it asks the host) to logf, so a job can show
// the stop order in its own log.
func (s *Service) RestartCleanlyLogged(ctx context.Context, actor, reason string, logf func(string, ...any)) error {
	return s.powerCycle(ctx, actor, reason, "restart", logf)
}

// ShutDownCleanly is RestartCleanly's counterpart for powering off. Apps are started again at the next boot, which
// is when a person turns the machine back on.
func (s *Service) ShutDownCleanly(ctx context.Context, actor, reason string) error {
	return s.powerCycle(ctx, actor, reason, "shutdown", nil)
}

// ErrInProgress is returned when a restart or shut down is already on its way.
var ErrInProgress = errors.New("a restart or shut down is already on its way")

func (s *Service) powerCycle(ctx context.Context, actor, reason, action string, logf func(string, ...any)) error {
	if logf == nil {
		logf = func(f string, a ...any) { s.app.Logger().Info(fmt.Sprintf(f, a...)) }
	}
	// A list of saved apps means an earlier cycle has stopped them and the host has not come back yet (Resume clears it at the next start,
	// and a refused reboot clears it at once). A second cycle would overwrite that list with the few containers still running, and
	// after the boot most apps would never be started.
	if st, err := s.read(); err == nil && st.Pending != nil {
		logf("A %s is already on its way (apps stopped at %s); not starting another.", st.Pending.Action, st.Pending.At.Format("15:04:05"))
		return ErrInProgress
	}
	logf("Stopping apps before the %s", action)
	p, err := s.stopApps(ctx, action, reason, logf)
	if err != nil {
		// Nothing was stopped that we cannot start again; make sure of it, then report.
		s.resumeNow(context.Background(), actor, logf)
		return err
	}
	if err := audit.Log(s.app, audit.Entry{Actor: actor, Action: "host.power", Target: action, Detail: map[string]any{
		"reason": reason, "stopped": len(p.Containers)}}); err != nil {
		s.app.Logger().Error("audit write failed", "action", "host.power", "error", err)
	}
	// The token authorises exactly this host action. The typed confirmation was checked by the caller (the endpoint
	// asks for the server's name; a schedule and an update are settings the admin made).
	sysAction := sysbus.ActionReboot
	if action == "shutdown" {
		sysAction = sysbus.ActionPowerOff
	}
	token, _ := s.opts.Confirm.IssueTarget(sysAction, confirm.TargetHost)
	logf("Apps stopped; asking the host to %s", action)
	if action == "shutdown" {
		err = s.opts.Bus.PowerOff(ctx, actor, token)
	} else {
		err = s.opts.Bus.Reboot(ctx, actor, token)
	}
	if err != nil {
		// The host is not going down: bring the apps back.
		s.resumeNow(context.Background(), actor, logf)
		return fmt.Errorf("%s: %w", action, err)
	}
	if s.opts.SimulateBoot && action == "restart" {
		delay := s.opts.BootDelay
		if delay <= 0 {
			delay = 6 * time.Second
		}
		go func() {
			time.Sleep(delay)
			if s.opts.OnBoot != nil {
				s.opts.OnBoot()
			}
			s.resumeNow(context.Background(), "system", func(f string, a ...any) { s.app.Logger().Info(fmt.Sprintf(f, a...)) })
		}()
	}
	return nil
}

// Resume starts the containers a restart stopped, once Docker answers. Call it at start-up in the background.
func (s *Service) Resume(ctx context.Context) {
	st, err := s.read()
	if err != nil || st.Pending == nil {
		return
	}
	answered := false
	for range s.opts.ResumeAttempts {
		if _, err := s.opts.Docker.Containers(ctx); err == nil {
			answered = true
			break
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(s.opts.ResumeEvery):
		}
	}
	logf := func(f string, a ...any) { s.app.Logger().Info(fmt.Sprintf(f, a...)) }
	if newBoot(st.Pending.Boot, bootMarker(s.opts.Proc)) {
		logf("The saved app list is from an earlier boot; starting those apps")
	}
	if !answered {
		// Docker never answered: a list we cannot act on must not stay behind, or Power would refuse every restart until someone cleared it.
		s.dropPending(st.Pending, "Docker did not answer after the start, so the apps from the earlier "+st.Pending.Action+" were not started again. Check Apps.")
		return
	}
	s.resumeNow(ctx, "system", logf)
}

// dropPending clears the saved list without starting anything and says so in the activity feed.
func (s *Service) dropPending(p *Pending, detail string) {
	if _, err := s.update(func(st *state) { st.Pending = nil }); err != nil {
		s.app.Logger().Error("power: clear pending", "error", err)
	}
	ev := activity.Event{Kind: "host.apps_not_started", Level: activity.Watch, Actor: "system",
		Title: fmt.Sprintf("%d apps were not started again after the %s", len(p.Containers), p.Action), Detail: detail}
	if _, err := activity.Record(s.app, ev); err != nil {
		s.app.Logger().Warn("power: record activity", "error", err)
	}
}

// staleAfter is how long a pending list stays trustworthy; after that someone may have stopped apps on purpose.
const staleAfter = 24 * time.Hour

func (s *Service) resumeNow(ctx context.Context, actor string, logf func(string, ...any)) {
	st, err := s.read()
	if err != nil || st.Pending == nil {
		return
	}
	p := *st.Pending
	if _, err := s.update(func(st *state) { st.Pending = nil }); err != nil {
		s.app.Logger().Error("power: clear pending", "error", err)
		return // without clearing, a later start would start them again; stop here
	}
	if p.Action == "restart" && s.opts.Now().Sub(p.At) > staleAfter {
		logf("Not starting apps from a restart %s ago", s.opts.Now().Sub(p.At).Round(time.Hour))
		return
	}
	var notBack []NotBack
	for _, c := range p.Containers {
		if ctx.Err() != nil {
			return
		}
		logf("Starting %s", c.Name)
		if err := s.opts.Docker.StartContainer(ctx, c.ID); err != nil {
			if !errors.Is(err, docker.ErrNotFound) {
				logf("%s did not start: %v", c.Name, err)
				notBack = append(notBack, NotBack{ID: c.ID, Name: c.Name})
			}
			continue
		}
		// The next container may depend on this one: wait until it runs and, with a health check, is healthy.
		if !s.waitReady(ctx, c.ID) {
			logf("%s did not become healthy in time", c.Name)
			notBack = append(notBack, NotBack{ID: c.ID, Name: c.Name})
		}
	}
	failed := len(notBack)
	if failed > 0 {
		if _, err := s.update(func(st *state) { st.NotBack = notBack }); err != nil {
			s.app.Logger().Error("power: save containers not back", "error", err)
		}
	}
	ev := activity.Event{Kind: "host.apps_started", Level: activity.Info, Actor: actor,
		Title: fmt.Sprintf("%d apps started again after the %s", len(p.Containers)-failed, p.Action)}
	if failed > 0 {
		ev.Level, ev.Detail = activity.Watch, fmt.Sprintf("%d containers did not come back healthy; check Apps.", failed)
	}
	if _, err := activity.Record(s.app, ev); err != nil {
		s.app.Logger().Warn("power: record activity", "error", err)
	}
}
