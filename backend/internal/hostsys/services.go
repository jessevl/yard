// @file services.go
// @description Host services: status and restart for the services Yard relies on, through sysbus only (typed, audited). Only units that exist on this host are listed or accepted.
// Used by: hostsys.go routes.
//
// Restart is the only action: stopping one of these from a browser can cut Yard off from the box (ssh, docker) and
// Yard's own features have their own switches. Restarting Docker restarts every app and drops Yard's engine connection
// for a moment, so it needs `{"confirm": true}`; the other services restart without one.
package hostsys

import (
	"context"
	"net/http"
	"slices"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/audit"
	"yard/internal/auth"
)

// managedService is one service Yard shows.
type managedService struct {
	Unit, Name, Purpose string
	// RestartWarning, when set, must be confirmed first.
	RestartWarning string
}

var managedServices = []managedService{
	{"docker.service", "Docker", "Runs your apps", "Restarting Docker restarts every app, and Yard reconnects to it afterwards."},
	{"smbd.service", "Samba", "File sharing for Windows, macOS and phones", ""},
	{"nmbd.service", "Samba names", "NetBIOS names for older clients", ""},
	{"wsdd2.service", "Network discovery", "Shows this server in Windows Network", ""},
	{"tailscaled.service", "Tailscale", "Private access from anywhere", ""},
	{"ssh.service", "SSH", "Remote command line", ""},
	{"avahi-daemon.service", "mDNS", "The .local names", ""},
}

// Service status as shown by the Services page.
type ServiceStatus struct {
	Unit        string `json:"unit"`
	Name        string `json:"name"`
	Purpose     string `json:"purpose"`
	Description string `json:"description"`
	// State is active, inactive, failed or activating; Sub is the unit's own word (running, dead, exited).
	State   string `json:"state"`
	Sub     string `json:"sub"`
	Enabled bool   `json:"enabled"`
	// RestartWarning is shown before the restart is confirmed; empty when none is needed.
	RestartWarning string `json:"restartWarning,omitempty"`
}

func (s *Service) status(ctx context.Context, m managedService) (ServiceStatus, bool, error) {
	u, err := s.opts.Bus.UnitStatus(ctx, m.Unit)
	if err != nil {
		return ServiceStatus{}, false, err
	}
	if u.LoadState != "loaded" {
		return ServiceStatus{}, false, nil // not installed here
	}
	return ServiceStatus{Unit: m.Unit, Name: m.Name, Purpose: m.Purpose, Description: u.Description, State: u.ActiveState, Sub: u.SubState,
		Enabled: u.UnitFileState == "enabled", RestartWarning: m.RestartWarning}, true, nil
}

func (s *Service) listServices(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	out := []ServiceStatus{}
	for _, m := range managedServices {
		st, ok, err := s.status(e.Request.Context(), m)
		if err != nil {
			return e.InternalServerError("", err)
		}
		if ok {
			out = append(out, st)
		}
	}
	return e.JSON(http.StatusOK, out)
}

// restartRequest is the body of the restart endpoint.
type restartRequest struct {
	Confirm bool `json:"confirm"`
}

func (s *Service) restartService(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	unit := e.Request.PathValue("unit")
	i := slices.IndexFunc(managedServices, func(m managedService) bool { return m.Unit == unit })
	if i < 0 {
		return e.NotFoundError("Yard does not manage that service.", nil)
	}
	m := managedServices[i]
	ctx := e.Request.Context()
	if _, ok, err := s.status(ctx, m); err != nil {
		return e.InternalServerError("", err)
	} else if !ok {
		return e.NotFoundError("That service is not installed on this server.", nil)
	}
	var in restartRequest
	_ = e.BindBody(&in) // an empty body is fine
	if m.RestartWarning != "" && !in.Confirm {
		return e.Error(http.StatusConflict, m.RestartWarning+" Send {\"confirm\": true} to go ahead.", nil)
	}
	if err := s.opts.Bus.RestartUnit(ctx, audit.UserActor(e.Auth), m.Unit); err != nil {
		return e.Error(http.StatusBadGateway, "The server did not restart "+m.Name+".", err)
	}
	st, _, err := s.status(ctx, m)
	if err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusOK, st)
}
