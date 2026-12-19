// @file api.go
// @description The folders and usage endpoints (contract: docs/api/folders.md): list, create, rename, delete, a folder's size history, and the usage view.
// Used by: internal/server (Routes).
package folders

import (
	"context"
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
	rt.GET("/api/yard/folders", s.list)
	rt.POST("/api/yard/folders", s.create)
	rt.PUT("/api/yard/folders/{id}", s.rename)
	rt.DELETE("/api/yard/folders/{id}", s.remove)
	rt.GET("/api/yard/folders/{id}/history", s.history)
	rt.GET("/api/yard/storage/usage", s.usage)
	rt.POST("/api/yard/storage/usage/measure", s.measure)
}

func fail(e *core.RequestEvent, err error, what string) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return e.NotFoundError("That folder is not here.", nil)
	case errors.Is(err, ErrInvalid):
		return e.BadRequestError(trim(err, ErrInvalid), nil)
	case errors.Is(err, ErrConflict):
		return e.Error(http.StatusConflict, trim(err, ErrConflict), nil)
	}
	return e.InternalServerError(what, err)
}

func trim(err, sentinel error) string {
	return strings.TrimPrefix(err.Error(), sentinel.Error()+": ")
}

func (s *Service) audit(e *core.RequestEvent, action, target string, detail map[string]any) {
	if err := audit.Log(s.app, audit.Entry{Actor: audit.UserActor(e.Auth), Action: action, Target: target, IP: e.RealIP(), Detail: detail}); err != nil {
		s.app.Logger().Error("audit write failed", "action", action, "error", err)
	}
}

func (s *Service) list(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	vs, err := s.List(e.Request.Context())
	if err != nil {
		return fail(e, err, "Could not read the folders.")
	}
	return e.JSON(http.StatusOK, vs)
}

func (s *Service) create(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var in Input
	if err := e.BindBody(&in); err != nil {
		return e.BadRequestError("Send the folder as JSON.", err)
	}
	v, err := s.Create(audit.UserActor(e.Auth), in)
	if err != nil {
		return fail(e, err, "Could not create the folder.")
	}
	s.audit(e, "folder.create", v.Name, map[string]any{"disk": v.DiskName, "path": v.Path})
	return e.JSON(http.StatusCreated, v)
}

func (s *Service) rename(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var in Input
	if err := e.BindBody(&in); err != nil {
		return e.BadRequestError("Send the folder as JSON.", err)
	}
	v, err := s.Rename(e.Request.PathValue("id"), in.Name)
	if err != nil {
		return fail(e, err, "Could not rename the folder.")
	}
	s.audit(e, "folder.rename", v.Name, nil)
	return e.JSON(http.StatusOK, v)
}

func (s *Service) remove(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	id := e.Request.PathValue("id")
	if err := s.Delete(id); err != nil {
		return fail(e, err, "Could not remove the folder.")
	}
	s.audit(e, "folder.delete", id, nil)
	return e.NoContent(http.StatusNoContent)
}

func (s *Service) history(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	rng := e.Request.URL.Query().Get("range")
	if rng == "" {
		rng = "30d"
	}
	pts, err := s.HistoryPoints(e.Request.Context(), e.Request.PathValue("id"), rng)
	if err != nil {
		return fail(e, err, "Could not read the history.")
	}
	return e.JSON(http.StatusOK, map[string]any{"range": rng, "points": pts})
}

func (s *Service) usage(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	u, err := s.Usage(e.Request.Context())
	if err != nil {
		return fail(e, err, "Could not build the usage view.")
	}
	return e.JSON(http.StatusOK, u)
}

// measure starts a measurement in the background and returns at once.
func (s *Service) measure(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	go s.Measure(context.Background())
	return e.JSON(http.StatusAccepted, map[string]bool{"measuring": true})
}
