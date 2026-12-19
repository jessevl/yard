// @file api.go
// @description The disks endpoints (contract: docs/api/disks.md): the list, one disk's detail, the typed erase confirmation, setup, mount, eject, ignore, self-tests and their schedule, what a disk is for (use), and installing smartmontools.
// Used by: internal/server (Routes).
package disks

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"

	"yard/internal/audit"
	"yard/internal/auth"
	"yard/internal/hostexec"
	"yard/internal/jobs"
)

// Routes registers the disks endpoints. Every handler starts with auth.RequireAdmin.
func (s *Service) Routes(rt *router.Router[*core.RequestEvent]) {
	rt.GET("/api/yard/disks", s.list)
	rt.POST("/api/yard/disks/refresh", s.refreshHandler)
	rt.POST("/api/yard/disks/smart/install", s.installSmart)
	rt.GET("/api/yard/disks/{serial}", s.get)
	rt.DELETE("/api/yard/disks/{serial}", s.forget)
	rt.POST("/api/yard/disks/{serial}/erase-confirmation", s.eraseConfirmation)
	rt.POST("/api/yard/disks/{serial}/setup", s.setup)
	rt.POST("/api/yard/disks/{serial}/ignore", s.ignore)
	rt.POST("/api/yard/disks/{serial}/mount", s.mount)
	rt.POST("/api/yard/disks/{serial}/eject", s.eject)
	rt.POST("/api/yard/disks/{serial}/test", s.test)
	rt.PUT("/api/yard/disks/{serial}/schedule", s.putSchedule)
	rt.PUT("/api/yard/disks/{serial}/use", s.putUse)
}

// fail maps the service's errors to the status codes of docs/api/disks.md.
func fail(e *core.RequestEvent, err error, what string) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return e.NotFoundError("That disk is not here.", nil)
	case errors.Is(err, ErrInvalid):
		return e.BadRequestError(trimSentinel(err, ErrInvalid), nil)
	case errors.Is(err, ErrConflict):
		return e.Error(http.StatusConflict, trimSentinel(err, ErrConflict), nil)
	case errors.Is(err, hostexec.ErrNeedsConfirmation):
		return e.BadRequestError("Erasing needs a confirmation; ask for one first.", nil)
	}
	return e.InternalServerError(what, err)
}

// trimSentinel drops the "invalid request: " lead so the person reads only the reason.
func trimSentinel(err, sentinel error) string {
	return strings.TrimPrefix(err.Error(), sentinel.Error()+": ")
}

func (s *Service) key(e *core.RequestEvent) string {
	k, err := url.PathUnescape(e.Request.PathValue("serial"))
	if err != nil {
		return e.Request.PathValue("serial")
	}
	return k
}

// listResponse is GET /api/yard/disks.
type listResponse struct {
	Disks   []View  `json:"disks"`
	Summary Summary `json:"summary"`
	// SmartMissing: smartmontools is not installed on the host, so health cannot be read.
	SmartMissing bool      `json:"smartMissing"`
	CheckedAt    time.Time `json:"checkedAt"`
}

func (s *Service) list(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	vs := s.Views()
	s.mu.Lock()
	missing, at := s.smartMissing, s.devsAt
	s.mu.Unlock()
	return e.JSON(http.StatusOK, listResponse{Disks: vs, Summary: summarize(vs), SmartMissing: missing, CheckedAt: at})
}

func (s *Service) refreshHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	if err := s.Refresh(e.Request.Context()); err != nil {
		return e.InternalServerError("Could not read the disks.", err)
	}
	if err := s.RefreshSmart(e.Request.Context(), ""); err != nil {
		s.app.Logger().Warn("Could not read SMART", "error", err)
	}
	return s.list(e)
}

// Use is something that lives on a disk.
type Use struct {
	ID   string `json:"id,omitempty"`
	Name string `json:"name"`
	Path string `json:"path,omitempty"`
}

// Detail is GET /api/yard/disks/{serial}.
type Detail struct {
	View
	Smart    *Report   `json:"smart"`
	Baseline *Baseline `json:"baseline"`
	Schedule *Schedule `json:"schedule"`
	Folders  []Use     `json:"folders"`
	Apps     []Use     `json:"apps"`
	// AppsKnown is false when Yard could not ask Docker which apps use the disk.
	AppsKnown bool `json:"appsKnown"`
}

