// @file api.go
// @description Admin endpoints of the suite section: the three bundled apps with their install state, install one, and read the one-time link of a finished claim (docs/api/suite.md).
// Used by: internal/server (wiring).
package suite

import (
	"errors"
	"net/http"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"

	"yard/internal/audit"
	"yard/internal/auth"
	"yard/internal/diskguard"
)

// Routes registers the suite endpoints.
func (s *Service) Routes(rt *router.Router[*core.RequestEvent]) {
	rt.GET("/api/yard/suite", s.listHandler)
	rt.GET("/api/yard/suite/apps", s.switcherHandler)
	rt.GET("/api/yard/access", s.accessHandler)
	rt.PUT("/api/yard/access/{person}", s.accessPutHandler)
	// Sign-in with Yard: any signed-in person, for the app they open.
	rt.POST("/api/yard/oidc/authorize", s.authorizeHandler)
	rt.POST("/api/yard/suite/{id}/install", s.installHandler)
	rt.GET("/api/yard/suite/{id}/claim", s.claimHandler)
	rt.POST("/api/yard/suite/{id}/claim", s.refreshHandler)
	rt.POST("/api/yard/suite/{id}/reset-password", s.resetHandler)
	rt.POST("/api/yard/suite/{id}/db-admin", s.dbAdminHandler)
	rt.POST("/api/yard/suite/{id}/db-admin/login", s.dbAdminLoginHandler)
	rt.GET("/api/yard/suite/{id}/linked", s.linkedGetHandler)
	rt.PUT("/api/yard/suite/{id}/linked", s.linkedPutHandler)
}

// View is a suite app as GET /api/yard/suite returns it.
type View struct {
	App
	// Version and Image are what a new install uses: "latest" means the newest release, looked up when the install
	// starts. Minimum is the bundled floor.
	Version   string `json:"version"`
	Image     string `json:"image"`
	Minimum   string `json:"minimum"`
	Installed bool   `json:"installed"`
	State     string `json:"state"`
	Claim     string `json:"claim"`
	// DBAdminAvailable is true for an app with a database admin switch; DBAdmin is whether it is on.
	DBAdminAvailable bool `json:"dbAdminAvailable"`
	DBAdmin          bool `json:"dbAdmin"`
	// Managed is true when Yard manages the app's accounts (it has the suite secret): then the database admin is the app's own account.
	Managed bool `json:"managed"`
	// Placement is where the app's state and files live, or would go for a new install.
	Placement Placement `json:"placement"`
	// LinkedAvailable is true for an app that can show Yard folders read-only (Drift).
	LinkedAvailable bool `json:"linkedAvailable"`
}

func (s *Service) listHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	out := make([]View, 0, len(Apps))
	for _, a := range Apps {
		v, err := a.Version()
		if err != nil {
			return e.InternalServerError("Yard could not read the bundled apps.", err)
		}
		state, installed := s.deploy.State(a.ID)
		out = append(out, View{App: a, Version: "latest", Image: s.repo(a) + ":latest", Minimum: v, Installed: installed, State: state, Claim: s.claimStatus(a.ID), DBAdminAvailable: a.DBAdmin, DBAdmin: installed && s.dbAdminOn(a), Managed: installed && s.managedApp(a), Placement: s.placementOf(a), LinkedAvailable: a.LinkedSince != ""})
	}
	return e.JSON(http.StatusOK, map[string]any{"apps": out})
}

