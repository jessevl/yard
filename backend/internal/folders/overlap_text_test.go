// @file overlap_text_test.go
// @description The words a person reads when a place overlaps another folder: a plain sentence that says what to do, without the status sentinel.
package folders

import (
	"errors"
	"strings"
	"testing"
)

func TestOverlapIsAPlainSentence(t *testing.T) {
	err := error(&OverlapError{Folder: "Media"})
	if !errors.Is(err, ErrConflict) {
		t.Fatal("an overlap is still a conflict for the API")
	}
	got := Plain(err)
	for _, bad := range []string{"not possible right now", "This overlaps"} {
		if strings.Contains(got, bad) {
			t.Errorf("%q still says %q", got, bad)
		}
	}
	for _, want := range []string{`"Media"`, "Choose a place outside it", "remove that folder in Storage", "stay on the disk"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q lacks %q", got, want)
		}
	}
	if got := Plain(errors.New("disk gone")); got != "disk gone." {
		t.Errorf("a plain error: %q", got)
	}
}
