// @file local_test.go
// @description Tests the local runner: allowlist and argument check, destructive guard, environment, exit codes and audit, using the test binary itself as the "bundled" program.
package hostexec

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
)

// TestMain lets the test binary stand in for a bundled program: it prints its arguments and environment and exits
// with the code asked for.
//
// Fake mode is chosen by argv, not by the environment: Local replaces the child's environment, so an env marker set
// with t.Setenv never reaches the child, which then ran the whole suite again and spawned children of its own (a fork
// bomb). `go test` only ever passes -test.* flags, so a first argument that is not a flag
// means "you are the fake program".
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && !strings.HasPrefix(os.Args[1], "-") {
		fmt.Println("args:" + strings.Join(os.Args[1:], "|"))
		fmt.Println("proj:" + os.Getenv("COMPOSE_PROJECT_NAME"))
		fmt.Println("path:" + os.Getenv("PATH"))
		if os.Getenv("YARD_EXIT") != "" {
			fmt.Fprintln(os.Stderr, "boom")
			os.Exit(3)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func localTest(t *testing.T, audits *[]AuditRecord) *Local {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return NewLocal(Options{
		Allow: Allowlist{
			"docker": {Path: exe, Check: composeOnly},
			"wipe":   {Path: exe, Destructive: true},
		},
		Audit: func(r AuditRecord) { *audits = append(*audits, r) },
	})
}

func TestLocalRunsArgvAndEnv(t *testing.T) {
	var audits []AuditRecord
	l := localTest(t, &audits)
	res, err := l.Run(context.Background(), Cmd{
		Name: "docker", Args: []string{"compose", "-p", "drift", "up", "-d"}, Env: []string{"COMPOSE_PROJECT_NAME=drift"}, Actor: "user:abc",
	})
	if err != nil {
		t.Fatal(err)
	}
	out := string(res.Stdout)
	for _, want := range []string{"args:compose|-p|drift|up|-d", "proj:drift", "path:/usr/local/bin:/usr/bin:/bin"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	if len(audits) != 1 || audits[0].Actor != "user:abc" || audits[0].Line != "docker compose -p drift up -d" {
		t.Fatalf("audit: %+v", audits)
	}
}

func TestLocalExitError(t *testing.T) {
	var audits []AuditRecord
	res, err := localTest(t, &audits).Run(context.Background(), Cmd{Name: "docker", Args: []string{"compose", "ps"}, Env: []string{"YARD_EXIT=1"}})
	var ee *ExitError
	if !errors.As(err, &ee) || ee.Code != 3 || res.ExitCode != 3 || !strings.Contains(string(res.Stderr), "boom") {
		t.Fatalf("err %v res %+v", err, res)
	}
	if len(audits) != 1 || audits[0].ExitCode != 3 || audits[0].Err == "" {
		t.Fatalf("audit: %+v", audits)
	}
}

func TestLocalRefuses(t *testing.T) {
	var audits []AuditRecord
	l := localTest(t, &audits)
	ctx := context.Background()
	cases := map[string]Cmd{
		"unknown binary":          {Name: "sh", Args: []string{"-c", "id"}},
		"docker without compose":  {Name: "docker", Args: []string{"run", "--privileged", "alpine"}},
		"docker without argument": {Name: "docker"},
	}
	for name, c := range cases {
		if _, err := l.Run(ctx, c); !errors.Is(err, ErrNotAllowed) {
			t.Errorf("%s: err %v, want ErrNotAllowed", name, err)
		}
	}
	if _, err := l.Run(ctx, Cmd{Name: "wipe", Args: []string{"x"}}); !errors.Is(err, ErrNeedsConfirmation) {
		t.Errorf("destructive without token: err %v", err)
	}
	if len(audits) != 0 {
		t.Errorf("refused commands must not run or audit: %+v", audits)
	}
}

func TestLocalDefaultAllowlist(t *testing.T) {
	al := LocalDefault()
	if len(al) != 2 || al["docker"].Path != "/usr/local/bin/docker" || al["restic"].Path != "/usr/local/bin/restic" {
		t.Fatalf("allowlist %+v", al)
	}
	// Through the fake, with the same guard: compose passes, anything else on docker does not.
	f := NewFake(Options{Allow: al})
	f.On(Answer{}, "docker", "compose", "version")
	if _, err := f.Run(context.Background(), Cmd{Name: "docker", Args: []string{"compose", "version"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Run(context.Background(), Cmd{Name: "docker", Args: []string{"ps"}}); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("docker ps: %v", err)
	}
	// Compass's two network calls pass with exactly this argv; nothing like them does.
	f.Handle(func(Cmd) (Answer, bool) { return Answer{}, true })
	for _, ok := range [][]string{
		{"network", "connect", "--alias", "compass", "yard-compass-drift", "yard-compass"},
		{"network", "disconnect", "yard-compass-drift", "yard-compass"},
	} {
		if _, err := f.Run(context.Background(), Cmd{Name: "docker", Args: ok}); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range [][]string{
		{"network", "connect", "yard-compass-drift", "yard-compass"},
		{"network", "connect", "--alias", "drift", "yard-compass-drift", "yard-compass"},
		{"network", "connect", "--alias", "compass", "host", "yard-compass"},
		{"network", "connect", "--alias", "compass", "yard-compass-drift", "drift"},
		{"network", "disconnect", "-f", "yard-compass-drift", "yard-compass"},
		{"network", "disconnect", "yard-compass-drift", "yard-proxy"},
		{"network", "rm", "yard-compass-drift"},
		{"network", "connect", "--alias", "compass", "yard-compass-Drift;", "yard-compass"},
	} {
		if _, err := f.Run(context.Background(), Cmd{Name: "docker", Args: bad}); !errors.Is(err, ErrNotAllowed) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	// A nil allowlist on NewLocal means LocalDefault, never the host list.
	if _, err := NewLocal(Options{}).Run(context.Background(), Cmd{Name: "lsblk"}); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("lsblk on local: %v", err)
	}
}

func TestLocalStdoutStreamsAndIsNotBuffered(t *testing.T) {
	var audits []AuditRecord
	var sink strings.Builder
	res, err := localTest(t, &audits).Run(context.Background(), Cmd{Name: "docker", Args: []string{"compose", "ps"}, Stdout: &sink})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sink.String(), "args:compose|ps") || len(res.Stdout) != 0 {
		t.Fatalf("sink %q, buffered %q", sink.String(), res.Stdout)
	}
}

func TestFakeStdoutStreams(t *testing.T) {
	f := NewFake(Options{Allow: LocalDefault()})
	f.On(Answer{Stdout: "file bytes"}, "restic", "dump", "abc", "/x")
	var sink strings.Builder
	res, err := f.Run(context.Background(), Cmd{Name: "restic", Args: []string{"dump", "abc", "/x"}, Stdout: &sink})
	if err != nil || sink.String() != "file bytes" || len(res.Stdout) != 0 {
		t.Fatalf("sink %q res %q err %v", sink.String(), res.Stdout, err)
	}
}
