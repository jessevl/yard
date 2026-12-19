// @file api.go
// @description Admin endpoints for private registry sign-ins (docs/api/registries.md): list, add or replace, test and remove.
// Used by: internal/server.
package registries

import (
	"context"
	"errors"
	"net/http"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"

	"yard/internal/audit"
	"yard/internal/auth"
	"yard/internal/updates"
)

// Routes registers the endpoints.
func (s *Service) Routes(rt *router.Router[*core.RequestEvent]) {
	rt.GET("/api/yard/registries", s.list)
	rt.POST("/api/yard/registries", s.add)
	rt.POST("/api/yard/registries/{host}/test", s.test)
	rt.DELETE("/api/yard/registries/{host}", s.remove)
}

func (s *Service) list(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	views, err := s.List()
	if err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusOK, map[string]any{"registries": views})
}

func (s *Service) add(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var in struct {
		Host     string `json:"host"`
		Username string `json:"username"`
		Secret   string `json:"secret"`
	}
	if err := e.BindBody(&in); err != nil {
		return e.BadRequestError("Send {\"host\", \"username\", \"secret\"}.", nil)
	}
	v, err := s.Add(e.Request.Context(), audit.UserActor(e.Auth), in.Host, in.Username, in.Secret)
	switch {
	case err == nil:
		return e.JSON(http.StatusOK, map[string]any{"registry": v})
	case errors.Is(err, ErrInvalid):
		return e.BadRequestError(err.Error(), nil)
	case v.Host != "":
		return e.JSON(http.StatusOK, map[string]any{"registry": v, "warning": err.Error()})
	}
	return e.InternalServerError("", err)
}

func (s *Service) remove(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	err := s.Remove(e.Request.Context(), audit.UserActor(e.Auth), e.Request.PathValue("host"))
	switch {
	case err == nil:
		return e.NoContent(http.StatusNoContent)
	case errors.Is(err, ErrInvalid):
		return e.BadRequestError(err.Error(), nil)
	case errors.Is(err, ErrNotFound):
		return e.NotFoundError(err.Error(), nil)
	}
	// Removed, but the docker file could not be rewritten.
	return e.JSON(http.StatusOK, map[string]string{"warning": err.Error()})
}

// test answers 200 {"ok": bool, "message"} so the UI can show the registry's verdict; a bad name or a missing
// sign-in is a 400 or 404.
func (s *Service) test(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(e.Request.Context(), 20*time.Second)
	defer cancel()
	err := s.Test(ctx, e.Request.PathValue("host"))
	switch {
	case err == nil:
		return e.JSON(http.StatusOK, map[string]any{"ok": true})
	case errors.Is(err, ErrInvalid):
		return e.BadRequestError(err.Error(), nil)
	case errors.Is(err, ErrNotFound):
		return e.NotFoundError(err.Error(), nil)
	case errors.Is(err, updates.ErrUnauthorized):
		return e.JSON(http.StatusOK, map[string]any{"ok": false, "message": "The registry did not accept this user name and password or token."})
	}
	return e.JSON(http.StatusOK, map[string]any{"ok": false, "message": "Could not reach the registry: " + err.Error()})
}