func (s *Service) get(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	key := s.key(e)
	v, ok := s.ViewOf(key)
	if !ok {
		return fail(e, ErrNotFound, "")
	}
	d := Detail{View: v, Folders: []Use{}, Apps: []Use{}}
	s.mu.Lock()
	if rep, ok := s.reports[key]; ok {
		d.Smart = &rep
	}
	s.mu.Unlock()
	if rec := s.record(key); rec != nil {
		var b Baseline
		_ = rec.UnmarshalJSONField("smartBaseline", &b)
		if b.History == nil {
			b.History = []Watched{}
		}
		sch := s.schedule(rec)
		d.Baseline, d.Schedule = &b, &sch
		for _, f := range s.folderRecords(rec.Id) {
			d.Folders = append(d.Folders, Use{ID: f.Id, Name: f.GetString("name"), Path: v.Mount + "/" + f.GetString("path")})
		}
	}
	if s.opts.Apps != nil && v.Mount != "" {
		if apps, err := s.opts.Apps.AppMounts(e.Request.Context()); err == nil {
			d.AppsKnown = true
			for _, a := range apps {
				if len(appsUsing([]AppMounts{a}, []string{v.Mount})) > 0 {
					d.Apps = append(d.Apps, Use{ID: a.Slug, Name: a.Name})
				}
			}
		}
	}
	return e.JSON(http.StatusOK, d)
}

type typedBody struct {
	Typed string `json:"typed"`
}

func (s *Service) eraseConfirmation(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var b typedBody
	if err := e.BindBody(&b); err != nil {
		return e.BadRequestError("Send the typed word as JSON.", err)
	}
	tok, exp, err := s.EraseToken(s.key(e), b.Typed)
	if err != nil {
		return fail(e, err, "Could not prepare the erase.")
	}
	s.audit(e, "disk.erase.confirmed", s.key(e), nil)
	return e.JSON(http.StatusOK, map[string]any{"token": tok, "expiresAt": exp})
}

func (s *Service) audit(e *core.RequestEvent, action, target string, detail map[string]any) {
	if err := audit.Log(s.app, audit.Entry{Actor: audit.UserActor(e.Auth), Action: action, Target: target, IP: e.RealIP(), Detail: detail}); err != nil {
		s.app.Logger().Error("audit write failed", "action", action, "error", err)
	}
}

func (s *Service) jobResponse(e *core.RequestEvent, j *jobs.Job) error {
	return e.JSON(http.StatusAccepted, map[string]string{"jobId": j.ID})
}

func (s *Service) setup(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var req SetupRequest
	if err := e.BindBody(&req); err != nil {
		return e.BadRequestError("Send the setup as JSON.", err)
	}
	key := s.key(e)
	j, err := s.Setup(audit.UserActor(e.Auth), key, req)
	if err != nil {
		return fail(e, err, "Could not start the setup.")
	}
	s.audit(e, "disk.setup", key, map[string]any{"mode": req.Mode, "name": req.Name, "fs": req.FS, "role": req.Role, "use": req.Use, "job": j.ID})
	return s.jobResponse(e, j)
}

type ignoreBody struct {
	Ignore bool `json:"ignore"`
}

func (s *Service) ignore(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var b ignoreBody
	if err := e.BindBody(&b); err != nil {
		return e.BadRequestError("Send {\"ignore\": true} or false.", err)
	}
	if err := s.Ignore(s.key(e), b.Ignore); err != nil {
		return fail(e, err, "Could not change the disk.")
	}
	s.audit(e, "disk.ignore", s.key(e), map[string]any{"ignore": b.Ignore})
	return e.NoContent(http.StatusNoContent)
}

func (s *Service) forget(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	if err := s.Forget(audit.UserActor(e.Auth), s.key(e)); err != nil {
		return fail(e, err, "Could not forget the disk.")
	}
	s.audit(e, "disk.forget", s.key(e), nil)
	return e.NoContent(http.StatusNoContent)
}

