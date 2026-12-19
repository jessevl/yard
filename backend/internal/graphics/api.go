// @file api.go
// @description The graphics card's endpoints (docs/api/graphics.md): GET /api/yard/host/graphics (Status), GET /api/yard/host/graphics/plan (what a setup would install) and POST /api/yard/host/graphics/setup (the job). Admin only.
// Used by: internal/server (wiring).
package graphics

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
	rt.GET("/api/yard/host/graphics", s.getStatus)
	rt.GET("/api/yard/host/graphics/plan", s.getPlan)
	rt.POST("/api/yard/host/graphics/setup", s.postSetup)
}

func (s *Service) getStatus(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	return e.JSON(http.StatusOK, s.Status(e.Request.Context()))
}

func (s *Service) getPlan(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	ctx := e.Request.Context()
	if st := s.Status(ctx); !st.CanSetUp {
		return e.Error(http.StatusConflict, "There is nothing to set up. "+st.Message, nil)
	}
	p, err := s.Preview(ctx, audit.UserActor(e.Auth))
	if err != nil {
		return e.InternalServerError("Yard could not work out what to install.", err)
	}
	return e.JSON(http.StatusOK, p)
}

func (s *Service) postSetup(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	j, err := s.SetUp(e.Request.Context(), audit.UserActor(e.Auth), e.RealIP())
	var not NotNow
	if errors.As(err, &not) {
		return e.Error(http.StatusConflict, not.Reason, nil)
	}
	if err != nil {
		return e.InternalServerError("Yard could not start the setup.", err)
	}
	return e.JSON(http.StatusAccepted, map[string]any{"job": map[string]string{"id": j.ID}})
}
