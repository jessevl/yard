// @file api.go
// @description Admin endpoints for shares (docs/api/shares.md): list with status, options for the editor, create, update, delete and apply.
// Used by: internal/server.
package shares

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
	rt.GET("/api/yard/shares", s.listHandler)
	rt.GET("/api/yard/shares/options", s.optionsHandler)
	rt.POST("/api/yard/shares", s.createHandler)
	rt.PATCH("/api/yard/shares/{id}", s.updateHandler)
	rt.DELETE("/api/yard/shares/{id}", s.deleteHandler)
	rt.POST("/api/yard/shares/apply", s.applyHandler)
	rt.POST("/api/yard/shares/{id}/make-writable", s.makeWritableHandler)
}

// Saved is the answer to a create or update. Warning is set when the share was saved but Samba could not be updated,
// so the screen can keep the share and say why it is not live yet.
type Saved struct {
	Share   View   `json:"share"`
	Warning string `json:"warning,omitempty"`
}

func (s *Service) listHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	ctx := e.Request.Context()
	shares, err := s.List(ctx)
	if err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusOK, map[string]any{"shares": shares, "status": s.Status(ctx)})
}

func (s *Service) optionsHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	folders, err := s.opts.Folders.List(e.Request.Context())
	if err != nil {
		return e.InternalServerError("", err)
	}
	people, err := s.people(e.Request.Context())
	if err != nil {
		return e.InternalServerError("", err)
	}
	if folders == nil {
		folders = []Folder{}
	}
	return e.JSON(http.StatusOK, map[string]any{"folders": folders, "people": people})
}

func (s *Service) createHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var in Input
	if err := e.BindBody(&in); err != nil {
		return e.BadRequestError("Send the share as JSON.", nil)
	}
	v, err := s.Create(e.Request.Context(), audit.UserActor(e.Auth), in)
	return saveResponse(e, http.StatusCreated, v, err)
}

func (s *Service) updateHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var in Input
	if err := e.BindBody(&in); err != nil {
		return e.BadRequestError("Send the share as JSON.", nil)
	}
	v, err := s.Update(e.Request.Context(), audit.UserActor(e.Auth), e.Request.PathValue("id"), in)
	return saveResponse(e, http.StatusOK, v, err)
}

func (s *Service) deleteHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	err := s.Delete(e.Request.Context(), audit.UserActor(e.Auth), e.Request.PathValue("id"))
	if err != nil && (errors.Is(err, ErrNotFound) || errors.Is(err, ErrInvalid)) {
		return failure(e, err)
	}
	if err != nil {
		// Deleted, but Samba could not be updated.
		return e.JSON(http.StatusOK, map[string]string{"warning": err.Error()})
	}
	return e.NoContent(http.StatusNoContent)
}

func (s *Service) applyHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	ctx := e.Request.Context()
	if err := s.Reconcile(ctx, audit.UserActor(e.Auth)); err != nil {
		return e.JSON(http.StatusOK, map[string]any{"status": s.Status(ctx), "warning": err.Error()})
	}
	return e.JSON(http.StatusOK, map[string]any{"status": s.Status(ctx)})
}

// failure maps this package's errors to HTTP statuses.
func failure(e *core.RequestEvent, err error) error {
	switch {
	case errors.Is(err, ErrInvalid):
		return e.BadRequestError(err.Error(), nil)
	case errors.Is(err, ErrConflict):
		return e.JSON(http.StatusConflict, map[string]string{"message": err.Error()})
	case errors.Is(err, ErrNotFound):
		return e.NotFoundError(err.Error(), nil)
	}
	return e.InternalServerError("", err)
}

func saveResponse(e *core.RequestEvent, okStatus int, v View, err error) error {
	switch {
	case err == nil:
		return e.JSON(okStatus, Saved{Share: v})
	case v.ID != "":
		return e.JSON(okStatus, Saved{Share: v, Warning: err.Error()})
	}
	return failure(e, err)
}

func (s *Service) makeWritableHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	job, err := s.MakeWritable(e.Request.Context(), audit.UserActor(e.Auth), e.Request.PathValue("id"))
	if err != nil {
		return failure(e, err)
	}
	return e.JSON(http.StatusAccepted, map[string]string{"jobId": job.ID})
}
