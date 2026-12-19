// @file hostexec.go
// @description The one gateway for commands on the host (AGENTS.md, Host Safety): commands as argv on an allowlist, destructive ones only with a confirmation token, every run audited (a Frequent reading only when it fails).
// Used by: every package that changes or reads the host (disks, accounts, shares, hostupdates…).
//
// Two runners implement Runner: Nsenter (production, runs the host's own binaries in PID 1's namespaces) and Fake
// (tests and `YARD_HOST=fake`). Both apply the same guard, so a test fails when code uses a binary that is not on the
// allowlist or skips a confirmation.
package hostexec

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

// Cmd is one host command: an allowlisted binary and its arguments. There is no shell form on purpose.
type Cmd struct {
	// Name is the allowlist key, for example "lsblk". The binary's absolute path comes from the allowlist.
	Name string
	Args []string
	// Env adds variables such as DEBIAN_FRONTEND=noninteractive to the minimal environment.
	Env []string
	// Stdin is passed to the command (chpasswd, smbpasswd read passwords there). It is never logged or audited.
	Stdin []byte
	// Confirm is the confirmation token a destructive command needs; the UI gets one only after a typed confirmation.
	Confirm string
	// Actor names who asked, for the audit record ("user:abc123", "job:backup-nightly", "system").
	Actor string
	// OnStdoutLine, when set, is called with each line of stdout as it arrives (Local, Nsenter) or when the command ends (Fake), for
	// progress of long commands such as `restic backup --json` or `apt-get dist-upgrade`. The output is still returned whole.
	OnStdoutLine func(line []byte)
	// Stdout, when set, receives the command's stdout as it is produced and Result.Stdout stays empty, for output that
	// is too big to hold in memory (`restic dump` of a stored file). The caller closes nothing; a write error ends the command.
	Stdout io.Writer
}

// Line is the command as a person would read it, without stdin, for logs and audit records.
func (c Cmd) Line() string {
	return strings.TrimSpace(c.Name + " " + strings.Join(c.Args, " "))
}

// Result is what a command left behind.
type Result struct {
	Stdout   []byte
	Stderr   []byte
	ExitCode int
}

// Runner runs host commands.
type Runner interface {
	Run(ctx context.Context, c Cmd) (Result, error)
}

var (
	// ErrNotAllowed: the binary is not on the allowlist.
	ErrNotAllowed = errors.New("host command not on the allowlist")
	// ErrNeedsConfirmation: the binary is destructive and the command carries no valid confirmation token.
	ErrNeedsConfirmation = errors.New("destructive host command needs a confirmation")
)

// ExitError is returned when a command ran but exited non-zero; the Result still carries its output.
type ExitError struct {
	Line   string
	Code   int
	Stderr string
}

func (e *ExitError) Error() string {
	msg := strings.TrimSpace(e.Stderr)
	if len(msg) > 300 {
		msg = msg[:300] + "…"
	}
	return fmt.Sprintf("%s: exit %d: %s", e.Line, e.Code, msg)
}

// AuditRecord describes one run, for the audit log. It never holds stdin.
type AuditRecord struct {
	Actor    string
	Line     string
	ExitCode int
	Err      string
	Started  time.Time
	Duration time.Duration
}

// Options are shared by both runners.
type Options struct {
	// Allow is the allowlist; nil means Default().
	Allow Allowlist
	// Confirm checks a confirmation token for a destructive command. Nil refuses every destructive command.
	Confirm func(token string, c Cmd) bool
	// Audit receives a record of every run that passed the guard, successful or not, but for successful Frequent ones. Nil discards them.
	Audit func(AuditRecord)
}

func (o Options) allowlist() Allowlist {
	if o.Allow == nil {
		return Default()
	}
	return o.Allow
}

// guard checks a command against the allowlist and, for destructive binaries, its confirmation token.
func guard(o Options, c Cmd) (Binary, error) {
	bin, ok := o.allowlist()[c.Name]
	if !ok {
		return Binary{}, fmt.Errorf("%s: %w", c.Name, ErrNotAllowed)
	}
	if bin.Interactive {
		return Binary{}, fmt.Errorf("%s: %w", c.Name, ErrNotInteractive)
	}
	if bin.Check != nil {
		if err := bin.Check(c.Args); err != nil {
			return Binary{}, fmt.Errorf("%s: %w: %v", c.Line(), ErrNotAllowed, err)
		}
	}
	if bin.Destructive && (c.Confirm == "" || o.Confirm == nil || !o.Confirm(c.Confirm, c)) {
		return Binary{}, fmt.Errorf("%s: %w", c.Line(), ErrNeedsConfirmation)
	}
	return bin, nil
}

func audit(o Options, c Cmd, started time.Time, res Result, err error) {
	if o.Audit == nil || err == nil && o.allowlist()[c.Name].Frequent {
		return
	}
	rec := AuditRecord{Actor: c.Actor, Line: c.Line(), ExitCode: res.ExitCode, Started: started, Duration: time.Since(started)}
	if err != nil {
		rec.Err = err.Error()
	}
	o.Audit(rec)
}