func (s *Service) installHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var req InstallRequest
	if err := e.BindBody(&req); err != nil {
		return e.BadRequestError("The request is not valid JSON.", err)
	}
	res, err := s.Install(e.Request.Context(), audit.UserActor(e.Auth), e.RealIP(), e.Request.PathValue("id"), req)
	var p *Problem
	switch {
	case err == nil:
		return e.JSON(http.StatusAccepted, map[string]any{"app": res.App, "jobs": map[string]string{"deploy": res.DeployJobID, "claim": res.ClaimJobID}, "version": res.Version, "note": res.Note, "retried": res.Retried, "placement": res.Placement})
	case errors.Is(err, ErrUnknown):
		return e.NotFoundError("There is no such app in the suite.", nil)
	case errors.Is(err, ErrInstalled):
		return e.JSON(http.StatusConflict, map[string]any{"status": http.StatusConflict, "message": "This app is already installed."})
	case errors.As(err, &p):
		return e.JSON(http.StatusUnprocessableEntity, map[string]any{"status": http.StatusUnprocessableEntity, "message": p.Message})
	}
	if missing, ok := diskguard.As(err); ok {
		return e.JSON(http.StatusConflict, map[string]any{"status": http.StatusConflict, "message": missing.Error(), "disks": missing.Names})
	}
	return e.InternalServerError("Yard could not install that. "+err.Error(), err)
}

func (s *Service) claimHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	cl, ok := s.ClaimLink(e.Request.PathValue("id"))
	if !ok {
		return e.NotFoundError("There is no link to open. Use \"Reset the admin password\" if the password is lost.", nil)
	}
	// The link is a secret: never cached.
	e.Response.Header().Set("Cache-Control", "no-store")
	return e.JSON(http.StatusOK, cl)
}

func (s *Service) refreshHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	jobID, err := s.RefreshClaim(audit.UserActor(e.Auth), e.RealIP(), e.Request.PathValue("id"))
	switch {
	case err == nil:
		return e.JSON(http.StatusAccepted, map[string]any{"job": map[string]string{"id": jobID}})
	case errors.Is(err, ErrUnknown), errors.Is(err, ErrNotInstalled):
		return e.NotFoundError("That app is not installed.", nil)
	case errors.Is(err, ErrSpent):
		return e.JSON(http.StatusConflict, map[string]any{"status": http.StatusConflict, "message": "This app is already set up. Use \"Reset the admin password\" to set a new one."})
	}
	return e.InternalServerError("Yard could not ask for a new link. "+err.Error(), err)
}

func (s *Service) resetHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var req struct {
		Password string `json:"password"`
	}
	if err := e.BindBody(&req); err != nil {
		return e.BadRequestError("The request is not valid JSON.", err)
	}
	jobID, err := s.ResetPassword(audit.UserActor(e.Auth), e.RealIP(), e.Request.PathValue("id"), req.Password)
	var p *Problem
	var old *TooOld
	switch {
	case err == nil:
		return e.JSON(http.StatusAccepted, map[string]any{"job": map[string]string{"id": jobID}})
	case errors.Is(err, ErrUnknown), errors.Is(err, ErrNotInstalled):
		return e.NotFoundError("That app is not installed.", nil)
	case errors.Is(err, ErrNoReset):
		return e.JSON(http.StatusUnprocessableEntity, map[string]any{"status": http.StatusUnprocessableEntity, "message": "This app cannot be reset from Yard."})
	case errors.As(err, &old):
		return e.JSON(http.StatusConflict, map[string]any{"status": http.StatusConflict, "message": old.Message})
	case errors.As(err, &p):
		return e.JSON(http.StatusUnprocessableEntity, map[string]any{"status": http.StatusUnprocessableEntity, "message": p.Message})
	}
	return e.InternalServerError("Yard could not reset that. "+err.Error(), err)
}

