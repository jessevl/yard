// @file switcher.go
// @description GET /api/yard/suite/apps: the installed, running suite apps and the addresses they were given (their <PREFIX>_PUBLIC_URL; with a home domain the name under it, and the .local name as localUrl), for the app switcher in Yard's own rail. The shape is the one every suite app answers at GET /api/suite/apps: {"apps":[{"id","name","url"}]}. An app that is not deployed, or whose address is not http(s), is left out.
// Used by: api.go (Routes); the frontend's useSuiteApps (through suiteApi.ts).
package suite

import (
	"net/http"
	"strings"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/auth"
	"yard/internal/deploy"
)

// SwitcherApp is one entry of the switcher.
type SwitcherApp struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// URL is the address to open: https://<prefix>.<domain> while a home domain is set, else the app's own address.
	URL string `json:"url"`
	// LocalURL is the .local name beside it, the fallback when the internet is down; absent without a home domain.
	LocalURL string `json:"localUrl,omitempty"`
}

// SwitcherApps are the deployed suite apps with a usable address, in the suite's order.
func (s *Service) SwitcherApps() []SwitcherApp {
	out := []SwitcherApp{}
	for _, a := range Apps {
		if state, installed := s.deploy.State(a.ID); !installed || state != deploy.StateDeployed {
			continue
		}
		addr, ok, err := s.deploy.EnvValue(a.ID, a.publicURLVar())
		addr = strings.TrimRight(strings.TrimSpace(addr), "/")
		if err != nil || !ok || !usableAddress(addr) {
			continue
		}
		item := SwitcherApp{ID: a.ID, Name: a.Name, URL: addr}
		if s.homeDomain() != "" {
			item.URL, item.LocalURL = s.AppAddress(a), "https://"+s.routeLabel(a.ID, a.ID)+".local"
		}
		out = append(out, item)
	}
	return out
}

// switcherHandler is open to every signed-in person: the addresses are not sensitive and the phone's More sheet
// shows the list to everyone.
func (s *Service) switcherHandler(e *core.RequestEvent) error {
	if err := auth.RequireUser(e); err != nil {
		return err
	}
	return e.JSON(http.StatusOK, map[string]any{"apps": s.SwitcherApps()})
}
