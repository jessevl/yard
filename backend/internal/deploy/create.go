// @file create.go
// @description Create an app from a compose file or the single-container form, read and edit its compose file, and remove it. Each change validates first, writes files through hostfs, records the app, and hands the slow part to a job.
// Used by: api.go routes.
package deploy

import (
	"context"
	"errors"
	"net/http"
	"path"
	"strings"
	"sync"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/compose"
)

// mu serializes read-modify-write of app records between handlers and the jobs they start.
var mu sync.Mutex

// update changes fields of an app's record under the lock, reading it fresh first.
func (s *Service) update(slug string, fn func(*core.Record)) {
	mu.Lock()
	defer mu.Unlock()
	rec, err := s.find(slug)
	if err != nil {
		return
	}
	fn(rec)
	if err := s.app.Save(rec); err != nil {
		s.app.Logger().Error("save app", "app", slug, "error", err)
	}
}

// CreateRequest is the body of POST /api/yard/apps.
type CreateRequest struct {
	Name string `json:"name"`
	// Slug is the directory name; empty means one made from the name.
	Slug    string `json:"slug"`
	Compose string `json:"compose"`
	// Container is the single-container form; when present it replaces Compose and the app's source is "single".
	Container *compose.Container `json:"container,omitempty"`
	Env       []EnvEntry         `json:"env"`
	// Folders are the folders from the analysis (their absolute paths) Yard should create before starting.
	Folders []string `json:"folders"`
	Icon    string   `json:"icon"`
}

// Problem is an error a person can fix, with the analysis the editor marks lines from. The handler answers 422.
type Problem struct {
	Message  string
	Analysis *compose.Analysis
}

// Error implements error.
func (p *Problem) Error() string { return p.Message }

// CreateResult is what a new app comes back with.
type CreateResult struct {
	App      AppView
	JobID    string
	Analysis compose.Analysis
	// Generated are the names of the variables Yard made up values for.
	Generated []string
}

func (s *Service) createHandler(e *core.RequestEvent) error {
	actor, ip, err := requireAdmin(e)
	if err != nil {
		return err
	}
	var req CreateRequest
	if err := e.BindBody(&req); err != nil {
		return e.BadRequestError("The request is not valid JSON.", err)
	}
	res, err := s.Create(e.Request.Context(), actor, ip, req)
	if err != nil {
		var p *Problem
		if errors.As(err, &p) {
			return problem(e, p.Message, p.Analysis)
		}
		return fail(e, err)
	}
	return e.JSON(http.StatusAccepted, map[string]any{"app": res.App, "job": map[string]string{"id": res.JobID}, "analysis": res.Analysis, "generated": res.Generated})
}

