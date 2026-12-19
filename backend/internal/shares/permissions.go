// @file permissions.go
// @description Who owns a share's files on the host. Every share is served as one system account (`yardshare`, no login, no home): Samba's `force user` and `force group` make every file a person creates belong to it, so "Read and write" works at the filesystem as well as in Samba, whoever the person is. Samba's valid users, read list and write list stay the access control. Yard gives the top level of a share folder to the account when the folder is still root's (a folder Yard made); a folder that belongs to someone else is left alone and flagged, and the person chooses "Make it writable for the share", which gives the whole tree to the account as an audited job.
// Used by: Service.Reconcile (account and top-level folder), the share view (the flag) and the make-writable endpoint.
//
// Why not chown/chmod binaries: they are not on the hostexec allowlist; ownership changes go through hostfs (Own,
// OwnTree), which audits them and refuses anything but data folders. Why only the top level on its own: re-owning
// files that apps or people already own could lock them out of their own data, so a whole tree changes only when the
// person asks. Modes are only widened (group read and write added), never narrowed.
package shares

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"yard/internal/accounts"
	"yard/internal/hostexec"
	"yard/internal/hostfs"
	"yard/internal/jobs"
)

// ShareUser is the system account that owns and serves every share's files.
const ShareUser = "yardshare"

// PermissionsKind is the kind of the make-writable job.
const PermissionsKind = "share.permissions"

// Permission states of a share, as the view reports them.
const (
	// PermOK: the share folder belongs to the share account, so writing works.
	PermOK = "ok"
	// PermNeedsFix: the folder belongs to someone else, so people with Read and write could not save to it.
	PermNeedsFix = "needsFix"
)

const (
	passwdFile = "/etc/passwd"
	// Modes added to the folders and files handed to the share account: owner and group read/write (and enter, for folders).
	addDirMode  = 0o770
	addFileMode = 0o660
)

// shareOwner reads the share account's ids from the host's passwd file.
func (s *Service) shareOwner() (hostfs.Owner, bool) {
	b, err := s.opts.Files.ReadFile(passwdFile)
	if err != nil {
		return hostfs.Owner{}, false
	}
	for _, e := range accounts.ParsePasswd(b) {
		if e.Name == ShareUser {
			return hostfs.Owner{UID: e.UID, GID: e.GID}, true
		}
	}
	return hostfs.Owner{}, false
}

// ensureShareAccount creates the share account once (a system user with its own group, no login and no home).
func (s *Service) ensureShareAccount(ctx context.Context, actor string) (hostfs.Owner, error) {
	if o, ok := s.shareOwner(); ok {
		return o, nil
	}
	_, err := s.opts.Exec.Run(ctx, hostexec.Cmd{Name: "useradd", Actor: actor,
		Args: []string{"--system", "--no-create-home", "--user-group", "--shell", "/usr/sbin/nologin", ShareUser}})
	if err != nil {
		return hostfs.Owner{}, fmt.Errorf("create the %s account: %w", ShareUser, err)
	}
	o, ok := s.shareOwner()
	if !ok {
		return hostfs.Owner{}, fmt.Errorf("the %s account was created but is not in %s", ShareUser, passwdFile)
	}
	return o, nil
}

// prepareFolders gives the top level of each served share folder to the share account when it still belongs to root.
// A folder owned by anyone else is not touched. Trouble with one folder is logged and does not stop the others.
func (s *Service) prepareFolders(ctx context.Context, actor string, shares []ConfShare) {
	if len(shares) == 0 {
		return
	}
	owner, err := s.ensureShareAccount(ctx, actor)
	if err != nil {
		s.app.Logger().Warn("share account", "error", err)
		return
	}
	for _, sh := range shares {
		cur, known, err := s.opts.Files.OwnerOf(sh.Path)
		if err != nil || !known || cur.UID != 0 {
			continue
		}
		if _, err := s.opts.Files.Own(actor, sh.Path, owner, addDirMode); err != nil && !errors.Is(err, hostfs.ErrNotOwnable) {
			s.app.Logger().Warn("share folder owner", "share", sh.Name, "error", err)
		}
	}
}

// permissionState says whether a share folder can be written by the share account: "" when it does not matter or is
// unknown (no writers, folder missing, a host without owners), PermOK or PermNeedsFix.
func (s *Service) permissionState(folderPath string, writers bool) string {
	if !writers || folderPath == "" {
		return ""
	}
	cur, known, err := s.opts.Files.OwnerOf(folderPath)
	if err != nil || !known || cur.UID == 0 {
		return "" // unknown, or still root's: the next apply hands it over
	}
	if owner, ok := s.shareOwner(); ok && cur == owner {
		return PermOK
	}
	return PermNeedsFix
}

// MakeWritable starts the job that gives the share's whole folder to the share account, so everything in it can be
// changed through the share. It is the person's explicit choice: nothing else re-owns existing data.
func (s *Service) MakeWritable(ctx context.Context, actor, id string) (*jobs.Job, error) {
	v, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if v.Problem != "" {
		return nil, fmt.Errorf("%w: %s", ErrConflict, strings.ToLower(v.Problem[:1])+v.Problem[1:])
	}
	if err := ValidHostPath(v.FolderPath); err != nil {
		return nil, invalid("%v", err)
	}
	s.logAudit(actor, "share.make-writable", v.Name)
	return s.opts.Jobs.Start(actor, PermissionsKind, "share:"+id, func(ctx context.Context, j *jobs.Job) error {
		j.Progress(5, "Looking at "+v.FolderPath)
		owner, err := s.ensureShareAccount(ctx, actor)
		if err != nil {
			return err
		}
		j.Logf("Giving %s and everything in it to %s (uid %d). Links are left alone, so is any other disk that sits inside it; existing access is only widened.", v.FolderPath, ShareUser, owner.UID)
		res, err := s.opts.Files.OwnTree(ctx, actor, v.FolderPath, owner, addDirMode, addFileMode)
		j.Logf("Looked at %d files and %d folders, changed %d, skipped %d links and %d folders on other disks.", res.Files, res.Dirs, res.Changed, res.Links, res.OtherFS)
		if err != nil {
			return err
		}
		j.Progress(100, "Done")
		return nil
	})
}
