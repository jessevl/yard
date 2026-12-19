// @file control_test.go
// @description Tests that actions on the example box change what it reports, and that its fake shell answers.
package fakehost

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"yard/internal/docker"
	"yard/internal/hostexec"
)

func stateOf(t *testing.T, d *Docker, name string) string {
	t.Helper()
	cs, err := d.Containers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cs {
		if c.Name() == name {
			return c.State
		}
	}
	return "missing"
}

func TestStopStartRestartChangeState(t *testing.T) {
	ctx := context.Background()
	d := New(fixed, hostexec.Options{}).Docker
	const name = "drift-drift-1"
	if got := stateOf(t, d, name); got != "running" {
		t.Fatalf("before: %s", got)
	}
	if err := d.StopContainer(ctx, name, 0); err != nil {
		t.Fatal(err)
	}
	if got := stateOf(t, d, name); got != "exited" {
		t.Fatalf("after stop: %s", got)
	}
	det, _ := d.Inspect(ctx, name)
	if det.State.Running {
		t.Fatal("inspect still says running")
	}
	if err := d.StopContainer(ctx, name, 0); err != nil {
		t.Fatalf("stopping a stopped container must succeed: %v", err)
	}
	if err := d.StartContainer(ctx, name); err != nil {
		t.Fatal(err)
	}
	if got := stateOf(t, d, name); got != "running" {
		t.Fatalf("after start: %s", got)
	}
	if err := d.RestartContainer(ctx, name, 0); err != nil {
		t.Fatal(err)
	}
	if err := d.StartContainer(ctx, "nope"); !errors.Is(err, docker.ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
}

func TestRemoveNeedsStopOrForce(t *testing.T) {
	ctx := context.Background()
	d := New(fixed, hostexec.Options{}).Docker
	const name = "drift-drift-1"
	var apiErr *docker.APIError
	if err := d.RemoveContainer(ctx, name, docker.RemoveOptions{}); !errors.As(err, &apiErr) || apiErr.Status != 409 {
		t.Fatalf("removing a running container: %v", err)
	}
	if err := d.RemoveContainer(ctx, name, docker.RemoveOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	if got := stateOf(t, d, name); got != "missing" {
		t.Fatalf("after remove: %s", got)
	}
}

func TestCreateThenStart(t *testing.T) {
	ctx := context.Background()
	d := New(fixed, hostexec.Options{}).Docker
	id, err := d.CreateContainer(ctx, docker.CreateSpec{Name: "helper", Image: "alpine:3.20"})
	if err != nil || id == "" {
		t.Fatalf("id=%q err=%v", id, err)
	}
	if got := stateOf(t, d, "helper"); got != "created" {
		t.Fatalf("after create: %s", got)
	}
	if _, err := d.CreateContainer(ctx, docker.CreateSpec{Name: "helper", Image: "alpine"}); err == nil {
		t.Fatal("duplicate name accepted")
	}
	if err := d.StartContainer(ctx, "helper"); err != nil {
		t.Fatal(err)
	}
	if got := stateOf(t, d, "helper"); got != "running" {
		t.Fatalf("after start: %s", got)
	}
}

func TestExecShell(t *testing.T) {
	ctx := context.Background()
	d := New(fixed, hostexec.Options{}).Docker
	if _, err := d.ExecCreate(ctx, "speedtest-tracker-speedtest-tracker-1", docker.ExecConfig{Cmd: []string{"/bin/sh"}}); err == nil {
		t.Fatal("exec in a stopped container accepted")
	}
	id, err := d.ExecCreate(ctx, "drift-drift-1", docker.ExecConfig{Cmd: []string{"/bin/sh"}})
	if err != nil {
		t.Fatal(err)
	}
	s, err := d.ExecAttach(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.ExecResize(ctx, id, 30, 100); err != nil {
		t.Fatal(err)
	}
	if r, c, _ := d.ExecSize(id); r != 30 || c != 100 {
		t.Fatalf("size %d x %d", r, c)
	}
	readUntil := func(want string) string {
		t.Helper()
		var got strings.Builder
		buf := make([]byte, 256)
		deadline := time.AfterFunc(5*time.Second, func() { s.Close() })
		defer deadline.Stop()
		for !strings.Contains(got.String(), want) {
			n, err := s.Read(buf)
			got.Write(buf[:n])
			if err != nil {
				t.Fatalf("waiting for %q, got %q: %v", want, got.String(), err)
			}
		}
		return got.String()
	}
	readUntil("/ # ")
	_, _ = s.Write([]byte("echo hi\r"))
	readUntil("hi\r\n/ # ")
	_, _ = s.Write([]byte("exit\r"))
	if _, err := io.ReadAll(s); err != nil {
		t.Fatal(err)
	}
	info, _ := d.ExecInspect(ctx, id)
	if info.Running {
		t.Fatal("exec still running after exit")
	}
}