// Create validates a new app, writes its files, records it and starts its deploy job. It is what POST /api/yard/apps
// does, and what the suite installs through, so both take the same path and the same checks.
func (s *Service) Create(ctx context.Context, actor, ip string, req CreateRequest) (CreateResult, error) {
	text, err := composeText(req.Compose, req.Container)
	if err != nil {
		return CreateResult{}, err
	}
	source := SourceCompose
	if req.Container != nil {
		source = SourceSingle
	}

	name, slug := cleanName(req.Name), req.Slug
	if name == "" && req.Container != nil {
		name = cleanName(req.Container.Name)
	}
	if name == "" && slug == "" {
		// A yard.name label can name the app.
		name = compose.Analyze(ctx, text, compose.Options{}).Labels.Name
	}
	if slug == "" {
		slug = compose.Slugify(name)
	}
	if name == "" {
		name = slug
	}
	if !ValidSlug(slug) {
		return CreateResult{}, &Problem{Message: "Give the app a name made of letters and numbers."}
	}
	dir := path.Join(s.opts.AppsDir, slug)
	if _, findErr := s.find(slug); findErr == nil || s.dirInUse(dir) {
		return CreateResult{}, ErrSlugTaken
	}

	env, err := resolveEnv(append(formEntries(req.Container), req.Env...), nil)
	if err != nil {
		return CreateResult{}, err
	}
	a := s.analyze(ctx, slug, slug, text, env.vars)
	if !a.Valid {
		return CreateResult{}, &Problem{Message: "The compose file has errors.", Analysis: &a}
	}
	if msg := missingVariables(a); msg != "" {
		return CreateResult{}, &Problem{Message: msg, Analysis: &a}
	}
	if err := s.guard(slug, a); err != nil {
		return CreateResult{}, err
	}
	if _, err := s.createFolders(actor, a, req.Folders); err != nil {
		return CreateResult{}, err
	}
	sealed, err := s.sealed(env)
	if err != nil {
		return CreateResult{}, err
	}

	col, err := s.app.FindCachedCollectionByNameOrId(Collection)
	if err != nil {
		return CreateResult{}, err
	}
	rec := core.NewRecord(col)
	rec.Set("name", name)
	rec.Set("slug", slug)
	rec.Set("source", source)
	rec.Set("state", StateDeploying)
	rec.Set("updatePolicy", "ask")
	rec.Set("project", slug)
	rec.Set("secrets", sealed)
	rec.Set("icon", firstOf(req.Icon, a.Labels.Icon))
	if a.WebPort != nil {
		rec.Set("webPort", a.WebPort.Container)
	}
	if err := s.app.Save(rec); err != nil {
		if _, findErr := s.find(slug); findErr == nil {
			return CreateResult{}, ErrSlugTaken
		}
		return CreateResult{}, err
	}
	if err := s.writeFiles(actor, dir, text, env.vars, meta{Name: name, Slug: slug, Source: source, Project: slug, Icon: rec.GetString("icon")}); err != nil {
		// Nothing was started: forget the record so the name is free again. Files that were written stay for inspection.
		_ = s.app.Delete(rec)
		return CreateResult{}, err
	}
	if err := s.auditApp(actor, ip, "app.create", slug, map[string]any{"source": source, "folders": req.Folders}); err != nil {
		return CreateResult{}, err
	}
	job, err := s.jobs.Start(actor, JobDeploy, resource(slug), s.deployJob(rec, slug, dir, text, secretValues(env), true, actor))
	if err != nil {
		s.update(slug, func(r *core.Record) { r.Set("state", StateFailed) })
		return CreateResult{}, err
	}
	s.update(slug, func(r *core.Record) { r.Set("lastJob", job.ID) })
	rec, _ = s.find(slug)
	return CreateResult{App: s.view(rec), JobID: job.ID, Analysis: a, Generated: env.created}, nil
}

// missingVariables explains the first variable that still has no value, or returns "".
func missingVariables(a compose.Analysis) string {
	var names []string
	for _, v := range a.Variables {
		if v.Status == "missing" {
			names = append(names, v.Name)
		}
	}
	if len(names) == 0 {
		return ""
	}
	return "Give a value for " + strings.Join(names, ", ") + ", or let Yard generate it."
}

func firstOf(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

// EnvView is one variable as the API returns it; a secret's value is never in it.
type EnvView struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Secret bool   `json:"secret"`
	Masked bool   `json:"masked"`
}

func (s *Service) getComposeHandler(e *core.RequestEvent) error {
	if _, _, err := requireAdmin(e); err != nil {
		return err
	}
	rec, err := s.find(e.Request.PathValue("slug"))
	if err != nil {
		return fail(e, err)
	}
	dir := s.dirOf(rec)
	b, err := s.fs.ReadFile(s.composePath(dir))
	if err != nil {
		return fail(e, err)
	}
	vars, err := s.readEnv(dir)
	if err != nil {
		return fail(e, err)
	}
	stored := storedSecretNames(rec)
	env := make([]EnvView, 0, len(vars))
	for _, v := range vars {
		secret := stored[v.Name] || compose.IsSecretName(v.Name)
		ev := EnvView{Name: v.Name, Secret: secret}
		if secret {
			ev.Masked = v.Value != ""
		} else {
			ev.Value = v.Value
		}
		env = append(env, ev)
	}
	a := s.analyze(e.Request.Context(), rec.GetString("slug"), rec.GetString("project"), string(b), vars)
	return e.JSON(http.StatusOK, map[string]any{"app": s.view(rec), "compose": string(b), "env": env, "analysis": a})
}

// EditRequest is the body of PUT /api/yard/apps/{slug}/compose: the whole file and the whole variable list.
type EditRequest struct {
	Compose string     `json:"compose"`
	Env     []EnvEntry `json:"env"`
	Folders []string   `json:"folders"`
}

