// @file api.go
// @description Power endpoints: state, the restart schedule, and restart and shut down as jobs. Admin only; restart and shut down need the server's name typed as confirmation, and refuse while something else is running.
// Used by: internal/server (wiring); docs/api/host.md.
package power

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"

	"yard/internal/audit"
	"yard/internal/auth"
	"yard/internal/jobs"
)

// Routes registers the endpoints.
func (s *Service) Routes(rt *router.Router[*core.RequestEvent]) {
	rt.GET("/api/yard/host/power", s.getState)
	rt.PUT("/api/yard/host/power/schedule", s.putSchedule)
	rt.POST("/api/yard/host/power/restart", func(e *core.RequestEvent) error { return s.request(e, "restart") })
	rt.POST("/api/yard/host/power/shutdown", func(e *core.RequestEvent) error { return s.request(e, "shutdown") })
}

// View is GET /api/yard/host/power.
type View struct {
	Schedule Schedule `json:"schedule"`
	// Busy lists what a restart now would cut off; empty means it can go ahead.
	Busy []string `json:"busy"`
	// Pending is set while apps stopped for a restart still have to be started again.
	Pending *Pending `json:"pending"`
}

func (s *Service) getState(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	st, err := s.read()
	if err != nil {
		return e.InternalServerError("", err)
	}
	busy := s.Busy()
	if busy == nil {
		busy = []string{}
	}
	return e.JSON(http.StatusOK, View{Schedule: st.Schedule, Busy: busy, Pending: st.Pending})
}

func (s *Service) putSchedule(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var in struct {
		Enabled bool   `json:"enabled"`
		Time    string `json:"time"`
		Days    []int  `json:"days"`
	}
	if err := e.BindBody(&in); err != nil {
		return e.BadRequestError("Send enabled, time and days.", nil)
	}
	if _, _, err := ParseClock(in.Time); err != nil {
		return e.BadRequestError(err.Error(), nil)
	}
	for _, d := range in.Days {
		if d < 0 || d > 6 {
			return e.BadRequestError("days are numbers from 0 (Sunday) to 6 (Saturday).", nil)
		}
	}
	days := slices.Compact(slices.Sorted(slices.Values(in.Days)))
	if days == nil {
		days = []int{}
	}
	st, err := s.update(func(st *state) {
		st.Schedule.Enabled, st.Schedule.Time, st.Schedule.Days = in.Enabled, in.Time, days
	})
	if err != nil {
		return e.InternalServerError("", err)
	}
	if err := audit.Log(s.app, audit.Entry{Actor: audit.UserActor(e.Auth), Action: "host.restart_schedule", IP: e.RealIP(),
		Target: in.Time, Detail: map[string]any{"enabled": in.Enabled, "days": days}}); err != nil {
		s.app.Logger().Error("audit write failed", "action", "host.restart_schedule", "error", err)
	}
	busy := s.Busy()
	if busy == nil {
		busy = []string{}
	}
	return e.JSON(http.StatusOK, View{Schedule: st.Schedule, Busy: busy, Pending: st.Pending})
}

// JobStarted is the answer to a restart or shutdown: follow it on /api/yard/jobs/{id}.
type JobStarted struct {
	JobID    string `json:"jobId"`
	Kind     string `json:"kind"`
	Resource string `json:"resource"`
}

// request starts a restart or shutdown job after the typed confirmation.
func (s *Service) request(e *core.RequestEvent, action string) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var in struct {
		Confirm string `json:"confirm"`
	}
	if err := e.BindBody(&in); err != nil {
		return e.BadRequestError("Send confirm with the name of the server.", nil)
	}
	ctx := e.Request.Context()
	if !s.nameMatches(ctx, in.Confirm) {
		return e.BadRequestError("Type the name of the server to confirm.", nil)
	}
	if busy := s.Busy(); len(busy) > 0 {
		return e.Error(http.StatusConflict, "Something is still running: "+strings.Join(busy, ", ")+". Wait for it to finish, then try again.", nil)
	}
	if s.cycling() {
		return e.Error(http.StatusConflict, "A restart or shut down is already on its way.", nil)
	}
	actor := audit.UserActor(e.Auth)
	kind := KindRestart
	if action == "shutdown" {
		kind = KindShutdown
	}
	reason := "requested by " + actor
	j, err := s.opts.Jobs.Start(actor, kind, Resource, func(_ context.Context, j *jobs.Job) error {
		// A background context: the HTTP request is long gone and the job must not be cut when it ends.
		return s.powerCycle(context.Background(), actor, reason, action, j.Logf)
	})
	if err != nil {
		return e.InternalServerError("Could not start the job.", err)
	}
	return e.JSON(http.StatusAccepted, JobStarted{JobID: j.ID, Kind: kind, Resource: Resource})
}

// nameMatches reports whether typed is the host name or the display name, ignoring case and surrounding space.
func (s *Service) nameMatches(ctx context.Context, typed string) bool {
	typed = strings.TrimSpace(typed)
	if typed == "" {
		return false
	}
	for _, get := range []func(context.Context) (string, error){s.opts.Bus.Hostname, s.opts.Bus.PrettyHostname} {
		if name, err := get(ctx); err == nil && name != "" && strings.EqualFold(name, typed) {
			return true
		}
	}
	return false
}
