// @file api.go
// @description Admin endpoints for backups (docs/api/backups.md): destinations, jobs and runs, restore points, restore and download, coverage, the recovery key and restoring settings on a new box.
// Used by: internal/server (wiring).
package backups

import (
	"errors"
	"io"
	"net/http"
	"strconv"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"

	"yard/internal/audit"
	"yard/internal/auth"
	"yard/internal/diskguard"
)

// API serves the endpoints.
type API struct {
	S *Service
}

// Routes registers the endpoints.
func (a *API) Routes(rt *router.Router[*core.RequestEvent]) {
	rt.GET("/api/yard/backups", a.admin(a.overview))
	rt.GET("/api/yard/backups/disks", a.admin(a.disks))

	rt.GET("/api/yard/backups/destinations", a.admin(a.listDestinations))
	rt.POST("/api/yard/backups/destinations", a.admin(a.createDestination))
	rt.PUT("/api/yard/backups/destinations/{id}", a.admin(a.updateDestination))
	rt.DELETE("/api/yard/backups/destinations/{id}", a.admin(a.deleteDestination))
	rt.POST("/api/yard/backups/destinations/{id}/test", a.admin(a.testDestination))
	rt.POST("/api/yard/backups/destinations/{id}/start-again", a.admin(a.startAgain))
	rt.POST("/api/yard/backups/downloads", a.admin(a.prepareDownload))
	// No admin check: the one-time ticket in the path is the credential (api_downloads.go).
	rt.GET("/api/yard/backups/downloads/{ticket}", a.openDownload)
	rt.POST("/api/yard/backups/destinations/{id}/check", a.admin(a.checkDestination))
	rt.GET("/api/yard/backups/destinations/{id}/history", a.admin(a.sizeHistory))
	rt.GET("/api/yard/backups/destinations/{id}/restore-points", a.admin(a.restorePoints))
	rt.GET("/api/yard/backups/destinations/{id}/restore-points/{snap}/files", a.admin(a.browse))
	rt.GET("/api/yard/backups/destinations/{id}/restore-points/{snap}/download", a.admin(a.download))

	rt.GET("/api/yard/backups/jobs", a.admin(a.listJobs))
	rt.POST("/api/yard/backups/jobs", a.admin(a.createJob))
	rt.PUT("/api/yard/backups/jobs/{id}", a.admin(a.updateJob))
	rt.DELETE("/api/yard/backups/jobs/{id}", a.admin(a.deleteJob))
	rt.POST("/api/yard/backups/jobs/{id}/run", a.admin(a.runJob))
	rt.GET("/api/yard/backups/jobs/{id}/runs", a.admin(a.runs))

	rt.POST("/api/yard/backups/restore/files", a.admin(a.restoreFiles))
	rt.POST("/api/yard/backups/restore/app", a.admin(a.restoreApp))
	rt.POST("/api/yard/backups/restore/settings", a.admin(a.restoreSettings))
	rt.POST("/api/yard/backups/restore/everything", a.admin(a.restoreEverything))
	a.namesRoutes(func(method, p string, h func(*core.RequestEvent) error) { rt.Route(method, p, a.admin(h)) })

	rt.GET("/api/yard/backups/coverage", a.admin(a.coverage))
	rt.PUT("/api/yard/backups/coverage/ignored", a.admin(a.ignore))

	rt.GET("/api/yard/backups/recovery-key", a.admin(a.recoveryKey))
	rt.POST("/api/yard/backups/recovery-key/confirm", a.admin(a.confirmKey))
	rt.POST("/api/yard/backups/recover/list", a.admin(a.recoverList))
	rt.POST("/api/yard/backups/recover/stage", a.admin(a.recoverStage))
	rt.POST("/api/yard/backups/recover/restart", a.admin(a.recoverRestart))
}

// admin starts every handler with the admin check, as AGENTS.md requires.
func (a *API) admin(h func(e *core.RequestEvent) error) func(e *core.RequestEvent) error {
	return func(e *core.RequestEvent) error {
		if err := auth.RequireAdmin(e); err != nil {
			return err
		}
		return h(e)
	}
}

func msg(status int, text string) map[string]any {
	return map[string]any{"status": status, "message": text}
}

