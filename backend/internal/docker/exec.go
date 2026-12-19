// @file exec.go
// @description Exec without a terminal: standard output and error come back as separate, unmodified streams, standard input can be sent and closed, and a container's environment can be read for a few named variables.
// Used by: internal/backups (database dumps and imports); cmd/yard wiring.
//
// ExecAttach (control.go) is for the web terminal: a TTY merges the streams and turns \n into \r\n, which would corrupt a
// dump. This path asks for no TTY, so the engine frames the output (8-byte header: stream, 3 zero bytes, size) and
// Exec splits it. It needs the raw connection (to half-close stdin), so it dials the socket itself.
package docker

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ExecOptions describe a command to run inside a container without a terminal. Cmd is an argv: never a shell line.
type ExecOptions struct {
	Cmd  []string
	Env  []string
	User string
	// Stdin, when set, is sent to the process and then closed.
	Stdin io.Reader
	// Stdout receives the process's standard output as it arrives; nil discards it.
	Stdout io.Writer
}

// ExecResult is how an exec ended. Stderr is the last part of the process's standard error.
type ExecResult struct {
	ExitCode int
	Stderr   string
}

// Executor runs commands in containers without a terminal. *Client implements it; tests use fakes.
type Executor interface {
	Exec(ctx context.Context, container string, o ExecOptions) (ExecResult, error)
	// EnvValues returns the values of the named variables from the container's configuration (empty ones are left
	// out). It is the only way a caller gets an app's secret-looking variables, and only the names asked for.
	EnvValues(ctx context.Context, container string, names ...string) (map[string]string, error)
}

var _ Executor = (*Client)(nil)

const stderrKeep = 8 << 10

// EnvValues implements Executor. Inspect masks secrets while decoding, so this decodes the raw list itself and keeps
// only the wanted names; nothing else of the environment leaves this function.
func (c *Client) EnvValues(ctx context.Context, container string, names ...string) (map[string]string, error) {
	var v struct {
		Config struct {
			Env []string `json:"Env"`
		} `json:"Config"`
	}
	if err := c.getJSON(ctx, c.timeout(), "/containers/"+url.PathEscape(container)+"/json", nil, true, &v); err != nil {
		return nil, fmt.Errorf("inspect container %s: %w", container, err)
	}
	want := make(map[string]bool, len(names))
	for _, n := range names {
		want[n] = true
	}
	out := map[string]string{}
	for _, kv := range v.Config.Env {
		if k, val, ok := strings.Cut(kv, "="); ok && want[k] && val != "" {
			out[k] = val
		}
	}
	return out, nil
}

// execJSON runs one bounded request and decodes a JSON answer.
func (c *Client) execJSON(ctx context.Context, method, p string, body, out any) error {
	ctx, cancel := context.WithTimeout(ctx, c.timeout())
	defer cancel()
	resp, err := c.send(ctx, method, p, nil, body, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if out != nil {
		return json.NewDecoder(resp.Body).Decode(out)
	}
	return nil
}

// Exec implements Executor.
func (c *Client) Exec(ctx context.Context, container string, o ExecOptions) (ExecResult, error) {
	if c.dial == nil {
		return ExecResult{}, errors.New("exec: the client has no dialer")
	}
	var created struct {
		ID string `json:"Id"`
	}
	err := c.execJSON(ctx, http.MethodPost, "/containers/"+url.PathEscape(container)+"/exec", map[string]any{
		"AttachStdin": o.Stdin != nil, "AttachStdout": true, "AttachStderr": true, "Tty": false,
		"Cmd": o.Cmd, "Env": o.Env, "User": o.User,
	}, &created)
	if err != nil {
		return ExecResult{}, fmt.Errorf("exec in %s: %w", container, err)
	}

	conn, err := c.dial(ctx, "", "")
	if err != nil {
		return ExecResult{}, fmt.Errorf("exec in %s: %w", container, err)
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()

	payload, _ := json.Marshal(map[string]any{"Detach": false, "Tty": false})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "http://docker/v"+APIVersion+"/exec/"+url.PathEscape(created.ID)+"/start", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "tcp")
	if err := req.Write(conn); err != nil {
		return ExecResult{}, fmt.Errorf("start exec: %w", err)
	}
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, req)
	if err != nil {
		return ExecResult{}, fmt.Errorf("start exec: %w", err)
	}
	if resp.StatusCode != http.StatusSwitchingProtocols && resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		return ExecResult{}, fmt.Errorf("start exec: engine answered %d %s", resp.StatusCode, bytes.TrimSpace(b))
	}

	if o.Stdin != nil {
		go func() {
			_, _ = io.Copy(conn, o.Stdin)
			if cw, ok := conn.(interface{ CloseWrite() error }); ok {
				_ = cw.CloseWrite()
			}
		}()
	}
	var stderr tail
	if err := demux(br, o.Stdout, &stderr); err != nil {
		if ctx.Err() != nil {
			return ExecResult{}, ctx.Err()
		}
		return ExecResult{}, fmt.Errorf("read exec output: %w", err)
	}
	var info ExecInfo
	for i := 0; i < 20; i++ {
		if info, err = c.ExecInspect(ctx, created.ID); err != nil {
			return ExecResult{}, err
		}
		if !info.Running {
			break
		}
		select {
		case <-ctx.Done():
			return ExecResult{}, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
	return ExecResult{ExitCode: info.ExitCode, Stderr: stderr.String()}, nil
}

// tail keeps the last stderrKeep bytes written to it.
type tail struct{ b []byte }

func (t *tail) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	if len(t.b) > stderrKeep {
		t.b = t.b[len(t.b)-stderrKeep:]
	}
	return len(p), nil
}

func (t *tail) String() string { return string(bytes.TrimSpace(t.b)) }

// demux reads the engine's multiplexed stream until it ends, sending stream 1 to stdout and stream 2 to stderr.
func demux(r io.Reader, stdout, stderr io.Writer) error {
	var hdr [8]byte
	for {
		if _, err := io.ReadFull(r, hdr[:]); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		n := int64(binary.BigEndian.Uint32(hdr[4:]))
		var w io.Writer = io.Discard
		switch hdr[0] {
		case 1:
			if stdout != nil {
				w = stdout
			}
		case 2:
			w = stderr
		}
		if _, err := io.CopyN(w, r, n); err != nil {
			return err
		}
	}
}
