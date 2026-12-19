// @file api.go
// @description GET /api/yard/prebuilt: every catalogue entry with its state (not installed, installing, running, waiting for disk, needs attention), version and placement (docs/api/prebuilt.md). Installing and the other actions of the Yard section stay on /api/yard/suite/*.
// Used by: internal/server (wiring).
package catalogue

import (
	"context"
	"net/http"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"

	"yard/internal/apps"
	"yard/internal/auth"
	"yard/internal/suite"
)

// Entry states.
const (
	StateNotInstalled = "not-installed"
	StateInstalling   = "installing"
	StateRunning      = "running"
	StateWaiting      = "waiting"
	StateAttention    = "attention"
	StateStopped      = "stopped"
)

// AppLister is the apps service as the catalogue needs it.
type AppLister interface {
	List(ctx context.Context) (apps.List, error)
}

// Placer says where an app's state and files live; *suite.Service does.
type Placer interface {
	PlacementOf(id string) suite.Placement
}

// MediaView is what the media stack adds to the list: where an app's files live.
type MediaView interface {
	PlacementOf(id string) (suite.Placement, bool)
}

// Service answers the catalogue endpoints.
type Service struct {
	entries []Entry
	apps    AppLister
	place   Placer
	media   MediaView
}

// SetMedia adds the media stack's view of its entries.
func (s *Service) SetMedia(m MediaView) { s.media = m }

// New returns the service for the entries.
func New(entries []Entry, a AppLister, p Placer) *Service {
	return &Service{entries: entries, apps: a, place: p}
}

// Routes registers the endpoint.
func (s *Service) Routes(rt *router.Router[*core.RequestEvent]) {
	rt.GET("/api/yard/prebuilt", s.listHandler)
}

// View is an entry as the list returns it.
type View struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Summary string `json:"summary"`
	Section string `json:"section"`
	Image   string `json:"image"`
	WebPort int    `json:"webPort"`
	// Files are the container paths kept on a Files disk.
	Files []string `json:"files"`
	State string   `json:"state"`
	// Version is the installed tag, or "latest" (the newest release at install time) before; Minimum is the bundled floor.
	Version string `json:"version"`
	Minimum string `json:"minimum"`
	// WaitingFor names the disks that keep the app from starting, when State is "waiting".
	WaitingFor  []string        `json:"waitingFor,omitempty"`
	Placement   suite.Placement `json:"placement"`
	InstallPath string          `json:"installPath"`
}

func stateOf(s apps.State) string {
	switch s {
	case apps.Running, apps.Updating:
		return StateRunning
	case apps.Deploying:
		return StateInstalling
	case apps.Waiting:
		return StateWaiting
	case apps.Stopped:
		return StateStopped
	}
	return StateAttention
}

func (s *Service) listHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	l, err := s.apps.List(e.Request.Context())
	if err != nil {
		return e.InternalServerError("Yard could not read the apps. "+err.Error(), err)
	}
	bySlug := map[string]apps.App{}
	for _, a := range l.Apps {
		if a.Managed {
			bySlug[a.Slug] = a
		}
	}
	out := make([]View, 0, len(s.entries))
	for _, en := range s.entries {
		v := View{ID: en.ID, Name: en.Name, Summary: en.Summary, Section: en.Section, Image: en.Image, WebPort: en.WebPort, Files: en.Files, State: StateNotInstalled, Version: "latest", Minimum: en.Floor, InstallPath: en.InstallPath}
		if v.Files == nil {
			v.Files = []string{}
		}
		if a, ok := bySlug[en.ID]; ok {
			v.State = stateOf(a.State)
			v.WaitingFor = a.WaitingFor
			if a.Version != "" {
				v.Version = a.Version
			}
		}
		v.Placement = s.place.PlacementOf(en.ID)
		if en.Section == SectionMedia && s.media != nil {
			if p, ok := s.media.PlacementOf(en.ID); ok {
				v.Placement = p
			}
		}
		out = append(out, v)
	}
	return e.JSON(http.StatusOK, map[string]any{"entries": out})
}
