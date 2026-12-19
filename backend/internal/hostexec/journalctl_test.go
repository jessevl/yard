// @file journalctl_test.go
// @description Tests that the journalctl allowlist entry accepts the viewer's argv and refuses everything that could change the journal.
package hostexec

import (
	"context"
	"errors"
	"testing"
)

func TestJournalctlOnlyReads(t *testing.T) {
	ok := [][]string{
		{"-o", "json", "-n", "200", "--no-pager"},
		{"-o", "json", "-n", "50", "--no-pager", "-r", "-u", "docker.service", "-g", "error|fail", "-b"},
		{"-o", "json", "-n", "100", "--no-pager", "--since", "2026-10-30 12:00:00", "--until", "2026-10-30T13:00:00+01:00"},
		{"-o", "json", "-n", "100", "--no-pager", "-r", "--after-cursor", "s=abc;i=1f;b=2c;m=9;t=5;x=7"},
		{"-g", "error", "--since", "24 hours ago"}, {"--since", "7 days ago"}, {"--since", "2026-10-30 12:00:00 UTC"},
		{"-g", "-f"}, // a pattern that looks like a flag is data
	}
	for _, args := range ok {
		if err := journalctlRead(args); err != nil {
			t.Errorf("%v refused: %v", args, err)
		}
	}
	bad := [][]string{
		{"--vacuum-size=1M"}, {"--vacuum-time=1d"}, {"--vacuum-files", "1"}, {"--rotate"}, {"--flush"}, {"--relinquish-var"},
		{"--sync"}, {"--setup-keys"}, {"--update-catalog"}, {"--verify"}, {"-f"}, {"--follow"}, {"--output-fields=MESSAGE"},
		{"-o", "export"}, {"-o"}, {"-n", "0"}, {"-n", "99999"}, {"-n", "x"}, {"-n"},
		{"-u", "docker"}, {"-u", "../x.service"}, {"-u"}, {"-u", "a.service\n"},
		{"--after-cursor", "a b"}, {"--after-cursor"}, {"--since", "x;rm -rf"}, {"--since"}, {"--since", "yesterday"}, {"--since", "-2h"}, {"--since", "0 days ago"}, {"--since", "24 hours ago; id"}, {"--until", "now"},
		{"-D", "/etc"}, {"--directory=/etc"}, {"--file", "/etc/shadow"}, {"_SYSTEMD_UNIT=sshd.service"}, {"-g"}, {"-g", ""},
		{"-n", "10", "--vacuum-size=1"},
	}
	for _, args := range bad {
		if err := journalctlRead(args); err == nil {
			t.Errorf("%v accepted", args)
		}
	}
}

func TestJournalctlRunsThroughTheGuard(t *testing.T) {
	f := NewFake(Options{})
	f.On(Answer{Stdout: "{}\n"}, "journalctl", "-o", "json", "-n", "5", "--no-pager")
	if _, err := f.Run(context.Background(), Cmd{Name: "journalctl", Args: []string{"-o", "json", "-n", "5", "--no-pager"}}); err != nil {
		t.Fatal(err)
	}
	_, err := f.Run(context.Background(), Cmd{Name: "journalctl", Args: []string{"--vacuum-size=1M"}})
	if !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("err %v", err)
	}
	if got := Default()["journalctl"]; got.Destructive || got.Path != "/usr/bin/journalctl" {
		t.Fatalf("entry %+v", got)
	}
}
