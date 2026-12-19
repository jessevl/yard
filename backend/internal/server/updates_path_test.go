// @file updates_path_test.go
// @description The example box resolves Yard's own folders under its scratch root, never under the owner's real /srv/yard; a real host keeps the production path.
package server

import (
	"strings"
	"testing"

	"yard/internal/docker"
	"yard/internal/host"
	"yard/internal/hostfs"
)

func TestFakeFilePathStaysOutOfSrvYard(t *testing.T) {
	root := t.TempDir()
	fsys, err := hostfs.New(hostfs.Options{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	fp := fakeFilePath(&host.Host{Fake: true, FS: fsys})
	if fp == nil {
		t.Fatal("the example box needs a path mapper")
	}
	for _, p := range []string{docker.AppsDir, docker.AppsDir + "/drift/compose.yml", docker.AppsDir + "/drift/yard.pin.yml", "/srv/yard/registries", "/srv/yard/apps/new/.env"} {
		got := fp(p)
		if strings.HasPrefix(got, "/srv/yard") || !strings.HasPrefix(got, root) {
			t.Errorf("%s resolves to %s, outside the example box's root", p, got)
		}
	}
}

func TestRealHostKeepsProductionPaths(t *testing.T) {
	if fakeFilePath(&host.Host{}) != nil {
		t.Fatal("a real host opens host paths as they are")
	}
	if docker.AppsDir != "/srv/yard/apps" {
		t.Fatalf("AppsDir = %s", docker.AppsDir)
	}
}
