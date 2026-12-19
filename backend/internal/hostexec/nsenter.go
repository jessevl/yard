// @file nsenter.go
// @description The production runner: runs an allowlisted host binary inside PID 1's namespaces with nsenter.
// Used by: cmd/yard (wiring), through the Runner interface everywhere else.
//
// Yard's container shares the host's PID namespace (--pid=host) and is privileged, so PID 1 is the host's init and
// nsenter can join its mount, UTS, IPC, network and PID namespaces. The host's own binary runs, with the host's
// libraries and configuration, so versions always match the host.
package hostexec

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os/exec"
	"time"
)

// minimalEnv is the whole environment a host command gets, plus Cmd.Env. A fixed locale keeps output parseable.
var minimalEnv = []string{
	"PATH=/usr/sbin:/usr/bin:/sbin:/bin",
	"LANG=C.UTF-8",
	"LC_ALL=C.UTF-8",
}

// Nsenter runs commands on the host.
type Nsenter struct {
	opts Options
	// nsenter is the path of nsenter inside Yard's own image.
	nsenter string
}

// NewNsenter returns the production runner.
func NewNsenter(opts Options) *Nsenter {
	return &Nsenter{opts: opts, nsenter: "/usr/bin/nsenter"}
}

// nsenterArgv is the full argv for running path with args on the host.
func nsenterArgv(nsenter, path string, args []string) []string {
	argv := []string{nsenter, "--target", "1", "--mount", "--uts", "--ipc", "--net", "--pid", "--", path}
	return append(argv, args...)
}

// Run implements Runner.
func (n *Nsenter) Run(ctx context.Context, c Cmd) (Result, error) {
	bin, err := guard(n.opts, c)
	if err != nil {
		return Result{}, err
	}
	argv := nsenterArgv(n.nsenter, bin.Path, c.Args)
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Env = append(append([]string{}, minimalEnv...), c.Env...)
	if c.Stdin != nil {
		cmd.Stdin = bytes.NewReader(c.Stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if c.Stdout != nil {
		cmd.Stdout = c.Stdout
	}
	// A long apt run streams its log into the job as it goes (hostupdates).
	var lines *lineWriter
	if c.OnStdoutLine != nil {
		lines = &lineWriter{fn: c.OnStdoutLine}
		cmd.Stdout = io.MultiWriter(cmd.Stdout, lines)
	}

	started := time.Now()
	runErr := cmd.Run()
	res := Result{Stdout: stdout.Bytes(), Stderr: stderr.Bytes()}
	var exitErr *exec.ExitError
	switch {
	case runErr == nil:
	case errors.As(runErr, &exitErr):
		res.ExitCode = exitErr.ExitCode()
		runErr = &ExitError{Line: c.Line(), Code: res.ExitCode, Stderr: stderr.String()}
	default:
		res.ExitCode = -1
	}
	audit(n.opts, c, started, res, runErr)
	return res, runErr
}
