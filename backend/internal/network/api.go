// @file api.go
// @description Admin endpoints for routes, the proxy, the local CA and forward auth (docs/api/network.md).
// Used by: internal/server.
package network

import (
	"context"
	"errors"
	"net/http"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"

	"yard/internal/audit"
	"yard/internal/auth"
)

// Routes registers the endpoints. verify and callback are the two that cannot start with RequireAdmin; see verify.go.
func (s *Service) Routes(rt *router.Router[*core.RequestEvent]) {
	rt.GET("/api/yard/routes", s.listHandler)
	rt.POST("/api/yard/routes", s.createHandler)
	rt.PATCH("/api/yard/routes/{id}", s.updateHandler)
	rt.DELETE("/api/yard/routes/{id}", s.deleteHandler)

	s.homeRoutes(rt)
	rt.GET("/api/yard/network/status", s.statusHandler)
	rt.POST("/api/yard/network/apply", s.applyHandler)
	rt.PATCH("/api/yard/network/acme", s.acmeHandler)
	rt.GET("/api/yard/network/public", s.publicHandler)
	rt.POST("/api/yard/network/public/check", s.publicCheckHandler)
	rt.GET("/api/yard/network/public-ip", s.publicIPGetHandler)
	rt.PUT("/api/yard/network/public-ip", s.publicIPPutHandler)
	rt.GET("/api/yard/network/gate", s.gateGetHandler)
	rt.PUT("/api/yard/network/gate", s.gatePutHandler)
	rt.PUT("/api/yard/network/local-names", s.localNamesHandler)
	rt.PUT("/api/yard/network/ipv6-home", s.ipv6HomeHandler)
	rt.GET("/api/yard/network/certificates", s.certificatesHandler)
	rt.GET("/api/yard/network/ca", s.caHandler)
	rt.GET("/api/yard/network/ca/root.crt", s.caDownloadHandler)

	rt.POST("/api/yard/auth/forward/grant", s.grantHandler)
	// PocketBase's rejectUnknownToken answers 401 to any Authorization header that is not a Yard token. Caddy forwards
	// the protected app's own request headers here (an app's Bearer or Basic credentials), and verify reads only the
	// cookie and never e.Auth, so the middleware is unbound on this route alone.
	rt.GET(VerifyPath, s.verify).Unbind(apis.DefaultRejectUnknownTokenMiddlewareId)
	rt.GET(callbackUpstreamPath, s.callback)
}

// RouteResult is the answer to a create or update. Warning is set when the route was saved but the proxy could not be
// updated, so the UI can keep the route and show why it is not live yet.
type RouteResult struct {
	Route   View   `json:"route"`
	Warning string `json:"warning,omitempty"`
}

func (s *Service) listHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	routes, err := s.List(e.Request.Context())
	if err != nil {
		return e.InternalServerError("", err)
	}
	yard, err := s.yardHost(e.Request.Context())
	if err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusOK, map[string]any{"routes": routes, "yardHost": yard, "gate": s.Gate()})
}

func (s *Service) createHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var b struct {
		RouteInput
		// ForwardAuth shadows the embedded field to tell "left out" from false.
		ForwardAuth *bool `json:"forwardAuth"`
	}
	if err := e.BindBody(&b); err != nil {
		return e.BadRequestError("Send the route as JSON.", nil)
	}
	in := b.RouteInput
	in.ForwardAuth = s.defaultForwardAuth(in, b.ForwardAuth)
	v, err := s.Create(e.Request.Context(), audit.UserActor(e.Auth), in)
	return routeResponse(e, http.StatusCreated, v, err)
}

func (s *Service) updateHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var in RouteInput
	if err := e.BindBody(&in); err != nil {
		return e.BadRequestError("Send the route as JSON.", nil)
	}
	v, err := s.Update(e.Request.Context(), audit.UserActor(e.Auth), e.Request.PathValue("id"), in)
	return routeResponse(e, http.StatusOK, v, err)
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
		// Deleted, but the proxy could not be updated.
		return e.JSON(http.StatusOK, map[string]string{"warning": err.Error()})
	}
	return e.NoContent(http.StatusNoContent)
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

func routeResponse(e *core.RequestEvent, okStatus int, v View, err error) error {
	switch {
	case err == nil:
		return e.JSON(okStatus, RouteResult{Route: v})
	case v.ID != "":
		return e.JSON(okStatus, RouteResult{Route: v, Warning: err.Error()})
	}
	return failure(e, err)
}

func (s *Service) statusHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(e.Request.Context(), 5*time.Second)
	defer cancel()
	st, err := s.Status(ctx)
	if err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusOK, st)
}

func (s *Service) applyHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	if err := s.Apply(e.Request.Context(), audit.UserActor(e.Auth)); err != nil {
		return e.JSON(http.StatusBadGateway, map[string]string{"message": err.Error()})
	}
	return e.NoContent(http.StatusNoContent)
}

type acmeBody struct {
	Directory string `json:"directory"`
	Email     string `json:"email"`
}

