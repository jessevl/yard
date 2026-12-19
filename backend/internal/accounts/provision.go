// @file provision.go
// @description The first admin's Linux and Samba accounts, created in setup, and the Samba step that waits for a password when Samba was not installed yet. Implements auth.AccountSync.
// Used by: internal/server (wiring), through auth.Service.SetAccountSync.
package accounts

import (
	"context"
	"net/http"

	"yard/internal/audit"
	"yard/internal/auth"
)

var _ auth.AccountSync = (*Service)(nil)

// CreateFirstAdmin makes (or adopts) the Linux login of the owner, the admin created in setup, and sets its Linux
// password (the owner has a real login). The owner's Samba side is made like anyone's: when they are
// given a share, the hidden share account follows.
func (s *Service) CreateFirstAdmin(ctx context.Context, name, password string) (map[string]any, error) {
	if msg := validPassword(password); msg != "" {
		return nil, problem(http.StatusBadRequest, "%s", msg)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	const actor = "setup"
	snap, err := s.host.read(ctx)
	if err != nil {
		return nil, err
	}
	p, exists := snap.passwd[name]
	if exists && !isHuman(p) {
		return nil, problem(http.StatusConflict, "%s is a system account. Pick another name.", name)
	}
	if !exists {
		if err := s.host.addUser(ctx, actor, name, "", true, s.nextUID()); err != nil {
			return nil, err
		}
	}
	if err := s.host.setLinuxPassword(ctx, actor, name, password); err != nil {
		return nil, err
	}
	after, err := s.host.read(ctx)
	if err != nil {
		return nil, err
	}
	fields := map[string]any{
		"uid": after.passwd[name].UID, "adopted": exists, "sudo": inGroup(after.groups, sudoGroup, name),
		"pwFingerprint": after.shadow[name].Fingerprint, "externalChange": "",
	}
	return fields, audit.Log(s.app, audit.Entry{Actor: actor, Action: "people.create", Target: "person:" + name, Detail: map[string]any{"role": auth.RoleAdmin, "owner": true, "adopted": exists}})
}

// AfterLogin finishes what had to wait for the plaintext password: the Linux password of a login that was switched on
// without one, and the Samba user of a person who was given a share (or whose Samba was not installed). It is best
// effort and never fails a sign-in.
func (s *Service) AfterLogin(ctx context.Context, user record, password string) {
	if !user.GetBool("smbPending") && !user.GetBool("linuxPending") {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	fresh, err := s.app.FindRecordById("users", user.Id)
	if err != nil || (!fresh.GetBool("smbPending") && !fresh.GetBool("linuxPending")) {
		return
	}
	name := fresh.GetString("linuxName")
	actor := actorOf(fresh)
	if fresh.GetBool("linuxPending") && fresh.GetBool("linuxUser") {
		if err := s.host.setLinuxPassword(ctx, actor, name, password); err != nil {
			s.app.Logger().Warn("Linux password for a signed-in admin", "name", name, "error", err)
		} else if after, err := s.host.read(ctx); err == nil {
			fresh.Set("linuxPending", false)
			setLinuxBaseline(fresh, after, name)
		}
	}
	if fresh.GetBool("smbPending") {
		if _, err := s.syncFiles(ctx, actor, fresh, password); err != nil {
			s.app.Logger().Warn("Samba user for a signed-in person", "name", name, "error", err)
		}
	}
	if err := s.app.Save(fresh); err != nil {
		s.app.Logger().Warn("save baselines", "name", name, "error", err)
	}
	s.sambaChanged()
}
