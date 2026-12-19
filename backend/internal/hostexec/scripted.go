// @file scripted.go
// @description A scripted interactive session for the fake runner: tests and the example box drive the "terminal" by hand.
// Used by: Fake.Start; tests of the host shell.
package hostexec

import (
	"context"
	"io"
	"sync"
	"time"
)

var _ Starter = (*Fake)(nil)

// Scripted is a Session whose output is whatever Print writes. Keystrokes are recorded in Typed (tests only; the
// real runner never records them), and the session ends with End.
type Scripted struct {
	outR *io.PipeReader
	outW *io.PipeWriter

	mu    sync.Mutex
	typed []byte
	sizes []Size
	done  chan struct{}
	code  int
	once  sync.Once
}

// NewScripted returns a running scripted session.
func NewScripted() *Scripted {
	r, w := io.Pipe()
	return &Scripted{outR: r, outW: w, done: make(chan struct{})}
}

// Print makes text appear on the terminal.
func (s *Scripted) Print(text string) { _, _ = s.outW.Write([]byte(text)) }

// End ends the program with code; the terminal's output then reaches EOF.
func (s *Scripted) End(code int) {
	s.once.Do(func() {
		s.mu.Lock()
		s.code = code
		s.mu.Unlock()
		_ = s.outW.Close()
		close(s.done)
	})
}

// Typed returns the keystrokes received so far.
func (s *Scripted) Typed() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]byte(nil), s.typed...)
}

// Sizes returns the sizes the terminal was given, the first being the one at start.
func (s *Scripted) Sizes() []Size {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Size(nil), s.sizes...)
}

// Read implements io.Reader.
func (s *Scripted) Read(p []byte) (int, error) { return s.outR.Read(p) }

// Write implements io.Writer.
func (s *Scripted) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.typed = append(s.typed, p...)
	return len(p), nil
}

// Resize implements Session.
func (s *Scripted) Resize(z Size) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sizes = append(s.sizes, z)
	return nil
}

// Close hangs the terminal up: the program ends with the code a shell gets from SIGHUP.
func (s *Scripted) Close() error {
	s.End(129)
	return nil
}

// Wait implements Session.
func (s *Scripted) Wait() int {
	<-s.done
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.code
}

// Start implements Starter: the same guard as production, then a scripted session. The command is recorded in Calls.
func (f *Fake) Start(_ context.Context, c Cmd, size Size) (Session, error) {
	if _, err := guardInteractive(f.opts, c); err != nil {
		return nil, err
	}
	started := time.Now()
	s := NewScripted()
	s.sizes = append(s.sizes, size)
	f.mu.Lock()
	f.calls = append(f.calls, c)
	f.sessions = append(f.sessions, s)
	f.mu.Unlock()
	audit(f.opts, c, started, Result{}, nil)
	return s, nil
}

// Sessions returns the sessions started so far, oldest first.
func (f *Fake) Sessions() []*Scripted {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*Scripted(nil), f.sessions...)
}
