// @file api.go
// @description The media endpoints (docs/api/media.md): setup, one app's detail, password, key reveal and rotate. Every handler starts with auth.RequireAdmin.
// Used by: internal/server (wiring).
package media

import (
	"errors"
	"net/http"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"

	"yard/internal/audit"
	"yard/internal/auth"
	"yard/internal/diskguard"
)

// Routes registers the endpoints.
func (s *Service) Routes(rt *router.Router[*core.RequestEvent]) {
	rt.POST("/api/yard/media/setup", s.setupHandler)
	rt.POST("/api/yard/media/folders/match", s.matchHandler)
	rt.GET("/api/yard/media/{id}", s.detailHandler)
	rt.POST("/api/yard/media/{id}/password", s.passwordHandler)
	rt.POST("/api/yard/media/{id}/key/reveal", s.revealHandler)
	rt.POST("/api/yard/media/{id}/key/rotate", s.rotateHandler)
}

// fail turns an error into an answer.
func fail(e *core.RequestEvent, err error, what string) error {
	var p *Problem
	switch {
	case errors.As(err, &p):
		return e.JSON(http.StatusBadRequest, map[string]any{"status": http.StatusBadRequest, "message": p.Message})
	case errors.Is(err, ErrUnknown), errors.Is(err, ErrNotInstalled):
		return e.NotFoundError("That app is not installed.", nil)
	}
	if missing, ok := diskguard.As(err); ok {
		return e.JSON(http.StatusConflict, map[string]any{"status": http.StatusConflict, "message": missing.Error(), "disks": missing.Names})
	}
	return e.InternalServerError("Yard could not "+what+". "+errText(err), err)
}

func accepted(e *core.RequestEvent, jobID string) error {
	return e.JSON(http.StatusAccepted, map[string]any{"job": map[string]string{"id": jobID}})
}

func (s *Service) setupHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var req SetupRequest
	if err := e.BindBody(&req); err != nil {
		return e.BadRequestError("The request is not valid JSON.", err)
	}
	res, err := s.Setup(e.Request.Context(), audit.UserActor(e.Auth), e.RealIP(), req)
	if err != nil {
		return fail(e, err, "set up the media apps")
	}
	return e.JSON(http.StatusAccepted, res)
}

func (s *Service) detailHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	d, err := s.Detail(e.Request.PathValue("id"))
	if err != nil {
		return fail(e, err, "read that app")
	}
	return e.JSON(http.StatusOK, d)
}

func (s *Service) passwordHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var req struct {
		Password string `json:"password"`
	}
	if err := e.BindBody(&req); err != nil {
		return e.BadRequestError("The request is not valid JSON.", err)
	}
	id, err := s.ResetPassword(audit.UserActor(e.Auth), e.RealIP(), e.Request.PathValue("id"), req.Password)
	if err != nil {
		return fail(e, err, "reset that password")
	}
	return accepted(e, id)
}

func (s *Service) revealHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	key, err := s.RevealKey(audit.UserActor(e.Auth), e.RealIP(), e.Request.PathValue("id"))
	if err != nil {
		return fail(e, err, "show that key")
	}
	// The key is a secret: never cached.
	e.Response.Header().Set("Cache-Control", "no-store")
	return e.JSON(http.StatusOK, map[string]string{"apiKey": key})
}

func (s *Service) rotateHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	id, err := s.RotateKey(audit.UserActor(e.Auth), e.RealIP(), e.Request.PathValue("id"))
	if err != nil {
		return fail(e, err, "make a new key")
	}
	return accepted(e, id)
}

func (s *Service) matchHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	id, err := s.MatchFolders(audit.UserActor(e.Auth), e.RealIP())
	if err != nil {
		return fail(e, err, "point the apps at one folder")
	}
	return accepted(e, id)
}