// fail turns an error from the service into an answer with a sentence a person can act on.
func (a *API) fail(e *core.RequestEvent, err error) error {
	var inv *Invalid
	switch {
	case errors.As(err, &inv):
		return e.JSON(http.StatusBadRequest, msg(http.StatusBadRequest, inv.Msg))
	case errors.Is(err, ErrNotFound):
		return e.JSON(http.StatusNotFound, msg(http.StatusNotFound, "There is no such backup item."))
	case errors.Is(err, ErrBusy):
		return e.JSON(http.StatusConflict, msg(http.StatusConflict, "That is already running."))
	case isMissingDisk(err):
		return e.JSON(http.StatusConflict, msg(http.StatusConflict, err.Error()))
	case errors.Is(err, ErrDestinationAbsent):
		return e.JSON(http.StatusConflict, msg(http.StatusConflict, Plain(err)))
	case errors.Is(err, ErrWrongPassword), errors.Is(err, ErrAccess), errors.Is(err, ErrUnreachable), errors.Is(err, ErrNoSpace), errors.Is(err, ErrLocked), errors.Is(err, ErrRepoMissing):
		return e.JSON(http.StatusUnprocessableEntity, msg(http.StatusUnprocessableEntity, Plain(err)))
	}
	a.S.o.App.Logger().Error("backups", "error", err)
	return e.JSON(http.StatusInternalServerError, msg(http.StatusInternalServerError, Plain(err)))
}

func (a *API) audit(e *core.RequestEvent, action, target string, detail map[string]any) error {
	if err := audit.Log(a.S.o.App, audit.Entry{Actor: audit.UserActor(e.Auth), Action: action, Target: target, IP: e.RealIP(), Detail: detail}); err != nil {
		return e.InternalServerError("The change was made but could not be audited.", err)
	}
	return nil
}

func (a *API) overview(e *core.RequestEvent) error {
	ds, err := a.S.ListDestinations(e.Request.Context())
	if err != nil {
		return a.fail(e, err)
	}
	js, err := a.S.ListJobs()
	if err != nil {
		return a.fail(e, err)
	}
	cov, err := a.S.Coverage(e.Request.Context())
	if err != nil {
		return a.fail(e, err)
	}
	key := a.S.RecoveryKey()
	return e.JSON(http.StatusOK, map[string]any{
		"destinations": ds, "jobs": js, "uncovered": cov.Uncovered,
		"recoveryKey":    map[string]any{"confirmedAt": key.ConfirmedAt, "cloudDestinations": key.CloudDestinations, "warning": key.Warning},
		"pendingRestore": a.S.PendingRestore(),
	})
}

func (a *API) disks(e *core.RequestEvent) error {
	d, err := a.S.o.Disks.BackupDisks(e.Request.Context())
	if err != nil {
		return a.fail(e, err)
	}
	if d == nil {
		d = []Disk{}
	}
	return e.JSON(http.StatusOK, map[string]any{"disks": d})
}

func (a *API) listDestinations(e *core.RequestEvent) error {
	ds, err := a.S.ListDestinations(e.Request.Context())
	if err != nil {
		return a.fail(e, err)
	}
	return e.JSON(http.StatusOK, map[string]any{"destinations": ds})
}

func (a *API) createDestination(e *core.RequestEvent) error {
	var in DestinationInput
	if err := e.BindBody(&in); err != nil {
		return e.BadRequestError("Send the destination as JSON.", err)
	}
	d, err := a.S.CreateDestination(e.Request.Context(), audit.UserActor(e.Auth), in)
	if err != nil {
		return a.fail(e, err)
	}
	a.S.attachSystemJob(d.ID)
	if err := a.audit(e, "backups.destination.create", d.Name, map[string]any{"kind": d.Kind}); err != nil {
		return err
	}
	return e.JSON(http.StatusCreated, d)
}

func (a *API) updateDestination(e *core.RequestEvent) error {
	var in DestinationInput
	if err := e.BindBody(&in); err != nil {
		return e.BadRequestError("Send the destination as JSON.", err)
	}
	d, err := a.S.UpdateDestination(e.Request.Context(), audit.UserActor(e.Auth), e.Request.PathValue("id"), in)
	if err != nil {
		return a.fail(e, err)
	}
	if err := a.audit(e, "backups.destination.update", d.Name, nil); err != nil {
		return err
	}
	return e.JSON(http.StatusOK, d)
}

