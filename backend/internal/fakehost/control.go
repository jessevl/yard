// @file control.go
// @description The example box's writes: start, stop, restart, remove and create change what the box reports, and exec gives a tiny fake shell.
// Used by: internal/apps and internal/terminal handler tests, `make dev`.
//
// State lives in the box's spec list, so the apps list, inspect and stats all agree after an action. Events are not
// emitted for these changes (the box's event stream tells the example box's story); the apps list is derived from
// Containers on every request, so screens still show the new state on their next read.
package fakehost

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"yard/internal/docker"
)

var _ docker.Controller = (*Docker)(nil)

// list returns a copy of the container specs, so callers iterate without holding the lock.
func (d *Docker) list() []spec {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]spec(nil), d.specs...)
}

// down is true for a container that is not running (never started, or stopped).
func (s spec) down() bool { return s.state == "exited" || s.state == "created" }

func (d *Docker) stoppedFor(s spec) time.Time {
	if !s.stopped.IsZero() {
		return s.stopped
	}
	return d.stoppedAt()
}

// change finds a container and lets fn edit it under the lock.
func (d *Docker) change(id string, fn func(*spec) error) error {
	s, err := d.find(id)
	if err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for i := range d.specs {
		if d.specs[i].name == s.name {
			return fn(&d.specs[i])
		}
	}
	return &docker.APIError{Status: http.StatusNotFound, Message: "No such container: " + id}
}

func (d *Docker) up(s *spec) {
	s.state, s.started, s.stopped = "running", d.now(), time.Time{}
}

// StartContainer implements docker.Controller.
func (d *Docker) StartContainer(_ context.Context, id string) error {
	return d.change(id, func(s *spec) error {
		d.up(s)
		return nil
	})
}

// StopContainer implements docker.Controller.
func (d *Docker) StopContainer(_ context.Context, id string, _ time.Duration) error {
	return d.change(id, func(s *spec) error {
		if !s.down() {
			s.state, s.stopped = "exited", d.now()
		}
		return nil
	})
}

// RestartContainer implements docker.Controller.
func (d *Docker) RestartContainer(_ context.Context, id string, _ time.Duration) error {
	return d.change(id, func(s *spec) error {
		d.up(s)
		return nil
	})
}

// RemoveContainer implements docker.Controller.
func (d *Docker) RemoveContainer(_ context.Context, id string, o docker.RemoveOptions) error {
	s, err := d.find(id)
	if err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if !s.down() && !o.Force {
		return &docker.APIError{Status: http.StatusConflict,
			Message: "cannot remove container \"/" + s.name + "\": container is running: stop the container before removing it or force remove"}
	}
	for i := range d.specs {
		if d.specs[i].name == s.name {
			d.specs = append(d.specs[:i:i], d.specs[i+1:]...)
			break
		}
	}
	return nil
}

// CreateContainer implements docker.Controller. The new container is "created" and stopped, as on a real engine.
func (d *Docker) CreateContainer(_ context.Context, c docker.CreateSpec) (string, error) {
	if c.Image == "" {
		return "", &docker.APIError{Status: http.StatusBadRequest, Message: "no image specified"}
	}
	name := strings.TrimPrefix(c.Name, "/")
	if name == "" {
		name = fmt.Sprintf("fake_%d", d.now().UnixNano()%1_000_000)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, s := range d.specs {
		if s.name == name {
			return "", &docker.APIError{Status: http.StatusConflict, Message: "Conflict. The container name \"/" + name + "\" is already in use"}
		}
	}
	network := c.HostConfig.NetworkMode
	if network == "" {
		network = "bridge"
	}
	d.specs = append(d.specs, spec{name: name, image: c.Image, state: "created", network: network, tty: c.Tty, logs: "generic"})
	return hexID("container", name), nil
}

// fakeExec is one prepared exec.
type fakeExec struct {
	container  string
	cfg        docker.ExecConfig
	rows, cols uint
	started    bool
	done       bool
	exit       int
}

type execTable struct {
	mu sync.Mutex
	m  map[string]*fakeExec
	n  int
}

// ExecCreate implements docker.Controller. Only running containers accept an exec.
func (d *Docker) ExecCreate(_ context.Context, container string, e docker.ExecConfig) (string, error) {
	s, err := d.find(container)
	if err != nil {
		return "", err
	}
	if s.state != "running" {
		return "", &docker.APIError{Status: http.StatusConflict, Message: "container " + hexID("container", s.name) + " is not running"}
	}
	if len(e.Cmd) == 0 {
		return "", &docker.APIError{Status: http.StatusBadRequest, Message: "No exec command specified"}
	}
	d.execs.mu.Lock()
	defer d.execs.mu.Unlock()
	if d.execs.m == nil {
		d.execs.m = map[string]*fakeExec{}
	}
	d.execs.n++
	id := hexID("exec", fmt.Sprintf("%s/%d", s.name, d.execs.n))
	d.execs.m[id] = &fakeExec{container: s.name, cfg: e}
	return id, nil
}

func (d *Docker) exec(id string) (*fakeExec, error) {
	d.execs.mu.Lock()
	defer d.execs.mu.Unlock()
	if x, ok := d.execs.m[id]; ok {
		return x, nil
	}
	return nil, &docker.APIError{Status: http.StatusNotFound, Message: "No such exec instance: " + id}
}

// ExecAttach implements docker.Controller: a stream wired to a tiny shell (see shell.go).
func (d *Docker) ExecAttach(_ context.Context, execID string) (docker.ExecStream, error) {
	x, err := d.exec(execID)
	if err != nil {
		return nil, err
	}
	d.execs.mu.Lock()
	if x.started {
		d.execs.mu.Unlock()
		return nil, &docker.APIError{Status: http.StatusConflict, Message: "Exec command already running"}
	}
	x.started = true
	d.execs.mu.Unlock()
	return newShell(x.container, func(code int) {
		d.execs.mu.Lock()
		x.done, x.exit = true, code
		d.execs.mu.Unlock()
	}), nil
}

// ExecResize implements docker.Controller.
func (d *Docker) ExecResize(_ context.Context, execID string, rows, cols uint) error {
	x, err := d.exec(execID)
	if err != nil {
		return err
	}
	d.execs.mu.Lock()
	x.rows, x.cols = rows, cols
	d.execs.mu.Unlock()
	return nil
}

// ExecInspect implements docker.Controller.
func (d *Docker) ExecInspect(_ context.Context, execID string) (docker.ExecInfo, error) {
	x, err := d.exec(execID)
	if err != nil {
		return docker.ExecInfo{}, err
	}
	d.execs.mu.Lock()
	defer d.execs.mu.Unlock()
	return docker.ExecInfo{ID: execID, Running: x.started && !x.done, ExitCode: x.exit}, nil
}

// ExecSize reports the last terminal size set on an exec (rows, cols), for tests of the resize path.
func (d *Docker) ExecSize(execID string) (rows, cols uint, ok bool) {
	x, err := d.exec(execID)
	if err != nil {
		return 0, 0, false
	}
	d.execs.mu.Lock()
	defer d.execs.mu.Unlock()
	return x.rows, x.cols, true
}

var _ io.ReadWriteCloser = (*shell)(nil)

// CreateNetwork implements docker.Controller. Networks other than the example box's own are not tracked: it only answers
// with a stable ID, so a setup that asks twice sees the same one.
func (d *Docker) CreateNetwork(_ context.Context, name string, _ map[string]string) (string, error) {
	return hexID("network", name), nil
}
