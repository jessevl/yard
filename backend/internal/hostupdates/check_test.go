// @file check_test.go
// @description Tests the listing, the restart detection, the Docker hold guarantee and the endpoints' access rules, asserting the exact commands sent to the host.
package hostupdates

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"yard/internal/auth"
	"yard/internal/hostexec"
	"yard/internal/jobs"
)

func TestEndpointsNeedAnAdmin(t *testing.T) {
	h := newHarness(t)
	shares := h.user("sam", auth.RoleMember)
	routes := []struct{ method, path, body string }{
		{"GET", "/api/yard/host/updates", ""},
		{"POST", "/api/yard/host/updates/check", ""},
		{"POST", "/api/yard/host/updates/install", ""},
		{"POST", "/api/yard/host/updates/schedule", `{"at":null}`},
		{"GET", "/api/yard/host/updates/settings", ""},
		{"PUT", "/api/yard/host/updates/settings", `{"autoRestart":true}`},
		{"POST", "/api/yard/host/updates/restart", `{"confirm":"restart"}`},
		{"GET", "/api/yard/host/updates/docker", ""},
		{"POST", "/api/yard/host/updates/docker/update", ""},
	}
	for _, r := range routes {
		if got := h.call(r.method, r.path, "", r.body).Code; got != http.StatusUnauthorized {
			t.Errorf("%s %s without sign-in = %d", r.method, r.path, got)
		}
		if got := h.call(r.method, r.path, shares, r.body).Code; got != http.StatusForbidden {
			t.Errorf("%s %s as shares = %d", r.method, r.path, got)
		}
	}
	if len(h.exec.Calls()) != 0 || len(h.apps.log()) != 0 || h.bus.Power() != "" {
		t.Error("a refused request changed the host")
	}
}

func TestCheckStoresTheListAndRestartState(t *testing.T) {
	h := newHarness(t)
	h.exec.On(hostexec.Answer{Stdout: "something-else\n"}, "apt-mark", "showhold")
	h.exec.On(hostexec.Answer{}, "apt-mark", "hold", "docker-ce", "docker-ce-cli", "containerd.io")
	h.exec.On(hostexec.Answer{}, "apt-get", "update")
	h.exec.On(hostexec.Answer{Stdout: string(fixture(t, "debian12-simulate.txt"))}, "apt-get", "-s", "dist-upgrade")
	h.exec.On(hostexec.Answer{Stdout: "Inst docker-ce [5:27.3.1-1~debian.12~bookworm] (5:27.4.0-1~debian.12~bookworm Docker:bookworm/stable [amd64])\n"},
		"apt-get", "-s", "install", "--only-upgrade", "--allow-change-held-packages", "docker-ce", "docker-ce-cli", "containerd.io")
	h.writeHost("/var/lib/dpkg/status", dpkgDebian+"Package: linux-image-6.1.0-27-amd64\nStatus: install ok installed\nVersion: 6.1.115-1\n\n")
	h.writeHost("/run/reboot-required", "*** System restart required ***\n")
	h.writeHost("/run/reboot-required.pkgs", "libc6\nlibc6\nlinux-image-6.1.0-27-amd64\n")

	j, err := h.svc.StartCheck("user:ada")
	if err != nil {
		t.Fatal(err)
	}
	if rec := h.wait(j); rec.GetString("status") != "succeeded" {
		t.Fatalf("job %s: %s\n%s", rec.GetString("status"), rec.GetString("error"), h.log(j))
	}
	want := []string{
		"apt-mark showhold",
		"apt-mark hold docker-ce docker-ce-cli containerd.io",
		"apt-get update",
		"apt-get -s dist-upgrade",
		"apt-get -s install --only-upgrade --allow-change-held-packages docker-ce docker-ce-cli containerd.io",
	}
	if got := h.lines(); !reflect.DeepEqual(got, want) {
		t.Fatalf("commands:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for _, c := range h.exec.Calls() {
		if c.Name == "apt-get" && !reflect.DeepEqual(c.Env, []string{"DEBIAN_FRONTEND=noninteractive"}) {
			t.Errorf("%s ran with env %v", c.Line(), c.Env)
		}
	}

	rec := h.call("GET", "/api/yard/host/updates", h.admin, "")
	h.ok(http.StatusOK, rec)
	var st Status
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if st.CheckedAt == nil || len(st.Packages) != 9 || st.Counts.Security != 7 || st.Counts.Regular != 2 {
		t.Errorf("status = %+v", st.Counts)
	}
	if !st.Restart.Required || st.Restart.Kernel.Running != "6.1.0-25-amd64" || st.Restart.Kernel.Newest != "6.1.0-27-amd64" {
		t.Errorf("restart = %+v", st.Restart)
	}
	if !reflect.DeepEqual(st.Restart.Reasons, []string{"libc6", "linux-image-6.1.0-27-amd64"}) {
		t.Errorf("reasons = %v (each package once)", st.Restart.Reasons)
	}
	if !st.Docker.Installed || st.Docker.Version != "5:27.3.1-1~debian.12~bookworm" || !st.Docker.Available || len(st.Docker.Pending) != 1 {
		t.Errorf("docker = %+v", st.Docker)
	}
	if st.Packages[0].Security != true {
		t.Error("security updates are listed first")
	}
	issues, err := h.svc.UpdateIssues()
	if err != nil || len(issues) != 2 || issues[0].Key != "host-updates:security" || issues[1].Key != "host-updates:restart" {
		t.Errorf("issues = %+v, %v", issues, err)
	}
}

func TestCheckFailureKeepsTheOldListAndSaysWhy(t *testing.T) {
	h := newHarness(t)
	h.answerApt(string(fixture(t, "debian12-simulate.txt")))
	j, _ := h.svc.StartCheck("system")
	h.wait(j)
	h.exec.On(hostexec.Answer{ExitCode: 100, Stderr: "E: Could not resolve 'deb.debian.org'"}, "apt-get", "update")
	j, _ = h.svc.StartCheck("system")
	if rec := h.wait(j); rec.GetString("status") != "failed" {
		t.Fatalf("status %s", rec.GetString("status"))
	}
	st, _ := h.svc.Status(t.Context())
	if len(st.Packages) != 9 || !strings.Contains(st.CheckError, "Could not resolve") {
		t.Errorf("packages %d, error %q", len(st.Packages), st.CheckError)
	}
}

func TestNoRestartNeededOnACurrentKernel(t *testing.T) {
	h := newHarness(t)
	h.answerApt("")
	j, _ := h.svc.StartCheck("system")
	h.wait(j)
	st, _ := h.svc.Status(t.Context())
	if st.Restart.Required || len(st.Packages) != 0 {
		t.Errorf("status = %+v", st)
	}
	if issues, _ := h.svc.UpdateIssues(); len(issues) != 0 {
		t.Errorf("issues = %+v", issues)
	}
}

func TestOnlyOneHostJobAtATime(t *testing.T) {
	h := newHarness(t)
	h.answerApt("")
	block := make(chan struct{})
	if _, err := h.svc.start("t", "host.test", func(_ context.Context, _ *jobs.Job) error { <-block; return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.StartCheck("system"); err != ErrBusy {
		t.Errorf("second job = %v, want ErrBusy", err)
	}
	if rec := h.call("POST", "/api/yard/host/updates/install", h.admin, ""); rec.Code != http.StatusConflict {
		t.Errorf("install while busy = %d", rec.Code)
	}
	close(block)
}
