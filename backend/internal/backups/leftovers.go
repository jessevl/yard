// @file leftovers.go
// @description Scratch files a backup, restore or download leaves under <DataRoot>/backup-cache when Yard is stopped
// in the middle of it (a restart, an update, a crash). Each is removed after use in the normal course; at start-up
// nothing can be using them, so they are all removed then: restore-tmp (a download's or a restore by name's unpacked
// files), keys (unsealed copies of SFTP keys), staging (an app's database dumps) and the name cache's half-written
// .stage- folders. The restic cache, the name cache itself and known_hosts stay.
// Used by: internal/server, once, before the scheduler starts.
package backups

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Leftovers says what CleanLeftovers removed.
type Leftovers struct {
	Entries int
	Bytes   int64
}

// CleanLeftovers removes the scratch files of operations that cannot be running yet. Call it before the scheduler and
// the API start. Errors are skipped: a folder that cannot be removed now is tried again at the next start.
func (s *Service) CleanLeftovers() Leftovers {
	cache := filepath.Join(s.o.DataRoot, "backup-cache")
	var out Leftovers
	drop := func(p string) {
		out.Bytes += sizeOf(p)
		if os.RemoveAll(p) == nil {
			out.Entries++
		}
	}
	for _, dir := range []string{"restore-tmp", "keys", "staging"} {
		entries, _ := os.ReadDir(filepath.Join(cache, dir))
		for _, e := range entries {
			drop(filepath.Join(cache, dir, e.Name()))
		}
	}
	// The name cache: <names>/<destination>/.stage-* only.
	dests, _ := os.ReadDir(filepath.Join(cache, "names"))
	for _, d := range dests {
		if !d.IsDir() {
			continue
		}
		inner, _ := os.ReadDir(filepath.Join(cache, "names", d.Name()))
		for _, e := range inner {
			if strings.HasPrefix(e.Name(), ".stage-") {
				drop(filepath.Join(cache, "names", d.Name(), e.Name()))
			}
		}
	}
	if out.Entries > 0 {
		s.o.App.Logger().Info("backups: removed leftovers of interrupted work", "entries", out.Entries, "bytes", out.Bytes)
	}
	return out
}

func sizeOf(p string) int64 {
	var n int64
	_ = filepath.WalkDir(p, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if info, ierr := d.Info(); ierr == nil {
				n += info.Size()
			}
		}
		return nil
	})
	return n
}
