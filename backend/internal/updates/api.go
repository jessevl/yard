// @file api.go
// @description Admin endpoints for app updates (docs/api/updates.md): update state and "check now", the update policy, start an update, History and rollback.
package updates

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"

	"yard/internal/audit"
	"yard/internal/auth"
	"yard/internal/diskguard"
	"yard/internal/jobs"
)

// API serves the endpoints.
type API struct {
	Checker *Checker
	Updater *Updater
}

// Routes registers the update endpoints.
func (a *API) Routes(rt *router.Router[*core.RequestEvent]) {
	rt.GET("/api/yard/updates", a.list)
	rt.POST("/api/yard/updates/check", a.checkNow)
	rt.GET("/api/yard/apps/{slug}/updates", a.get)
	rt.PUT("/api/yard/apps/{slug}/update-policy", a.setPolicy)
	rt.PUT("/api/yard/apps/{slug}/skip-update", a.setSkip)
	rt.POST("/api/yard/apps/{slug}/update", a.update)
	rt.GET("/api/yard/apps/{slug}/history", a.history)
	rt.POST("/api/yard/apps/{slug}/rollback", a.rollback)
}

func (a *API) list(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	states, err := a.Checker.States()
	if err != nil {
		return e.InternalServerError("Could not read update state.", err)
	}
	n := 0
	for _, s := range states {
		if s.Available {
			n++
		}
	}
	return e.JSON(http.StatusOK, map[string]any{"apps": states, "available": n})
}

// checkNow checks one app (body {"slug": "…"}) or every app, and answers with the new states. It waits for the
// registries, so it can take several seconds.
func (a *API) checkNow(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var body struct {
		Slug string `json:"slug"`
	}
	if e.Request.ContentLength != 0 {
		if err := e.BindBody(&body); err != nil {
			return e.BadRequestError("Send {\"slug\": \"…\"} or nothing.", err)
		}
	}
	ctx, cancel := context.WithTimeout(e.Request.Context(), 2*time.Minute)
	defer cancel()
	if body.Slug != "" {
		st, err := a.Checker.CheckApp(ctx, body.Slug)
		if errors.Is(err, ErrNoApp) {
			return e.NotFoundError("There is no such app.", nil)
		}
		if err != nil {
			return e.Error(http.StatusBadGateway, "The update check failed.", err)
		}
		return e.JSON(http.StatusOK, map[string]any{"apps": []State{st}})
	}
	if err := a.Checker.CheckAll(ctx); err != nil {
		// Per-app problems are on each app's rows; this is Docker itself failing.
		if _, listErr := a.Checker.projects(ctx); listErr != nil {
			return e.Error(http.StatusBadGateway, "Docker did not answer. Check that the Docker engine is running.", err)
		}
	}
	return a.list(e)
}

func (a *API) get(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	st, err := a.Checker.State(e.Request.PathValue("slug"))
	if err != nil {
		return e.InternalServerError("Could not read update state.", err)
	}
	return e.JSON(http.StatusOK, st)
}

func (a *API) setPolicy(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	slug := e.Request.PathValue("slug")
	var body struct {
		Policy Policy `json:"policy"`
	}
	if err := e.BindBody(&body); err != nil || !body.Policy.Valid() {
		return e.BadRequestError("policy must be ask, patch or off.", err)
	}
	ps, err := a.Checker.projects(e.Request.Context())
	if err != nil {
		return e.Error(http.StatusBadGateway, "Docker did not answer. Check that the Docker engine is running.", err)
	}
	if _, ok := ps[slug]; !ok {
		return e.NotFoundError("There is no such app.", nil)
	}
	if err := a.Checker.SetPolicy(slug, body.Policy); errors.Is(err, ErrNoRecord) {
		return e.JSON(http.StatusConflict, map[string]any{"status": http.StatusConflict, "message": "Yard did not deploy this app, so it has nowhere to keep an update policy. Adopt it first."})
	} else if err != nil {
		return e.InternalServerError("Could not save the update policy.", err)
	}
	if err := audit.Log(a.Checker.app, audit.Entry{Actor: audit.UserActor(e.Auth), Action: "app.update_policy", Target: slug, IP: e.RealIP(),
		Detail: map[string]any{"policy": string(body.Policy)}}); err != nil {
		return e.InternalServerError("The policy was saved but could not be audited.", err)
	}
	st, err := a.Checker.State(slug)
	if err != nil {
		return e.InternalServerError("Could not read update state.", err)
	}
	return e.JSON(http.StatusOK, st)
}

func (a *API) who(e *core.RequestEvent) Who {
	return Who{Actor: audit.UserActor(e.Auth), IP: e.RealIP()}
}

func (a *API) update(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	// {"major": true} moves to the newer major version too; no body is an ordinary update.
	var body struct {
		Major bool `json:"major"`
	}
	if e.Request.ContentLength != 0 {
		if err := e.BindBody(&body); err != nil {
			return e.BadRequestError("Send {\"major\": true} or nothing.", err)
		}
	}
	limit := LimitUpdate
	if body.Major {
		limit = LimitMajor
	}
	j, err := a.Updater.StartUpdateWith(a.who(e), e.Request.PathValue("slug"), limit)
	return a.started(e, j, err)
}

