// @file ignore.go
// @description Ignoring an unmanaged app: a compose project or container Yard did not start can be left alone, and brought back. The choice is a row in ignored_apps (migration 025) keyed by the slug the list gives the app; the list marks the app `ignored` and the Apps page tucks it away. Nothing runs, nothing on the host changes, and Docker stays the truth for what exists.
// Used by: service.go (List marks ignored apps), api.go (Routes).
package apps

import (
	"database/sql"
	"errors"
	"net/http"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/audit"
	"yard/internal/auth"
)

const ignoredCollection = "ignored_apps"

// ignoredSlugs reads the ignore list. A missing collection or a failed read gives none: nothing is hidden by mistake.
func (s *Service) ignoredSlugs() map[string]bool {
	out := map[string]bool{}
	if s.app == nil {
		return out
	}
	recs, err := s.app.FindAllRecords(ignoredCollection)
	if err != nil {
		return out
	}
	for _, r := range recs {
		out[r.GetString("slug")] = true
	}
	return out
}

// markIgnored sets Ignored on the unmanaged apps on the list. A managed app is never ignored, whatever the list says.
func (s *Service) markIgnored(apps []App) {
	ignored := s.ignoredSlugs()
	if len(ignored) == 0 {
		return
	}
	for i := range apps {
		apps[i].Ignored = !apps[i].Managed && ignored[apps[i].Slug]
	}
}

// ignoreHandler is POST /api/yard/apps/{slug}/ignore.
func (s *Service) ignoreHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	g, err := s.find(e.Request.Context(), e.Request.PathValue("slug"))
	if errors.Is(err, ErrNoApp) {
		return e.NotFoundError("There is no such app.", nil)
	}
	if err != nil {
		return engineError(e, err)
	}
	if g.managed {
		return e.Error(http.StatusConflict, "Yard manages this app, so it can't be ignored.", nil)
	}
	actor := audit.UserActor(e.Auth)
	if err := audit.Log(s.app, audit.Entry{Actor: actor, Action: "app.ignore", Target: "app:" + g.slug, IP: e.RealIP()}); err != nil {
		return e.InternalServerError("Could not record the change, so it was not made.", err)
	}
	if s.ignoredSlugs()[g.slug] {
		return e.JSON(http.StatusOK, map[string]any{"slug": g.slug, "ignored": true})
	}
	col, err := s.app.FindCachedCollectionByNameOrId(ignoredCollection)
	if err != nil {
		return e.InternalServerError("Could not save the choice.", err)
	}
	r := core.NewRecord(col)
	r.Set("slug", g.slug)
	r.Set("actor", actor)
	if err := s.app.Save(r); err != nil {
		return e.InternalServerError("Could not save the choice.", err)
	}
	return e.JSON(http.StatusOK, map[string]any{"slug": g.slug, "ignored": true})
}

// unignoreHandler is DELETE /api/yard/apps/{slug}/ignore. It does not need the app to exist: an ignored container may be gone.
func (s *Service) unignoreHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	slug := e.Request.PathValue("slug")
	r, err := s.app.FindFirstRecordByFilter(ignoredCollection, "slug = {:slug}", dbx.Params{"slug": slug})
	if errors.Is(err, sql.ErrNoRows) {
		return e.NotFoundError("This app is not ignored.", nil)
	}
	if err != nil {
		return e.InternalServerError("Could not read the ignore list.", err)
	}
	if err := audit.Log(s.app, audit.Entry{Actor: audit.UserActor(e.Auth), Action: "app.unignore", Target: "app:" + slug, IP: e.RealIP()}); err != nil {
		return e.InternalServerError("Could not record the change, so it was not made.", err)
	}
	if err := s.app.Delete(r); err != nil {
		return e.InternalServerError("Could not save the choice.", err)
	}
	return e.JSON(http.StatusOK, map[string]any{"slug": slug, "ignored": false})
}
