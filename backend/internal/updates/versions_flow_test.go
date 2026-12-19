// @file versions_flow_test.go
// @description Version moves through the update flow: the compose file's tag line is the only thing edited, a healthy update keeps it, an unhealthy one and a manual rollback put the old tag back with the old images, and a file Yard cannot edit stops the update before anything changes.
package updates

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"yard/internal/compose"
	"yard/internal/docker"
	"yard/internal/hostexec"
	"yard/internal/jobs"
	"yard/internal/notify"
)

const (
	oldTag   = "ghcr.io/immich-app/immich-server:1.0.0"
	newTag   = "ghcr.io/immich-app/immich-server:1.2.0"
	fileOld  = "# my stack\nservices:\n  server:\n    image: ghcr.io/immich-app/immich-server:1.0.0 # keep this comment\n    restart: always\n  database:\n    image: postgres:16\n"
	fileNew  = "# my stack\nservices:\n  server:\n    image: ghcr.io/immich-app/immich-server:1.2.0 # keep this comment\n    restart: always\n  database:\n    image: postgres:16\n"
	mailFile = "services:\n  server:\n    image: ghcr.io/immich-app/immich-server:${TAG}\n"
)

// versionBox puts the harness's server on a version tag, writes the compose file and stores the check that offers 1.2.0.
func versionBox(t *testing.T, h *flowHarness, composeText string, st ImageStatus) {
	t.Helper()
	if err := os.WriteFile(h.compose(), []byte(composeText), 0o644); err != nil {
		t.Fatal(err)
	}
	h.eng.mu.Lock()
	for i := range h.eng.containers {
		if h.eng.containers[i].Labels[docker.LabelService] == "server" {
			h.eng.containers[i].Image = oldTag
		}
	}
	h.eng.mu.Unlock()
	h.retag(oldTag, oldServer)
	rec, err := h.up.o.Checker.record("immich")
	if err != nil {
		t.Fatal(err)
	}
	st.Service, st.Image = "server", oldTag
	rec.Set("images", []ImageStatus{st})
	rec.Set("available", st.Available)
	if err := h.app.Save(rec); err != nil {
		t.Fatal(err)
	}
}

func minorMove() ImageStatus {
	return ImageStatus{Available: true, Target: "1.2.0", Newer: Newer{Minor: "1.2.0", Major: "2.0.0"}, Major: "2.0.0"}
}

// pullNew simulates the pull of the new tag, recreate its `up`.
func (h *flowHarness) pullNew() {
	h.eng.mu.Lock()
	defer h.eng.mu.Unlock()
	h.eng.images = append(h.eng.images, docker.Image{ID: newServer, RepoTags: []string{newTag}, RepoDigests: []string{"ghcr.io/immich-app/immich-server@" + digest("e")}})
}