func (a *API) deleteDestination(e *core.RequestEvent) error {
	id := e.Request.PathValue("id")
	name := id
	if r, err := a.S.o.App.FindRecordById(ColDestinations, id); err == nil {
		name = r.GetString("name")
	}
	if err := a.S.DeleteDestination(id); err != nil {
		return a.fail(e, err)
	}
	if err := a.audit(e, "backups.destination.delete", name, nil); err != nil {
		return err
	}
	return e.NoContent(http.StatusNoContent)
}

func (a *API) testDestination(e *core.RequestEvent) error {
	if err := a.S.TestDestination(e.Request.Context(), audit.UserActor(e.Auth), e.Request.PathValue("id")); err != nil {
		return a.fail(e, err)
	}
	return e.JSON(http.StatusOK, map[string]any{"ok": true})
}

func (a *API) startAgain(e *core.RequestEvent) error {
	id := e.Request.PathValue("id")
	d, err := a.S.StartAgain(e.Request.Context(), audit.UserActor(e.Auth), id)
	if err != nil {
		return a.fail(e, err)
	}
	if err := a.audit(e, "backups.destination.start-again", id, nil); err != nil {
		return err
	}
	return e.JSON(http.StatusOK, d)
}

func (a *API) checkDestination(e *core.RequestEvent) error {
	var body struct {
		Subset *int `json:"subset"`
	}
	if e.Request.ContentLength != 0 {
		if err := e.BindBody(&body); err != nil {
			return e.BadRequestError("Send {\"subset\": 5} or nothing.", err)
		}
	}
	subset := 5
	if body.Subset != nil {
		subset = *body.Subset
	}
	j, err := a.S.StartCheck(audit.UserActor(e.Auth), e.Request.PathValue("id"), subset)
	if err != nil {
		return a.fail(e, err)
	}
	if err := a.audit(e, "backups.check", e.Request.PathValue("id"), map[string]any{"subset": subset}); err != nil {
		return err
	}
	return e.JSON(http.StatusAccepted, map[string]any{"jobId": j.ID})
}

func (a *API) restorePoints(e *core.RequestEvent) error {
	pts, err := a.S.RestorePoints(e.Request.Context(), audit.UserActor(e.Auth), e.Request.PathValue("id"), e.Request.URL.Query().Get("source"))
	if err != nil {
		return a.fail(e, err)
	}
	return e.JSON(http.StatusOK, map[string]any{"restorePoints": pts})
}

func (a *API) browse(e *core.RequestEvent) error {
	nodes, err := a.S.Browse(e.Request.Context(), audit.UserActor(e.Auth), e.Request.PathValue("id"), e.Request.PathValue("snap"), e.Request.URL.Query().Get("dir"))
	if err != nil {
		return a.fail(e, err)
	}
	return e.JSON(http.StatusOK, map[string]any{"files": nodes})
}

func (a *API) download(e *core.RequestEvent) error {
	id, snap, p := e.Request.PathValue("id"), e.Request.PathValue("snap"), e.Request.URL.Query().Get("path")
	if err := a.audit(e, "backups.download", p, map[string]any{"destination": id, "snapshot": snap}); err != nil {
		return err
	}
	started := false
	err := a.S.Download(e.Request.Context(), audit.UserActor(e.Auth), id, snap, p, func(name, ct string) io.Writer {
		started = true
		h := e.Response.Header()
		h.Set("Content-Type", ct)
		h.Set("Content-Disposition", contentDisposition(name))
		return e.Response
	})
	if err != nil {
		if started {
			// Headers are gone; all that is left is to cut the stream so the browser sees a failed download.
			abortStream()
		}
		return a.fail(e, err)
	}
	return nil
}

func (a *API) listJobs(e *core.RequestEvent) error {
	js, err := a.S.ListJobs()
	if err != nil {
		return a.fail(e, err)
	}
	return e.JSON(http.StatusOK, map[string]any{"jobs": js})
}

func (a *API) createJob(e *core.RequestEvent) error {
	var in JobInput
	if err := e.BindBody(&in); err != nil {
		return e.BadRequestError("Send the job as JSON.", err)
	}
	j, err := a.S.CreateJob(in)
	if err != nil {
		return a.fail(e, err)
	}
	if err := a.audit(e, "backups.job.create", j.Name, nil); err != nil {
		return err
	}
	return e.JSON(http.StatusCreated, j)
}

