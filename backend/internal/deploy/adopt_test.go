// @file adopt_test.go
// @description Tests of adoption: copy and link, the cases that must be refused, and that nothing is restarted.
package deploy

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"yard/internal/docker"
)

const portainerCompose = `services:
  portainer:
    image: portainer/portainer-ce:2.21.4
    ports:
      - "9000:9000"
    environment:
      ADMIN_PASSWORD: ${ADMIN_PASSWORD}
    labels:
      yard.name: Portainer
`

// putHost writes a file into the fake host root.
func (h *harness) putHost(t *testing.T, p, content string) {
	t.Helper()
	full := h.hostPath(p)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (h *harness) unmanaged(project, dir, file string) {
	h.engine.containers = append(h.engine.containers, docker.Container{
		ID: project + "-1", Names: []string{"/" + project + "-" + project + "-1"}, State: "running",
		Labels: map[string]string{
			docker.LabelProject: project, docker.LabelService: project, docker.LabelWorkingDir: dir, docker.LabelConfigFiles: file,
		},
	})
}

func TestAdoptByCopyRestartsNothing(t *testing.T) {
	h := newHarness(t)
	h.putHost(t, "/home/jelle/portainer/docker-compose.yml", portainerCompose)
	h.putHost(t, "/home/jelle/portainer/.env", "ADMIN_PASSWORD=correct-horse-battery\n")
	h.unmanaged("portainer", "/home/jelle/portainer", "/home/jelle/portainer/docker-compose.yml")

	out := h.as(t, "POST", "/api/yard/apps/adopt", map[string]any{"project": "portainer"}, http.StatusCreated)
	app := out["app"].(map[string]any)
	if app["source"] != "adopted" || app["slug"] != "portainer" || app["name"] != "Portainer" || app["project"] != "portainer" || app["dir"] != "/srv/yard/apps/portainer" {
		t.Errorf("app = %v", app)
	}
	if len(h.exec.Calls()) != 0 {
		t.Errorf("adoption ran commands: %v", h.argv())
	}
	if h.readHost(t, "/srv/yard/apps/portainer/compose.yml") != portainerCompose {
		t.Error("compose file not copied as is")
	}
	if !strings.Contains(h.readHost(t, "/srv/yard/apps/portainer/.env"), "ADMIN_PASSWORD=correct-horse-battery") {
		t.Error(".env not copied")
	}
	if !h.hostExists("/home/jelle/portainer/docker-compose.yml") {
		t.Error("the original must stay")
	}
	rec, _ := h.svc.find("portainer")
	if s := rec.GetString("secrets"); !strings.Contains(s, "ADMIN_PASSWORD") || strings.Contains(s, "correct-horse") {
		t.Errorf("secrets = %s", s)
	}
	if len(h.routes.deployed) != 1 || h.routes.deployed[0].Source != SourceAdopted {
		t.Errorf("route hook = %+v", h.routes.deployed)
	}

	// Redeploying it afterwards keeps the original project name, so Docker sees the same project.
	h.answerOK("portainer", "/srv/yard/apps/portainer")
	edit := h.as(t, "PUT", "/api/yard/apps/portainer/compose", map[string]any{"compose": portainerCompose, "env": []map[string]any{{"name": "ADMIN_PASSWORD", "secret": true, "masked": true}}}, http.StatusAccepted)
	h.await(t, edit)
	if got := h.argv(); len(got) != 1 || got[0][2] != "-p" || got[0][3] != "portainer" {
		t.Errorf("commands = %v", got)
	}
	// And adopting again is refused.
	h.as(t, "POST", "/api/yard/apps/adopt", map[string]any{"project": "portainer", "slug": "other"}, http.StatusConflict)
}

func TestAdoptCopyRefusesProjectsThatNeedTheirDirectory(t *testing.T) {
	h := newHarness(t)
	withData := "services:\n  app:\n    image: nginx:1\n    volumes:\n      - ./data:/data\n"
	h.putHost(t, "/home/jelle/notes/compose.yml", withData)
	h.unmanaged("notes", "/home/jelle/notes", "/home/jelle/notes/compose.yml")
	out := h.as(t, "POST", "/api/yard/apps/adopt", map[string]any{"project": "notes"}, http.StatusUnprocessableEntity)
	if !strings.Contains(out["message"].(string), "link") {
		t.Errorf("message = %v", out["message"])
	}

	withEnvFile := "services:\n  app:\n    image: nginx:1\n    env_file: [app.env]\n"
	h.putHost(t, "/home/jelle/envy/compose.yml", withEnvFile)
	h.unmanaged("envy", "/home/jelle/envy", "/home/jelle/envy/compose.yml")
	out = h.as(t, "POST", "/api/yard/apps/adopt", map[string]any{"project": "envy"}, http.StatusUnprocessableEntity)
	if !strings.Contains(out["message"].(string), "app.env") {
		t.Errorf("message = %v", out["message"])
	}
	if h.hostExists("/srv/yard/apps/notes") || h.hostExists("/srv/yard/apps/envy") {
		t.Error("a refused adoption wrote files")
	}
}

func TestAdoptByLink(t *testing.T) {
	if err := os.Symlink(t.TempDir(), filepath.Join(t.TempDir(), "probe")); err != nil {
		t.Skipf("symlinks unavailable here: %v", err)
	}
	h := newHarness(t)
	withData := "services:\n  app:\n    image: nginx:1.27\n    volumes:\n      - ./data:/data\n"
	h.putHost(t, "/srv/yard/legacy/notes/compose.yml", withData)
	h.unmanaged("notes", "/srv/yard/legacy/notes", "/srv/yard/legacy/notes/compose.yml")

	// Not reachable at that path from inside the container: refused.
	h.as(t, "POST", "/api/yard/apps/adopt", map[string]any{"project": "notes", "mode": "link"}, http.StatusUnprocessableEntity)

	h.visible["/srv/yard/legacy/notes"] = true
	out := h.as(t, "POST", "/api/yard/apps/adopt", map[string]any{"project": "notes", "mode": "link"}, http.StatusCreated)
	if out["app"].(map[string]any)["dir"] != "/srv/yard/legacy/notes" {
		t.Errorf("app = %v", out["app"])
	}
	fi, err := os.Lstat(h.hostPath("/srv/yard/apps/notes"))
	if err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Skipf("symlinks unavailable here: %v", err)
	}

	// Edits go to the original directory, and compose runs there, with the project's own name.
	h.answerOK("notes", "/srv/yard/legacy/notes")
	edit := h.as(t, "PUT", "/api/yard/apps/notes/compose", map[string]any{"compose": strings.Replace(withData, "1.27", "1.28", 1), "env": []map[string]any{}}, http.StatusAccepted)
	h.await(t, edit)
	if !strings.Contains(h.readHost(t, "/srv/yard/legacy/notes/compose.yml"), "1.28") {
		t.Error("edit did not reach the linked directory")
	}

	// Removing an adopted app with its data removes the link and never the directory.
	h.await(t, h.as(t, "DELETE", "/api/yard/apps/notes", map[string]any{"deleteData": true, "confirm": "notes"}, http.StatusAccepted))
	if h.hostExists("/srv/yard/apps/notes") || !h.hostExists("/srv/yard/legacy/notes/compose.yml") {
		t.Error("removal must delete the link only")
	}
}

