// @file adopt.go
// @description Adopting a compose project Yard didn't start: found through the compose labels on its containers, taken over by copying its compose file and .env under /srv/yard/apps or by linking its directory there. Nothing is restarted.
// Used by: api.go routes.
//
// Why two modes. The bundled compose CLI reads the project's files from inside Yard's container, where only /srv/yard
// exists at the same path as on the host. Copying works for any project whose files do not depend on their
// directory; linking keeps the directory where it is and so works only when that directory is visible at the same
// path inside the container (for example already under /srv/yard).
package deploy

import (
	"errors"
	"io/fs"
	"net/http"
	"path"
	"strings"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/apps"
	"yard/internal/compose"
	"yard/internal/docker"
)

// Adoption modes.
const (
	ModeCopy = "copy"
	ModeLink = "link"
)

// AdoptRequest is the body of POST /api/yard/apps/adopt.
type AdoptRequest struct {
	// Project is the compose project's name, as the apps list shows it for an adoptable app.
	Project string `json:"project"`
	// Mode is "copy" (default) or "link".
	Mode string `json:"mode"`
	Name string `json:"name"`
	Slug string `json:"slug"`
}

// composeNames are the file names `docker compose` looks for, in its order of preference.
var composeNames = []string{"compose.yaml", "compose.yml", "docker-compose.yaml", "docker-compose.yml"}

// composePath returns the compose file inside dir: the one compose would use, or compose.yml for a new app.
func (s *Service) composePath(dir string) string {
	for _, n := range composeNames {
		if _, err := s.fs.Stat(path.Join(dir, n)); err == nil {
			return path.Join(dir, n)
		}
	}
	return path.Join(dir, composeFile)
}

func (s *Service) adoptHandler(e *core.RequestEvent) error {
	actor, ip, err := requireAdmin(e)
	if err != nil {
		return err
	}
	var req AdoptRequest
	if err := e.BindBody(&req); err != nil {
		return e.BadRequestError("The request is not valid JSON.", err)
	}
	if req.Mode == "" {
		req.Mode = ModeCopy
	}
	if req.Mode != ModeCopy && req.Mode != ModeLink {
		return problem(e, "Mode must be copy or link.", nil)
	}
	ctx := e.Request.Context()
	cs, err := s.engine.Containers(ctx)
	if err != nil {
		return e.Error(http.StatusBadGateway, "Docker did not answer. Check that the Docker engine is running.", err)
	}
	var proj *docker.Project
	groups := docker.Group(cs)
	for _, p := range groups.Unmanaged() {
		if p.Name == req.Project {
			proj = &p
			break
		}
	}
	if proj == nil {
		return e.NotFoundError("There is no unmanaged compose project with that name.", nil)
	}
	for _, c := range proj.Containers {
		if apps.IsSystem(c) {
			return problem(e, "That project is part of Yard itself.", nil)
		}
	}
	if proj.WorkingDir == "" || len(proj.ConfigFiles) != 1 {
		return problem(e, "Yard can adopt a project that was started from one compose file in one directory; this one was not.", nil)
	}

	text, vars, err := s.readProject(proj)
	if err != nil {
		return fail(e, err)
	}
	slug := req.Slug
	if slug == "" {
		slug = compose.Slugify(proj.Name)
	}
	if !ValidSlug(slug) {
		return problem(e, "That name cannot be used for an app directory; give another one.", nil)
	}
	dir := path.Join(s.opts.AppsDir, slug)
	if _, findErr := s.find(slug); findErr == nil || s.dirInUse(dir) {
		return fail(e, ErrSlugTaken)
	}
	if _, taken := s.projectTaken(proj.Name); taken {
		return e.JSON(http.StatusConflict, map[string]any{"status": http.StatusConflict, "message": "Yard already manages an app for this project."})
	}

	entries := make([]EnvEntry, 0, len(vars))
	for _, v := range vars {
		entries = append(entries, EnvEntry{Name: v.Name, Value: v.Value})
	}
	env, err := resolveEnv(entries, nil)
	if err != nil {
		return fail(e, err)
	}
	analysisDir := slug
	a := s.analyze(ctx, analysisDir, proj.Name, text, env.vars)
	if !a.Valid {
		return problem(e, "The compose file has errors, so Yard cannot adopt it yet.", &a)
	}
	if req.Mode == ModeCopy {
		if refs := compose.ReferencedFiles(text); len(refs) > 0 {
			return problem(e, "This project reads files next to its compose file ("+strings.Join(refs, ", ")+"). Link it instead, or move them first.", &a)
		}
		for _, f := range a.Folders {
			if f.InApp {
				return problem(e, "This project keeps its data in folders next to its compose file ("+f.Path+"). Copying would leave the data behind: link it instead.", &a)
			}
		}
	} else if !s.opts.Visible(proj.WorkingDir) {
		return problem(e, proj.WorkingDir+" cannot be reached at that path from inside Yard, so it cannot be linked. Copy it instead.", &a)
	}

	sealed, err := s.sealed(env)
	if err != nil {
		return fail(e, err)
	}
	name := firstOf(cleanName(req.Name), a.Labels.Name, prettify(proj.Name))
	col, err := s.app.FindCachedCollectionByNameOrId(Collection)
	if err != nil {
		return fail(e, err)
	}
	rec := core.NewRecord(col)
	rec.Set("name", name)
	rec.Set("slug", slug)
	rec.Set("source", SourceAdopted)
	rec.Set("state", StateDeployed)
	rec.Set("updatePolicy", "ask")
	rec.Set("project", proj.Name)
	rec.Set("secrets", sealed)
	rec.Set("icon", a.Labels.Icon)
	if a.WebPort != nil {
		rec.Set("webPort", a.WebPort.Container)
	}
	switch req.Mode {
	case ModeCopy:
		err = s.writeFiles(actor, dir, text, env.vars, meta{Name: name, Slug: slug, Source: SourceAdopted, Project: proj.Name, Icon: a.Labels.Icon})
	case ModeLink:
		rec.Set("dir", proj.WorkingDir)
		if _, mkErr := s.fs.MkdirAll(actor, s.opts.AppsDir, 0o755, nil); mkErr != nil {
			return fail(e, mkErr)
		}
		err = s.fs.Symlink(actor, proj.WorkingDir, dir)
	}
	if err != nil {
		if errors.Is(err, ErrBadRequest) {
			return fail(e, err)
		}
		// The raw file error stays in the log; the person gets what to do.
		e.App.Logger().Error("adopt: writing the app's files", "app", slug, "error", err)
		return e.InternalServerError("Yard could not set up the app's folder. Check that the disk is not full and that Yard may write to the apps folder, then try again.", err)
	}
	if err := s.app.Save(rec); err != nil {
		// Undo the files, so the name is free again; the project itself was never touched.
		if req.Mode == ModeLink {
			_ = s.fs.Remove(actor, dir)
		} else {
			_ = s.fs.RemoveAll(actor, dir)
		}
		return fail(e, err)
	}
	if err := s.auditApp(actor, ip, "app.adopt", slug, map[string]any{"project": proj.Name, "mode": req.Mode, "from": proj.WorkingDir}); err != nil {
		return fail(e, err)
	}
	if hookErr := s.opts.Routes.AppDeployed(ctx, infoOf(rec, a, actor)); hookErr != nil {
		s.app.Logger().Warn("route for adopted app", "app", slug, "error", hookErr)
	}
	return e.JSON(http.StatusCreated, map[string]any{"app": s.view(rec), "analysis": a})
}

