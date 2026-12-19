// @file interactive_test.go
// @description Tests that the host shell's argv can never carry a command string: only `login -f <user>`, only through Start, never through Run.
package hostexec

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func TestHostShellArgvIsPinned(t *testing.T) {
	ok := [][]string{{"-f", "jelle"}, {"-f", "sam_2"}, {"-f", "a-b"}}
	for _, a := range ok {
		if err := loginExact(a); err != nil {
			t.Errorf("%v refused: %v", a, err)
		}
	}
	bad := [][]string{
		nil, {"-f"}, {"jelle"}, {"-f", "root"}, {"-f", "Jelle"}, {"-f", ""}, {"-f", "a b"}, {"-f", "-c"}, {"-f", "jelle;id"},
		{"-f", "jelle", "-c", "id"}, {"-f", "jelle", "extra"}, {"-p", "jelle"}, {"-h", "x", "-f", "jelle"}, {"-c", "id"},
		{"-f", "jelle", "-c"}, {"-f", "../jelle"}, {"-f", "jelle\n"},
	}
	for _, a := range bad {
		if err := loginExact(a); err == nil {
			t.Errorf("%v accepted", a)
		}
	}
}

func TestNoAllowedInteractiveArgvHasDashC(t *testing.T) {
	// Whatever the check accepts, "-c" is never among the arguments.
	for _, name := range []string{"-c", "jelle", "x"} {
		args := []string{"-f", name}
		if loginExact(args) == nil {
			for _, a := range args {
				if a == "-c" {
					t.Fatalf("%v carries -c", args)
				}
			}
		}
	}
}

func TestInteractiveAndBatchModesAreSeparate(t *testing.T) {
	f := NewFake(Options{})
	ctx := context.Background()
	// An interactive entry cannot run in batch mode, with or without answers.
	f.On(Answer{}, "login", "-f", "jelle")
	if _, err := f.Run(ctx, Cmd{Name: "login", Args: []string{"-f", "jelle"}}); !errors.Is(err, ErrNotInteractive) {
		t.Fatalf("Run: %v", err)
	}
	// A batch entry cannot be started under a terminal.
	if _, err := f.Start(ctx, Cmd{Name: "lsblk"}, Size{80, 24}); !errors.Is(err, ErrNotInteractive) {
		t.Fatalf("Start lsblk: %v", err)
	}
	if _, err := f.Start(ctx, Cmd{Name: "nope"}, Size{}); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("Start nope: %v", err)
	}
	for _, args := range [][]string{{"-c", "id"}, {"-f", "root"}, {"-f", "jelle", "-c", "id"}} {
		if _, err := f.Start(ctx, Cmd{Name: "login", Args: args}, Size{}); !errors.Is(err, ErrNotAllowed) {
			t.Errorf("Start %v: %v", args, err)
		}
	}
	var recs []AuditRecord
	f = NewFake(Options{Audit: func(r AuditRecord) { recs = append(recs, r) }})
	s, err := f.Start(ctx, Cmd{Name: "login", Args: []string{"-f", "jelle"}, Actor: "user:abc"}, Size{100, 30})
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 1 || recs[0].Line != "login -f jelle" || recs[0].Actor != "user:abc" {
		t.Fatalf("audit %+v", recs)
	}
	_, _ = s.Write([]byte("secret keystrokes"))
	if recs[0].Line != "login -f jelle" {
		t.Fatal("keystrokes reached the audit record")
	}
	if got := f.Sessions()[0].Sizes(); !reflect.DeepEqual(got, []Size{{100, 30}}) {
		t.Fatalf("sizes %v", got)
	}
}

func TestNsenterRunsTheLoginInPID1(t *testing.T) {
	got := nsenterArgv("/usr/bin/nsenter", Default()["login"].Path, []string{"-f", "jelle"})
	want := []string{"/usr/bin/nsenter", "--target", "1", "--mount", "--uts", "--ipc", "--net", "--pid", "--", "/usr/bin/login", "-f", "jelle"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("argv %v", got)
	}
	// The real runner applies the same guard before it opens a terminal.
	n := NewNsenter(Options{})
	if _, err := n.Start(context.Background(), Cmd{Name: "login", Args: []string{"-c", "id"}}, Size{}); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("err %v", err)
	}
	if _, err := n.Run(context.Background(), Cmd{Name: "login", Args: []string{"-f", "jelle"}}); !errors.Is(err, ErrNotInteractive) {
		t.Fatalf("err %v", err)
	}
}
