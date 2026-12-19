// @file files.go
// @description Files access: which shares a person opens (the existing share_access rows) and the hidden share account that serves them to Samba. A person with at least one share gets the system user `yp-<name>` (uid 60600 to 60999, shell nologin, no home, password locked for PAM) whose Samba password is the person's Yard password. When the last share goes, the Samba user is turned off (smbpasswd -d); the system account stays.
// Used by: create.go, change.go, provision.go, remove.go, selfservice.go and the shares package (SyncShareAccounts, through Reconcile).
//
// Why the system account is kept rather than removed: userdel is destructive and only runs after a typed confirmation
// (AGENTS.md), and a person losing a share is not a moment to ask for one. A kept account is harmless: nologin, locked,
// no home, no files of its own (every share file belongs to `yardshare`). Giving the share back turns the Samba user on
// again with the same password. Removing the person removes their Samba user (pdbedit -x) and leaves the account for the
// same reason; adding the same name later reuses it.
//
// Why a password may have to wait: Samba's password is the person's Yard password, and Yard only ever holds that in
// plaintext during the request that sets it. A share given later has no plaintext, so the account is made at once and the
// Samba password is set at the person's next sign-in or password change (smbPending, finished by AfterLogin).
package accounts

import (
	"context"
	"fmt"
	"net/http"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/audit"
)

// Linux login choices of an admin.
const (
	loginNone      = "none"
	loginShellOnly = "shell"
	loginSudo      = "sudo"
)

func validLogin(l string) bool { return l == loginNone || l == loginShellOnly || l == loginSudo }

// checkGrants validates a map of share id to level for a person.
func (s *Service) checkGrants(grants map[string]string) error {
	for id, level := range grants {
		if level == "none" || level == "" {
			continue
		}
		if level != "read" && level != "write" {
			return problem(http.StatusBadRequest, "Access to a share is none, read, or read and write.")
		}
		if _, err := s.app.FindRecordById("shares", id); err != nil {
			return problem(http.StatusBadRequest, "One of the shares doesn't exist any more.")
		}
	}
	return nil
}

// writeGrants makes the person's share_access rows equal to grants (share id to "read" or "write"; "none" or a missing
// share means no row). It is the same collection the Shares page writes.
func (s *Service) writeGrants(personID string, grants map[string]string) error {
	col, err := s.app.FindCachedCollectionByNameOrId("share_access")
	if err != nil {
		if len(grants) == 0 {
			return nil
		}
		return fmt.Errorf("shares are not set up: %w", err)
	}
	old, err := s.app.FindRecordsByFilter("share_access", "user = {:u}", "", 0, 0, dbx.Params{"u": personID})
	if err != nil {
		return err
	}
	keep := map[string]bool{}
	for _, o := range old {
		level := grants[o.GetString("share")]
		if level != "read" && level != "write" {
			if err := s.app.Delete(o); err != nil {
				return fmt.Errorf("remove share access: %w", err)
			}
			continue
		}
		keep[o.GetString("share")] = true
		if o.GetString("level") != level {
			o.Set("level", level)
			if err := s.app.Save(o); err != nil {
				return fmt.Errorf("change share access: %w", err)
			}
		}
	}
	for id, level := range grants {
		if keep[id] || (level != "read" && level != "write") {
			continue
		}
		rec := core.NewRecord(col)
		rec.Set("share", id)
		rec.Set("user", personID)
		rec.Set("level", level)
		if err := s.app.Save(rec); err != nil {
			return fmt.Errorf("give share access: %w", err)
		}
	}
	return nil
}

