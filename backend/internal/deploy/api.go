// @file api.go
// @description Admin endpoints to analyze a compose file, create an app from it or from the single-container form, read and edit its compose file, and remove it (docs/api/apps.md). Deploys run as jobs.
// Used by: internal/server (wiring).
package deploy

import (
	"errors"
	"net/http"
	"sort"
	"yard/internal/diskguard"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"

	"yard/internal/audit"
	"yard/internal/auth"
	"yard/internal/compose"
)

// Routes registers the deploy endpoints.
func (s *Service) Routes(rt *router.Router[*core.RequestEvent]) {
	rt.POST("/api/yard/apps/analyze", s.analyzeHandler)
	rt.POST("/api/yard/apps", s.createHandler)
	rt.POST("/api/yard/apps/adopt", s.adoptHandler)
	rt.POST("/api/yard/apps/settings", s.settingsHandler)
	rt.GET("/api/yard/apps/{slug}/compose", s.getComposeHandler)
	rt.PUT("/api/yard/apps/{slug}/compose", s.putComposeHandler)
	rt.DELETE("/api/yard/apps/{slug}", s.removeHandler)
}

// AppView is an app as these endpoints return it. Secrets are never in it, only their names.
type AppView struct {
	Slug         string   `json:"slug"`
	Name         string   `json:"name"`
	Source       string   `json:"source"` // compose, single or adopted
	State        string   `json:"state"`  // deploying, deployed, failed or removing: the last deploy, not the containers' state
	Project      string   `json:"project"`
	Dir          string   `json:"dir"`
	WebPort      int      `json:"webPort,omitempty"`
	Icon         string   `json:"icon,omitempty"`
	Pinned       bool     `json:"pinned"`
	UpdatePolicy string   `json:"updatePolicy"`
	LastJob      string   `json:"lastJob,omitempty"`
	Secrets      []string `json:"secrets"` // names of the variables Yard keeps sealed
}

func (s *Service) view(rec *core.Record) AppView {
	names := []string{}
	for n := range storedSecretNames(rec) {
		names = append(names, n)
	}
	sort.Strings(names)
	return AppView{
		Slug: rec.GetString("slug"), Name: rec.GetString("name"), Source: rec.GetString("source"), State: rec.GetString("state"),
		Project: rec.GetString("project"), Dir: s.dirOf(rec), WebPort: rec.GetInt("webPort"), Icon: rec.GetString("icon"),
		Pinned: rec.GetBool("pinned"), UpdatePolicy: rec.GetString("updatePolicy"), LastJob: rec.GetString("lastJob"), Secrets: names,
	}
}

// problem answers 422 with the analysis, so the editor can mark the lines.
func problem(e *core.RequestEvent, msg string, a *compose.Analysis) error {
	body := map[string]any{"status": http.StatusUnprocessableEntity, "message": msg}
	if a != nil {
		body["analysis"] = a
	}
	return e.JSON(http.StatusUnprocessableEntity, body)
}

// fail maps a service error to its answer.
func fail(e *core.RequestEvent, err error) error {
	switch {
	case errors.Is(err, ErrNoApp):
		return e.NotFoundError("There is no such app.", nil)
	case errors.Is(err, ErrSlugTaken):
		return e.JSON(http.StatusConflict, map[string]any{"status": http.StatusConflict, "message": "An app with this name already exists. Pick another name."})
	case errors.Is(err, ErrBadRequest):
		return problem(e, errMessage(err), nil)
	}
	if missing, ok := diskguard.As(err); ok {
		return e.JSON(http.StatusConflict, map[string]any{"status": http.StatusConflict, "message": missing.Error(), "disks": missing.Names})
	}
	return e.InternalServerError("Yard could not do that. "+err.Error(), err)
}

// errMessage drops the "bad request: " prefix, which is for code, not people.
func errMessage(err error) string {
	return err.Error()[len(ErrBadRequest.Error())+2:]
}

// AnalyzeRequest is the body of POST /api/yard/apps/analyze.
type AnalyzeRequest struct {
	Compose string `json:"compose"`
	// Container is the single-container form; it replaces Compose.
	Container *compose.Container `json:"container,omitempty"`
	Env       []EnvEntry         `json:"env"`
	// Slug is the app being edited, or the one the name will become; used for its directory and to leave its own ports out of the conflicts.
	Slug string `json:"slug"`
	// Name is the name typed for a new app; its slug decides the app's directory when Slug is empty, so relative paths and the App data suggestion match what create will do.
	Name string `json:"name,omitempty"`
}

func (s *Service) analyzeHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var req AnalyzeRequest
	if err := e.BindBody(&req); err != nil {
		return e.BadRequestError("The request is not valid JSON.", err)
	}
	text, err := composeText(req.Compose, req.Container)
	if err != nil {
		return fail(e, err)
	}
	var current []compose.EnvVar
	if req.Slug != "" {
		if rec, findErr := s.find(req.Slug); findErr == nil {
			current, _ = s.readEnv(s.dirOf(rec))
		}
	}
	entries := append(formEntries(req.Container), req.Env...)
	// Analysis never generates: a Generate entry counts as unset, so the editor sees what is still missing.
	for i := range entries {
		if entries[i].Generate {
			entries[i].Generate, entries[i].Value = false, ""
		}
	}
	env, err := resolveEnv(entries, current)
	if err != nil {
		return fail(e, err)
	}
	project := req.Slug
	if rec, findErr := s.find(req.Slug); findErr == nil {
		project = rec.GetString("project")
	}
	slug := req.Slug
	if slug == "" && req.Name != "" {
		if sl := compose.Slugify(cleanName(req.Name)); ValidSlug(sl) {
			slug = sl
		}
	}
	a := s.analyze(e.Request.Context(), slug, project, text, env.vars)
	return e.JSON(http.StatusOK, map[string]any{"analysis": a, "compose": text})
}

// composeText returns the compose text for a request: the pasted file, or the one the form makes.
func composeText(text string, form *compose.Container) (string, error) {
	if form == nil {
		return text, nil
	}
	out, _, err := form.Compose()
	if err != nil {
		return "", badf("%s", err.Error())
	}
	return out, nil
}

// formEntries are the variables the single-container form keeps in .env: its secrets, referenced from the compose
// file as ${NAME}.
func formEntries(form *compose.Container) []EnvEntry {
	if form == nil {
		return nil
	}
	var out []EnvEntry
	for _, v := range form.Env {
		if v.Secret || v.Generate || compose.IsSecretName(v.Name) {
			out = append(out, EnvEntry{Name: v.Name, Value: v.Value, Secret: true, Generate: v.Generate})
		}
	}
	return out
}

// requireAdmin is auth.RequireAdmin plus the actor and address the audit log needs.
func requireAdmin(e *core.RequestEvent) (actor, ip string, err error) {
	if err := auth.RequireAdmin(e); err != nil {
		return "", "", err
	}
	return audit.UserActor(e.Auth), e.RealIP(), nil
}
