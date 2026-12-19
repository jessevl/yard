// @file icon.go
// @description The picture a person chooses for an app in its Settings: a Lucide icon name and one of Drift's named hues, kept in the app's record (apps.iconGlyph, apps.iconHue; migration 041). Both empty puts the tinted monogram back. Yard ships no third-party logos, so this is how an app gets a picture of its own.
// Used by: the apps API.
package apps

import (
	"errors"
	"net/http"
	"regexp"
	"slices"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/audit"
	"yard/internal/auth"
)

var glyphName = regexp.MustCompile(`^[A-Z][A-Za-z0-9]{0,59}$`)

// iconHandler is PUT /api/yard/apps/{slug}/icon with {"glyph": "Camera", "hue": "teal"}; empty values reset it.
func (s *Service) iconHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var body struct {
		Glyph string `json:"glyph"`
		Hue   string `json:"hue"`
	}
	if err := e.BindBody(&body); err != nil {
		return e.BadRequestError("Send a glyph and a hue.", err)
	}
	if body.Glyph != "" && !glyphName.MatchString(body.Glyph) {
		return e.BadRequestError("The icon name is not a Lucide name.", nil)
	}
	if body.Hue != "" && !slices.Contains(iconHues, body.Hue) {
		return e.BadRequestError("The tint must be one of "+joinHues()+".", nil)
	}
	slug := e.Request.PathValue("slug")
	rec, err := s.app.FindFirstRecordByData(recordsCollection, "slug", slug)
	if err != nil {
		return e.JSON(http.StatusConflict, map[string]any{"status": http.StatusConflict, "message": "Yard did not deploy this app, so it has nowhere to keep a picture. Adopt it first."})
	}
	if err := audit.Log(s.app, audit.Entry{Actor: audit.UserActor(e.Auth), Action: "app.icon", Target: "app:" + slug, IP: e.RealIP(),
		Detail: map[string]any{"glyph": body.Glyph, "hue": body.Hue}}); err != nil {
		return e.InternalServerError("Could not record the change, so it was not made.", err)
	}
	rec.Set("iconGlyph", body.Glyph)
	rec.Set("iconHue", body.Hue)
	if err := s.app.Save(rec); err != nil {
		return e.InternalServerError("Could not save the picture.", err)
	}
	a, err := s.Get(e.Request.Context(), slug)
	if errors.Is(err, ErrNoApp) {
		return e.NotFoundError("There is no such app.", nil)
	}
	if err != nil {
		return engineError(e, err)
	}
	return e.JSON(http.StatusOK, a)
}

func joinHues() string {
	out := ""
	for i, h := range iconHues {
		if i > 0 {
			out += ", "
		}
		out += h
	}
	return out
}
