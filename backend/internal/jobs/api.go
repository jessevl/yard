// @file api.go
// @description Admin endpoints for jobs (docs/api/jobs.md): list, read, log (plain or followed over SSE) and cancel.
package jobs

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"

	"yard/internal/audit"
	"yard/internal/auth"
)

// View is a job as the API returns it. The log path stays on the server; the log has its own endpoint.
type View struct {
	ID       string  `json:"id"`
	Kind     string  `json:"kind"`
	Resource string  `json:"resource"`
	Status   string  `json:"status"`
	Progress float64 `json:"progress"`
	Message  string  `json:"message"`
	Actor    string  `json:"actor"`
	Error    string  `json:"error"`
	Created  string  `json:"created"`
	Started  string  `json:"started"`
	Finished string  `json:"finished"`
}

func viewOf(rec *core.Record) View {
	return View{
		ID:       rec.Id,
		Kind:     rec.GetString("kind"),
		Resource: rec.GetString("resource"),
		Status:   rec.GetString("status"),
		Progress: rec.GetFloat("progress"),
		Message:  rec.GetString("message"),
		Actor:    rec.GetString("actor"),
		Error:    rec.GetString("error"),
		Created:  rec.GetString("created"),
		Started:  rec.GetString("started"),
		Finished: rec.GetString("finished"),
	}
}

// Routes registers the jobs endpoints.
func (r *Runner) Routes(rt *router.Router[*core.RequestEvent]) {
	rt.GET("/api/yard/jobs", r.list)
	rt.GET("/api/yard/jobs/{id}", r.get)
	rt.GET("/api/yard/jobs/{id}/log", r.logHandler)
	rt.POST("/api/yard/jobs/{id}/cancel", r.cancelHandler)
}

const (
	defaultLimit = 50
	maxLimit     = 200
)

func (r *Runner) list(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	limit := defaultLimit
	if s := e.Request.URL.Query().Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > maxLimit {
			return e.BadRequestError(fmt.Sprintf("limit must be a number from 1 to %d.", maxLimit), nil)
		}
		limit = n
	}
	q := r.app.RecordQuery(Collection).OrderBy("created DESC", "rowid DESC").Limit(int64(limit))
	if res := e.Request.URL.Query().Get("resource"); res != "" {
		q = q.AndWhere(dbx.HashExp{"resource": res})
	}
	var recs []*core.Record
	if err := q.All(&recs); err != nil {
		return e.InternalServerError("Could not read jobs.", fmt.Errorf("list jobs: %w", err))
	}
	views := make([]View, 0, len(recs))
	for _, rec := range recs {
		views = append(views, viewOf(rec))
	}
	return e.JSON(http.StatusOK, views)
}

// find returns the job record or the error to return as is.
func (r *Runner) find(e *core.RequestEvent) (*core.Record, error) {
	rec, err := r.app.FindRecordById(Collection, e.Request.PathValue("id"))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, e.NotFoundError("There is no such job.", nil)
	}
	if err != nil {
		return nil, e.InternalServerError("Could not read the job.", fmt.Errorf("find job: %w", err))
	}
	return rec, nil
}

func (r *Runner) get(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	rec, err := r.find(e)
	if err != nil {
		return err
	}
	return e.JSON(http.StatusOK, viewOf(rec))
}

func (r *Runner) logHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	rec, err := r.find(e)
	if err != nil {
		return err
	}
	if e.Request.URL.Query().Get("follow") == "1" {
		return r.followLog(e, rec.Id)
	}
	// The path comes from the id, not the stored logPath, so a tampered record can't point the API at another file.
	f, err := os.Open(r.LogPath(rec.Id))
	if errors.Is(err, os.ErrNotExist) {
		return e.Blob(http.StatusOK, "text/plain; charset=utf-8", nil)
	}
	if err != nil {
		return e.InternalServerError("Could not read the job's log.", fmt.Errorf("open job log: %w", err))
	}
	defer f.Close()
	return e.Stream(http.StatusOK, "text/plain; charset=utf-8", f)
}

// followLog streams the log as server-sent events: one "log" event per line, then one "end" event with the job once
// it has finished. A job that already finished gets its whole log and the end event at once.
func (r *Runner) followLog(e *core.RequestEvent, id string) error {
	done := r.Done(id)
	w := e.Response
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	f, err := os.Open(r.LogPath(id))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("open job log: %w", err)
	}
	if f != nil {
		defer f.Close()
	}
	var partial []byte
	buf := make([]byte, 32*1024)
	tick := time.NewTicker(r.follow)
	defer tick.Stop()
	finished := false
	for {
		for f != nil {
			n, readErr := f.Read(buf)
			partial = append(partial, buf[:n]...)
			for {
				i := bytes.IndexByte(partial, '\n')
				if i < 0 {
					break
				}
				writeEvent(w, "log", bytes.TrimRight(partial[:i], "\r"))
				partial = partial[i+1:]
			}
			if readErr == io.EOF || n == 0 {
				break
			}
			if readErr != nil {
				return fmt.Errorf("read job log: %w", readErr)
			}
		}
		if finished {
			if len(partial) > 0 {
				writeEvent(w, "log", partial)
			}
			end := []byte("{}")
			if rec, err := r.app.FindRecordById(Collection, id); err == nil {
				end, _ = json.Marshal(viewOf(rec))
			}
			writeEvent(w, "end", end)
			return e.Flush()
		}
		if err := e.Flush(); err != nil {
			return nil // the client went away
		}
		select {
		case <-e.Request.Context().Done():
			return nil
		case <-done:
			// Read once more: the last lines were written just before the job ended.
			finished = true
		case <-tick.C:
		}
	}
}

func writeEvent(w io.Writer, event string, data []byte) {
	_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, data)
}

func (r *Runner) cancelHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	rec, err := r.find(e)
	if err != nil {
		return err
	}
	if !r.isActive(rec.Id) {
		return errConflict()
	}
	if err := audit.Log(r.app, audit.Entry{Actor: audit.UserActor(e.Auth), Action: "job.cancel", Target: rec.Id, IP: e.RealIP(),
		Detail: map[string]any{"kind": rec.GetString("kind"), "resource": rec.GetString("resource")}}); err != nil {
		return e.InternalServerError("Could not record the cancellation, so the job goes on.", err)
	}
	if err := r.Cancel(rec.Id); errors.Is(err, ErrNotActive) {
		return errConflict()
	} else if err != nil {
		return e.InternalServerError("Could not cancel the job.", err)
	}
	if rec, err = r.find(e); err != nil {
		return err
	}
	return e.JSON(http.StatusOK, viewOf(rec))
}

func errConflict() error {
	return router.NewApiError(http.StatusConflict, "This job has already finished.", nil)
}

func (r *Runner) isActive(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.active[id]
	return ok
}
