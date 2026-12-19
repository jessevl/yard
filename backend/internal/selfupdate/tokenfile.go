// @file tokenfile.go
// @description Takes in the GitHub token that install.sh hands over when the image package is private: a one-shot file that Yard seals as the self-update token and deletes.
// Used by: internal/server (wiring, before the first check).
//
// install.sh runs on the host, outside Yard, so it cannot call the API (nobody has signed in yet on a first install) and
// must not keep the token in plaintext. It writes it to /srv/yard/selfupdate/token.in (mode 0600, root) after a pull
// that needed it succeeded; Yard seals it at its next start, which is the one install.sh causes by starting the container.
// The token is the same one the release check and the self-update pull already use (SetToken); Options.OnInstallToken lets
// the server also store it as the ghcr.io registry sign-in, which the proxy and the apps pull with.
package selfupdate

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// InstallTokenFile is the file install.sh writes the token to.
func InstallTokenFile(dataRoot string) string { return filepath.Join(Dir(dataRoot), "token.in") }

// ImportInstallToken seals the token left by install.sh, hands it to Options.OnInstallToken and deletes the file. No file is not an error. A file that is not
// a plain file, or holds something that is not a token, is deleted and reported: it must never stay around.
func (s *Service) ImportInstallToken() error {
	path := InstallTokenFile(s.dataDir)
	// Opened without following a symlink (O_NOFOLLOW) and without blocking on a pipe, then checked and read through the
	// same descriptor, so nothing swapped in between a look and a read is ever followed.
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if errors.Is(err, syscall.ELOOP) { // a symlink
		_ = os.Remove(path)
		return fmt.Errorf("%s was not a small plain file; removed it", path)
	}
	if err != nil {
		return fmt.Errorf("open %s: %w", path, err)
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return fmt.Errorf("look at %s: %w", path, err)
	}
	if !fi.Mode().IsRegular() || fi.Size() > 4096 {
		f.Close()
		_ = os.Remove(path)
		return fmt.Errorf("%s was not a small plain file; removed it", path)
	}
	b, err := io.ReadAll(io.LimitReader(f, 4097))
	f.Close()
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	if len(b) > 4096 {
		_ = os.Remove(path)
		return fmt.Errorf("%s was not a small plain file; removed it", path)
	}
	token := strings.TrimSpace(string(b))
	if token == "" || s.o.Box == nil {
		_ = os.Remove(path)
		return nil
	}
	// Sealed first, deleted second: a crash in between imports it again, never loses it.
	if err := s.SetToken("install", "", token); err != nil {
		_ = os.Remove(path)
		return fmt.Errorf("seal the token from %s: %w", path, err)
	}
	// The hook may fail (the registry sign-in could not be stored); the file goes anyway, the self-update token is sealed.
	var hookErr error
	if s.o.OnInstallToken != nil {
		if err := s.o.OnInstallToken(token); err != nil {
			hookErr = fmt.Errorf("use the token from %s as the ghcr.io sign-in: %w", path, err)
		}
	}
	if err := os.Remove(path); err != nil {
		return errors.Join(hookErr, fmt.Errorf("remove %s: %w", path, err))
	}
	return hookErr
}