// syncFiles brings the person's Samba side in line with their shares and returns notes for the person. plaintext is the
// Yard password when this request has it ("" otherwise). It changes r but does not save it. Errors are real failures of a
// host step; Samba not being installable is a note, and leaves the password pending.
func (s *Service) syncFiles(ctx context.Context, actor string, r record, plaintext string) ([]string, error) {
	snap, err := s.host.read(ctx)
	if err != nil {
		return nil, err
	}
	name := r.GetString("linuxName")
	acct := r.GetString("sambaUser")
	grants := len(s.sharesOf(r.Id)) > 0
	if acct == "" {
		if !grants {
			return nil, nil
		}
		acct = shareAccountName(name)
	}
	if !grants {
		if u, ok := snap.samba[acct]; ok && !u.Disabled {
			if err := s.host.setSambaEnabled(ctx, actor, acct, false); err != nil {
				return nil, fmt.Errorf("turn off the share user: %w", err)
			}
		}
		return nil, nil
	}

	var notes []string
	if snap.samba == nil {
		if err := s.host.installSamba(ctx, actor); err != nil {
			r.Set("sambaUser", acct)
			r.Set("smbPending", true)
			return []string{"Samba could not be installed (" + err.Error() + "). Its password is set the next time this person's password is set."}, nil
		}
		if snap, err = s.host.read(ctx); err != nil {
			return nil, err
		}
	}
	// The hidden share account, unless the person's own Linux user serves them (an adopted one).
	if acct != name {
		switch p, ok := snap.passwd[acct]; {
		case !ok:
			uid := nextShareUID(snap)
			if uid == 0 {
				return nil, fmt.Errorf("all %d share account numbers are in use", shareUIDLast-shareUIDFirst+1)
			}
			if err := s.host.addShareAccount(ctx, actor, acct, displayName(r), uid); err != nil {
				return nil, fmt.Errorf("make the share account: %w", err)
			}
		case !isShareAccount(p):
			return nil, fmt.Errorf("%s exists on this box but is not a Yard share account", acct)
		}
	}
	r.Set("sambaUser", acct)
	u, has := snap.samba[acct]
	pending := r.GetBool("smbPending")
	switch {
	case plaintext != "":
		if err := s.host.setSambaPassword(ctx, actor, acct, plaintext); err != nil {
			return notes, fmt.Errorf("set the Samba password: %w", err)
		}
		pending = false
	case !has:
		pending = true
	}
	if has && u.Disabled {
		if err := s.host.setSambaEnabled(ctx, actor, acct, true); err != nil {
			return notes, fmt.Errorf("turn on the share user: %w", err)
		}
	}
	after, err := s.host.read(ctx)
	if err != nil {
		return notes, err
	}
	setSambaBaseline(r, after, acct, pending)
	if pending {
		notes = append(notes, "This person opens shares after their next sign-in to Yard, or when you set their password again.")
	}
	return notes, nil
}

// SyncShareAccounts makes every person's Samba user follow their shares: the account and Samba user of a person who was
// given a share (their Samba password waits for their next sign-in), and the Samba user of a person with none turned off.
// The shares package calls it before every apply, so a share saved on the Shares page needs no extra step. Errors are
// logged: a person's trouble never stops the others.
func (s *Service) SyncShareAccounts(ctx context.Context, actor string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	recs, err := s.records()
	if err != nil {
		s.app.Logger().Warn("share accounts", "error", err)
		return
	}
	snap, err := s.host.read(ctx)
	if err != nil {
		s.app.Logger().Warn("share accounts", "error", err)
		return
	}
	for _, r := range recs {
		acct := r.GetString("sambaUser")
		grants := len(s.sharesOf(r.Id)) > 0
		u, has := snap.samba[acct]
		switch {
		case grants && (acct == "" || (snap.samba != nil && (!has || u.Disabled))), !grants && acct != "" && has && !u.Disabled:
		default:
			continue
		}
		if _, err := s.syncFiles(ctx, actor, r, ""); err != nil {
			s.app.Logger().Warn("share account", "person", r.GetString("linuxName"), "error", err)
			continue
		}
		if err := s.app.Save(r); err != nil {
			s.app.Logger().Warn("save share account", "person", r.GetString("linuxName"), "error", err)
			continue
		}
		_ = audit.Log(s.app, audit.Entry{Actor: actor, Action: "people.files", Target: "person:" + r.GetString("linuxName"), Detail: map[string]any{"shares": len(s.sharesOf(r.Id))}})
	}
}
