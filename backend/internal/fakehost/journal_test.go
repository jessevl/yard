// @file journal_test.go
// @description Tests the example box's journalctl: newest-first paging by cursor, the unit filter and an empty search.
package fakehost

import (
	"context"
	"strings"
	"testing"
	"time"

	"yard/internal/hostexec"
)

func TestFakeJournalPagesByCursor(t *testing.T) {
	box := New(func() time.Time { return time.Date(2026, 10, 30, 9, 0, 0, 0, time.UTC) }, hostexec.Options{})
	run := func(args ...string) (string, error) {
		res, err := box.Exec.Run(context.Background(), hostexec.Cmd{Name: "journalctl", Args: args})
		return string(res.Stdout), err
	}
	first, err := run("-o", "json", "-n", "3", "--no-pager", "-r")
	if err != nil || strings.Count(first, "\n") != 3 || !strings.Contains(strings.Split(first, "\n")[0], `"s=fake;i=60"`) {
		t.Fatalf("first page %q, %v", first, err)
	}
	next, err := run("-o", "json", "-n", "3", "--no-pager", "-r", "--after-cursor", "s=fake;i=58")
	if err != nil || !strings.Contains(strings.Split(next, "\n")[0], `"s=fake;i=57"`) {
		t.Fatalf("second page %q, %v", next, err)
	}
	fwd, _ := run("-o", "json", "-n", "5", "--no-pager", "--after-cursor", "s=fake;i=58")
	if strings.Count(fwd, "\n") != 2 {
		t.Fatalf("forward page %q", fwd)
	}
	ssh, _ := run("-o", "json", "-n", "100", "--no-pager", "-u", "ssh.service")
	if strings.Contains(ssh, "smbd") || !strings.Contains(ssh, "sshd") {
		t.Fatalf("unit filter %q", ssh)
	}
	if _, err := run("-o", "json", "-n", "5", "--no-pager", "-g", "no such text anywhere"); err == nil {
		t.Fatal("an empty search should exit 1 like journalctl")
	}
}
