// @file fake.go
// @description A recording runner for tests and for `YARD_HOST=fake`: canned answers per exact argv, the same guard as production.
// Used by: tests in every package that runs host commands; internal/fakehost (development).
//
// Answers are keyed by the exact command line, so a changed flag shows up as an unexpected command in review, and
// tests can assert the argv a package sends.
package hostexec

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
)

// Answer is a canned result for one command line.
type Answer struct {
	Stdout   string
	Stderr   string
	ExitCode int
}

// Fake records every command it is asked to run.
type Fake struct {
	opts     Options
	mu       sync.Mutex
	answers  map[string]Answer
	handlers []func(Cmd) (Answer, bool)
	calls    []Cmd
	sessions []*Scripted
}

// NewFake returns a fake with the given options (the default allowlist when opts.Allow is nil).
func NewFake(opts Options) *Fake {
	return &Fake{opts: opts, answers: map[string]Answer{}}
}

func key(name string, args []string) string {
	return strings.Join(append([]string{name}, args...), "\x00")
}

// On sets the answer for the exact command name args….
func (f *Fake) On(a Answer, name string, args ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.answers[key(name, args)] = a
}

// Handle sets a function that answers commands without an exact answer, for fakes that keep state (the example box
// starts containers when it is asked to `compose up`). It returns false to leave the command unanswered. It replaces
// any earlier handler; Chain adds one behind it.
func (f *Fake) Handle(fn func(Cmd) (Answer, bool)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.handlers = []func(Cmd) (Answer, bool){fn}
}

// Chain adds a handler that is tried when the ones before it leave a command unanswered (the example box adds restic
// next to its docker compose handler).
func (f *Fake) Chain(fn func(Cmd) (Answer, bool)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.handlers = append(f.handlers, fn)
}

// Calls returns the commands that passed the guard, in order.
func (f *Fake) Calls() []Cmd {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Cmd(nil), f.calls...)
}

// Run implements Runner. A command without a canned answer is an error, so nothing runs by accident.
func (f *Fake) Run(_ context.Context, c Cmd) (Result, error) {
	if _, err := guard(f.opts, c); err != nil {
		return Result{}, err
	}
	started := time.Now()
	f.mu.Lock()
	f.calls = append(f.calls, c)
	a, ok := f.answers[key(c.Name, c.Args)]
	handlers := f.handlers
	f.mu.Unlock()
	for _, h := range handlers {
		if ok {
			break
		}
		a, ok = h(c)
	}

	var err error
	res := Result{Stdout: []byte(a.Stdout), Stderr: []byte(a.Stderr), ExitCode: a.ExitCode}
	switch {
	case !ok:
		res, err = Result{ExitCode: -1}, fmt.Errorf("fake host: no answer for %q", c.Line())
	case a.ExitCode != 0:
		err = &ExitError{Line: c.Line(), Code: a.ExitCode, Stderr: a.Stderr}
	}
	if c.OnStdoutLine != nil {
		lw := &lineWriter{fn: c.OnStdoutLine}
		_, _ = lw.Write(res.Stdout)
		lw.flush()
	}
	if c.Stdout != nil {
		_, _ = c.Stdout.Write(res.Stdout)
		res.Stdout = nil
	}
	audit(f.opts, c, started, res, err)
	return res, err
}
