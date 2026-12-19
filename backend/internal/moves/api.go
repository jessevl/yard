// @file api.go
// @description The moves endpoints (contract: docs/api/moves.md): plan, start, list, get, pause, resume, cancel and the two steps that remove the old copy.
// Used by: internal/server (Routes).
package moves

import (
	"errors"
	"net/http"
	"strings"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"

	"yard/internal/audit"
	"yard/internal/auth"
)

// Routes registers the endpoints. Every handler starts with auth.RequireAdmin.
func (s *Service) Routes(rt *router.Router[*core.RequestEvent]) {
	rt.POST("/api/yard/moves/plan", s.plan)
	rt.POST("/api/yard/moves/rsync/install", s.installRsync)
	rt.POST("/api/yard/moves", s.start)
	rt.GET("/api/yard/moves/browse", s.browse)
	rt.GET("/api/yard/moves", s.list)
	rt.GET("/api/yard/moves/{id}", s.get)
	rt.POST("/api/yard/moves/{id}/pause", s.pause)
	rt.POST("/api/yard/moves/{id}/resume", s.resume)
	rt.POST("/api/yard/moves/{id}/cancel", s.cancel)
	rt.POST("/api/yard/moves/{id}/remove-source/confirmation", s.removeConfirmation)
	rt.POST("/api/yard/moves/{id}/remove-source", s.removeSource)
}

func fail(e *core.RequestEvent, err error, what string) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return e.NotFoundError("That move is not here.", nil)
	case errors.Is(err, ErrInvalid):
		return e.BadRequestError(strings.TrimPrefix(err.Error(), ErrInvalid.Error()+": "), nil)
	case errors.Is(err, ErrConflict):
		return e.Error(http.StatusConflict, strings.TrimPrefix(err.Error(), ErrConflict.Error()+": "), nil)
	}
	return e.InternalServerError(what, err)
}

func (s *Service) plan(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var req Request
	if err := e.BindBody(&req); err != nil {
		return e.BadRequestError("Send the move as JSON.", err)
	}
	m, err := s.Plan(e.Request.Context(), audit.UserActor(e.Auth), e.RealIP(), req)
	if err != nil {
		return fail(e, err, "Could not plan the move.")
	}
	return e.JSON(http.StatusOK, m)
}

func (s *Service) start(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var body struct {
		Plan string `json:"plan"`
	}
	if err := e.BindBody(&body); err != nil || body.Plan == "" {
		return e.BadRequestError(`Send the plan to start: {"plan": "<id>"}.`, err)
	}
	m, err := s.Start(audit.UserActor(e.Auth), e.RealIP(), body.Plan)
	if err != nil {
		return fail(e, err, "Could not start the move.")
	}
	return e.JSON(http.StatusAccepted, m)
}

func (s *Service) list(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	ms, err := s.List()
	if err != nil {
		return fail(e, err, "Could not read the moves.")
	}
	return e.JSON(http.StatusOK, ms)
}

func (s *Service) get(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	m, err := s.Get(e.Request.PathValue("id"))
	if err != nil {
		return fail(e, err, "Could not read the move.")
	}
	return e.JSON(http.StatusOK, m)
}

func (s *Service) pause(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	m, err := s.Pause(e.Request.Context(), audit.UserActor(e.Auth), e.RealIP(), e.Request.PathValue("id"))
	if err != nil {
		return fail(e, err, "Could not pause the move.")
	}
	return e.JSON(http.StatusAccepted, m)
}

func (s *Service) resume(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	m, err := s.Resume(audit.UserActor(e.Auth), e.RealIP(), e.Request.PathValue("id"))
	if err != nil {
		return fail(e, err, "Could not resume the move.")
	}
	return e.JSON(http.StatusAccepted, m)
}

func (s *Service) cancel(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	m, err := s.Cancel(e.Request.Context(), audit.UserActor(e.Auth), e.RealIP(), e.Request.PathValue("id"))
	if err != nil {
		return fail(e, err, "Could not cancel the move.")
	}
	return e.JSON(http.StatusAccepted, m)
}

func (s *Service) removeConfirmation(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var body struct {
		Name string `json:"name"`
	}
	if err := e.BindBody(&body); err != nil {
		return e.BadRequestError(`Send the typed name: {"name": "<folder name>"}.`, err)
	}
	c, err := s.RemoveSourceConfirmation(e.Request.Context(), e.Request.PathValue("id"), body.Name)
	if err != nil {
		return fail(e, err, "Could not confirm the removal.")
	}
	return e.JSON(http.StatusOK, c)
}

func (s *Service) removeSource(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var body struct {
		Confirm string `json:"confirm"`
	}
	if err := e.BindBody(&body); err != nil {
		return e.BadRequestError(`Send the confirmation token: {"confirm": "<token>"}.`, err)
	}
	m, err := s.RemoveSource(e.Request.Context(), audit.UserActor(e.Auth), e.RealIP(), e.Request.PathValue("id"), body.Confirm)
	if err != nil {
		return fail(e, err, "Could not remove the old copy.")
	}
	return e.JSON(http.StatusAccepted, m)
}

// installRsync installs rsync on the host as a job, for a plan that said it is missing.
func (s *Service) installRsync(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	actor := audit.UserActor(e.Auth)
	j, err := s.InstallRsync(actor)
	if err != nil {
		return e.InternalServerError("Could not start the install.", err)
	}
	s.auditMove(actor, e.RealIP(), "move.rsync-install", "rsync", map[string]any{"job": j.ID})
	return e.JSON(http.StatusAccepted, map[string]string{"jobId": j.ID})
}
