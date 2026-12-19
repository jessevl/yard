// @file remove.go
// @description Removing a person: a Linux login user goes (userdel without -r, after a typed confirmation), the Samba user and Yard's record with it, and the files stay where they are unless the admin picks a folder on the same disk to move the home into. The hidden share account of a member stays (see files.go); the owner is never removed.
// Used by: api.go.
//
// Files are never deleted. They keep the removed person's numeric owner, so a person added later could in theory be
// given the same uid by useradd; Yard avoids that by choosing the uid itself only when it adopts, and the
// folder move below is the way to tidy up.
package accounts

import (
	"context"
	"fmt"
	"net/http"
	"path"
	"strings"

	"ganigeorgiev.com/pocketbase/dbx"

	"yard/internal/audit"
	"yard/internal/auth"
	"yard/internal/hostexec"
)

// moveRoots are the places a removed person's home may be moved into.
var moveRoots = []string{"/srv/", "/mnt/", "/media/", "/home/"}

// Removal is a request to remove a person.
type Removal struct {
	// Confirm must equal the person's Linux name: the admin typed it (AGENTS.md, destructive commands).
	Confirm string
	// MoveHomeTo is a folder to move the person's home directory into, "" to leave it in place.
	MoveHomeTo string
	// Apps says per installed suite app what happens to the person's things there: "keep" (default) or "delete".
	Apps map[string]string
}

// Removed is what happened.
type Removed struct {
	// FilesAt is where the person's home directory is now ("" when they had none).
	FilesAt  string   `json:"filesAt"`
	Warnings []string `json:"warnings"`
}

// Remove removes a person and keeps their files.
func (s *Service) Remove(ctx context.Context, admin record, ip, id string, in Removal) (*Removed, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, prob := s.person(id)
	if prob != nil {
		return nil, prob
	}
	name := r.GetString("linuxName")
	if r.GetBool("owner") {
		return nil, problem(http.StatusConflict, "The owner can't be removed.")
	}
	if in.Confirm != name {
		return nil, problem(http.StatusBadRequest, "Type %s to confirm.", name)
	}
	if r.Id == admin.Id {
		return nil, problem(http.StatusConflict, "You can't remove yourself. Ask another admin.")
	}
	if r.GetString("role") == auth.RoleAdmin {
		n, err := s.app.CountRecords("users", dbx.HashExp{"role": auth.RoleAdmin})
		if err != nil {
			return nil, err
		}
		if n <= 1 {
			return nil, problem(http.StatusConflict, "This is the last admin. Add another admin first.")
		}
	}
	snap, err := s.host.read(ctx)
	if err != nil {
		return nil, problem(http.StatusInternalServerError, "Could not read the accounts on this box: %v", err)
	}
	p, onHost := snap.passwd[name]
	onHost = onHost && r.GetBool("linuxUser")
	if onHost && !isHuman(p) {
		return nil, problem(http.StatusForbidden, "That is a system account. Yard never removes those.")
	}
	var dest string
	if in.MoveHomeTo != "" {
		if !onHost {
			return nil, problem(http.StatusBadRequest, "There is no home directory to move.")
		}
		if dest, prob = s.checkMove(p, in.MoveHomeTo); prob != nil {
			return nil, prob
		}
	}

	// Written before anything is removed: the UID must never be handed to a new person (uids.go).
	if r.GetBool("linuxUser") {
		s.raiseUIDMark(r.GetInt("uid"))
	}
	if onHost {
		s.raiseUIDMark(p.UID)
	}
	actor := actorOf(admin)
	out := &Removed{Warnings: []string{}}
	if onHost {
		cmd := hostexec.Cmd{Name: "userdel", Args: []string{name}, Actor: actor}
		if cmd.Confirm, err = s.confirm.Issue(cmd); err != nil {
			return nil, err
		}
		if _, err := s.host.exec.Run(ctx, cmd); err != nil {
			return nil, &Problem{Status: http.StatusBadGateway, Message: "Linux step failed: " + err.Error() + ". Nothing was removed.", Steps: []Step{{System: "linux", Error: err.Error()}}}
		}
		out.FilesAt = p.Home
	}
	if acct := r.GetString("sambaUser"); acct != "" {
		if _, ok := snap.samba[acct]; ok {
			if err := s.host.removeSamba(ctx, actor, acct); err != nil {
				out.Warnings = append(out.Warnings, "The Samba user could not be removed: "+err.Error())
			}
		}
	}
	if err := s.dropRecords(r.Id); err != nil {
		return nil, err
	}
	if dest != "" {
		if err := s.host.fs.Move(actor, p.Home, dest); err != nil {
			out.Warnings = append(out.Warnings, fmt.Sprintf("The files could not be moved and stay in %s: %v", p.Home, err))
		} else {
			out.FilesAt = dest
		}
	}
	s.sambaChanged()
	if s.onPersonRemoved != nil {
		s.onPersonRemoved(r.Id, in.Apps)
	}
	if err := audit.Log(s.app, audit.Entry{Actor: actor, Action: "people.remove", Target: "person:" + name, IP: ip,
		Detail: map[string]any{"filesAt": out.FilesAt, "linuxUser": onHost, "sambaUser": r.GetString("sambaUser"), "apps": in.Apps}}); err != nil {
		return nil, err
	}
	return out, nil
}

// checkMove validates the folder to move a home into and returns the path the home will get.
func (s *Service) checkMove(p PasswdEntry, folder string) (string, *Problem) {
	folder = path.Clean(folder)
	ok := false
	for _, root := range moveRoots {
		ok = ok || strings.HasPrefix(folder+"/", root)
	}
	if !path.IsAbs(folder) || !ok || folder+"/" == "/home/" {
		return "", problem(http.StatusBadRequest, "Pick a folder under /srv, /mnt, /media or /home.")
	}
	if !strings.HasPrefix(p.Home, "/home/") {
		return "", problem(http.StatusBadRequest, "Yard only moves homes that are in /home.")
	}
	if fi, err := s.host.fs.Stat(folder); err != nil || !fi.IsDir() {
		return "", problem(http.StatusBadRequest, "%s is not a folder on this box.", folder)
	}
	if _, err := s.host.fs.Stat(p.Home); err != nil {
		return "", problem(http.StatusBadRequest, "%s has no home directory to move.", p.Name)
	}
	dest := folder + "/" + p.Name
	if _, err := s.host.fs.Stat(dest); err == nil {
		return "", problem(http.StatusConflict, "%s already exists.", dest)
	}
	return dest, nil
}

// dropRecords deletes the person's sessions, share access and record.
func (s *Service) dropRecords(userID string) error {
	if s.signin != nil {
		if err := s.signin.DeleteUserSessions(userID); err != nil {
			return err
		}
	}
	// share_access belongs to internal/shares and may not exist yet.
	if grants, err := s.app.FindRecordsByFilter("share_access", "user = {:u}", "", 0, 0, dbx.Params{"u": userID}); err == nil {
		for _, g := range grants {
			if err := s.app.Delete(g); err != nil {
				return fmt.Errorf("delete share access: %w", err)
			}
		}
	}
	r, err := s.app.FindRecordById("users", userID)
	if err != nil {
		return err
	}
	return s.app.Delete(r)
}
