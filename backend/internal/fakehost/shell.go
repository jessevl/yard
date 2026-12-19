// @file shell.go
// @description A tiny fake shell behind the example box's exec: echoes typed characters and answers a handful of commands, so the terminal can be built and tested without a container.
// Used by: fakehost's ExecAttach.
package fakehost

import (
	"io"
	"strings"
	"sync"
)

// shell is the terminal side of a fake exec. Writes are keystrokes; reads are what the terminal prints.
type shell struct {
	host   string
	exited func(code int)

	out    *io.PipeReader
	outW   *io.PipeWriter
	mu     sync.Mutex
	line   []byte
	closed bool
	once   sync.Once
}

func newShell(container string, exited func(int)) *shell {
	r, w := io.Pipe()
	s := &shell{host: container, exited: exited, out: r, outW: w}
	go s.print("/ # ")
	return s
}

func (s *shell) prompt() string { return "/ # " }

func (s *shell) print(text string) {
	// A closed reader just means the session is over.
	_, _ = s.outW.Write([]byte(text))
}

// Read implements io.Reader.
func (s *shell) Read(p []byte) (int, error) { return s.out.Read(p) }

// Write implements io.Writer: echo the keys like a TTY and run a line on Enter. Output goes through one goroutine per
// write so a slow reader cannot block the writer (the pipe is unbuffered).
func (s *shell) Write(p []byte) (int, error) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return 0, io.ErrClosedPipe
	}
	var echo strings.Builder
	var run []string
	for _, b := range p {
		switch b {
		case '\r', '\n':
			echo.WriteString("\r\n")
			run = append(run, string(s.line))
			s.line = s.line[:0]
		case 0x7f, 0x08:
			if len(s.line) > 0 {
				s.line = s.line[:len(s.line)-1]
				echo.WriteString("\b \b")
			}
		case 0x04: // ctrl-d on an empty line leaves the shell
			if len(s.line) == 0 {
				run = append(run, "exit")
			}
		default:
			s.line = append(s.line, b)
			echo.WriteByte(b)
		}
	}
	s.mu.Unlock()

	var out strings.Builder
	out.WriteString(echo.String())
	exit := false
	for _, l := range run {
		text, leave := s.command(strings.TrimSpace(l))
		out.WriteString(text)
		if leave {
			exit = true
			break
		}
		out.WriteString(s.prompt())
	}
	if out.Len() > 0 {
		go s.print(out.String())
	}
	if exit {
		go s.finish(0)
	}
	return len(p), nil
}

// command answers one line. The second result is true when the shell should end.
func (s *shell) command(line string) (string, bool) {
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return "", false
	}
	switch fields[0] {
	case "exit":
		return "", true
	case "pwd":
		return "/\r\n", false
	case "whoami":
		return "root\r\n", false
	case "hostname":
		return s.host[:min(len(s.host), 12)] + "\r\n", false
	case "echo":
		return strings.Join(fields[1:], " ") + "\r\n", false
	case "ls":
		return "bin  data  dev  etc  home  lib  proc  root  sys  tmp  usr  var\r\n", false
	}
	return "sh: " + fields[0] + ": not found\r\n", false
}

func (s *shell) finish(code int) {
	s.once.Do(func() {
		s.mu.Lock()
		s.closed = true
		s.mu.Unlock()
		if s.exited != nil {
			s.exited(code)
		}
		_ = s.outW.Close()
	})
}

// Close implements io.Closer.
func (s *shell) Close() error {
	s.finish(137)
	_ = s.out.Close()
	return nil
}