func (s *Service) mount(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	if err := s.Mount(e.Request.Context(), audit.UserActor(e.Auth), s.key(e)); err != nil {
		return fail(e, err, "Could not mount the disk.")
	}
	s.audit(e, "disk.mount", s.key(e), nil)
	return e.NoContent(http.StatusNoContent)
}

func (s *Service) eject(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	if err := s.Eject(e.Request.Context(), audit.UserActor(e.Auth), s.key(e)); err != nil {
		return fail(e, err, "Could not eject the disk.")
	}
	s.audit(e, "disk.eject", s.key(e), nil)
	return e.NoContent(http.StatusNoContent)
}

type testBody struct {
	Kind string `json:"kind"`
}

func (s *Service) test(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var b testBody
	if err := e.BindBody(&b); err != nil {
		return e.BadRequestError("Send {\"kind\": \"short\"} or \"long\".", err)
	}
	if err := s.StartSelfTest(e.Request.Context(), audit.UserActor(e.Auth), s.key(e), b.Kind); err != nil {
		return fail(e, err, "Could not start the test.")
	}
	s.audit(e, "disk.test", s.key(e), map[string]any{"kind": b.Kind})
	return e.NoContent(http.StatusNoContent)
}

func (s *Service) putSchedule(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var in Schedule
	if err := e.BindBody(&in); err != nil {
		return e.BadRequestError("Send the schedule as JSON.", err)
	}
	out, err := s.SetSchedule(s.key(e), in)
	if err != nil {
		return fail(e, err, "Could not save the schedule.")
	}
	s.audit(e, "disk.schedule", s.key(e), nil)
	return e.JSON(http.StatusOK, out)
}

type useBody struct {
	Use []string `json:"use"`
}

// putUse changes what a system or data disk is for.
func (s *Service) putUse(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var b useBody
	if err := e.BindBody(&b); err != nil {
		return e.BadRequestError("Send {\"use\": [\"apps\", \"files\"]} as JSON.", err)
	}
	before, after, res, err := s.SetUse(e.Request.Context(), audit.UserActor(e.Auth), s.key(e), b.Use)
	if err != nil {
		return fail(e, err, "Could not change what the disk is for.")
	}
	s.audit(e, "disk.use", s.key(e), map[string]any{"before": before, "after": after, "appsBind": res.Bind})
	if res.Bind == BindMade || res.Bind == BindRemoved {
		s.audit(e, "disk.apps-bind", s.key(e), map[string]any{"change": res.Bind, "target": AppsDir})
	}
	v, _ := s.ViewOf(s.key(e))
	return e.JSON(http.StatusOK, useAnswer{View: v, UseResult: res})
}

// useAnswer is the disk after the change, plus what happened to the Apps bind (appsBind: bound, unbound or pending; note: the sentence to show).
type useAnswer struct {
	View
	UseResult
}

// installSmart installs smartmontools on the host as a job (disk health needs smartctl).
func (s *Service) installSmart(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	actor := audit.UserActor(e.Auth)
	j, err := s.opts.Jobs.Start(actor, "disk.smart-install", "host:apt", func(ctx context.Context, j *jobs.Job) error {
		env := []string{"DEBIAN_FRONTEND=noninteractive"}
		j.Progress(10, "Reading the package list")
		if _, err := s.run(ctx, j, hostexec.Cmd{Name: "apt-get", Args: []string{"update"}, Env: env, Actor: actor}); err != nil {
			j.Logf("apt-get update failed (%v); trying the install anyway.", err)
		}
		j.Progress(40, "Installing smartmontools")
		if _, err := s.run(ctx, j, hostexec.Cmd{Name: "apt-get", Args: []string{"install", "-y", "--no-install-recommends", "smartmontools"}, Env: env, Actor: actor}); err != nil {
			return err
		}
		j.Progress(90, "Reading the disks")
		_ = s.RefreshSmart(ctx, "")
		return nil
	})
	if err != nil {
		return fail(e, err, "Could not start the install.")
	}
	s.audit(e, "disk.smart-install", "smartmontools", map[string]any{"job": j.ID})
	return s.jobResponse(e, j)
}
