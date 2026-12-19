// @file service.go
// @description The storage map service and its endpoint GET /api/yard/storage/map (contract: docs/api/storage-map.md): gathers the inputs through small interfaces and hands them to Build.
// Used by: internal/server (wireStorageMap).
package storagemap

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"

	"yard/internal/auth"
)

// Sources are where the service reads its inputs. Each is small so tests and the server can supply their own.
type Sources struct {
	// Disks lists the recorded disks that can hold parts (not ignored ones).
	Disks func() []Disk
	// Usage returns the folders and the apps' measured paths.
	Usage func(ctx context.Context) ([]Folder, []App, error)
	// Shares lists the shares and the folder ids they serve.
	Shares func(ctx context.Context) ([]Share, error)
	// Backups returns coverage and the state of the jobs.
	Backups func(ctx context.Context) ([]Cover, []Job, error)
	// Now defaults to time.Now.
	Now func() time.Time
}

// Service builds the map on request. There is no cache yet: every request reads the inputs and walks nothing
// (sizes are the last measurements), so it is cheap.
type Service struct{ src Sources }

// New returns a service.
func New(src Sources) *Service {
	if src.Now == nil {
		src.Now = time.Now
	}
	return &Service{src: src}
}

// Map reads the inputs and builds the map.
func (s *Service) Map(ctx context.Context) (Map, error) {
	var in Inputs
	var err error
	if s.src.Disks != nil {
		in.Disks = s.src.Disks()
	}
	if s.src.Usage != nil {
		if in.Folders, in.Apps, err = s.src.Usage(ctx); err != nil {
			return Map{}, fmt.Errorf("storage map usage: %w", err)
		}
	}
	if s.src.Shares != nil {
		if in.Shares, err = s.src.Shares(ctx); err != nil {
			return Map{}, fmt.Errorf("storage map shares: %w", err)
		}
	}
	if s.src.Backups != nil {
		if in.Coverage, in.Jobs, err = s.src.Backups(ctx); err != nil {
			return Map{}, fmt.Errorf("storage map backups: %w", err)
		}
	}
	return Build(in, s.src.Now()), nil
}

// Routes registers the endpoint. The handler starts with auth.RequireAdmin.
func (s *Service) Routes(rt *router.Router[*core.RequestEvent]) {
	rt.GET("/api/yard/storage/map", func(e *core.RequestEvent) error {
		if err := auth.RequireAdmin(e); err != nil {
			return err
		}
		m, err := s.Map(e.Request.Context())
		if err != nil {
			return e.InternalServerError("Could not build the storage map.", err)
		}
		return e.JSON(http.StatusOK, m)
	})
}
