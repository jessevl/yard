// @file settings.go
// @description The "Yard and host settings" source: a consistent copy of Yard's database, the apps' compose directories and the host files Yard manages (Samba, users, fstab block, apt settings). Never secret.key: the recovery key opens the rest.
// Used by: run.go (the settings unit), recover.go (what a restore expects to find).
//
// Snapshots made here are enough to rebuild the box on new hardware: the database holds people,
// shares, routes and apps; the compose directories hold the apps; Samba's password database and the account files hold
// the logins that SMB clients use. Everything sealed in the database stays sealed, and the key that opens it is not in
// the backup, so a cloud copy is unreadable without the recovery key.
package backups

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// SettingsArchive is the name of the database copy inside the settings snapshot.
const SettingsArchive = "pb_data.zip"

// hostSettingsFiles are the host files Yard manages or depends on, backed up when they exist.
var hostSettingsFiles = []string{
	"/etc/samba/yard.conf",
	"/etc/samba/smb.conf",
	"/var/lib/samba/private/passdb.tdb",
	"/etc/passwd",
	"/etc/group",
	"/etc/shadow",
	"/etc/gshadow",
	"/etc/fstab",
	"/etc/apt/apt.conf.d/52yard",
}

// settingsPaths is what the settings snapshot includes, given the staging directory.
func (s *Service) settingsPaths(staging string) []string {
	paths := []string{staging, s.o.AppsDir}
	for _, f := range hostSettingsFiles {
		if s.o.Exists(s.hostPath(f)) {
			paths = append(paths, s.hostPath(f))
		}
	}
	return paths
}

// prepareSettings copies the database with PocketBase's own backup (a consistent copy while Yard keeps writing) into
// the staging directory.
func (s *Service) prepareSettings(ctx context.Context, log func(string, ...any)) ([]string, []string, func() error, error) {
	dir := s.stagingDir("settings")
	_ = os.RemoveAll(dir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, nil, nil, fmt.Errorf("staging directory: %w", err)
	}
	name := "yard-settings-" + s.o.Now().UTC().Format("20060102T150405") + ".zip"
	if err := s.o.App.CreateBackup(ctx, name); err != nil {
		_ = os.RemoveAll(dir)
		return nil, nil, nil, fmt.Errorf("copy Yard's database: %w", err)
	}
	src := filepath.Join(s.o.App.DataDir(), "backups", name)
	defer os.Remove(src)
	if err := copyFile(src, filepath.Join(dir, SettingsArchive)); err != nil {
		_ = os.RemoveAll(dir)
		return nil, nil, nil, fmt.Errorf("stage Yard's database: %w", err)
	}
	log("Copied Yard's database (%s).", name)
	return s.settingsPaths(dir), nil, func() error { return os.RemoveAll(dir) }, nil
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
