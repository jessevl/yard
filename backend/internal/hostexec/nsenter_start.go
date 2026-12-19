// @file nsenter_start.go
// @description Starts an interactive allowlisted program in PID 1's namespaces under a PTY and wraps it as a Session.
// Used by: cmd/yard wiring through internal/host.
package hostexec

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"sync"
	"time"
)

var _ Starter = (*Nsenter)(nil)

// Start implements Starter. The environment is minimal plus TERM, so nothing of Yard's own leaks into the shell.
func (n *Nsenter) Start(ctx context.Context, c Cmd, size Size) (Session, error) {
	bin, err := guardInteractive(n.opts, c)
	if err != nil {
		return nil, err
	}
	master, slave, err := openPTY()
	if err != nil {
		return nil, err
	}
	argv := nsenterArgv(n.nsenter, bin.Path, c.Args)
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Env = append(append([]string{}, minimalEnv...), "TERM=xterm-256color")
	cmd.Env = append(cmd.Env, c.Env...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	cmd.SysProcAttr = sessionAttr()
	started := time.Now()
	if err := cmd.Start(); err != nil {
		master.Close()
		slave.Close()
		audit(n.opts, c, started, Result{ExitCode: -1}, err)
		return nil, err
	}
	slave.Close() // the child holds it now; closing ours lets the master see the hangup when the shell ends
	if size.Cols > 0 && size.Rows > 0 {
		_ = setSize(master, size)
	}
	s := &ptySession{master: master, cmd: cmd, done: make(chan struct{})}
	go func() {
		err := cmd.Wait()
		res := Result{}
		var exitErr *exec.ExitError
		switch {
		case err == nil:
		case errors.As(err, &exitErr):
			res.ExitCode = exitErr.ExitCode()
			err = &ExitError{Line: c.Line(), Code: res.ExitCode}
		default:
			res.ExitCode = -1
		}
		s.code = res.ExitCode
		audit(n.opts, c, started, res, err)
		close(s.done)
	}()
	return s, nil
}

type ptySession struct {
	master *os.File
	cmd    *exec.Cmd
	done   chan struct{}
	code   int
	once   sync.Once
}

func (s *ptySession) Read(p []byte) (int, error)  { return s.master.Read(p) }
func (s *ptySession) Write(p []byte) (int, error) { return s.master.Write(p) }
func (s *ptySession) Resize(z Size) error         { return setSize(s.master, z) }

// Close hangs the terminal up (the shell gets SIGHUP), then kills what is left after a moment.
func (s *ptySession) Close() error {
	s.once.Do(func() {
		_ = s.master.Close()
		go func() {
			select {
			case <-s.done:
			case <-time.After(3 * time.Second):
				if s.cmd.Process != nil {
					_ = s.cmd.Process.Kill()
				}
			}
		}()
	})
	return nil
}

func (s *ptySession) Wait() int {
	<-s.done
	return s.code
}
