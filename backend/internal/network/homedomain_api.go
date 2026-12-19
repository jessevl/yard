// @file homedomain_api.go
// @description Endpoints of the home domain (docs/api/network.md, "Home domain"): status, providers, domain list, save, test and remove.
// Used by: internal/server (through Service.Routes).
package network

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"

	"yard/internal/audit"
	"yard/internal/auth"
)

func (s *Service) homeRoutes(rt *router.Router[*core.RequestEvent]) {
	rt.GET("/api/yard/network/home-domain", s.homeGetHandler)
	rt.PUT("/api/yard/network/home-domain", s.homePutHandler)
	rt.DELETE("/api/yard/network/home-domain", s.homeDeleteHandler)
	rt.GET("/api/yard/network/home-domain/providers", s.homeProvidersHandler)
	rt.POST("/api/yard/network/home-domain/domains", s.homeDomainsHandler)
	rt.POST("/api/yard/network/home-domain/test", s.homeTestHandler)
	rt.POST("/api/yard/network/home-domain/apply-apps", s.homeApplyAppsHandler)
	rt.POST("/api/yard/network/home-domain/check", s.homeCheckHandler)
	rt.GET("/api/yard/network/home-domain/detect", s.homeDetectHandler)
}

func (s *Service) homeGetHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	ctx := e.Request.Context()
	return e.JSON(http.StatusOK, map[string]any{"homeDomain": s.HomeStatus(ctx)})
}

func (s *Service) homeProvidersHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	return e.JSON(http.StatusOK, map[string]any{"providers": Providers})
}

func (s *Service) homePutHandler(e *core.RequestEvent) error {
	if err := auth.RequireOwner(e); err != nil {
		return err
	}
	var b HomeInputBody
	if err := e.BindBody(&b); err != nil {
		return e.BadRequestError("Send {\"provider\", \"domain\", \"credentials\"}.", nil)
	}
	st, err := s.SetHome(e.Request.Context(), audit.UserActor(e.Auth), b)
	switch {
	case err == nil:
		return e.JSON(http.StatusOK, map[string]any{"homeDomain": st})
	case errors.Is(err, ErrInvalid):
		return failure(e, err)
	case st.Configured:
		return e.JSON(http.StatusOK, map[string]any{"homeDomain": st, "warning": err.Error()})
	}
	return e.InternalServerError("", err)
}

func (s *Service) homeDeleteHandler(e *core.RequestEvent) error {
	if err := auth.RequireOwner(e); err != nil {
		return err
	}
	recWarn, err := s.RemoveHome(e.Request.Context(), audit.UserActor(e.Auth))
	if err != nil && recWarn != "" {
		err = fmt.Errorf("%s; %w", recWarn, err)
	}
	switch {
	case err != nil:
		return e.JSON(http.StatusOK, map[string]string{"warning": err.Error()})
	case recWarn != "":
		return e.JSON(http.StatusOK, map[string]string{"warning": recWarn})
	}
	return e.NoContent(http.StatusNoContent)
}

func (s *Service) homeDomainsHandler(e *core.RequestEvent) error {
	if err := auth.RequireOwner(e); err != nil {
		return err
	}
	var b HomeInputBody
	if err := e.BindBody(&b); err != nil {
		return e.BadRequestError("Send {\"provider\", \"credentials\"}.", nil)
	}
	out, err := s.ListHomeDomains(e.Request.Context(), b)
	switch {
	case err == nil:
		return e.JSON(http.StatusOK, out)
	case errors.Is(err, ErrInvalid):
		return failure(e, err)
	}
	// The provider said no (a wrong token, say): the form shows it and offers the typed domain.
	return e.JSON(http.StatusOK, map[string]any{"listed": false, "domains": []string{}, "error": err.Error()})
}

// homeTestHandler answers 200 {"ok", "steps"} so the form can show where it stopped; bad input is a 400.
func (s *Service) homeTestHandler(e *core.RequestEvent) error {
	if err := auth.RequireOwner(e); err != nil {
		return err
	}
	var b HomeInputBody
	if err := e.BindBody(&b); err != nil {
		return e.BadRequestError("Send {\"provider\", \"domain\", \"credentials\"} or nothing to test the saved setting.", nil)
	}
	out, err := s.TestHome(e.Request.Context(), b)
	if err != nil {
		return failure(e, err)
	}
	return e.JSON(http.StatusOK, out)
}

// homeApplyAppsHandler starts the job that recreates the suite apps that wait for the home domain's names (owner only).
func (s *Service) homeApplyAppsHandler(e *core.RequestEvent) error {
	if err := auth.RequireOwner(e); err != nil {
		return err
	}
	if s.homeApps_ == nil {
		return e.BadRequestError("There are no suite apps to switch.", nil)
	}
	id, err := s.homeApps_.ApplyHomeApps(audit.UserActor(e.Auth))
	if err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusAccepted, map[string]any{"job": map[string]string{"id": id}})
}

// checkInterval is the shortest time between two forced checks: the button cannot hammer the provider's API.
const checkInterval = 10 * time.Second

// homeCheckHandler runs the maintenance pass now (the record, the checks) and answers like GET (owner only, as every
// action that can write at the provider).
func (s *Service) homeCheckHandler(e *core.RequestEvent) error {
	if err := auth.RequireOwner(e); err != nil {
		return err
	}
	if wait := s.claimForcedCheck(); wait > 0 {
		e.Response.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
		return e.JSON(http.StatusTooManyRequests, map[string]string{"message": "Checked a moment ago. Try again in a few seconds."})
	}
	ctx := e.Request.Context()
	s.Maintain(ctx, audit.UserActor(e.Auth), true)
	return e.JSON(http.StatusOK, map[string]any{"homeDomain": s.HomeStatus(ctx)})
}

// claimForcedCheck records a forced run and returns 0, or returns how long to wait when the last one was too recent.
func (s *Service) claimForcedCheck() time.Duration {
	h := &s.home
	h.mu.Lock()
	defer h.mu.Unlock()
	now := s.opts.Now()
	if since := now.Sub(h.forcedAt); !h.forcedAt.IsZero() && since >= 0 && since < checkInterval {
		return checkInterval - since
	}
	h.forcedAt = now
	return 0
}

// homeDetectHandler guesses the DNS provider from the domain's nameservers (owner only, like the form it feeds).
func (s *Service) homeDetectHandler(e *core.RequestEvent) error {
	if err := auth.RequireOwner(e); err != nil {
		return err
	}
	out, err := s.DetectProvider(e.Request.Context(), e.Request.URL.Query().Get("domain"))
	if err != nil {
		if errors.Is(err, ErrInvalid) {
			return failure(e, err)
		}
		// The lookup failed (no network): the form just keeps its own choice.
		return e.JSON(http.StatusOK, map[string]any{"provider": "", "nameservers": []string{}, "error": err.Error()})
	}
	return e.JSON(http.StatusOK, out)
}
