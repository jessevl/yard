// @file api.go
// @description Admin endpoints for Yard's own update (docs/api/selfupdate.md): status, check now, update now and the access token.
// Used by: internal/server.
package selfupdate

import (
	"errors"
	"net/http"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"

	"yard/internal/audit"
	"yard/internal/auth"
)

// Routes registers the endpoints.
func (s *Service) Routes(rt *router.Router[*core.RequestEvent]) {
	rt.GET("/api/yard/host/yard", s.status)
	rt.POST("/api/yard/host/yard/check", s.checkNow)
	rt.POST("/api/yard/host/yard/update", s.update)
	rt.PUT("/api/yard/host/yard/token", s.putToken)
	rt.DELETE("/api/yard/host/yard/token", s.deleteToken)
}

func (s *Service) writeStatus(e *core.RequestEvent) error {
	st, err := s.Status(e.Request.Context())
	if err != nil {
		return e.InternalServerError("Could not read the update state.", err)
	}
	return e.JSON(http.StatusOK, st)
}

func (s *Service) status(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	return s.writeStatus(e)
}

func (s *Service) checkNow(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	// A failed check is an answer ("can't check"), not an error: the screen shows it.
	s.CheckNow(e.Request.Context())
	return s.writeStatus(e)
}

func (s *Service) update(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var req Request
	if e.Request.ContentLength != 0 {
		if err := e.BindBody(&req); err != nil {
			return e.BadRequestError("Send {} or {\"version\": \"0.2.0\"}.", err)
		}
	}
	j, err := s.StartUpdate(Who{Actor: audit.UserActor(e.Auth), IP: e.RealIP()}, req)
	switch {
	case err == nil:
		return e.JSON(http.StatusAccepted, map[string]string{"jobId": j.ID})
	case errors.Is(err, ErrInvalid):
		return e.BadRequestError(err.Error(), nil)
	case errors.Is(err, ErrNoUpdate):
		return e.Error(http.StatusConflict, "No newer version is known. Check for updates first.", nil)
	case errors.Is(err, ErrBusy):
		return e.Error(http.StatusConflict, "An update is already running.", nil)
	case errors.Is(err, ErrUnsupported):
		return e.Error(http.StatusConflict, err.Error(), nil)
	}
	return e.Error(http.StatusBadGateway, "Could not start the update. Check that the Docker engine is running.", err)
}

func (s *Service) putToken(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var in struct {
		Token string `json:"token"`
	}
	if err := e.BindBody(&in); err != nil || in.Token == "" {
		return e.BadRequestError("Send {\"token\": \"<GitHub access token>\"}.", err)
	}
	return s.saveToken(e, in.Token)
}

func (s *Service) deleteToken(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	return s.saveToken(e, "")
}

func (s *Service) saveToken(e *core.RequestEvent, token string) error {
	err := s.SetToken(audit.UserActor(e.Auth), e.RealIP(), token)
	switch {
	case err == nil:
		// Look again at once: the saved result (often "needs a token") would otherwise stand until the next daily check.
		s.CheckNow(e.Request.Context())
		return s.writeStatus(e)
	case errors.Is(err, ErrInvalid):
		return e.BadRequestError(err.Error(), nil)
	}
	return e.InternalServerError("Could not store the token.", err)
}
