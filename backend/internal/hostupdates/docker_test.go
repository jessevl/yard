// @file docker_test.go
// @description Tests the Docker engine update: the exact steps and commands, resuming from a recorded step after Yard restarts, stopping a run that keeps restarting, and what happens when an app or the upgrade fails.
package hostupdates

import (
	"net/http"
	"reflect"
	"strings"
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/types"

	"yard/internal/hostexec"
)

// answerDocker scripts the Docker update's commands; the upgrade rewrites the host's dpkg status to the new version.
func (h *harness) answerDocker() {
	h.exec.On(hostexec.Answer{}, "apt-mark", "unhold", "docker-ce", "docker-ce-cli", "containerd.io")
	h.exec.On(hostexec.Answer{}, "apt-mark", "hold", "docker-ce", "docker-ce-cli", "containerd.io")
	h.exec.On(hostexec.Answer{}, "apt-get", "update")
	// The list is refreshed at the end: nothing is pending any more.
	h.exec.On(hostexec.Answer{Stdout: "docker-ce\ndocker-ce-cli\ncontainerd.io\n"}, "apt-mark", "showhold")
	h.exec.On(hostexec.Answer{}, "apt-get", "-s", "dist-upgrade")
	h.exec.On(hostexec.Answer{}, "apt-get", "-s", "install", "--only-upgrade", "--allow-change-held-packages", "docker-ce", "docker-ce-cli", "containerd.io")
	h.exec.On(hostexec.Answer{}, "systemd-run", hostexec.UpgradeArgs(true)...)
	h.exec.Chain(func(c hostexec.Cmd) (hostexec.Answer, bool) {
		want := hostexec.UpgradeArgs(false, dockerPkgs...)
		if c.Name != "systemd-run" || !reflect.DeepEqual(c.Args, want) {
			return hostexec.Answer{}, false
		}
		h.writeHost("/var/lib/dpkg/status", strings.ReplaceAll(dpkgDebian, "5:27.3.1-1", "5:27.4.0-1"))
		return hostexec.Answer{Stdout: "Setting up docker-ce (5:27.4.0-1~debian.12~bookworm) ...\n"}, true
	})
}

var dockerUpdateCommands = []string{
	"apt-mark unhold docker-ce docker-ce-cli containerd.io",
	"apt-get update",
	"systemd-run " + strings.Join(hostexec.UpgradeArgs(true), " "),
	"systemd-run " + strings.Join(hostexec.UpgradeArgs(false, dockerPkgs...), " "),
	"apt-mark hold docker-ce docker-ce-cli containerd.io",
	"apt-mark showhold",
	"apt-get -s dist-upgrade",
	"apt-get -s install --only-upgrade --allow-change-held-packages docker-ce docker-ce-cli containerd.io",
}

func (h *harness) lastDocker() *core.Record {
	h.t.Helper()
	rec, err := h.svc.lastRun()
	if err != nil || rec == nil {
		h.t.Fatalf("no docker update record: %v", err)
	}
	return rec
}

func TestDockerUpdateStepsInOrder(t *testing.T) {
	h := newHarness(t, "immich", "jellyfin")
	h.answerDocker()
	h.eng.failing = 3 // the engine needs a few polls to come back
	rec := h.call("POST", "/api/yard/host/updates/docker/update", h.admin, "")
	h.ok(http.StatusAccepted, rec)
	h.waitIdle()

	if got := h.lines(); !reflect.DeepEqual(got, dockerUpdateCommands) {
		t.Fatalf("commands:\n%s", strings.Join(got, "\n"))
	}
	want := []string{"stop:jellyfin", "stop:immich", "start:immich", "start:jellyfin"}
	if got := h.apps.log(); !reflect.DeepEqual(got, want) {
		t.Errorf("apps = %v, want %v", got, want)
	}
	r := runOf(h.lastDocker())
	if r.Status != "succeeded" || r.Step != "verified" || r.FromVersion != "5:27.3.1-1~debian.12~bookworm" || r.ToVersion != "5:27.4.0-1~debian.12~bookworm" ||
		!reflect.DeepEqual(r.Apps, []string{"immich", "jellyfin"}) || len(r.Results) != 2 || !r.Results[0].OK {
		t.Errorf("run = %+v", r)
	}
	audits, _ := h.app.FindRecordsByFilter("audit", "action = 'host.docker.update'", "", 5, 0)
	if len(audits) != 1 {
		t.Errorf("%d audit records", len(audits))
	}
	if issues, _ := h.svc.UpdateIssues(); len(issues) != 0 {
		t.Errorf("issues = %+v", issues)
	}
}