func (s *Service) acmeHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var b acmeBody
	if err := e.BindBody(&b); err != nil {
		return e.BadRequestError("Send {\"directory\", \"email\"}.", nil)
	}
	out, err := s.SetACME(e.Request.Context(), audit.UserActor(e.Auth), b.Directory, b.Email)
	if err != nil && !errors.Is(err, ErrInvalid) && out.Directory != "" {
		return e.JSON(http.StatusOK, map[string]any{"acme": out, "warning": err.Error()})
	}
	if err != nil {
		return failure(e, err)
	}
	return e.JSON(http.StatusOK, map[string]any{"acme": out})
}

func (s *Service) publicHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(e.Request.Context(), 40*time.Second)
	defer cancel()
	return e.JSON(http.StatusOK, NewPublicHelp(LANAddresses(), s.allDNS01(ctx)))
}

func (s *Service) caHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	_, info, err := s.RootPEM(e.Request.Context())
	if err != nil {
		return e.JSON(http.StatusServiceUnavailable, map[string]string{"message": err.Error()})
	}
	return e.JSON(http.StatusOK, map[string]any{"certificate": info, "platforms": TrustPlatforms})
}

// caDownloadHandler serves the root certificate. It is public by nature, so a phone can trust Yard before its
// first sign-in, but only to private and tailnet client addresses; anyone else must be a signed-in admin. ClientAddr
// believes X-Forwarded-For only from a loopback peer (yard-proxy), so a direct client cannot claim to be at home.
func (s *Service) caDownloadHandler(e *core.RequestEvent) error {
	if IsPublic(ClientAddr(e.Request)) {
		if err := auth.RequireAdmin(e); err != nil {
			return err
		}
	}
	pem, info, err := s.RootPEM(e.Request.Context())
	if err != nil {
		return e.JSON(http.StatusServiceUnavailable, map[string]string{"message": err.Error()})
	}
	h := e.Response.Header()
	h.Set("Content-Type", "application/x-x509-ca-cert")
	h.Set("Content-Disposition", `attachment; filename="`+info.File+`"`)
	_, err = e.Response.Write(pem)
	return err
}

func (s *Service) gateGetHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	return e.JSON(http.StatusOK, map[string]any{"gate": s.Gate()})
}

type gateBody struct {
	Enabled bool   `json:"enabled"`
	Host    string `json:"host"`
}

// gatePutHandler turns "Sign in from the internet" on or off. The owner only, and never from a gate-scoped
// session (RequireOwner refuses it through RequireAdmin): it decides what the internet can reach.
func (s *Service) gatePutHandler(e *core.RequestEvent) error {
	if err := auth.RequireOwner(e); err != nil {
		return err
	}
	var b gateBody
	if err := e.BindBody(&b); err != nil {
		return e.BadRequestError("Send {\"enabled\", \"host\"}.", nil)
	}
	out, err := s.SetGate(e.Request.Context(), audit.UserActor(e.Auth), b.Enabled, b.Host)
	if err != nil && !errors.Is(err, ErrInvalid) && !errors.Is(err, ErrConflict) && out.Host != "" {
		return e.JSON(http.StatusOK, map[string]any{"gate": out, "warning": err.Error()})
	}
	if err != nil {
		return failure(e, err)
	}
	return e.JSON(http.StatusOK, map[string]any{"gate": out})
}

type localNamesBody struct {
	On bool `json:"on"`
}

// localNamesHandler turns the announcing of .local names on or off and answers with the network status.
func (s *Service) localNamesHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var b localNamesBody
	if err := e.BindBody(&b); err != nil {
		return e.BadRequestError("Send {\"on\": true or false}.", nil)
	}
	ctx, cancel := context.WithTimeout(e.Request.Context(), 30*time.Second)
	defer cancel()
	_, err := s.SetLocalNames(ctx, audit.UserActor(e.Auth), b.On)
	var warning string
	if err != nil {
		if errors.Is(err, ErrInvalid) || errors.Is(err, ErrConflict) || s.LocalNamesOff() == b.On {
			return failure(e, err)
		}
		warning = err.Error()
	}
	st, serr := s.Status(ctx)
	if serr != nil {
		return e.InternalServerError("", serr)
	}
	if warning != "" {
		return e.JSON(http.StatusOK, map[string]any{"status": st, "warning": warning})
	}
	return e.JSON(http.StatusOK, map[string]any{"status": st})
}

type ipv6HomeBody struct {
	On bool `json:"on"`
}

// ipv6HomeHandler turns counting this network's IPv6 addresses as home on or off and answers with the network status.
func (s *Service) ipv6HomeHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var b ipv6HomeBody
	if err := e.BindBody(&b); err != nil {
		return e.BadRequestError("Send {\"on\": true or false}.", nil)
	}
	ctx, cancel := context.WithTimeout(e.Request.Context(), 30*time.Second)
	defer cancel()
	if err := s.SetIPv6Home(ctx, audit.UserActor(e.Auth), b.On); err != nil {
		return e.InternalServerError("", err)
	}
	st, err := s.Status(ctx)
	if err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusOK, map[string]any{"status": st})
}
