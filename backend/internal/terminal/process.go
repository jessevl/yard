// @file process.go
// @description What the WebSocket bridge needs from whatever runs behind a terminal: a byte stream, a resize, and how it ended. A container exec and the host shell both fit.
// Used by: terminal.go (container shells), host.go (the host shell).
package terminal

import (
	"context"
	"io"
)

// process is one terminal program behind a socket.
type process struct {
	stream io.ReadWriteCloser
	resize func(ctx context.Context, cols, rows uint) error
	// exit reports the exit code once the stream ended (-1 when unknown).
	exit func() int
}

// attachExec attaches to a created exec as a process.
func (s *Service) attachExec(ctx context.Context, execID string) (process, error) {
	stream, err := s.opts.Docker.ExecAttach(ctx, execID)
	if err != nil {
		return process{}, err
	}
	return process{
		stream: stream,
		resize: func(ctx context.Context, cols, rows uint) error {
			return s.opts.Docker.ExecResize(ctx, execID, rows, cols)
		},
		exit: func() int { return s.exitCode(execID) },
	}, nil
}
