// @file linked_test.go
// @description An app adopted by link (record in the apps collection, working directory outside /srv/yard/apps, project name different from the slug) is found by the update check and updated with its real project name and directory.
package updates

import (
	"os"
	"path/filepath"
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/docker"
	"yard/internal/jobs"
)

func TestLinkedAppIsCheckedAndUpdatedWithItsOwnProjectAndDirectory(t *testing.T) {
	h := newFlowHarness(t)
	linked := t.TempDir() // outside the apps directory
	if err := os.WriteFile(filepath.Join(linked, "docker-compose.yaml"), []byte("services: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c := ctr("stack", "web", "nginx:1", oldServer, "running", "healthy")
	c.Labels[docker.LabelWorkingDir] = linked
	c.Labels[docker.LabelConfigFiles] = filepath.Join(linked, "docker-compose.yaml")
	h.eng.mu.Lock()
	h.eng.containers = append(h.eng.containers, c)
	h.eng.mu.Unlock()

	col, err := h.app.FindCachedCollectionByNameOrId(AppsCollection)
	if err != nil {
		t.Fatal(err)
	}
	r := core.NewRecord(col)
	r.Set("name", "Photos")
	r.Set("slug", "photos")
	r.Set("source", "adopted")
	r.Set("state", "deployed")
	r.Set("project", "stack")
	r.Set("dir", linked)
	if err := h.app.Save(r); err != nil {
		t.Fatal(err)
	}

	ps, err := h.up.o.Checker.projects(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if svcs := ps["photos"]; len(svcs) != 1 || svcs[0].name != "web" {
		t.Fatalf("projects = %v", ps)
	}

	argv := func(extra ...string) []string {
		return append([]string{"compose", "-p", "stack", "--project-directory", linked}, extra...)
	}
	h.fake.On(ok(), "docker", argv("pull")...)
	j, err := h.up.StartUpdateWith(who(), "photos", LimitUpdate)
	if err != nil {
		t.Fatal(err)
	}
	if v := h.wait(j); v.Status != jobs.Succeeded {
		t.Fatalf("job = %+v", v)
	}
	if got := h.commands(); len(got) != 1 || !argvEq(got[0], argv("pull")) {
		t.Fatalf("commands = %v", got)
	}
}