func (a *API) updateJob(e *core.RequestEvent) error {
	var in JobInput
	if err := e.BindBody(&in); err != nil {
		return e.BadRequestError("Send the job as JSON.", err)
	}
	j, err := a.S.UpdateJob(e.Request.PathValue("id"), in)
	if err != nil {
		return a.fail(e, err)
	}
	if err := a.audit(e, "backups.job.update", j.Name, nil); err != nil {
		return err
	}
	return e.JSON(http.StatusOK, j)
}

func (a *API) deleteJob(e *core.RequestEvent) error {
	id := e.Request.PathValue("id")
	name := id
	if r, err := a.S.o.App.FindRecordById(ColJobs, id); err == nil {
		name = r.GetString("name")
	}
	if err := a.S.DeleteJob(id); err != nil {
		return a.fail(e, err)
	}
	if err := a.audit(e, "backups.job.delete", name, nil); err != nil {
		return err
	}
	return e.NoContent(http.StatusNoContent)
}

func (a *API) runJob(e *core.RequestEvent) error {
	var body struct {
		Destinations []string `json:"destinations"`
	}
	if e.Request.ContentLength != 0 {
		if err := e.BindBody(&body); err != nil {
			return e.BadRequestError("Send {\"destinations\": […]} or nothing.", err)
		}
	}
	id := e.Request.PathValue("id")
	j, err := a.S.StartRun(audit.UserActor(e.Auth), id, TriggerManual, body.Destinations)
	if err != nil {
		return a.fail(e, err)
	}
	if err := a.audit(e, "backups.run", id, nil); err != nil {
		return err
	}
	return e.JSON(http.StatusAccepted, map[string]any{"jobId": j.ID})
}

func (a *API) runs(e *core.RequestEvent) error {
	limit := 30
	if n, err := strconv.Atoi(e.Request.URL.Query().Get("limit")); err == nil && n > 0 && n <= 200 {
		limit = n
	}
	rs, err := a.S.Runs(e.Request.PathValue("id"), limit)
	if err != nil {
		return a.fail(e, err)
	}
	return e.JSON(http.StatusOK, map[string]any{"runs": rs})
}

func (a *API) restoreFiles(e *core.RequestEvent) error {
	var in RestoreRequest
	if err := e.BindBody(&in); err != nil {
		return e.BadRequestError("Send the restore request as JSON.", err)
	}
	j, err := a.S.StartRestoreFiles(audit.UserActor(e.Auth), in)
	if err != nil {
		return a.fail(e, err)
	}
	if err := a.audit(e, "backups.restore.files", in.Destination, map[string]any{"snapshot": in.Snapshot, "paths": in.Paths, "target": in.Target}); err != nil {
		return err
	}
	return e.JSON(http.StatusAccepted, map[string]any{"jobId": j.ID})
}

func (a *API) restoreApp(e *core.RequestEvent) error {
	var in struct {
		Destination string `json:"destination"`
		Snapshot    string `json:"snapshot"`
		App         string `json:"app"`
		Confirm     string `json:"confirm"`
	}
	if err := e.BindBody(&in); err != nil {
		return e.BadRequestError("Send the restore request as JSON.", err)
	}
	j, err := a.S.StartRestoreApp(audit.UserActor(e.Auth), in.Destination, in.Snapshot, in.App, in.Confirm)
	if err != nil {
		return a.fail(e, err)
	}
	if err := a.audit(e, "backups.restore.app", in.App, map[string]any{"destination": in.Destination, "snapshot": in.Snapshot}); err != nil {
		return err
	}
	return e.JSON(http.StatusAccepted, map[string]any{"jobId": j.ID})
}

func (a *API) restoreSettings(e *core.RequestEvent) error {
	var in struct {
		Destination string `json:"destination"`
		Snapshot    string `json:"snapshot"`
		Confirm     string `json:"confirm"`
	}
	if err := e.BindBody(&in); err != nil {
		return e.BadRequestError("Send the restore request as JSON.", err)
	}
	if err := a.S.StageOwnSettings(e.Request.Context(), audit.UserActor(e.Auth), in.Destination, in.Snapshot, in.Confirm); err != nil {
		return a.fail(e, err)
	}
	if err := a.audit(e, "backups.restore.settings", in.Destination, map[string]any{"snapshot": in.Snapshot}); err != nil {
		return err
	}
	return e.JSON(http.StatusOK, map[string]any{"restartRequired": true, "canRestart": a.S.o.Restart != nil})
}

