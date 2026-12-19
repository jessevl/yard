// @file control_test.go
// @description Tests the writing calls of the Engine client against an httptest engine: exact method, path and query, 304 handling, error mapping, and the upgraded exec stream.
package docker

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestStartStopRestartRequests(t *testing.T) {
	var got []string
	h := func(status int) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			got = append(got, r.Method+" "+r.URL.RequestURI())
			w.WriteHeader(status)
		}
	}
	c, _ := newTestClient(t, map[string]http.HandlerFunc{
		"/v1.44/containers/abc/start":   h(http.StatusNoContent),
		"/v1.44/containers/abc/stop":    h(http.StatusNotModified), // already stopped is success
		"/v1.44/containers/abc/restart": h(http.StatusNoContent),
	})
	ctx := t.Context()
	if err := c.StartContainer(ctx, "abc"); err != nil {
		t.Fatal(err)
	}
	if err := c.StopContainer(ctx, "abc", 20*time.Second); err != nil {
		t.Fatalf("stop on an already stopped container: %v", err)
	}
	if err := c.RestartContainer(ctx, "abc", 0); err != nil {
		t.Fatal(err)
	}
	want := []string{"POST /v1.44/containers/abc/start", "POST /v1.44/containers/abc/stop?t=20", "POST /v1.44/containers/abc/restart"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("requests = %v, want %v", got, want)
	}
}

func TestControlErrorsMapToNotFound(t *testing.T) {
	c, _ := newTestClient(t, nil) // every path answers 404
	err := c.StartContainer(t.Context(), "nope")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestRemoveContainerFlags(t *testing.T) {
	var method, uri string
	c, _ := newTestClient(t, map[string]http.HandlerFunc{
		"/v1.44/containers/abc": func(w http.ResponseWriter, r *http.Request) {
			method, uri = r.Method, r.URL.RequestURI()
			w.WriteHeader(http.StatusNoContent)
		},
	})
	if err := c.RemoveContainer(t.Context(), "abc", RemoveOptions{Force: true, Volumes: true}); err != nil {
		t.Fatal(err)
	}
	if method != http.MethodDelete || uri != "/v1.44/containers/abc?force=1&v=1" {
		t.Fatalf("got %s %s", method, uri)
	}
}

func TestCreateContainerBody(t *testing.T) {
	var uri string
	var body map[string]any
	c, _ := newTestClient(t, map[string]http.HandlerFunc{
		"/v1.44/containers/create": func(w http.ResponseWriter, r *http.Request) {
			uri = r.URL.RequestURI()
			_ = json.NewDecoder(r.Body).Decode(&body)
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"Id":"deadbeef","Warnings":[]}`))
		},
	})
	id, err := c.CreateContainer(t.Context(), CreateSpec{
		Name: "yard-helper", Image: "alpine:3.20", Cmd: []string{"true"}, Labels: map[string]string{"yard.run.schema": "1"},
		HostConfig: CreateHostConfig{Binds: []string{"/srv/yard/apps/x:/data:ro"}, RestartPolicy: RestartPolicy{Name: "no"}, AutoRemove: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if id != "deadbeef" || uri != "/v1.44/containers/create?name=yard-helper" {
		t.Fatalf("id=%q uri=%q", id, uri)
	}
	if body["Image"] != "alpine:3.20" {
		t.Fatalf("body = %v", body)
	}
	if _, has := body["Name"]; has {
		t.Fatal("the name goes in the query, not the body")
	}
	hc := body["HostConfig"].(map[string]any)
	if hc["AutoRemove"] != true || hc["Binds"].([]any)[0] != "/srv/yard/apps/x:/data:ro" {
		t.Fatalf("hostconfig = %v", hc)
	}
}

func TestExecCreateAndResizeAndInspect(t *testing.T) {
	var created map[string]any
	var resize string
	c, _ := newTestClient(t, map[string]http.HandlerFunc{
		"/v1.44/containers/web/exec": func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewDecoder(r.Body).Decode(&created)
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"Id":"e1"}`))
		},
		"/v1.44/exec/e1/resize": func(w http.ResponseWriter, r *http.Request) {
			resize = r.URL.RawQuery
			w.WriteHeader(http.StatusOK)
		},
		"/v1.44/exec/e1/json": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"ID":"e1","Running":false,"ExitCode":3,"Pid":0}`))
		},
	})
	ctx := t.Context()
	id, err := c.ExecCreate(ctx, "web", ExecConfig{Cmd: []string{"/bin/sh"}, Env: []string{"TERM=xterm-256color"}})
	if err != nil || id != "e1" {
		t.Fatalf("id=%q err=%v", id, err)
	}
	if created["Tty"] != true || created["AttachStdin"] != true || created["Cmd"].([]any)[0] != "/bin/sh" {
		t.Fatalf("exec body = %v", created)
	}
	if err := c.ExecResize(ctx, "e1", 24, 80); err != nil || resize != "h=24&w=80" {
		t.Fatalf("resize %q err=%v", resize, err)
	}
	info, err := c.ExecInspect(ctx, "e1")
	if err != nil || info.Running || info.ExitCode != 3 {
		t.Fatalf("info=%+v err=%v", info, err)
	}
}

func TestExecAttachUpgradesToRawStream(t *testing.T) {
	c, _ := newTestClient(t, map[string]http.HandlerFunc{
		"/v1.44/exec/e1/start": func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Upgrade") != "tcp" {
				t.Errorf("Upgrade header = %q", r.Header.Get("Upgrade"))
			}
			_, _ = io.Copy(io.Discard, r.Body) // the request body is not part of the raw stream
			conn, rw, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			defer conn.Close()
			_, _ = rw.WriteString("HTTP/1.1 101 UPGRADED\r\nContent-Type: application/vnd.docker.raw-stream\r\nConnection: Upgrade\r\nUpgrade: tcp\r\n\r\n")
			_, _ = rw.WriteString("$ ")
			_ = rw.Flush()
			// Echo whatever the terminal sends, uppercased, until the client closes.
			buf := make([]byte, 64)
			for {
				n, err := rw.Read(buf)
				if err != nil {
					return
				}
				_, _ = rw.WriteString(strings.ToUpper(string(buf[:n])))
				_ = rw.Flush()
			}
		},
	})
	s, err := c.ExecAttach(t.Context(), "e1")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	buf := make([]byte, 2)
	if _, err := io.ReadFull(s, buf); err != nil || string(buf) != "$ " {
		t.Fatalf("prompt %q err=%v", buf, err)
	}
	if _, err := s.Write([]byte("ls")); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(s, buf); err != nil || string(buf) != "LS" {
		t.Fatalf("echo %q err=%v", buf, err)
	}
}

func TestExecAttachRefusedWithoutUpgrade(t *testing.T) {
	c, _ := newTestClient(t, map[string]http.HandlerFunc{
		"/v1.44/exec/e1/start": func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) },
	})
	if _, err := c.ExecAttach(t.Context(), "e1"); err == nil {
		t.Fatal("a plain 200 must not be taken for a terminal")
	}
}
