// @file compose_test.go
// @description Tests compose grouping: Yard's apps, unmanaged compose projects and standalone containers.
package docker

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestGroupFixture(t *testing.T) {
	var cs []Container
	if err := json.Unmarshal(fixture(t, "containers.json"), &cs); err != nil {
		t.Fatal(err)
	}
	g := Group(cs)
	golden(t, "group-containers", summarizeGroups(g))

	managed := g.Managed()
	if len(managed) != 2 || managed[0].Slug() != "immich" || managed[1].Slug() != "paperless" {
		t.Fatalf("managed = %+v", managed)
	}
	if un := g.Unmanaged(); len(un) != 1 || un[0].Name != "portainer" || un[0].Slug() != "" || un[0].ConfigFiles[0] != "/home/jelle/portainer/docker-compose.yml" {
		t.Fatalf("unmanaged = %+v", un)
	}
	if len(g.Standalone) != 1 || g.Standalone[0].Name() != "watchtower" {
		t.Fatalf("standalone = %+v", g.Standalone)
	}
}

// summarizeGroups keeps the golden file readable: project names, flags and container names only.
func summarizeGroups(g Groups) any {
	type proj struct {
		Name       string   `json:"name"`
		Managed    bool     `json:"managed"`
		WorkingDir string   `json:"workingDir"`
		Containers []string `json:"containers"`
	}
	out := struct {
		Projects   []proj   `json:"projects"`
		Standalone []string `json:"standalone"`
	}{}
	for _, p := range g.Projects {
		pp := proj{Name: p.Name, Managed: p.Managed, WorkingDir: p.WorkingDir}
		for _, c := range p.Containers {
			pp.Containers = append(pp.Containers, c.Name())
		}
		out.Projects = append(out.Projects, pp)
	}
	for _, c := range g.Standalone {
		out.Standalone = append(out.Standalone, c.Name())
	}
	return out
}

func TestIsManagedDir(t *testing.T) {
	for dir, want := range map[string]bool{
		"/srv/yard/apps/immich":       true,
		"/srv/yard/apps/immich/":      true,
		"/srv/yard/apps/a/../immich":  true,
		"/srv/yard/apps":              false,
		"/srv/yard/apps/":             false,
		"/srv/yard/apps/immich/sub":   false, // Yard never deploys from a subdirectory
		"/srv/yard/apps/../etc":       false,
		"/srv/yard/appsx/immich":      false,
		"/home/jelle/portainer":       false,
		"srv/yard/apps/immich":        false, // compose always records an absolute path
		"":                            false,
		"/srv/yard/apps/immich/../..": false,
	} {
		if got := IsManagedDir(dir); got != want {
			t.Errorf("IsManagedDir(%q) = %v, want %v", dir, got, want)
		}
	}
}

func TestGroupOrdersServicesAndKeepsOneoffs(t *testing.T) {
	mk := func(name, service, oneoff string) Container {
		return Container{Names: []string{"/" + name}, Labels: map[string]string{
			LabelProject: "drift", LabelWorkingDir: "/srv/yard/apps/drift", LabelService: service, LabelOneoff: oneoff,
		}}
	}
	g := Group([]Container{mk("drift-redis-1", "redis", "False"), mk("drift-drift-run-1a2b", "drift", "True"), mk("drift-drift-1", "drift", "False")})
	if len(g.Projects) != 1 || !g.Projects[0].Managed {
		t.Fatalf("projects = %+v", g.Projects)
	}
	var names []string
	for _, c := range g.Projects[0].Containers {
		names = append(names, c.Name())
	}
	if len(names) != 3 || names[0] != "drift-drift-1" || names[1] != "drift-drift-run-1a2b" || names[2] != "drift-redis-1" {
		t.Fatalf("order = %v", names)
	}
}

func TestImageRefUsesPinLabelOnlyForBareIDs(t *testing.T) {
	id := "sha256:" + strings.Repeat("a", 64)
	labels := map[string]string{LabelImageRef: "ghcr.io/x/web:v1.2.3"}
	if got := ImageRef(id, labels); got != "ghcr.io/x/web:v1.2.3" {
		t.Errorf("ID with label = %q", got)
	}
	if got := ImageRef("ghcr.io/x/web:v2", labels); got != "ghcr.io/x/web:v2" {
		t.Errorf("tagged image must win, got %q", got)
	}
	if got := ImageRef(id, nil); got != id {
		t.Errorf("ID without label = %q", got)
	}
}