func (a *API) restoreEverything(e *core.RequestEvent) error {
	var in EverythingRequest
	if err := e.BindBody(&in); err != nil {
		return e.BadRequestError("Send the restore request as JSON.", err)
	}
	j, restart, err := a.S.StartRestoreEverything(audit.UserActor(e.Auth), in)
	if err != nil {
		return a.fail(e, err)
	}
	if err := a.audit(e, "backups.restore.everything", in.Destination, map[string]any{"run": in.Run, "parts": in.Parts}); err != nil {
		return err
	}
	return e.JSON(http.StatusAccepted, map[string]any{"jobId": j.ID, "restartRequired": restart})
}

func (a *API) coverage(e *core.RequestEvent) error {
	c, err := a.S.Coverage(e.Request.Context())
	if err != nil {
		return a.fail(e, err)
	}
	return e.JSON(http.StatusOK, c)
}

func (a *API) ignore(e *core.RequestEvent) error {
	var in struct {
		Kind   string `json:"kind"`
		Ref    string `json:"ref"`
		Ignore bool   `json:"ignore"`
	}
	if err := e.BindBody(&in); err != nil {
		return e.BadRequestError("Send {\"kind\", \"ref\", \"ignore\"}.", err)
	}
	if err := a.S.SetIgnored(in.Kind, in.Ref, in.Ignore); err != nil {
		return a.fail(e, err)
	}
	return a.coverage(e)
}

func (a *API) recoveryKey(e *core.RequestEvent) error {
	if err := a.audit(e, "backups.recovery_key.view", "recovery key", nil); err != nil {
		return err
	}
	e.Response.Header().Set("Cache-Control", "no-store")
	return e.JSON(http.StatusOK, a.S.RecoveryKey())
}

func (a *API) confirmKey(e *core.RequestEvent) error {
	if err := a.S.ConfirmRecoveryKey(); err != nil {
		return a.fail(e, err)
	}
	if err := a.audit(e, "backups.recovery_key.confirm", "recovery key", nil); err != nil {
		return err
	}
	return e.JSON(http.StatusOK, a.S.RecoveryKey())
}

func (a *API) recoverList(e *core.RequestEvent) error {
	var in RecoverInput
	if err := e.BindBody(&in); err != nil {
		return e.BadRequestError("Send the recovery key and the destination as JSON.", err)
	}
	pts, err := a.S.RecoverList(e.Request.Context(), in)
	if err != nil {
		return a.fail(e, err)
	}
	return e.JSON(http.StatusOK, map[string]any{"restorePoints": pts})
}

func (a *API) recoverStage(e *core.RequestEvent) error {
	var in struct {
		RecoverInput
		Snapshot string `json:"snapshot"`
	}
	if err := e.BindBody(&in); err != nil {
		return e.BadRequestError("Send the recovery key, the destination and the restore point as JSON.", err)
	}
	if err := a.S.RecoverStage(e.Request.Context(), in.RecoverInput, in.Snapshot); err != nil {
		return a.fail(e, err)
	}
	if err := a.audit(e, "backups.recover.stage", in.Snapshot, nil); err != nil {
		return err
	}
	return e.JSON(http.StatusOK, map[string]any{"restartRequired": true, "canRestart": a.S.o.Restart != nil})
}

func (a *API) recoverRestart(e *core.RequestEvent) error {
	if !a.S.PendingRestore() {
		return e.JSON(http.StatusConflict, msg(http.StatusConflict, "There is no restored backup waiting."))
	}
	if err := a.audit(e, "backups.recover.restart", "yard", nil); err != nil {
		return err
	}
	if !a.S.Restart() {
		return e.JSON(http.StatusConflict, msg(http.StatusConflict, "Yard cannot restart itself here. Restart the yard container to finish."))
	}
	return e.JSON(http.StatusAccepted, map[string]any{"restarting": true})
}

func (a *API) sizeHistory(e *core.RequestEvent) error {
	rng := e.Request.URL.Query().Get("range")
	if rng == "" {
		rng = "30d"
	}
	if rng != "30d" && rng != "1y" {
		return e.BadRequestError("Ask for range=30d or range=1y.", nil)
	}
	pts, err := a.S.SizeHistory(e.Request.Context(), e.Request.PathValue("id"), rng)
	if err != nil {
		return a.fail(e, err)
	}
	return e.JSON(http.StatusOK, map[string]any{"range": rng, "points": pts})
}

func isMissingDisk(err error) bool {
	_, ok := diskguard.As(err)
	return ok
}