func (a *API) rollback(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var body struct {
		Version string `json:"version"`
		// RestoreData also restores the data from the pre-update backup of that run.
		RestoreData bool `json:"restoreData"`
	}
	if err := e.BindBody(&body); err != nil || body.Version == "" {
		return e.BadRequestError("Send the History record to go back to: {\"version\": \"<id>\"}.", err)
	}
	j, err := a.Updater.StartRollback(a.who(e), e.Request.PathValue("slug"), body.Version, body.RestoreData)
	return a.started(e, j, err)
}

// started answers 202 with the job to follow, or the error a start can return.
func (a *API) started(e *core.RequestEvent, j *jobs.Job, err error) error {
	switch {
	case errors.Is(err, ErrNoApp):
		return e.NotFoundError("There is no such app, or it has no compose file.", nil)
	case errors.Is(err, ErrNoVersion):
		return e.NotFoundError("There is no such version.", nil)
	case errors.Is(err, ErrNoMajor):
		return e.Error(http.StatusConflict, "There is no newer major version to update to.", nil)
	case errors.Is(err, ErrBusy):
		return e.Error(http.StatusConflict, "An update of this app is already running.", nil)
	case errors.Is(err, ErrImagesGone):
		return e.Error(http.StatusConflict, "The images of that version are no longer on this box.", err)
	case isMissing(err):
		return e.JSON(http.StatusConflict, map[string]any{"status": http.StatusConflict, "message": err.Error()})
	case err != nil:
		return e.Error(http.StatusBadGateway, "Could not start the job. Check that the Docker engine is running.", err)
	}
	return e.JSON(http.StatusAccepted, map[string]string{"jobId": j.ID})
}

// HistoryRecord is a History record as the API returns it.
type HistoryRecord struct {
	ID           string     `json:"id"`
	Slug         string     `json:"slug"`
	Kind         string     `json:"kind"`
	Result       string     `json:"result"`
	From         []ImageRef `json:"from"`
	To           []ImageRef `json:"to"`
	RestorePoint string     `json:"restorePoint,omitempty"`
	Healthy      bool       `json:"healthy"`
	CreatedBy    string     `json:"createdBy"`
	JobID        string     `json:"jobId"`
	Error        string     `json:"error,omitempty"`
	Created      string     `json:"created"`
	Started      string     `json:"started"`
	Finished     string     `json:"finished"`
	// CanRollback is true when going back to From is possible now: the run changed something and the images are still on the box.
	CanRollback bool `json:"canRollback"`
}

func (a *API) history(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	limit := 50
	if s := e.Request.URL.Query().Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > 200 {
			return e.BadRequestError("limit must be a number from 1 to 200.", nil)
		}
		limit = n
	}
	var recs []*core.Record
	err := a.Checker.app.RecordQuery(VersionsCollection).AndWhere(dbx.HashExp{"slug": e.Request.PathValue("slug")}).
		OrderBy("created DESC", "rowid DESC").Limit(int64(limit)).All(&recs)
	if err != nil {
		return e.InternalServerError("Could not read History.", err)
	}
	present := map[string]bool{}
	if imgs, err := a.Checker.docker.Images(e.Request.Context()); err == nil {
		for _, i := range imgs {
			present[i.ID] = true
		}
	}
	out := make([]HistoryRecord, 0, len(recs))
	for _, r := range recs {
		v := HistoryRecord{
			ID: r.Id, Slug: r.GetString("slug"), Kind: r.GetString("kind"), Result: r.GetString("result"),
			From: []ImageRef{}, To: []ImageRef{}, RestorePoint: r.GetString("restorePoint"), Healthy: r.GetBool("healthy"),
			CreatedBy: r.GetString("createdBy"), JobID: r.GetString("jobId"), Error: r.GetString("error"),
			Created: r.GetString("created"), Started: r.GetString("started"), Finished: r.GetString("finished"),
		}
		_ = r.UnmarshalJSONField("from", &v.From)
		_ = r.UnmarshalJSONField("to", &v.To)
		v.CanRollback = (v.Result == "updated" || v.Result == "restored") && len(v.From) > 0
		for _, f := range v.From {
			v.CanRollback = v.CanRollback && present[f.ImageID]
		}
		out = append(out, v)
	}
	return e.JSON(http.StatusOK, out)
}

func isMissing(err error) bool {
	_, ok := diskguard.As(err)
	return ok
}

// setSkip skips the update the app shows now, or brings it back ({"skip": false}).
func (a *API) setSkip(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	slug := e.Request.PathValue("slug")
	var body struct {
		Skip bool `json:"skip"`
	}
	if err := e.BindBody(&body); err != nil {
		return e.BadRequestError("Say {\"skip\": true} or {\"skip\": false}.", err)
	}
	st, err := a.Checker.SetSkipped(slug, body.Skip)
	if errors.Is(err, ErrNoRecord) {
		return e.JSON(http.StatusConflict, map[string]any{"status": http.StatusConflict, "message": "Yard did not deploy this app, so it has nowhere to keep a skipped version. Adopt it first."})
	} else if err != nil {
		return e.InternalServerError("Could not save the skipped version.", err)
	}
	action := "app.update_skip"
	if !body.Skip {
		action = "app.update_unskip"
	}
	if err := audit.Log(a.Checker.app, audit.Entry{Actor: audit.UserActor(e.Auth), Action: action, Target: slug, IP: e.RealIP()}); err != nil {
		return e.InternalServerError("The change was saved but could not be audited.", err)
	}
	return e.JSON(http.StatusOK, st)
}
