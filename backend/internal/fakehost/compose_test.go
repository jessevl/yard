// @file compose_test.go
// @description Tests that the example box's `docker compose up` and `down` follow the project's files: new projects get containers with compose labels (a host-network service on the host network), an edited file adds and removes services, and down removes them.
package fakehost

import (
	"context"
	"errors"
	"io/fs"
	"strings"
	"testing"

	"yard/internal/docker"
	"yard/internal/hostexec"
)

const notesFile = `services:
  web:
    image: ghcr.io/example/notes:1.0
    ports: ["8090:80"]
  db:
    image: postgres:16
`

func composeBox(files map[string]string) (*Box, func(args ...string) (hostexec.Result, error)) {
	b := New(fixed, hostexec.Options{})
	b.UseFiles(func(p string) ([]byte, error) {
		if s, ok := files[p]; ok {
			return []byte(s), nil
		}
		return nil, fs.ErrNotExist
	})
	run := func(args ...string) (hostexec.Result, error) {
		return b.Local.Run(context.Background(), hostexec.Cmd{Name: "docker", Args: append([]string{"compose", "-p", "notes", "--project-directory", "/srv/yard/apps/notes"}, args...)})
	}
	return b, run
}

func projectContainers(t *testing.T, b *Box, project string) map[string]docker.Container {
	t.Helper()
	cs, _ := b.Docker.Containers(context.Background())
	out := map[string]docker.Container{}
	for _, c := range cs {
		if c.Labels[docker.LabelProject] == project {
			out[c.Labels[docker.LabelService]] = c
		}
	}
	return out
}

func TestComposeUpCreatesTheProjectFromItsFile(t *testing.T) {
	b, run := composeBox(map[string]string{"/srv/yard/apps/notes/compose.yml": notesFile})
	if _, err := run("pull"); err != nil {
		t.Fatal(err)
	}
	if _, err := run("up", "-d", "--wait"); err != nil {
		t.Fatal(err)
	}
	got := projectContainers(t, b, "notes")
	web := got["web"]
	if len(got) != 2 || web.State != "running" || web.Image != "ghcr.io/example/notes:1.0" || web.Name() != "notes-web-1" ||
		web.Labels[docker.LabelWorkingDir] != "/srv/yard/apps/notes" || web.Labels[docker.LabelConfigFiles] != "/srv/yard/apps/notes/compose.yml" {
		t.Fatalf("containers = %+v", got)
	}
	var published bool
	for _, p := range web.Ports {
		published = published || (p.PrivatePort == 80 && p.PublicPort == 8090)
	}
	if !published {
		t.Errorf("ports = %+v", web.Ports)
	}
	// A second up changes nothing.
	if _, err := run("up", "-d", "--wait", "--remove-orphans"); err != nil || len(projectContainers(t, b, "notes")) != 2 {
		t.Fatalf("second up: %v", err)
	}
}

func TestComposeUpPutsAHostNetworkServiceOnTheHostNetwork(t *testing.T) {
	file := `services:
  web:
    image: ghcr.io/example/home:1.0.0
    network_mode: host
    labels:
      yard.web-port: "3018"
      yard.network: host
`
	b, run := composeBox(map[string]string{"/srv/yard/apps/notes/compose.yml": file})
	if _, err := run("up", "-d", "--wait"); err != nil {
		t.Fatal(err)
	}
	web := projectContainers(t, b, "notes")["web"]
	if web.HostConfig.NetworkMode != "host" || len(web.Ports) != 0 {
		t.Fatalf("network %q ports %+v", web.HostConfig.NetworkMode, web.Ports)
	}
	for _, ep := range web.NetworkSettings.Networks {
		if ep.IPAddress != "" {
			t.Errorf("a host-network container has no address of its own: %+v", ep)
		}
	}
}

func TestComposeUpFollowsAnEditedFile(t *testing.T) {
	files := map[string]string{"/srv/yard/apps/notes/compose.yml": notesFile, "/srv/yard/apps/notes/.env": "TAG=2\n"}
	b, run := composeBox(files)
	_, _ = run("up", "-d")
	files["/srv/yard/apps/notes/compose.yml"] = "services:\n  web:\n    image: ghcr.io/example/notes:${TAG}\n  cache:\n    image: redis:7\n"
	if _, err := run("up", "-d", "--wait", "--wait-timeout", "60", "--remove-orphans"); err != nil {
		t.Fatal(err)
	}
	got := projectContainers(t, b, "notes")
	if len(got) != 2 || got["web"].Image != "ghcr.io/example/notes:2" || got["cache"].Image != "redis:7" || got["db"].ID != "" {
		t.Errorf("after edit = %+v", got)
	}
	// Without --remove-orphans a dropped service stays, as with the real CLI.
	files["/srv/yard/apps/notes/compose.yml"] = "services:\n  web:\n    image: ghcr.io/example/notes:3\n"
	_, _ = run("up", "-d")
	if got := projectContainers(t, b, "notes"); len(got) != 2 || got["web"].Image != "ghcr.io/example/notes:3" {
		t.Errorf("without orphans = %+v", got)
	}
}

func TestComposeUpFailsOnABadFileAndDownRemoves(t *testing.T) {
	files := map[string]string{"/srv/yard/apps/notes/compose.yml": "services: {}\n"}
	b, run := composeBox(files)
	_, err := run("up", "-d")
	var ee *hostexec.ExitError
	if !errors.As(err, &ee) || !strings.Contains(ee.Stderr, "no services") {
		t.Fatalf("err = %v", err)
	}
	files["/srv/yard/apps/notes/compose.yml"] = notesFile
	_, _ = run("up", "-d")
	if _, err := run("down", "--remove-orphans", "--volumes"); err != nil {
		t.Fatal(err)
	}
	if got := projectContainers(t, b, "notes"); len(got) != 0 {
		t.Errorf("after down = %+v", got)
	}
}

func TestComposeUpWithoutAFileKeepsTheCanvasStory(t *testing.T) {
	b, run := composeBox(nil)
	cmd := hostexec.Cmd{Name: "docker", Args: []string{"compose", "-p", "speedtest", "--project-directory", "/srv/yard/apps/speedtest", "up", "-d"}}
	if _, err := b.Local.Run(context.Background(), cmd); err != nil {
		t.Fatal(err)
	}
	if st := projectContainers(t, b, "speedtest")["speedtest-tracker"]; st.State != "running" {
		t.Errorf("speedtest = %+v", st)
	}
	if _, err := run("up", "-d"); err != nil || len(projectContainers(t, b, "notes")) != 0 {
		t.Errorf("unknown project without a file: %v", err)
	}
}

func TestComposeUpAppliesAnOverrideFile(t *testing.T) {
	b, _ := composeBox(map[string]string{
		"/srv/yard/apps/notes/compose.yml":       notesFile,
		"/srv/yard/apps/notes/yard.rollback.yml": "services:\n  \"web\":\n    image: \"sha256:aaaa\"\n",
	})
	_, err := b.Local.Run(context.Background(), hostexec.Cmd{Name: "docker", Args: []string{"compose", "-p", "notes", "--project-directory", "/srv/yard/apps/notes",
		"-f", "/srv/yard/apps/notes/compose.yml", "-f", "/srv/yard/apps/notes/yard.rollback.yml", "up", "-d", "--wait", "--wait-timeout", "300"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := projectContainers(t, b, "notes"); len(got) != 2 || got["web"].Image != "sha256:aaaa" || got["db"].Image != "postgres:16" {
		t.Errorf("containers = %+v", got)
	}
}