func TestAdoptRefusals(t *testing.T) {
	h := newHarness(t)
	h.as(t, "POST", "/api/yard/apps/adopt", map[string]any{"project": "ghost"}, http.StatusNotFound)
	h.as(t, "POST", "/api/yard/apps/adopt", map[string]any{"project": "ghost", "mode": "move"}, http.StatusUnprocessableEntity)
	// Yard's own containers are never adopted.
	h.engine.containers = append(h.engine.containers, docker.Container{
		ID: "y", Names: []string{"/yard-proxy"}, State: "running",
		Labels: map[string]string{docker.LabelProject: "proxy", docker.LabelWorkingDir: "/opt/proxy", docker.LabelConfigFiles: "/opt/proxy/compose.yml", "yard.run.schema": "1"},
	})
	h.as(t, "POST", "/api/yard/apps/adopt", map[string]any{"project": "proxy"}, http.StatusUnprocessableEntity)
	// Two compose files cannot be copied as one.
	h.unmanaged("multi", "/opt/multi", "/opt/multi/compose.yml,/opt/multi/override.yml")
	h.as(t, "POST", "/api/yard/apps/adopt", map[string]any{"project": "multi"}, http.StatusUnprocessableEntity)
	// A project already managed under /srv/yard/apps is not unmanaged.
	h.engine.containers = append(h.engine.containers, runningWithPort("drift", "drift-1", 8090))
	h.as(t, "POST", "/api/yard/apps/adopt", map[string]any{"project": "drift"}, http.StatusNotFound)
}
