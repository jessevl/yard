// @file waiting_test.go
// @description Pure model tests for the "waiting" state: an app that cannot run because a recorded disk is not mounted.
package apps

import (
	"slices"
	"testing"

	"yard/internal/docker"
)

func waitingGroup(guard func([]string) []string, updating bool, cs ...docker.Container) (*group, map[string]enriched) {
	g := &group{slug: "immich", project: "immich", managed: true, kind: "compose", containers: cs, updating: updating, guard: guard}
	return g, map[string]enriched{}
}

func boundContainer(id, state, status, source string) docker.Container {
	c := docker.Container{ID: id, Names: []string{"/" + id}, State: state, Status: status}
	c.Mounts = []docker.Mount{{Type: "bind", Source: source, Destination: "/data"}, {Type: "volume", Name: "v", Source: "/var/lib/docker/volumes/v"}}
	return c
}

func guardFor(disk, mount string) func([]string) []string {
	return func(paths []string) []string {
		for _, p := range paths {
			if len(p) >= len(mount) && p[:len(mount)] == mount {
				return []string{disk}
			}
		}
		return nil
	}
}

func TestAppWaitsForAMissingDisk(t *testing.T) {
	guard := guardFor("data1", "/mnt/data1")
	cases := []struct {
		name     string
		updating bool
		cs       []docker.Container
		want     State
		disks    []string
	}{
		{"failed start", false, []docker.Container{boundContainer("a", "exited", "Exited (128) 3 minutes ago", "/mnt/data1/apps/immich")}, Waiting, []string{"data1"}},
		{"restart policy retrying", false, []docker.Container{boundContainer("a", "restarting", "Restarting (128) 5 seconds ago", "/mnt/data1/x")}, Waiting, []string{"data1"}},
		{"never started", false, []docker.Container{boundContainer("a", "created", "Created", "/mnt/data1/x")}, Waiting, []string{"data1"}},
		{"stopped by a person is not waiting", false, []docker.Container{boundContainer("a", "exited", "Exited (0) 3 minutes ago", "/mnt/data1/x")}, Stopped, nil},
		{"running is running", false, []docker.Container{boundContainer("a", "running", "Up 2 hours", "/mnt/data1/x")}, Running, nil},
		{"failed on another disk is failed", false, []docker.Container{boundContainer("a", "exited", "Exited (1) 3 minutes ago", "/srv/yard/apps/immich")}, Failed, nil},
		{"an update job keeps the app out of waiting", true, []docker.Container{boundContainer("a", "exited", "Exited (128) 3 minutes ago", "/mnt/data1/x")}, Failed, nil},
		{"waiting outranks a failed sibling", false, []docker.Container{
			boundContainer("a", "exited", "Exited (128) 1 minute ago", "/mnt/data1/x"),
			boundContainer("b", "exited", "Exited (1) 1 minute ago", "/srv/yard/apps/immich")}, Waiting, []string{"data1"}},
	}
	for _, c := range cases {
		g, info := waitingGroup(guard, c.updating, c.cs...)
		a := buildApp(g, info)
		if a.State != c.want || !slices.Equal(a.WaitingFor, c.disks) {
			t.Errorf("%s: state %s waitingFor %v, want %s %v", c.name, a.State, a.WaitingFor, c.want, c.disks)
		}
	}
}

func TestNoGuardNoWaiting(t *testing.T) {
	g, info := waitingGroup(nil, false, boundContainer("a", "exited", "Exited (128) 3 minutes ago", "/mnt/data1/x"))
	if a := buildApp(g, info); a.State != Failed || a.WaitingFor != nil {
		t.Errorf("state %s waitingFor %v, want failed", a.State, a.WaitingFor)
	}
}

func TestWaitingNeedsAttention(t *testing.T) {
	if !Waiting.NeedsAttention() {
		t.Error("a waiting app belongs in the Needs attention filter")
	}
}
