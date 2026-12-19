// @file restore.go
// @description Bringing people back after Yard's database was restored from a settings backup on another box: each person Yard knows who has no Linux user here gets one, with their role, sudo and SSH keys, and their Linux password when the backup's /etc/shadow has a usable hash. Samba needs a new password.
// Used by: internal/server (the restore step after a restart).
//
// The restored database holds the people but the new box has none of their Linux or Samba accounts. Only the people
// Yard's records name are recreated, one by one, through the same useradd/usermod/chpasswd path as adding a person.
// The backup's /etc/passwd, /etc/group and /etc/shadow are never copied over the box's own files: a user id or a system
// account of the old box would break this one. A person whose Linux user already exists is left exactly as it is.
//
// Passwords: the Linux hash goes back with `chpasswd -e` (the hash travels on stdin, from this person's own line of the
// backup). Samba's password database holds NT hashes Yard cannot move safely between boxes, so Samba is marked pending:
// an admin gets their Samba user at the next sign-in (AfterLogin), anyone else needs a new password set on the People
// page. Either way the person is flagged "restored" until the next scan.
package accounts

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"yard/internal/audit"
)

// Outcomes of restoring one person.
const (
	// RestoredCreated: the Linux user was made.
	RestoredCreated = "created"
	// RestoredPresent: a Linux user of that name was already here; nothing was changed.
	RestoredPresent = "already-here"
	// RestoredFailed: a step failed; Error says which.
	RestoredFailed = "failed"
)

// RestoredPerson is how restoring one person went.
type RestoredPerson struct {
	LinuxName string `json:"linuxName"`
	Outcome   string `json:"outcome"`
	// LinuxPassword is true when the Linux password came back from the backup.
	LinuxPassword bool `json:"linuxPassword"`
	// NeedsPassword is true when the person must have a new password set here (Samba, and Linux when no hash came back).
	NeedsPassword bool   `json:"needsPassword"`
	Error         string `json:"error,omitempty"`
}

// shadowHash matches a usable crypt(3) hash: $id$...; no locked or empty markers, no separators.
var shadowHash = regexp.MustCompile(`^\$[0-9a-z]+\$[A-Za-z0-9./$,=_+-]+$`)

// hashesOf reads name to hash from the text of a backed-up /etc/shadow, keeping only usable hashes.
func hashesOf(shadow []byte) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(string(shadow), "\n") {
		f := strings.Split(strings.TrimSpace(line), ":")
		if len(f) >= 2 && shadowHash.MatchString(f[1]) {
			out[f[0]] = f[1]
		}
	}
	return out
}

func (h hostOps) setLinuxPasswordHash(ctx context.Context, actor, name, hash string) error {
	_, err := h.exec.Run(ctx, hostexecChpasswdHash(actor, name, hash))
	return err
}

// RestorePeople recreates the Linux side of every person Yard knows. shadow is the backup's /etc/shadow, or nil.
func (s *Service) RestorePeople(ctx context.Context, actor string, shadow []byte) ([]RestoredPerson, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	recs, err := s.records()
	if err != nil {
		return nil, err
	}
	hashes := hashesOf(shadow)
	out := make([]RestoredPerson, 0, len(recs))
	for _, rec := range recs {
		name := rec.GetString("linuxName")
		if name == "" {
			continue
		}
		if !rec.GetBool("linuxUser") {
			// No Linux login to bring back. Their hidden share account is made again when the next apply finds them
			// without one, and the Samba password waits for their next sign-in.
			if rec.GetString("sambaUser") != "" {
				rec.Set("smbPending", true)
				_ = s.app.Save(rec)
			}
			continue
		}
		res := RestoredPerson{LinuxName: name}
		snap, err := s.host.read(ctx)
		if err != nil {
			return out, fmt.Errorf("read the accounts on this box: %w", err)
		}
		if _, there := snap.passwd[name]; there {
			res.Outcome = RestoredPresent
			out = append(out, res)
			continue
		}
		admin := rec.GetBool("login")
		fail := func(step string, err error) {
			res.Outcome, res.Error = RestoredFailed, step+": "+err.Error()
			out = append(out, res)
			s.app.Logger().Warn("restore person", "name", name, "step", step, "error", err)
		}
		if err := s.host.addUser(ctx, actor, name, rec.GetString("name"), admin, s.nextUID()); err != nil {
			fail("create the Linux user", err)
			continue
		}
		res.Outcome = RestoredCreated
		if hash, ok := hashes[name]; ok {
			if err := s.host.setLinuxPasswordHash(ctx, actor, name, hash); err != nil {
				fail("restore the Linux password", err)
				continue
			}
			res.LinuxPassword = true
		}
		after, err := s.host.read(ctx)
		if err != nil {
			fail("read the new account", err)
			continue
		}
		p := after.passwd[name]
		if admin && rec.GetBool("sudo") {
			if err := s.host.setSudo(ctx, actor, after, name, true); err != nil {
				s.app.Logger().Warn("restore sudo", "name", name, "error", err)
			}
		}
		if keys := splitKeys(rec.GetString("sshKeys")); admin && len(keys) > 0 {
			if err := s.host.writeKeys(actor, p, keys); err != nil {
				s.app.Logger().Warn("restore SSH keys", "name", name, "error", err)
			}
		}
		after, _ = s.host.read(ctx)
		rec.Set("uid", p.UID) // the new box may number it differently
		setLinuxBaseline(rec, after, name)
		rec.Set("linuxPending", !res.LinuxPassword)
		if rec.GetString("sambaUser") != "" {
			rec.Set("smbPending", true)
		}
		rec.Set("externalChange", "restored")
		if err := s.app.Save(rec); err != nil {
			fail("save the person", err)
			continue
		}
		res.NeedsPassword = true
		out = append(out, res)
		if err := audit.Log(s.app, audit.Entry{Actor: actor, Action: "people.restore", Target: "person:" + name,
			Detail: map[string]any{"role": rec.GetString("role"), "linuxPassword": res.LinuxPassword}}); err != nil {
			return out, err
		}
	}
	return out, nil
}
