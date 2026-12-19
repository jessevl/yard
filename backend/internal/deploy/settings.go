// @file settings.go
// @description POST /api/yard/apps/settings: reads the compose text into the fields the Settings tab edits and applies changes to them. It is a pure transformation of the text the editor sends; it writes nothing, runs nothing and keeps no secret. The editor puts the answer in its draft and the usual save validates, writes and redeploys.
// Used by: Routes; docs/api/apps.md.
package deploy

import (
	"net/http"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/auth"
	"yard/internal/compose"
)

// SettingsRequest is the body of POST /api/yard/apps/settings.
type SettingsRequest struct {
	Compose string           `json:"compose"`
	Changes []compose.Change `json:"changes"`
}

func (s *Service) settingsHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var req SettingsRequest
	if err := e.BindBody(&req); err != nil {
		return e.BadRequestError("The request is not valid JSON.", err)
	}
	res, err := compose.ApplySettings(req.Compose, req.Changes)
	if err != nil {
		return problem(e, err.Error(), nil)
	}
	return e.JSON(http.StatusOK, res)
}
