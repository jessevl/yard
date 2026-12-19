// @file writekeep_test.go
// @description The atomic compose write: mode kept, no temp file left on success or failure.
package updates

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWriteKeepIsAtomicAndKeepsTheMode(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "compose.yml")
	if err := os.WriteFile(p, []byte("old\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, 0o640); err != nil {
		t.Fatal(err)
	}
	if err := writeKeep(p, "new\n"); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(p)
	if b, _ := os.ReadFile(p); string(b) != "new\n" || st.Mode().Perm() != 0o640 {
		t.Errorf("text %q mode %v", b, st.Mode())
	}
	if es, _ := os.ReadDir(dir); len(es) != 1 {
		t.Errorf("files after success: %d", len(es))
	}
	// A missing target fails and leaves nothing behind.
	if err := writeKeep(filepath.Join(dir, "gone.yml"), "x"); err == nil {
		t.Error("write over a missing file succeeded")
	}
	if es, _ := os.ReadDir(dir); len(es) != 1 {
		t.Errorf("files after failure: %d", len(es))
	}
}