func (h *flowHarness) recreateAs(id, image string) {
	h.eng.mu.Lock()
	defer h.eng.mu.Unlock()
	for i := range h.eng.containers {
		if h.eng.containers[i].Labels[docker.LabelService] == "server" {
			h.eng.containers[i].ImageID, h.eng.containers[i].Image = id, image
		}
	}
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestVersionMoveRewritesOnlyTheTagAndKeepsItWhenHealthy(t *testing.T) {
	h := newFlowHarness(t)
	versionBox(t, h, fileOld, minorMove())
	pull, up := h.base("pull"), h.base("up", "-d", "--wait", "--wait-timeout", "300")
	h.fake.On(ok(), "docker", pull...)
	h.fake.On(ok(), "docker", up...)
	atPull := ""
	h.run.onRun = func(c hostexec.Cmd) {
		switch c.Args[len(c.Args)-1] {
		case "pull":
			atPull = readFile(t, h.compose())
			h.pullNew()
		case "300":
			h.recreateAs(newServer, newTag)
		}
	}
	j, err := h.up.StartUpdateWith(who(), "immich", LimitUpdate)
	if err != nil {
		t.Fatal(err)
	}
	if v := h.wait(j); v.Status != jobs.Succeeded {
		t.Fatalf("job = %+v", v)
	}
	if got := h.commands(); len(got) != 2 || !argvEq(got[0], pull) || !argvEq(got[1], up) {
		t.Fatalf("commands = %v", got)
	}
	if atPull != fileNew || readFile(t, h.compose()) != fileNew {
		t.Errorf("the file at pull time / now:\n%s\n%s", atPull, readFile(t, h.compose()))
	}
	if compose.HasPin(h.appDir()) {
		t.Error("an update must not leave a pin")
	}
	vs := h.versions()
	if len(vs) != 1 || vs[0].GetString("result") != "updated" {
		t.Fatalf("history = %+v", vs)
	}
	var to []ImageRef
	_ = vs[0].UnmarshalJSONField("to", &to)
	if to[1].Image != newTag {
		t.Errorf("to = %+v", to)
	}
	if auditCount(t, h.app, "app.update") != 1 || auditCount(t, h.app, "app.image_tag") != 1 {
		t.Error("the update and the tag edit are not both audited")
	}
	if n := h.notes.msgs; len(n) != 1 || !strings.Contains(n[0].Detail, "1.0.0 → 1.2.0") {
		t.Errorf("notifications = %+v", n)
	}
}

func TestUnhealthyVersionMoveRestoresTheFileAndPinsTheOldImages(t *testing.T) {
	h := newFlowHarness(t)
	versionBox(t, h, fileOld, minorMove())
	plain := h.base("up", "-d", "--wait", "--wait-timeout", "300")
	pinned := h.base("-f", h.compose(), "-f", filepath.Join(h.appDir(), PinFile), "up", "-d", "--wait", "--wait-timeout", "300")
	h.fake.On(ok(), "docker", h.base("pull")...)
	h.fake.On(fail("container immich-server-1 is unhealthy"), "docker", plain...)
	h.fake.On(ok(), "docker", pinned...)
	atPinned := ""
	h.run.onRun = func(c hostexec.Cmd) {
		switch {
		case c.Args[len(c.Args)-1] == "pull":
			h.pullNew()
		case argvEq(c.Args, plain):
			h.recreateAs(newServer, newTag)
		case argvEq(c.Args, pinned):
			atPinned = readFile(t, h.compose())
			h.recreateAs(oldServer, oldTag)
		}
	}
	j, _ := h.up.StartUpdateWith(who(), "immich", LimitUpdate)
	if v := h.wait(j); v.Status != jobs.Failed || !strings.Contains(v.Error, "rolled back") {
		t.Fatalf("job = %+v", v)
	}
	if got := h.commands(); len(got) != 3 || !argvEq(got[2], pinned) {
		t.Fatalf("commands = %v", got)
	}
	if atPinned != fileOld || readFile(t, h.compose()) != fileOld {
		t.Errorf("the file was not restored byte for byte:\n%s", readFile(t, h.compose()))
	}
	pin := readFile(t, filepath.Join(h.appDir(), PinFile))
	if !strings.Contains(pin, `image: "`+oldServer+`"`) || !strings.Contains(pin, oldTag) {
		t.Errorf("pin = %s", pin)
	}
	vs := h.versions()
	if len(vs) != 1 || vs[0].GetString("result") != "rolled_back" {
		t.Fatalf("history = %+v", vs)
	}
	var to []ImageRef
	_ = vs[0].UnmarshalJSONField("to", &to)
	if to[1].Image != oldTag || to[1].ImageID != oldServer {
		t.Errorf("after the rollback the box runs %+v", to)
	}
	if len(h.notes.msgs) != 1 || h.notes.msgs[0].Level != notify.LevelWatch {
		t.Errorf("notifications = %+v", h.notes.msgs)
	}
	if auditCount(t, h.app, "app.image_tag") != 2 {
		t.Errorf("tag edits audited = %d, want the edit and the restore", auditCount(t, h.app, "app.image_tag"))
	}
}

func TestManualRollbackPutsTheOldTagBackInTheFile(t *testing.T) {
	h := newFlowHarness(t)
	versionBox(t, h, fileOld, minorMove())
	pull, up := h.base("pull"), h.base("up", "-d", "--wait", "--wait-timeout", "300")
	pinned := h.base("-f", h.compose(), "-f", filepath.Join(h.appDir(), PinFile), "up", "-d", "--wait", "--wait-timeout", "300")
	h.fake.On(ok(), "docker", pull...)
	h.fake.On(ok(), "docker", up...)
	h.fake.On(ok(), "docker", pinned...)
	h.run.onRun = func(c hostexec.Cmd) {
		switch {
		case c.Args[len(c.Args)-1] == "pull":
			h.pullNew()
		case argvEq(c.Args, up):
			h.recreateAs(newServer, newTag)
		case argvEq(c.Args, pinned):
			h.recreateAs(oldServer, oldTag)
		}
	}
	j, _ := h.up.StartUpdateWith(who(), "immich", LimitUpdate)
	if v := h.wait(j); v.Status != jobs.Succeeded {
		t.Fatalf("update = %+v", v)
	}
	if readFile(t, h.compose()) != fileNew {
		t.Fatal("the update did not move the tag")
	}
	id := h.versions()[0].Id
	j, err := h.up.StartRollback(who(), "immich", id, false)
	if err != nil {
		t.Fatal(err)
	}
	if v := h.wait(j); v.Status != jobs.Succeeded {
		t.Fatalf("rollback = %+v", v)
	}
	if got := h.commands(); !argvEq(got[len(got)-1], pinned) {
		t.Fatalf("commands = %v", got)
	}
	if readFile(t, h.compose()) != fileOld {
		t.Errorf("the file after the rollback:\n%s", readFile(t, h.compose()))
	}
	if !compose.HasPin(h.appDir()) {
		t.Error("no pin after the rollback")
	}
}

func TestPullFailureOfAMovePutsTheTagBack(t *testing.T) {
	h := newFlowHarness(t)
	versionBox(t, h, fileOld, minorMove())
	h.fake.On(fail("manifest unknown"), "docker", h.base("pull")...)
	j, _ := h.up.StartUpdateWith(who(), "immich", LimitUpdate)
	if v := h.wait(j); v.Status != jobs.Failed {
		t.Fatalf("job = %+v", v)
	}
	if readFile(t, h.compose()) != fileOld || len(h.commands()) != 1 || len(h.versions()) != 0 {
		t.Errorf("a failed pull left the file %q, %d commands", readFile(t, h.compose()), len(h.commands()))
	}
}

func TestMoveInAFileYardCannotEditStopsBeforeAnythingChanges(t *testing.T) {
	h := newFlowHarness(t)
	versionBox(t, h, mailFile, minorMove())
	j, _ := h.up.StartUpdateWith(who(), "immich", LimitUpdate)
	v := h.wait(j)
	if v.Status != jobs.Failed || !strings.Contains(v.Error, "cannot change the version") {
		t.Fatalf("job = %+v", v)
	}
	if len(h.commands()) != 0 || len(h.backup.calls) != 0 || readFile(t, h.compose()) != mailFile {
		t.Error("something ran or changed before the refusal")
	}
}

func TestMajorOnlyOnRequest(t *testing.T) {
	h := newFlowHarness(t)
	versionBox(t, h, fileOld, ImageStatus{Newer: Newer{Major: "2.0.0"}, Major: "2.0.0"})
	// A normal update plans nothing for a major; the explicit request moves to 2.0.0.
	if ms, err := h.up.planMoves("immich", LimitUpdate); err != nil || len(ms) != 0 {
		t.Errorf("normal moves = %+v, %v", ms, err)
	}
	ms, err := h.up.planMoves("immich", LimitMajor)
	if err != nil || len(ms) != 1 || ms[0].To != "2.0.0" || ms[0].From != oldTag {
		t.Errorf("major moves = %+v, %v", ms, err)
	}
	// With no major to move to the request is refused.
	versionBox(t, h, fileOld, minorMove())
	rec, _ := h.up.o.Checker.record("immich")
	rec.Set("images", []ImageStatus{{Service: "server", Image: oldTag, Available: true, Target: "1.2.0", Newer: Newer{Minor: "1.2.0"}}})
	_ = h.app.Save(rec)
	if _, err := h.up.StartUpdateWith(who(), "immich", LimitMajor); err != ErrNoMajor {
		t.Errorf("no major: %v", err)
	}
}
