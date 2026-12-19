// @file exec_test.go
// @description Tests for exec without a terminal (framing, exit codes, stdin, the request body) and for reading named environment variables unmasked.
package docker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type execEngine struct {
	mu      sync.Mutex
	stdin   bytes.Buffer
	created map[string]any
}

// newExecEngine serves create, start (upgraded, multiplexed), inspect of the exec and of a container.
func newExecEngine(t *testing.T, exit int, wantStdin bool) (*Client, *execEngine) {
	t.Helper()
	fe := &execEngine{}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1.44/containers/{id}/exec", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("id") == "gone" {
			http.Error(w, `{"message":"No such container: gone"}`, 404)
			return
		}
		fe.mu.Lock()
		_ = json.NewDecoder(r.Body).Decode(&fe.created)
		fe.mu.Unlock()
		_, _ = w.Write([]byte(`{"Id":"e1"}`))
	})
	mux.HandleFunc("POST /v1.44/exec/e1/start", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		conn, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		_, _ = rw.WriteString("HTTP/1.1 101 UPGRADED\r\nContent-Type: application/vnd.docker.raw-stream\r\nConnection: Upgrade\r\nUpgrade: tcp\r\n\r\n")
		_, _ = rw.Write(frame(1, "hello "))
		_, _ = rw.Write(frame(2, "warning"))
		_, _ = rw.Write(frame(1, "world"))
		_ = rw.Flush()
		if wantStdin {
			b, _ := io.ReadAll(rw)
			fe.mu.Lock()
			fe.stdin.Write(b)
			fe.mu.Unlock()
		}
	})
	mux.HandleFunc("GET /v1.44/exec/e1/json", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"ExitCode": exit, "Running": false})
	})
	mux.HandleFunc("GET /v1.44/containers/db/json", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"Id":"x","Config":{"Env":["POSTGRES_USER=immich","POSTGRES_PASSWORD=s3cret","EMPTY=","OTHER_TOKEN=nope"]}}`))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	var d net.Dialer
	return newClient(func(ctx context.Context, _, _ string) (net.Conn, error) {
		return d.DialContext(ctx, "tcp", srv.Listener.Addr().String())
	}), fe
}

func TestExecSplitsStreamsReportsTheExitCodeAndSendsNoTTY(t *testing.T) {
	c, fe := newExecEngine(t, 3, false)
	var out bytes.Buffer
	res, err := c.Exec(context.Background(), "db", ExecOptions{Cmd: []string{"pg_dumpall"}, Env: []string{"PGPASSWORD=x"}, Stdout: &out})
	if err != nil {
		t.Fatal(err)
	}
	if out.String() != "hello world" || res.Stderr != "warning" || res.ExitCode != 3 {
		t.Errorf("out %q res %+v", out.String(), res)
	}
	if fe.created["Tty"] != false || fe.created["AttachStdin"] != false || fe.created["AttachStdout"] != true {
		t.Errorf("exec body %+v", fe.created)
	}
	if env, _ := fe.created["Env"].([]any); len(env) != 1 || env[0] != "PGPASSWORD=x" {
		t.Errorf("env %+v", fe.created["Env"])
	}
	_, err = c.Exec(context.Background(), "gone", ExecOptions{Cmd: []string{"x"}})
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != 404 {
		t.Errorf("missing container: %v", err)
	}
}

func TestExecSendsStdinAndClosesIt(t *testing.T) {
	c, fe := newExecEngine(t, 0, true)
	if _, err := c.Exec(context.Background(), "db", ExecOptions{Cmd: []string{"psql"}, Stdin: strings.NewReader("SELECT 1;\n")}); err != nil {
		t.Fatal(err)
	}
	fe.mu.Lock()
	defer fe.mu.Unlock()
	if fe.stdin.String() != "SELECT 1;\n" || fe.created["AttachStdin"] != true {
		t.Errorf("stdin %q body %+v", fe.stdin.String(), fe.created)
	}
}

func TestEnvValuesReturnsOnlyTheNamesAskedFor(t *testing.T) {
	c, _ := newExecEngine(t, 0, false)
	got, err := c.EnvValues(context.Background(), "db", "POSTGRES_USER", "POSTGRES_PASSWORD", "EMPTY", "MISSING")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got["POSTGRES_USER"] != "immich" || got["POSTGRES_PASSWORD"] != "s3cret" {
		t.Errorf("env %v", got)
	}
}
