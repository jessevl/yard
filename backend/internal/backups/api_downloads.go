// @file api_downloads.go
// @description The two halves of a download the browser saves itself: POST /api/yard/backups/downloads (admin,
// audited) finds the file or folder and answers a one-time link; GET /api/yard/backups/downloads/{ticket} streams it.
// The GET has no Authorization header (the browser opens it as a plain link): the ticket, made for one admin and one
// file a moment before, used once and good for two minutes, is the credential. It is not on the Yard gate's public
// list, so it answers on the home network and the tailnet only, like the rest of Yard.
package backups

import (
	"net/http"
	"strconv"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/audit"
)

func (a *API) prepareDownload(e *core.RequestEvent) error {
	var in DownloadRequest
	if err := e.BindBody(&in); err != nil {
		return e.BadRequestError("Send destination, snapshot and path.", err)
	}
	d, err := a.S.PrepareDownload(e.Request.Context(), audit.UserActor(e.Auth), in)
	if err != nil {
		return a.fail(e, err)
	}
	detail := map[string]any{"destination": in.Destination, "snapshot": in.Snapshot}
	if in.Names {
		detail["workspace"], detail["trash"] = in.Workspace, in.Trash
	}
	if err := a.audit(e, "backups.download", in.Path, detail); err != nil {
		return err
	}
	return e.JSON(http.StatusOK, d)
}

func (a *API) openDownload(e *core.RequestEvent) error {
	d, t, err := a.S.OpenDownload(e.Request.PathValue("ticket"))
	if err != nil {
		return e.JSON(http.StatusNotFound, msg(http.StatusNotFound, "This download link was used already or has run out. Start the download again in Yard."))
	}
	h := e.Response.Header()
	h.Set("Content-Type", "application/octet-stream")
	if d.Folder {
		h.Set("Content-Type", "application/zip")
	}
	h.Set("Content-Disposition", contentDisposition(d.Name))
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Content-Type-Options", "nosniff")
	if !d.Folder && !t.req.Names && d.Size > 0 {
		// restic's size of a file is exactly what dump writes, so the browser can show how far it is.
		h.Set("Content-Length", strconv.FormatInt(d.Size, 10))
	}
	// The headers go out at once, so the browser lists the download before restic has opened the repository.
	e.Response.WriteHeader(http.StatusOK)
	_ = http.NewResponseController(e.Response).Flush()
	if err := a.S.StreamDownload(e.Request.Context(), t, e.Response); err != nil {
		a.S.o.App.Logger().Warn("backups: download cut", "name", d.Name, "error", err)
		abortStream()
	}
	return nil
}

// abortStream cuts a response whose headers are gone, so the browser sees a failed download and not a short file or
// a zip with an error message at its end. PocketBase lets this panic through on purpose.
func abortStream() {
	panic(http.ErrAbortHandler)
}
