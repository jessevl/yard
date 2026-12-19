// @file matrix.go
// @description The access matrix API: GET /api/yard/access (the installed suite apps with their role descriptions, and every person's role and delivery state per app) and PUT /api/yard/access/{person} (change one or several roles of a person: admin, member or none; the owner's are fixed). Each change is audited and pushed to the app at once.
// Used by: api.go.
package suite

import (
	"net/http"
	"slices"
	"strings"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/audit"
	"yard/internal/auth"
	"yard/internal/network"
)

// AccessApp is a column of the matrix.
type AccessApp struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	State string `json:"state"`
	// Roles are the app's own words for admin and member (GET /api/suite/roles, cached; empty until it answered once).
	Roles map[string]string `json:"roles"`
	// Unsupported: the app predates the contract; the matrix says "Update <app> to manage its people from Yard".
	Unsupported bool `json:"unsupported"`
	// Other marks an app outside the suite that sits behind Yard's sign-in: its only choices are "Can open"
	// (role member) and "No access", because Yard cannot push roles into an app it does not manage.
	Other bool `json:"other,omitempty"`
}

// otherApps are the apps outside the suite that have a route with Yard's sign-in: one more column each.
func (s *Service) otherApps() []string {
	return network.ForwardAuthApps(s.app, func(slug string) bool { return slices.Contains(IDs(), slug) })
}

// otherName is the column heading of an app outside the suite: its slug, capitalised.
func otherName(slug string) string {
	if slug == "" {
		return slug
	}
	return strings.ToUpper(slug[:1]) + slug[1:]
}

// AccessCell is one person in one app. Role is owner, admin, member or "" (no access).
type AccessCell struct {
	Role    string `json:"role"`
	State   string `json:"state"`
	Message string `json:"message,omitempty"`
}

// AccessPerson is a row of the matrix.
type AccessPerson struct {
	ID    string                `json:"id"`
	Apps  map[string]AccessCell `json:"apps"`
	Owner bool                  `json:"owner"`
}

// otherRole is the person's cell in the column of an app outside the suite: the owner and admins always can open it.
func (s *Service) otherRole(p *core.Record, slug string) string {
	if p.GetBool("owner") {
		return RoleOwner
	}
	if p.GetString("role") == auth.RoleAdmin {
		return RoleAdmin
	}
	if s.personRow(p.Id, slug) != nil {
		return RoleMember
	}
	return ""
}

func (s *Service) accessHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	s.ensureOwnerRows()
	installed := s.installedApps()
	apps := make([]AccessApp, 0, len(installed))
	for _, a := range installed {
		st, _ := s.deploy.State(a.ID)
		s.push.mu.Lock()
		roles, unsupported := s.push.roles[a.ID], s.push.unsupported[a.ID]
		s.push.mu.Unlock()
		if roles == nil {
			roles = map[string]string{}
		}
		apps = append(apps, AccessApp{ID: a.ID, Name: a.Name, State: st, Roles: roles, Unsupported: unsupported})
	}
	others := s.otherApps()
	for _, slug := range others {
		apps = append(apps, AccessApp{ID: slug, Name: otherName(slug), State: "running", Roles: map[string]string{RoleMember: "Can open"}, Other: true})
	}
	recs, err := s.app.FindRecordsByFilter("users", "", "created", 0, 0)
	if err != nil {
		return e.InternalServerError("", err)
	}
	people := make([]AccessPerson, 0, len(recs))
	for _, p := range recs {
		row := AccessPerson{ID: p.Id, Owner: p.GetBool("owner"), Apps: map[string]AccessCell{}}
		for _, a := range installed {
			d := s.DeliveryOf(p.Id, a.ID)
			row.Apps[a.ID] = AccessCell{Role: s.RoleOf(p, a.ID), State: d.State, Message: d.Message}
		}
		for _, slug := range others {
			row.Apps[slug] = AccessCell{Role: s.otherRole(p, slug), State: "ok"}
		}
		people = append(people, row)
	}
	return e.JSON(http.StatusOK, map[string]any{"apps": apps, "people": people})
}

func (s *Service) accessPutHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var body struct {
		Apps map[string]string `json:"apps"`
	}
	if err := e.BindBody(&body); err != nil || len(body.Apps) == 0 {
		return e.BadRequestError("Send the apps to change.", err)
	}
	p, err := s.app.FindRecordById("users", e.Request.PathValue("person"))
	if err != nil {
		return e.NotFoundError("No such person.", nil)
	}
	if p.GetBool("owner") {
		return e.JSON(http.StatusConflict, map[string]any{"status": http.StatusConflict, "message": "The owner has every app and can't be changed.", "data": map[string]any{}})
	}
	installed := map[string]App{}
	for _, a := range s.installedApps() {
		installed[a.ID] = a
	}
	others := s.otherApps()
	want := map[string]string{}
	for id, role := range body.Apps {
		if slices.Contains(others, id) {
			// An app outside the suite: "Can open" or nothing. Admins always can, so there is nothing to set for them.
			switch {
			case role == RoleMember && p.GetString("role") != auth.RoleAdmin:
				want[id] = RoleMember
			case role == "none" || role == "":
				want[id] = ""
			case p.GetString("role") == auth.RoleAdmin:
				return e.BadRequestError("Admins can always open it.", nil)
			default:
				return e.BadRequestError("It is member or none.", nil)
			}
			continue
		}
		if _, ok := installed[id]; !ok {
			return e.BadRequestError("That app is not installed.", nil)
		}
		switch role {
		case RoleAdmin, RoleMember:
			want[id] = role
		case "none", "":
			want[id] = ""
		default:
			return e.BadRequestError("A role is admin, member or none.", nil)
		}
	}
	changed := map[string]string{}
	for id, role := range want {
		before := s.RoleOf(p, id)
		if before == role {
			continue
		}
		if err := s.setRole(p, id, role); err != nil {
			return e.InternalServerError("", err)
		}
		changed[id] = role
		if a, ok := installed[id]; ok {
			s.pushPerson(a, p.Id, role == "" && before != "")
		}
	}
	if len(changed) > 0 {
		if err := audit.Log(s.app, audit.Entry{Actor: audit.UserActor(e.Auth), Action: "suite.access", Target: "person:" + p.GetString("name"), IP: network.ClientAddr(e.Request), Detail: map[string]any{"apps": changed}}); err != nil {
			return e.InternalServerError("", err)
		}
	}
	row := AccessPerson{ID: p.Id, Apps: map[string]AccessCell{}}
	for id := range installed {
		d := s.DeliveryOf(p.Id, id)
		row.Apps[id] = AccessCell{Role: s.RoleOf(p, id), State: d.State, Message: d.Message}
	}
	for _, slug := range others {
		row.Apps[slug] = AccessCell{Role: s.otherRole(p, slug), State: "ok"}
	}
	return e.JSON(http.StatusOK, row)
}
