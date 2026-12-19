// @file api.go
// @description Admin endpoints for host updates (docs/api/host-updates.md): the stored list and restart state, check now, install now, a one-off schedule, settings, restart, and the Docker engine update.
// Used by: internal/server (wiring).
package hostupdates

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"

	"yard/internal/audit"
	"yard/internal/auth"
	"yard/internal/jobs"
)

// API serves the endpoints.
type API struct {
	S *Service
}

// RestartConfirmation is the word a person types before a restart; the UI sends it back as "confirm".
const RestartConfirmation = "restart"

// Routes registers the endpoints under /api/yard/host/updates.
func (a *API) Routes(rt *router.Router[*core.RequestEvent]) {
	const base = "/api/yard/host/updates"
	rt.GET(base, a.status)
	rt.POST(base+"/check", a.check)
	rt.POST(base+"/install", a.install)
	rt.POST(base+"/schedule", a.schedule)
	rt.GET(base+"/settings", a.getSettings)
	rt.PUT(base+"/settings", a.putSettings)
	rt.POST(base+"/restart", a.restart)
	rt.GET(base+"/docker", a.dockerStatus)
	rt.POST(base+"/docker/update", a.dockerUpdate)
}

// JobStarted is the answer to an endpoint that starts a job: follow it on /api/yard/jobs/{id}.
type JobStarted struct {
	JobID    string `json:"jobId"`
	Kind     string `json:"kind"`
	Resource string `json:"resource"`
}

func started(e *core.RequestEvent, j *jobs.Job) error {
	return e.JSON(http.StatusAccepted, JobStarted{JobID: j.ID, Kind: j.Kind, Resource: j.Resource})
}

// record audits a change before it is made: a change that can't be audited is not made.
func (a *API) record(e *core.RequestEvent, action string, detail map[string]any) error {
	if err := audit.Log(a.S.o.App, audit.Entry{Actor: audit.UserActor(e.Auth), Action: action, Target: "host", IP: e.RealIP(), Detail: detail}); err != nil {
		return e.InternalServerError("Could not record the change, so it was not made.", err)
	}
	return nil
}

// jobError turns a refusal to start into a response.
func jobError(e *core.RequestEvent, err error) error {
	switch {
	case errors.Is(err, ErrBusy):
		return e.Error(http.StatusConflict, "An update, restart or Docker update is already running. Wait for it to finish.", err)
	case errors.Is(err, ErrNoDocker):
		return e.Error(http.StatusConflict, "Docker is not installed from apt on this server, so Yard cannot update it.", err)
	}
	return e.InternalServerError("Could not start the job.", err)
}

func (a *API) status(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	st, err := a.S.Status(e.Request.Context())
	if err != nil {
		return e.InternalServerError("Could not read the update state.", err)
	}
	return e.JSON(http.StatusOK, st)
}

func (a *API) check(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	if err := a.record(e, "host.updates.check", nil); err != nil {
		return err
	}
	j, err := a.S.StartCheck(audit.UserActor(e.Auth))
	if err != nil {
		return jobError(e, err)
	}
	return started(e, j)
}

func (a *API) install(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	if err := a.record(e, "host.updates.install", nil); err != nil {
		return err
	}
	j, err := a.S.StartInstall(audit.UserActor(e.Auth), false)
	if err != nil {
		return jobError(e, err)
	}
	return started(e, j)
}

func (a *API) schedule(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var body struct {
		// At is an RFC 3339 time in the future, or null to clear the one-off install.
		At *string `json:"at"`
	}
	if err := e.BindBody(&body); err != nil {
		return e.BadRequestError(`Send {"at": "2026-11-01T03:30:00+01:00"} or {"at": null}.`, err)
	}
	var at *time.Time
	if body.At != nil {
		t, err := time.Parse(time.RFC3339, *body.At)
		if err != nil {
			return e.BadRequestError("The time must look like 2026-11-01T03:30:00+01:00.", err)
		}
		if !t.After(a.S.now()) {
			return e.BadRequestError("Pick a time in the future.", nil)
		}
		at = &t
	}
	if err := a.record(e, "host.updates.schedule", map[string]any{"at": body.At}); err != nil {
		return err
	}
	if err := a.S.SetOneOff(at); err != nil {
		return e.InternalServerError("Could not save the schedule.", err)
	}
	st, err := a.S.Settings()
	if err != nil {
		return e.InternalServerError("Could not read the settings.", err)
	}
	return e.JSON(http.StatusOK, st)
}

