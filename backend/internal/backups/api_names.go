// @file api_names.go
// @description Admin endpoints for restoring by name (docs/api/backups.md): whether a restore point has names, the folders and files in it, a download of a file or a folder, and the restore job into a folder and the one back into the app.
// Used by: api.go (Routes).
package backups

import (
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/audit"
)

func (a *API) namesRoutes(add func(method, p string, h func(*core.RequestEvent) error)) {
	add(http.MethodGet, "/api/yard/backups/destinations/{id}/restore-points/{snap}/names", a.names)
	add(http.MethodGet, "/api/yard/backups/destinations/{id}/restore-points/{snap}/names/list", a.namesList)
	add(http.MethodGet, "/api/yard/backups/destinations/{id}/restore-points/{snap}/names/download", a.namesDownload)
	add(http.MethodPost, "/api/yard/backups/restore/names", a.restoreNames)
	add(http.MethodPost, "/api/yard/backups/restore/names/into-app", a.restoreIntoApp)
}

func (a *API) names(e *core.RequestEvent) error {
	ans, err := a.S.Names(e.Request.Context(), audit.UserActor(e.Auth), e.Request.PathValue("id"), e.Request.PathValue("snap"))
	if err != nil {
		return a.fail(e, err)
	}
	return e.JSON(http.StatusOK, ans)
}

func (a *API) namesList(e *core.RequestEvent) error {
	q := e.Request.URL.Query()
	entries, total, err := a.S.ListNames(e.Request.Context(), audit.UserActor(e.Auth), e.Request.PathValue("id"), e.Request.PathValue("snap"), q.Get("workspace"), q.Get("dir"), q.Get("trash") == "1")
	if err != nil {
		return a.fail(e, err)
	}
	return e.JSON(http.StatusOK, map[string]any{"entries": entries, "total": total, "truncated": total > len(entries)})
}

// contentDisposition is an attachment header with the real name, encoded as RFC 6266 and RFC 5987 ask: a name of plain
// ASCII goes in `filename`; any other name gets an ASCII fallback in `filename` (every character that is not a letter,
// digit or one of ` ._-()+,@=` becomes an underscore) and the real name in `filename*=UTF-8”…`, which browsers prefer.
// Control characters become underscores first, so a name from the index cannot split the header.
// Used by both downloads (the raw restore point and the one by name).
func contentDisposition(name string) string {
	clean := strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return '_'
		}
		return r
	}, name)
	if clean == "" {
		return "attachment"
	}
	ascii := true
	for _, r := range clean {
		if r > 0x7e {
			ascii = false
		}
	}
	if ascii {
		if v := mime.FormatMediaType("attachment", map[string]string{"filename": clean}); v != "" {
			return v
		}
	}
	fallback := strings.Map(func(r rune) rune {
		if r < 0x7f && (r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune(" ._-()+,@=", r)) {
			return r
		}
		return '_'
	}, clean)
	var enc strings.Builder
	for _, b := range []byte(clean) {
		if b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || strings.IndexByte("!#$&+-.^_`|~", b) >= 0 {
			enc.WriteByte(b)
		} else {
			fmt.Fprintf(&enc, "%%%02X", b)
		}
	}
	return `attachment; filename="` + fallback + `"; filename*=UTF-8''` + enc.String()
}

func (a *API) namesDownload(e *core.RequestEvent) error {
	q := e.Request.URL.Query()
	id, snap, p := e.Request.PathValue("id"), e.Request.PathValue("snap"), q.Get("path")
	if err := a.audit(e, "backups.download", p, map[string]any{"destination": id, "snapshot": snap, "workspace": q.Get("workspace"), "trash": q.Get("trash") == "1"}); err != nil {
		return err
	}
	started := false
	err := a.S.DownloadNames(e.Request.Context(), audit.UserActor(e.Auth), id, snap, q.Get("workspace"), p, q.Get("trash") == "1", func(name, ct string) io.Writer {
		started = true
		h := e.Response.Header()
		h.Set("Content-Type", ct)
		h.Set("Content-Disposition", contentDisposition(name))
		return e.Response
	})
	if err != nil {
		if started {
			abortStream()
		}
		return a.fail(e, err)
	}
	return nil
}

func (a *API) restoreNames(e *core.RequestEvent) error {
	var in RestoreNamesRequest
	if err := e.BindBody(&in); err != nil {
		return e.BadRequestError("Send the restore request as JSON.", err)
	}
	j, err := a.S.StartRestoreNames(audit.UserActor(e.Auth), in)
	if err != nil {
		return a.fail(e, err)
	}
	if err := a.audit(e, "backups.restore.names", in.Destination, map[string]any{"snapshot": in.Snapshot, "workspace": in.Workspace, "paths": in.Paths, "trash": in.Trash, "target": in.Target}); err != nil {
		return err
	}
	return e.JSON(http.StatusAccepted, map[string]any{"jobId": j.ID})
}

func (a *API) restoreIntoApp(e *core.RequestEvent) error {
	var in IntoAppRequest
	if err := e.BindBody(&in); err != nil {
		return e.BadRequestError("Send the restore request as JSON.", err)
	}
	j, err := a.S.StartRestoreIntoApp(audit.UserActor(e.Auth), in)
	if err != nil {
		return a.fail(e, err)
	}
	return e.JSON(http.StatusAccepted, map[string]any{"jobId": j.ID})
}