// dbAdminLoginHandler makes the database admin's password and answers {email, password} once, never stored.
func (s *Service) dbAdminLoginHandler(e *core.RequestEvent) error {
	if err := auth.RequireOwner(e); err != nil {
		return err
	}
	login, err := s.DBAdminLogin(e.Request.Context(), audit.UserActor(e.Auth), e.RealIP(), e.Request.PathValue("id"))
	var p *Problem
	var old *TooOld
	switch {
	case err == nil:
		e.Response.Header().Set("Cache-Control", "no-store")
		return e.JSON(http.StatusOK, login)
	case errors.Is(err, ErrUnknown), errors.Is(err, ErrNotInstalled):
		return e.NotFoundError("That app is not installed.", nil)
	case errors.Is(err, ErrNoDBAdmin):
		return e.JSON(http.StatusUnprocessableEntity, map[string]any{"status": http.StatusUnprocessableEntity, "message": "This app has no database admin switch."})
	case errors.Is(err, ErrDBAdminOff):
		return e.JSON(http.StatusConflict, map[string]any{"status": http.StatusConflict, "message": "Switch the database admin on first."})
	case errors.As(err, &old):
		return e.JSON(http.StatusConflict, map[string]any{"status": http.StatusConflict, "message": old.Message})
	case errors.As(err, &p):
		return e.JSON(http.StatusUnprocessableEntity, map[string]any{"status": http.StatusUnprocessableEntity, "message": p.Message})
	}
	return e.InternalServerError("Yard could not make the database admin. "+err.Error(), err)
}

func (s *Service) dbAdminHandler(e *core.RequestEvent) error {
	if err := auth.RequireOwner(e); err != nil {
		return err
	}
	var req struct {
		Enabled *bool `json:"enabled"`
	}
	if err := e.BindBody(&req); err != nil || req.Enabled == nil {
		return e.BadRequestError("Say whether database admin should be on: {\"enabled\": true}.", err)
	}
	jobID, err := s.SetDBAdmin(audit.UserActor(e.Auth), e.RealIP(), e.Request.PathValue("id"), *req.Enabled)
	switch {
	case err == nil:
		return e.JSON(http.StatusAccepted, map[string]any{"job": map[string]string{"id": jobID}})
	case errors.Is(err, ErrUnknown), errors.Is(err, ErrNotInstalled):
		return e.NotFoundError("That app is not installed.", nil)
	case errors.Is(err, ErrNoDBAdmin):
		return e.JSON(http.StatusUnprocessableEntity, map[string]any{"status": http.StatusUnprocessableEntity, "message": "This app has no database admin switch."})
	}
	return e.InternalServerError("Yard could not change that. "+err.Error(), err)
}

// linkedFail maps the errors of the linked-folder calls to answers.
func linkedFail(e *core.RequestEvent, err error) error {
	var p *Problem
	var old *TooOld
	switch {
	case errors.Is(err, ErrUnknown), errors.Is(err, ErrNotInstalled):
		return e.NotFoundError("That app is not installed.", nil)
	case errors.Is(err, ErrNoLinked):
		return e.JSON(http.StatusUnprocessableEntity, map[string]any{"status": http.StatusUnprocessableEntity, "message": "This app cannot link folders."})
	case errors.As(err, &old):
		return e.JSON(http.StatusConflict, map[string]any{"status": http.StatusConflict, "message": old.Message})
	case errors.As(err, &p):
		return e.JSON(http.StatusUnprocessableEntity, map[string]any{"status": http.StatusUnprocessableEntity, "message": p.Message})
	}
	if missing, ok := diskguard.As(err); ok {
		return e.JSON(http.StatusConflict, map[string]any{"status": http.StatusConflict, "message": missing.Error(), "disks": missing.Names})
	}
	return e.InternalServerError("Yard could not change that. "+err.Error(), err)
}

func (s *Service) linkedGetHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	out, err := s.LinkedFolders(e.Request.Context(), e.Request.PathValue("id"))
	if err != nil {
		return linkedFail(e, err)
	}
	return e.JSON(http.StatusOK, out)
}

func (s *Service) linkedPutHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var req struct {
		Folders *[]string `json:"folders"`
	}
	if err := e.BindBody(&req); err != nil || req.Folders == nil {
		return e.BadRequestError("Say which folders to link: {\"folders\": [\"<folder id>\"]}.", err)
	}
	jobID, err := s.SetLinkedFolders(e.Request.Context(), audit.UserActor(e.Auth), e.RealIP(), e.Request.PathValue("id"), *req.Folders)
	if err != nil {
		return linkedFail(e, err)
	}
	return e.JSON(http.StatusAccepted, map[string]any{"job": map[string]string{"id": jobID}})
}