func TestDockerUpdateResumesFromTheLastFinishedStep(t *testing.T) {
	h := newHarness(t, "immich", "jellyfin")
	h.answerDocker()
	// Yard went down while the engine restarted during the upgrade: the apps are stopped, the packages unheld.
	for _, a := range []string{"immich", "jellyfin"} {
		h.apps.apps[a].Running, h.apps.apps[a].Healthy = false, false
	}
	col, _ := h.app.FindCollectionByNameOrId(ColDocker)
	rec := core.NewRecord(col)
	rec.Set("status", "running")
	rec.Set("step", "unheld")
	rec.Set("apps", []string{"immich", "jellyfin"})
	rec.Set("attempts", 1)
	rec.Set("fromVersion", "5:27.3.1-1~debian.12~bookworm")
	rec.Set("startedAt", types.NowDateTime())
	if err := h.app.Save(rec); err != nil {
		t.Fatal(err)
	}

	h.svc.Resume(t.Context())
	h.waitIdle()

	// Nothing before the upgrade runs again: no stop, no unhold. The half-finished dpkg run is repaired first.
	if got := h.lines(); !reflect.DeepEqual(got, dockerUpdateCommands[1:]) {
		t.Fatalf("commands:\n%s", strings.Join(got, "\n"))
	}
	if want := []string{"start:immich", "start:jellyfin"}; !reflect.DeepEqual(h.apps.log(), want) {
		t.Errorf("apps = %v", h.apps.log())
	}
	if r := runOf(h.lastDocker()); r.Status != "succeeded" || r.Attempts != 2 {
		t.Errorf("run = %+v", r)
	}
}

func TestDockerUpdateThatKeepsRestartingIsStopped(t *testing.T) {
	h := newHarness(t, "immich")
	h.exec.On(hostexec.Answer{}, "apt-mark", "hold", "docker-ce", "docker-ce-cli", "containerd.io")
	h.apps.apps["immich"].Running, h.apps.apps["immich"].Healthy = false, false
	col, _ := h.app.FindCollectionByNameOrId(ColDocker)
	rec := core.NewRecord(col)
	rec.Set("status", "running")
	rec.Set("step", "unheld")
	rec.Set("apps", []string{"immich"})
	rec.Set("attempts", maxAttempts)
	rec.Set("startedAt", types.NowDateTime())
	if err := h.app.Save(rec); err != nil {
		t.Fatal(err)
	}
	h.svc.Resume(t.Context())
	h.waitIdle()

	r := runOf(h.lastDocker())
	if r.Status != "failed" || !strings.Contains(r.Error, "stopped trying") {
		t.Fatalf("run = %+v", r)
	}
	// The host is put back: packages held, the app started, and no upgrade attempted.
	if got := h.lines(); !reflect.DeepEqual(got, []string{"apt-mark hold docker-ce docker-ce-cli containerd.io"}) {
		t.Errorf("commands = %v", got)
	}
	if !reflect.DeepEqual(h.apps.log(), []string{"start:immich"}) {
		t.Errorf("apps = %v", h.apps.log())
	}
	// No further resume: the record is final.
	h.svc.Resume(t.Context())
	h.waitIdle()
	if len(h.exec.Calls()) != 1 {
		t.Errorf("a finished run was resumed: %v", h.lines())
	}
}

func TestDockerUpdateAppThatDoesNotComeBackIsReportedOnce(t *testing.T) {
	h := newHarness(t, "immich", "paperless")
	h.answerDocker()
	h.apps.unhealthy["paperless"] = true
	j, err := h.svc.StartDockerUpdate("user:ada")
	if err != nil {
		t.Fatal(err)
	}
	if jr := h.wait(j); jr.GetString("status") != "failed" {
		t.Fatalf("job = %s", jr.GetString("status"))
	}
	r := runOf(h.lastDocker())
	if r.Status != "failed" || !strings.Contains(r.Error, "paperless") || r.Results[0].OK != true || r.Results[1].OK {
		t.Fatalf("run = %+v", r)
	}
	// Docker itself was updated and held again.
	if got := h.lines(); !reflect.DeepEqual(got, dockerUpdateCommands) {
		t.Errorf("commands = %v", got)
	}
	issues, err := h.svc.UpdateIssues()
	if err != nil || len(issues) != 1 || issues[0].Key != "docker-update:apps" || issues[0].Detail != "paperless" || issues[0].Level != "failed" {
		t.Fatalf("issues = %+v, %v", issues, err)
	}
	// Restarting Yard does not start the run again.
	h.svc.Resume(t.Context())
	h.waitIdle()
	if len(h.exec.Calls()) != len(dockerUpdateCommands) {
		t.Errorf("a failed run was retried: %v", h.lines())
	}
}

