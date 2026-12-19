// @file web.go
// @description The built frontend, embedded in the binary. `make build` copies frontend/dist into ./dist before compiling.
// Used by: internal/server.
//
// The directory holds only .gitkeep in the repository, so a backend built without the frontend still compiles and
// serves a placeholder page instead of failing.
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// FS returns the frontend build rooted at its index.html.
func FS() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		// fs.Sub only fails on an invalid name; "dist" is a constant.
		panic(err)
	}
	return sub
}
