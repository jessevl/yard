// @file access.go
// @description Who may use which suite app: the person_apps records {person, app, role}. The owner always has every installed app, as role owner (ensureOwnerRows makes the rows). Reads and writes go straight to the records; the matrix endpoints (matrix.go) and the sign-in (oidc.go) are the callers.
// Used by: oidc.go, matrix.go, push.go.
package suite

import (
	"context"
	"fmt"
	"strings"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/network"
)

// Roles in a suite app.
const (
	RoleOwner  = "owner"
	RoleAdmin  = "admin"
	RoleMember = "member"
)

// installedApps are the suite apps Yard has deployed or is deploying (a failed first deploy does not count).
func (s *Service) installedApps() []App {
	var out []App
	for _, a := range Apps {
		if st, ok := s.deploy.State(a.ID); ok && st != "failed" {
			out = append(out, a)
		}
	}
	return out
}

// ownerRecord is Yard's owner, or nil.
func (s *Service) ownerRecord() *core.Record {
	recs, err := s.app.FindRecordsByFilter("users", "owner = true", "created", 1, 0)
	if err != nil || len(recs) == 0 {
		return nil
	}
	return recs[0]
}

// appRows are the person_apps records of one app.
func (s *Service) appRows(app string) ([]*core.Record, error) {
	return s.app.FindRecordsByFilter("person_apps", "app = {:app}", "", 0, 0, dbx.Params{"app": app})
}

func (s *Service) personRow(person, app string) *core.Record {
	recs, err := s.app.FindRecordsByFilter("person_apps", "person = {:p} && app = {:a}", "", 1, 0, dbx.Params{"p": person, "a": app})
	if err != nil || len(recs) == 0 {
		return nil
	}
	return recs[0]
}

// ensureOwnerRows gives the owner a row, role owner, for every installed app, and takes the rows of apps that are gone.
func (s *Service) ensureOwnerRows() {
	owner := s.ownerRecord()
	installed := map[string]bool{}
	for _, a := range s.installedApps() {
		installed[a.ID] = true
		if owner == nil {
			continue
		}
		row := s.personRow(owner.Id, a.ID)
		if row == nil {
			col, err := s.app.FindCollectionByNameOrId("person_apps")
			if err != nil {
				return
			}
			row = core.NewRecord(col)
			row.Set("person", owner.Id)
			row.Set("app", a.ID)
		}
		if row.GetString("role") != RoleOwner {
			row.Set("role", RoleOwner)
			if err := s.app.Save(row); err != nil {
				s.app.Logger().Error("suite access: owner row", "app", a.ID, "error", err)
			}
		}
	}
	for _, a := range Apps {
		if installed[a.ID] {
			continue
		}
		if rows, err := s.appRows(a.ID); err == nil {
			for _, r := range rows {
				_ = s.app.Delete(r)
			}
		}
	}
}

// RoleOf is the person's role in the app: owner, admin, member, or "" for no access. The owner has every installed app.
func (s *Service) RoleOf(p *core.Record, app string) string {
	if p.GetBool("owner") {
		return RoleOwner
	}
	if row := s.personRow(p.Id, app); row != nil {
		return row.GetString("role")
	}
	return ""
}

// SetRole sets the person's role in an installed app ("" removes access). The owner's cannot be changed.
func (s *Service) setRole(p *core.Record, app, role string) error {
	if p.GetBool("owner") {
		return fmt.Errorf("The owner's access can't be changed.")
	}
	row := s.personRow(p.Id, app)
	if role == "" {
		if row != nil {
			return s.app.Delete(row)
		}
		return nil
	}
	if row == nil {
		col, err := s.app.FindCollectionByNameOrId("person_apps")
		if err != nil {
			return err
		}
		row = core.NewRecord(col)
		row.Set("person", p.Id)
		row.Set("app", app)
	}
	row.Set("role", role)
	return s.app.Save(row)
}

// originsOf are the origins the app answers at through Yard's proxy: the public address it was given, and every route
// of the app (https, plus http when the plain-HTTP switch is on).
func (s *Service) originsOf(a App) []string {
	seen := map[string]bool{}
	var out []string
	add := func(o string) {
		o = strings.TrimRight(strings.TrimSpace(o), "/")
		if o != "" && !seen[o] {
			seen[o] = true
			out = append(out, o)
		}
	}
	if v, ok, err := s.deploy.EnvValue(a.ID, a.publicURLVar()); err == nil && ok {
		add(v)
	}
	// The home-domain names that are really this app's: the same alias computation the proxy and sign-in use, so a name
	// that belongs to another route is never accepted. Its .local name is a route of the app too and is added below.
	if d := s.homeDomain(); d != "" {
		yard := ""
		if s.opts.YardAddress != nil {
			yard = hostOf(s.opts.YardAddress(context.Background()))
		}
		for alias, from := range network.HomeAliasesOf(s.app, d, yard) {
			if r, err := s.app.FindFirstRecordByFilter("routes", "host = {:h}", dbx.Params{"h": from}); err == nil && r.GetString("app") == a.ID {
				add("https://" + alias)
			}
		}
	}
	if recs, err := s.app.FindRecordsByFilter("routes", "app = {:app}", "host", 0, 0, dbx.Params{"app": a.ID}); err == nil {
		for _, r := range recs {
			h := r.GetString("host")
			if h == "" {
				continue
			}
			add("https://" + h)
			if r.GetBool("homeHttp") {
				add("http://" + h)
			}
		}
	}
	return out
}

// HasApp reports whether the person has the app in the Access matrix, at any role (the owner has every app). Forward auth
// asks it on every request for a suite app behind the gate, so it reads the records each time and keeps nothing.
func (s *Service) HasApp(personID, app string) bool {
	if personID == "" {
		return false
	}
	p, err := s.app.FindRecordById("users", personID)
	if err != nil {
		return false
	}
	return s.RoleOf(p, app) != ""
}
