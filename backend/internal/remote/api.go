// @file api.go
// @description Admin endpoints for Tailscale (docs/api/network.md): status and devices, install, sign-in, sign-out and certificate.
// Used by: internal/server.
package remote

import (
	"context"
	"errors"
	"net/http"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"

	"yard/internal/audit"
	"yard/internal/auth"
)

// Routes registers the Tailscale endpoints.
func (s *Service) Routes(rt *router.Router[*core.RequestEvent]) {
	rt.GET("/api/yard/tailscale", s.statusHandler)
	rt.POST("/api/yard/tailscale/install", s.installHandler)
	rt.POST("/api/yard/tailscale/login", s.loginHandler)
	rt.POST("/api/yard/tailscale/logout", s.logoutHandler)
	rt.POST("/api/yard/tailscale/cert", s.certHandler)
}

func (s *Service) statusHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(e.Request.Context(), 10*time.Second)
	defer cancel()
	st, err := s.Status(ctx)
	if err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusOK, st)
}

func (s *Service) installHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	actor := audit.UserActor(e.Auth)
	job, err := s.Install(actor)
	if err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusAccepted, map[string]string{"job": job.ID})
}

func (s *Service) loginHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	res, err := s.Login(e.Request.Context(), audit.UserActor(e.Auth))
	if err != nil {
		return failure(e, err)
	}
	return e.JSON(http.StatusOK, res)
}

func (s *Service) logoutHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	if err := s.Logout(e.Request.Context(), audit.UserActor(e.Auth)); err != nil {
		return failure(e, err)
	}
	return e.NoContent(http.StatusNoContent)
}

func (s *Service) certHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	if err := s.EnsureCert(e.Request.Context(), audit.UserActor(e.Auth)); err != nil {
		return failure(e, err)
	}
	return e.NoContent(http.StatusNoContent)
}

// failure maps this package's errors: not installed or not connected are conflicts the UI explains, the rest failures.
func failure(e *core.RequestEvent, err error) error {
	switch {
	case errors.Is(err, ErrNotInstalled), errors.Is(err, ErrNotConnected), errors.Is(err, ErrNoDaemon):
		return e.JSON(http.StatusConflict, map[string]string{"message": err.Error()})
	}
	return e.JSON(http.StatusBadGateway, map[string]string{"message": err.Error()})
}
