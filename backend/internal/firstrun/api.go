// @file api.go
// @description Admin endpoints for the first-run wizard (docs/api/firstrun.md): the server's name and time zone, and the wizard's progress.
// Used by: internal/server.
package firstrun

import (
	"errors"
	"net/http"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"

	"yard/internal/audit"
	"yard/internal/auth"
)

// Service is the wizard's backend.
type Service struct {
	app      core.App
	store    *Store
	identity *Identifier
}

// New returns a Service. changed is called after a host name change (see NewIdentifier).
func New(app core.App, id *Identifier) *Service {
	return &Service{app: app, store: NewStore(app), identity: id}
}

// Routes registers the endpoints.
func (s *Service) Routes(rt *router.Router[*core.RequestEvent]) {
	rt.GET("/api/yard/host/identity", s.getIdentity)
	rt.PUT("/api/yard/host/identity", s.putIdentity)
	rt.GET("/api/yard/wizard", s.getWizard)
	rt.PATCH("/api/yard/wizard", s.patchWizard)
}

func (s *Service) getIdentity(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	v, err := s.identity.Get(e.Request.Context())
	if err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusOK, v)
}

func (s *Service) putIdentity(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var in Identity
	if err := e.BindBody(&in); err != nil {
		return e.BadRequestError("Send {\"hostname\", \"prettyName\", \"timezone\"}.", nil)
	}
	v, warning, err := s.identity.Set(e.Request.Context(), audit.UserActor(e.Auth), in)
	if errors.Is(err, ErrInvalidIdentity) {
		return e.BadRequestError(err.Error(), nil)
	}
	if err != nil {
		return e.InternalServerError("", err)
	}
	out := map[string]any{"identity": v}
	if warning != nil {
		out["warning"] = warning.Error()
	}
	return e.JSON(http.StatusOK, out)
}

func (s *Service) getWizard(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	st, err := s.store.Get()
	if err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusOK, st)
}

func (s *Service) patchWizard(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var in Update
	if err := e.BindBody(&in); err != nil {
		return e.BadRequestError("Send {\"steps\": {…}, \"finished\": true}.", nil)
	}
	st, err := s.store.Apply(in)
	if errors.Is(err, ErrInvalid) {
		return e.BadRequestError(err.Error(), nil)
	}
	if err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusOK, st)
}
