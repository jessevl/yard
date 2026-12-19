// @file sftp_words_test.go
// @description An SFTP destination that refuses Yard gets its own words (host, user, key, path), never the S3 ones.
package backups

import (
	"context"
	"errors"
	"strings"
	"testing"

	"yard/internal/hostexec"
)

func TestSFTPRefusalHasItsOwnWords(t *testing.T) {
	h := newHarness(t)
	r := Restic{Run: h.local}
	for _, stderr := range []string{
		"Fatal: ssh: handshake failed: Permission denied (publickey)",
		"Fatal: unable to open repository: ssh: handshake failed: ssh: unable to authenticate, attempted methods [none publickey], no supported methods remain",
	} {
		h.fr.Fail = func(hostexec.Cmd, string) *hostexec.Answer { return &hostexec.Answer{ExitCode: 1, Stderr: stderr} }
		err := r.Probe(context.Background(), Repo{Location: "sftp:u@h:/bk", Password: "x"}, "t")
		got := Plain(err)
		if !errors.Is(err, ErrAccess) {
			t.Fatalf("%q: %v", stderr, err)
		}
		for _, want := range []string{"server", "user name", "key", "folder path"} {
			if !strings.Contains(got, want) {
				t.Errorf("%q lacks %q", got, want)
			}
		}
		for _, not := range []string{"access key", "secret", "bucket"} {
			if strings.Contains(got, not) {
				t.Errorf("%q has S3 word %q", got, not)
			}
		}
	}
	// A destination of unknown kind gets neutral words, not S3's.
	if got := PlainFor("", ErrAccess); strings.Contains(got, "bucket") {
		t.Errorf("neutral words: %q", got)
	}
}