func TestDockerUpgradeFailureHoldsAgainAndStartsTheApps(t *testing.T) {
	h := newHarness(t, "immich")
	h.exec.On(hostexec.Answer{}, "apt-mark", "unhold", "docker-ce", "docker-ce-cli", "containerd.io")
	h.exec.On(hostexec.Answer{}, "apt-mark", "hold", "docker-ce", "docker-ce-cli", "containerd.io")
	h.exec.On(hostexec.Answer{}, "apt-get", "update")
	h.exec.On(hostexec.Answer{}, "systemd-run", hostexec.UpgradeArgs(true)...)
	h.exec.On(hostexec.Answer{ExitCode: 100, Stderr: "E: Unable to fetch some archives"},
		"systemd-run", hostexec.UpgradeArgs(false, dockerPkgs...)...)
	j, _ := h.svc.StartDockerUpdate("user:ada")
	h.wait(j)
	r := runOf(h.lastDocker())
	if r.Status != "failed" || !strings.Contains(r.Error, "Unable to fetch") || r.Step != "unheld" {
		t.Fatalf("run = %+v", r)
	}
	lines := h.lines()
	if last := lines[len(lines)-1]; last != "apt-mark hold docker-ce docker-ce-cli containerd.io" {
		t.Errorf("the packages are not held again: %v", lines)
	}
	if want := []string{"stop:immich", "start:immich"}; !reflect.DeepEqual(h.apps.log(), want) {
		t.Errorf("apps = %v", h.apps.log())
	}
	if issues, _ := h.svc.UpdateIssues(); len(issues) != 1 || issues[0].Key != "docker-update:failed" {
		t.Errorf("issues = %+v", issues)
	}
}

func TestDockerUpdateRefusals(t *testing.T) {
	h := newHarness(t)
	h.writeHost("/var/lib/dpkg/status", "Package: bash\nStatus: install ok installed\nVersion: 5.2\n\n")
	if rec := h.call("POST", "/api/yard/host/updates/docker/update", h.admin, ""); rec.Code != http.StatusConflict {
		t.Errorf("without docker from apt = %d", rec.Code)
	}
	h.writeHost("/var/lib/dpkg/status", dpkgDebian)
	col, _ := h.app.FindCollectionByNameOrId(ColDocker)
	rec := core.NewRecord(col)
	rec.Set("status", "running")
	rec.Set("startedAt", types.NowDateTime())
	if err := h.app.Save(rec); err != nil {
		t.Fatal(err)
	}
	if rec := h.call("POST", "/api/yard/host/updates/docker/update", h.admin, ""); rec.Code != http.StatusConflict {
		t.Errorf("while one runs = %d", rec.Code)
	}
	if len(h.exec.Calls()) != 0 {
		t.Errorf("a refused update ran %v", h.lines())
	}
}

// After the update the stored list must not name the packages just installed, or the page would offer the update again
// until the next daily check.
func TestDockerUpdateRefreshesThePendingList(t *testing.T) {
	h := newHarness(t, "immich")
	h.answerDocker()
	if err := h.svc.update(func(rec *core.Record) {
		rec.Set("docker", []Package{{Name: "docker-ce", Old: "5:27.3.1-1~debian.12~bookworm", New: "5:27.4.0-1~debian.12~bookworm"}})
	}); err != nil {
		t.Fatal(err)
	}
	j, err := h.svc.StartDockerUpdate("user:ada")
	if err != nil {
		t.Fatal(err)
	}
	if jr := h.wait(j); jr.GetString("status") != "succeeded" {
		t.Fatalf("job = %s", jr.GetString("status"))
	}
	st, err := h.svc.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if st.Docker.Available || len(st.Docker.Pending) != 0 {
		t.Fatalf("the update is still offered: %+v", st.Docker)
	}
	if st.CheckedAt == nil {
		t.Error("the list was not re-checked")
	}
}
