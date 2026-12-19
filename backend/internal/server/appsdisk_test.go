// @file appsdisk_test.go
// @description Tests of the adapters behind the box-wide Apps disk: an app's bind mounts are told apart as state and files by the yard.files label of its containers, and the mount table check needs both the host's and the container's view.
package server

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"yard/internal/docker"
)

type listEngine struct {
	docker.Engine
	cs []docker.Container
}

func (l listEngine) Containers(context.Context) ([]docker.Container, error) { return l.cs, nil }

func TestAppMountsTellStateFromFiles(t *testing.T) {
	c := docker.Container{
		ID:    "a",
		Names: []string{"/drift"},
		Labels: map[string]string{
			"com.docker.compose.project": "drift",
			"yard.files":                 " /app/pb_data/storage/ , /other ",
		},
		Mounts: []docker.Mount{
			{Type: "bind", Source: "/srv/yard/apps/drift/data", Destination: "/app/pb_data"},
			{Type: "bind", Source: "/mnt/data1/apps/drift/storage", Destination: "/app/pb_data/storage"},
			{Type: "volume", Name: "v", Source: "/var/lib/docker/volumes/v/_data", Destination: "/v"},
		},
	}
	got, err := dockerAppMounts{listEngine{cs: []docker.Container{c}}}.AppMounts(context.Background())
	if err != nil || len(got) != 1 {
		t.Fatalf("mounts: %+v %v", got, err)
	}
	a := got[0]
	if !reflect.DeepEqual(a.Paths, []string{"/srv/yard/apps/drift/data", "/mnt/data1/apps/drift/storage"}) {
		t.Errorf("paths = %v", a.Paths)
	}
	if !reflect.DeepEqual(a.Files, []string{"/mnt/data1/apps/drift/storage"}) {
		t.Errorf("files = %v", a.Files)
	}
	if !reflect.DeepEqual(a.StatePaths(), []string{"/srv/yard/apps/drift/data"}) {
		t.Errorf("state = %v", a.StatePaths())
	}
}

func TestInMountTable(t *testing.T) {
	dir := t.TempDir()
	table := filepath.Join(dir, "mounts")
	if err := os.WriteFile(table, []byte("/dev/sda1 / ext4 rw 0 0\n/dev/sdb1 /srv/yard/apps ext4 rw 0 0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !inMountTable(table, "/srv/yard/apps") || inMountTable(table, "/srv/yard") || inMountTable(filepath.Join(dir, "missing"), "/") {
		t.Error("mount table lookup is wrong")
	}
}