func (a *API) getSettings(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	st, err := a.S.Settings()
	if err != nil {
		return e.InternalServerError("Could not read the settings.", err)
	}
	return e.JSON(http.StatusOK, st)
}

// putSettings changes the settings it is given and keeps the rest. Turning automatic security updates on or off
// applies at once as a job, whose id comes back.
func (a *API) putSettings(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var body struct {
		AutoRestart *bool `json:"autoRestart"`
		Unattended  *bool `json:"unattended"`
		Schedule    *struct {
			Mode *string `json:"mode"`
			Time *string `json:"time"`
		} `json:"schedule"`
	}
	if err := e.BindBody(&body); err != nil {
		return e.BadRequestError("The settings could not be read.", err)
	}
	cur, err := a.S.Settings()
	if err != nil {
		return e.InternalServerError("Could not read the settings.", err)
	}
	next := cur
	if body.AutoRestart != nil {
		next.AutoRestart = *body.AutoRestart
	}
	if body.Unattended != nil {
		next.Unattended = *body.Unattended
	}
	if body.Schedule != nil {
		if body.Schedule.Mode != nil {
			next.Schedule.Mode = strings.TrimSpace(*body.Schedule.Mode)
		}
		if body.Schedule.Time != nil {
			next.Schedule.Time = strings.TrimSpace(*body.Schedule.Time)
		}
	}
	if msg := next.Validate(); msg != "" {
		return e.BadRequestError(msg, nil)
	}
	if err := a.record(e, "host.updates.settings", map[string]any{"autoRestart": next.AutoRestart, "unattended": next.Unattended,
		"mode": next.Schedule.Mode, "time": next.Schedule.Time}); err != nil {
		return err
	}
	if err := a.S.SaveSettings(next); err != nil {
		return e.InternalServerError("Could not save the settings.", err)
	}
	out := map[string]any{"settings": next}
	if next.Unattended != cur.Unattended {
		// A busy lane is not an error here: the scheduler applies the setting on its next look.
		if j, err := a.S.StartUnattended(audit.UserActor(e.Auth)); err == nil {
			out["jobId"] = j.ID
		}
	}
	return e.JSON(http.StatusOK, out)
}

func (a *API) restart(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var body struct {
		Confirm    string `json:"confirm"`
		WarnShares bool   `json:"warnShares"`
	}
	if err := e.BindBody(&body); err != nil {
		return e.BadRequestError(`Send {"confirm": "restart"}.`, err)
	}
	if strings.ToLower(strings.TrimSpace(body.Confirm)) != RestartConfirmation {
		return e.BadRequestError(`Type "restart" to confirm.`, nil)
	}
	if err := a.record(e, "host.updates.restart", map[string]any{"warnShares": body.WarnShares}); err != nil {
		return err
	}
	j, err := a.S.StartRestart(audit.UserActor(e.Auth), body.WarnShares)
	if err != nil {
		return jobError(e, err)
	}
	return started(e, j)
}

func (a *API) dockerStatus(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	rec, err := a.S.state()
	if err != nil {
		return e.InternalServerError("Could not read the Docker update state.", err)
	}
	return e.JSON(http.StatusOK, a.S.dockerInfo(rec))
}

func (a *API) dockerUpdate(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	if err := a.record(e, "host.docker.update", nil); err != nil {
		return err
	}
	j, err := a.S.StartDockerUpdate(audit.UserActor(e.Auth))
	if err != nil {
		return jobError(e, err)
	}
	return started(e, j)
}