func (s *Service) putComposeHandler(e *core.RequestEvent) error {
	actor, ip, err := requireAdmin(e)
	if err != nil {
		return err
	}
	var req EditRequest
	if err := e.BindBody(&req); err != nil {
		return e.BadRequestError("The request is not valid JSON.", err)
	}
	slug := e.Request.PathValue("slug")
	rec, err := s.find(slug)
	if err != nil {
		return fail(e, err)
	}
	if rec.GetString("state") == StateRemoving {
		return e.JSON(http.StatusConflict, map[string]any{"status": http.StatusConflict, "message": "This app is being removed."})
	}
	ctx := e.Request.Context()
	dir, project := s.dirOf(rec), rec.GetString("project")
	current, err := s.readEnv(dir)
	if err != nil {
		return fail(e, err)
	}
	env, err := resolveEnv(req.Env, current)
	if err != nil {
		return fail(e, err)
	}
	a := s.analyze(ctx, slug, project, req.Compose, env.vars)
	if !a.Valid {
		return problem(e, "The compose file has errors.", &a)
	}
	if msg := missingVariables(a); msg != "" {
		return problem(e, msg, &a)
	}
	if err := s.guard(slug, a); err != nil {
		return fail(e, err)
	}
	if _, err := s.createFolders(actor, a, req.Folders); err != nil {
		return fail(e, err)
	}
	sealed, err := s.sealed(env)
	if err != nil {
		return fail(e, err)
	}
	if err := s.fs.WriteFile(actor, s.composePath(dir), []byte(ensureNewline(req.Compose)), 0o644, nil); err != nil {
		return fail(e, err)
	}
	if err := s.writeEnv(actor, dir, env.vars); err != nil {
		return fail(e, err)
	}
	s.update(slug, func(r *core.Record) {
		r.Set("secrets", sealed)
		r.Set("state", StateDeploying)
		if a.WebPort != nil {
			r.Set("webPort", a.WebPort.Container)
		}
	})
	if err := s.auditApp(actor, ip, "app.edit", slug, map[string]any{"folders": req.Folders}); err != nil {
		return fail(e, err)
	}
	rec, _ = s.find(slug)
	job, err := s.jobs.Start(actor, JobRedeploy, resource(slug), s.deployJob(rec, project, dir, req.Compose, secretValues(env), false, actor))
	if err != nil {
		s.update(slug, func(r *core.Record) { r.Set("state", StateFailed) })
		return fail(e, err)
	}
	s.update(slug, func(r *core.Record) { r.Set("lastJob", job.ID) })
	rec, _ = s.find(slug)
	return e.JSON(http.StatusAccepted, map[string]any{"app": s.view(rec), "job": map[string]string{"id": job.ID}, "analysis": a, "generated": env.created})
}

// RemoveRequest is the body of DELETE /api/yard/apps/{slug}.
type RemoveRequest struct {
	// DeleteData also deletes the app's named volumes and its directory (including ./data folders). Folders elsewhere
	// on the machine are never deleted.
	DeleteData bool `json:"deleteData"`
	// Confirm is what the person typed to confirm deleting data: the app's slug.
	Confirm string `json:"confirm"`
}

func (s *Service) removeHandler(e *core.RequestEvent) error {
	actor, ip, err := requireAdmin(e)
	if err != nil {
		return err
	}
	var req RemoveRequest
	if e.Request.ContentLength != 0 {
		if err := e.BindBody(&req); err != nil {
			return e.BadRequestError("The request is not valid JSON.", err)
		}
	}
	slug := e.Request.PathValue("slug")
	rec, err := s.find(slug)
	if err != nil {
		return fail(e, err)
	}
	if req.DeleteData && req.Confirm != slug {
		return problem(e, "Deleting an app's data needs a confirmation: type the app's name ("+slug+").", nil)
	}
	if rec.GetString("state") == StateRemoving {
		return e.JSON(http.StatusConflict, map[string]any{"status": http.StatusConflict, "message": "This app is already being removed."})
	}
	s.update(slug, func(r *core.Record) { r.Set("state", StateRemoving) })
	if err := s.auditApp(actor, ip, "app.remove", slug, map[string]any{"deleteData": req.DeleteData}); err != nil {
		return fail(e, err)
	}
	rec, _ = s.find(slug)
	job, err := s.jobs.Start(actor, JobRemove, resource(slug), s.removeJob(rec, s.dirOf(rec), actor, req.DeleteData))
	if err != nil {
		s.update(slug, func(r *core.Record) { r.Set("state", StateFailed) })
		return fail(e, err)
	}
	return e.JSON(http.StatusAccepted, map[string]any{"job": map[string]string{"id": job.ID}})
}
