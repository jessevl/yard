// @file api.go
// @description Settings, Compass's endpoints (docs/api/compass.md): GET /api/yard/compass (Status), PUT /api/yard/compass {"on"} (switch on or off), PUT /api/yard/compass/apps/{id} {"on"} (one app's connection), POST /api/yard/compass/check (look for a newer release now), POST /api/yard/compass/update and POST /api/yard/compass/remove {"models"}; GET /api/yard/compass/insight and /history are in insight.go. Every one is admin only, every change is audited, and each answers without a token in it.
// Used by: internal/server (wiring).
package compass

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

// Routes registers the endpoints.
func (s *Service) Routes(rt *router.Router[*core.RequestEvent]) {
	rt.GET("/api/yard/compass", s.getHandler)
	rt.GET("/api/yard/compass/insight", s.insightHandler)
	rt.GET("/api/yard/compass/history", s.historyHandler)
	rt.PUT("/api/yard/compass", s.putHandler)
	rt.PUT("/api/yard/compass/apps/{id}", s.appHandler)
	rt.POST("/api/yard/compass/check", s.checkHandler)
	rt.POST("/api/yard/compass/update", s.updateHandler)
	rt.POST("/api/yard/compass/remove", s.removeHandler)
}

func (s *Service) getHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	return e.JSON(http.StatusOK, s.Status(e.Request.Context()))
}

type onBody struct {
	On *bool `json:"on"`
}

// jobAnswer is the answer of a change that runs as a job.
func jobAnswer(e *core.RequestEvent, id string, err error) error {
	switch {
	case errors.Is(err, errNotOn):
		return e.JSON(http.StatusConflict, map[string]string{"message": err.Error()})
	case err != nil:
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusAccepted, map[string]any{"job": map[string]string{"id": id}})
}

func (s *Service) putHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var b onBody
	if err := e.BindBody(&b); err != nil || b.On == nil {
		return e.BadRequestError("Send {\"on\": true or false}.", nil)
	}
	id, err := s.SetOn(audit.UserActor(e.Auth), e.RealIP(), *b.On)
	return jobAnswer(e, id, err)
}

func (s *Service) appHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var b onBody
	if err := e.BindBody(&b); err != nil || b.On == nil {
		return e.BadRequestError("Send {\"on\": true or false}.", nil)
	}
	ctx, cancel := context.WithTimeout(e.Request.Context(), 20*time.Second)
	defer cancel()
	err := s.SetApp(ctx, audit.UserActor(e.Auth), e.RealIP(), e.Request.PathValue("id"), *b.On)
	if errors.Is(err, ErrNoApp) {
		return e.NotFoundError("No such suite app.", nil)
	}
	if err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusOK, s.Status(ctx))
}

func (s *Service) checkHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	// A page that closes does not end the check: that would be kept as a registry that did not answer.
	u, err := s.CheckNow(context.WithoutCancel(e.Request.Context()))
	switch {
	case errors.Is(err, errNotOn), errors.Is(err, errNoCheck):
		return e.JSON(http.StatusConflict, map[string]string{"message": err.Error()})
	case err != nil:
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusOK, u)
}

func (s *Service) updateHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	id, err := s.Update(audit.UserActor(e.Auth), e.RealIP())
	return jobAnswer(e, id, err)
}

type removeBody struct {
	Models bool `json:"models"`
}

func (s *Service) removeHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var b removeBody
	if err := e.BindBody(&b); err != nil {
		return e.BadRequestError("Send {\"models\": true or false}.", nil)
	}
	id, err := s.Remove(audit.UserActor(e.Auth), e.RealIP(), b.Models)
	return jobAnswer(e, id, err)
}
