// @file local.go
// @description The local runner: runs an allowlisted binary that ships inside Yard's own image (docker CLI with its compose plugin, restic) directly, without nsenter.
// Used by: cmd/yard and internal/host (wiring), the apps/compose and backups packages through the Runner interface.
//
// These binaries must NOT run in the host's namespaces: the image's docker and restic are the versions Yard was tested
// with, and the host may not have them at all. They still pass the same guard as host commands (allowlist, argument
// check, confirmation for destructive ones) and write the same audit record, so "every command goes through hostexec"
// stays true. A command run here never reaches a host binary: the allowlist maps names to paths inside the image.
package hostexec

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"time"
)

// Local runs bundled binaries inside Yard's container.
type Local struct {
	opts Options
}

// NewLocal returns the runner for bundled binaries. A nil opts.Allow means LocalDefault().
func NewLocal(opts Options) *Local {
	if opts.Allow == nil {
		opts.Allow = LocalDefault()
	}
	return &Local{opts: opts}
}

// localEnv is the environment a bundled command gets, plus Cmd.Env. HOME matters: docker compose reads its config
// and plugin directory there.
func localEnv(extra []string) []string {
	home := os.Getenv("HOME")
	if home == "" {
		home = "/root"
	}
	env := []string{
		"PATH=/usr/local/bin:/usr/bin:/bin",
		"LANG=C.UTF-8",
		"LC_ALL=C.UTF-8",
		"HOME=" + home,
	}
	return append(env, extra...)
}

// Run implements Runner.
func (l *Local) Run(ctx context.Context, c Cmd) (Result, error) {
	bin, err := guard(l.opts, c)
	if err != nil {
		return Result{}, err
	}
	cmd := exec.CommandContext(ctx, bin.Path, c.Args...)
	cmd.Env = localEnv(c.Env)
	if c.Stdin != nil {
		cmd.Stdin = bytes.NewReader(c.Stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if c.Stdout != nil {
		cmd.Stdout = c.Stdout
	}
	var lines *lineWriter
	if c.OnStdoutLine != nil {
		lines = &lineWriter{fn: c.OnStdoutLine}
		cmd.Stdout = io.MultiWriter(cmd.Stdout, lines)
	}

	started := time.Now()
	runErr := cmd.Run()
	if lines != nil {
		lines.flush()
	}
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
	audit(l.opts, c, started, res, runErr)
	return res, runErr
}

// lineWriter splits what a command writes into lines for Cmd.OnStdoutLine.
type lineWriter struct {
	fn  func([]byte)
	buf []byte
}

func (w *lineWriter) Write(p []byte) (int, error) {
	w.buf = append(w.buf, p...)
	for {
		i := bytes.IndexByte(w.buf, '\n')
		if i < 0 {
			return len(p), nil
		}
		if line := bytes.TrimRight(w.buf[:i], "\r"); len(line) > 0 {
			w.fn(line)
		}
		w.buf = w.buf[i+1:]
	}
}

// flush hands over a last line that had no newline.
func (w *lineWriter) flush() {
	if len(w.buf) > 0 {
		w.fn(w.buf)
		w.buf = nil
	}
}
