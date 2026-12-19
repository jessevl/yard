// @file interactive.go
// @description The interactive mode of the host gateway: a program under a pseudo-terminal, for the admin's host shell only. Separate from Run on purpose, so a binary is either batch or interactive and never both.
// Used by: internal/terminal (host shell).
//
// A shell is the one thing Yard runs that takes arbitrary input. The limits are structural: only allowlist entries
// marked Interactive can be started this way (and they cannot be run with Run), the entry's Check pins the exact argv
// (`login -f <user>`, nothing else, so there is no `-c`, no command string and no extra argument), the audit record
// is written for every start, and what the person types never reaches Yard's logs or audit.
package hostexec

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
)

// ErrNotInteractive: Start was asked for a binary that is not an interactive entry, or Run for one that is.
var ErrNotInteractive = errors.New("host command is not allowed in this mode")

// Size is a terminal's size in characters.
type Size struct{ Cols, Rows uint16 }

// Session is a running interactive program: Read is its terminal output, Write is the person's keystrokes.
type Session interface {
	io.ReadWriteCloser
	// Resize tells the program the terminal changed size.
	Resize(Size) error
	// Wait blocks until the program ended and returns its exit code (-1 when it was killed or the code is unknown).
	Wait() int
}

// Starter starts interactive programs. Nsenter and Fake implement it.
type Starter interface {
	Start(ctx context.Context, c Cmd, size Size) (Session, error)
}

// guardInteractive checks c against the allowlist for interactive mode.
func guardInteractive(o Options, c Cmd) (Binary, error) {
	bin, ok := o.allowlist()[c.Name]
	if !ok {
		return Binary{}, fmt.Errorf("%s: %w", c.Name, ErrNotAllowed)
	}
	if !bin.Interactive {
		return Binary{}, fmt.Errorf("%s: %w", c.Name, ErrNotInteractive)
	}
	if bin.Check != nil {
		if err := bin.Check(c.Args); err != nil {
			return Binary{}, fmt.Errorf("%s: %w: %v", c.Line(), ErrNotAllowed, err)
		}
	}
	return bin, nil
}

// loginName is a Linux user name as useradd makes them. "root" is refused separately: the host shell is the
// signed-in admin's own account, never root's.
var loginName = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}$`)

// loginExact allows `login -f <user>` and nothing else: -f is "already authenticated" (Yard authenticated the admin),
// and the user is the admin's own account.
func loginExact(args []string) error {
	if len(args) != 2 || args[0] != "-f" {
		return errors.New("only `login -f <user>` may run")
	}
	if args[1] == "root" || !loginName.MatchString(args[1]) {
		return fmt.Errorf("%q is not a user the host shell may open as", args[1])
	}
	return nil
}