// readProject reads an adoptable project's compose file and .env from the host.
func (s *Service) readProject(p *docker.Project) (string, []compose.EnvVar, error) {
	b, err := s.fs.ReadFile(p.ConfigFiles[0])
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil, badf("Yard cannot find this project's compose file (%s) any more. It may have been moved or deleted: put it back and try again, or set the app up again with New app.", p.ConfigFiles[0])
	}
	if err != nil {
		return "", nil, badf("Yard is not allowed to read this project's compose file (%s). Check who owns the file, or set the app up again with New app.", p.ConfigFiles[0])
	}
	vars, err := s.readEnv(p.WorkingDir)
	if err != nil {
		return "", nil, badf("Yard cannot read the .env file next to this project's compose file. Check that it is a plain NAME=value list that Yard may read.")
	}
	return string(b), vars, nil
}

// projectTaken reports whether an app already manages the compose project name.
func (s *Service) projectTaken(project string) (*core.Record, bool) {
	recs, err := s.app.FindAllRecords(Collection)
	if err != nil {
		return nil, false
	}
	for _, r := range recs {
		if r.GetString("project") == project {
			return r, true
		}
	}
	return nil, false
}

// prettify turns a project name into a display name: uptime-kuma becomes Uptime Kuma.
func prettify(name string) string {
	words := strings.FieldsFunc(name, func(r rune) bool { return r == '-' || r == '_' || r == '.' })
	for i, w := range words {
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, " ")
}

// dirInUse reports whether a directory already holds a compose project. A directory that only holds data left by a
// removed app (removal without data keeps it) is free: the new app picks that data up again.
func (s *Service) dirInUse(dir string) bool {
	for _, n := range append([]string{metaFile}, composeNames...) {
		if s.exists(path.Join(dir, n)) {
			return true
		}
	}
	return false
}
