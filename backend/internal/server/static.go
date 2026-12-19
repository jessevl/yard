// @file static.go
// @description Serves the built UI with an index.html fallback and the suite's cache policy (Frameer's Go kit static.CacheControl): immutable hashed assets, revalidated everything else.
// Used by: internal/server.
//
// As in Drift: only /assets/ (Vite's content-hashed output) is immutable; a missing file with an extension is a 404
// instead of index.html, so a stale script URL fails loudly; unknown /api/ paths get a JSON 404.
package server

import (
	"errors"
	"io/fs"
	"net/http"
	"path"
	"strings"

	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	kitstatic "github.com/jessevl/frameer/go/static"
)

// placeholder is served when the binary was built without the frontend (backend-only development).
const placeholder = `<!doctype html><html lang="en"><meta charset="utf-8"><title>Yard</title>` +
	`<body style="font-family:system-ui;margin:48px">Yard's backend is running. Build the frontend with <code>make build</code>.</body></html>`

// staticHandler serves files from fsys. Paths without an extension are app routes and get index.html.
func staticHandler(fsys fs.FS) func(*core.RequestEvent) error {
	files := apis.Static(fsys, false)
	_, err := fs.Stat(fsys, "index.html")
	hasIndex := err == nil
	return func(e *core.RequestEvent) error {
		urlPath := e.Request.URL.Path
		if urlPath == "/api" || strings.HasPrefix(urlPath, "/api/") {
			return e.NotFoundError("The requested resource wasn't found.", nil)
		}
		e.Response.Header().Set("Cache-Control", kitstatic.CacheControl(urlPath))
		if path.Ext(urlPath) != "" {
			return files(e)
		}
		if !hasIndex {
			return e.HTML(http.StatusOK, placeholder)
		}
		index, err := fs.ReadFile(fsys, "index.html")
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return e.HTML(http.StatusOK, placeholder)
			}
			return e.InternalServerError("read index.html", err)
		}
		return e.HTML(http.StatusOK, string(index))
	}
}
