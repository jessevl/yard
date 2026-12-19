// @file follow_test.go
// @description Tests of the log follower: lines split across reads, carriage returns, the closing line, error codes, and the itemized differences of a verify. Also Service.Wait, which the other tests use to let every follower end.
package moves

import (
	"os"
	"path/filepath"
	"testing"
)

// Wait blocks until every follower has ended.
func (s *Service) Wait() { s.wg.Wait() }

func TestFollowerReadsALogInPieces(t *testing.T) {
	log := filepath.Join(t.TempDir(), "log")
	f := &follower{path: log}
	if err := f.poll(); err != nil {
		t.Fatal(err) // a log that does not exist yet is fine
	}
	whole := golden(t, "copy_rsync340.txt")
	for i := 0; i < len(whole); i += 37 {
		fh, _ := os.OpenFile(log, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		_, _ = fh.WriteString(whole[i:min(i+37, len(whole))])
		fh.Close()
		if err := f.poll(); err != nil {
			t.Fatal(err)
		}
	}
	if !f.finished || !f.haveProgress || f.progress.Left != 0 || f.progress.Bytes != 3000009 || f.code != 0 {
		t.Errorf("follower = %+v", f)
	}
}

func TestFollowerKeepsErrorsAndDifferences(t *testing.T) {
	f := &follower{}
	f.feed(golden(t, "error_rsync340.txt"))
	if f.code != 23 || len(f.errs) != 2 || f.finished {
		t.Errorf("error log: code %d errs %v finished %v", f.code, f.errs, f.finished)
	}
	g := &follower{}
	g.feed(golden(t, "verify_differs_rsync340.txt"))
	if g.diffCount != 4 || len(g.diffs) != 4 || !g.finished {
		t.Errorf("verify log: %d diffs, finished %v", g.diffCount, g.finished)
	}
	// A killed verify: lines but no closing line.
	k := &follower{}
	k.feed(">f+++++++++ a\n>f+++++++++ b\n")
	if k.finished || k.diffCount != 2 {
		t.Errorf("killed verify: %+v", k)
	}
}
