// @file leftovers_test.go
// @description Tests that start-up removes the scratch files of interrupted work and keeps the caches.
package backups

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCleanLeftoversRemovesScratchAndKeepsCaches(t *testing.T) {
	h := newHarness(t)
	cache := filepath.Join(h.root, "backup-cache")
	write := func(rel string) string {
		p := filepath.Join(cache, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("12345"), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	gone := []string{
		write("restore-tmp/dl-123/host/mnt/data/big.mkv"),
		write("restore-tmp/names-9/blob"),
		write("keys/sftp-77"),
		write("staging/immich/db.dump"),
		write("names/d1/.stage-4/meta.json"),
	}
	kept := []string{
		write("restic/abc/index/1"),
		write("names/d1/snap1/ws.tsv"),
		write("known_hosts"),
	}
	got := h.svc.CleanLeftovers()
	if got.Entries != 5 || got.Bytes != 25 {
		t.Errorf("removed %+v", got)
	}
	for _, p := range gone {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s is still there", p)
		}
	}
	for _, p := range kept {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s was removed: %v", p, err)
		}
	}
	for _, dir := range []string{"restore-tmp", "keys", "staging"} {
		if _, err := os.Stat(filepath.Join(cache, dir)); err != nil {
			t.Errorf("the %s folder itself went: %v", dir, err)
		}
	}
	if again := h.svc.CleanLeftovers(); again.Entries != 0 {
		t.Errorf("second run %+v", again)
	}
}
