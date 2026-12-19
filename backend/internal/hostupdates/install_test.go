// @file install_test.go
// @description Tests installing updates and automatic security updates: the exact apt argv and environment, the streamed log, the wait for backups, and the content of Yard's own 52yard.
package hostupdates

import (
	"context"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"yard/internal/hostexec"
	"yard/internal/jobs"
)

func (h *harness) answerInstall() {
	h.answerApt("")
	h.exec.On(hostexec.Answer{Stdout: "Reading package lists...\nSetting up libc6:amd64 (2.36-9+deb12u8) ...\nProcessing triggers for man-db ...\n"},
		"apt-get", "-y", "-o", "Dpkg::Options::=--force-confold", "dist-upgrade")
}

func TestInstallRunsDistUpgradeNonInteractive(t *testing.T) {
	h := newHarness(t)
	h.answerInstall()
	rec := h.call("POST", "/api/yard/host/updates/install", h.admin, "")
	h.ok(http.StatusAccepted, rec)

	// Find the job the endpoint started.
	jobsList, err := h.app.FindRecordsByFilter(jobs.Collection, "kind = {:k}", "", 1, 0, map[string]any{"k": KindInstall})
	if err != nil || len(jobsList) != 1 {
		t.Fatalf("install job: %v %d", err, len(jobsList))
	}
	<-h.jobs.Done(jobsList[0].Id)
	jr, _ := h.app.FindRecordById(jobs.Collection, jobsList[0].Id)
	if jr.GetString("status") != "succeeded" {
		t.Fatalf("status %s: %s", jr.GetString("status"), jr.GetString("error"))
	}
	want := []string{
		"apt-mark showhold",
		"apt-get update",
		"apt-get -y -o Dpkg::Options::=--force-confold dist-upgrade",
		// The list is refreshed afterwards, without another `apt-get update`.
		"apt-mark showhold",
		"apt-get -s dist-upgrade",
		"apt-get -s install --only-upgrade --allow-change-held-packages docker-ce docker-ce-cli containerd.io",
	}
	if got := h.lines(); !reflect.DeepEqual(got, want) {
		t.Fatalf("commands:\n%s", strings.Join(got, "\n"))
	}
	for _, c := range h.exec.Calls() {
		if c.Name == "apt-get" && !reflect.DeepEqual(c.Env, []string{"DEBIAN_FRONTEND=noninteractive"}) {
			t.Errorf("%s ran with env %v", c.Line(), c.Env)
		}
		if c.Name == "apt-get" && len(c.Args) > 0 && c.Args[0] == "-y" && c.OnStdoutLine == nil {
			t.Error("the install's log is not streamed into the job")
		}
	}
	log := h.logOf(jobsList[0].Id)
	if !strings.Contains(log, "Setting up libc6:amd64") || !strings.Contains(log, "$ apt-get -y -o Dpkg::Options::=--force-confold dist-upgrade") {
		t.Errorf("log:\n%s", log)
	}
}

func (h *harness) logOf(id string) string {
	j := &jobs.Job{ID: id}
	return h.log(j)
}

func TestInstallFailureIsReported(t *testing.T) {
	h := newHarness(t)
	h.answerApt("")
	h.exec.On(hostexec.Answer{ExitCode: 100, Stderr: "E: dpkg was interrupted"}, "apt-get", "-y", "-o", "Dpkg::Options::=--force-confold", "dist-upgrade")
	j, _ := h.svc.StartInstall("user:ada", false)
	rec := h.wait(j)
	if rec.GetString("status") != "failed" || !strings.Contains(rec.GetString("error"), "dpkg was interrupted") {
		t.Errorf("job = %s %q", rec.GetString("status"), rec.GetString("error"))
	}
}

func TestScheduledInstallWaitsForBackups(t *testing.T) {
	h := newHarness(t)
	h.answerInstall()
	release := make(chan struct{})
	b, err := h.jobs.Start("system", "backup.run", "backup:default", func(ctx context.Context, _ *jobs.Job) error { <-release; return nil })
	if err != nil {
		t.Fatal(err)
	}
	j, err := h.svc.StartInstall("schedule:updates", true)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(60 * time.Millisecond)
	for _, l := range h.lines() {
		if strings.Contains(l, "dist-upgrade") {
			t.Fatalf("apt ran under a running backup: %v", h.lines())
		}
	}
	close(release)
	<-h.jobs.Done(b.ID)
	if rec := h.wait(j); rec.GetString("status") != "succeeded" {
		t.Fatalf("job: %s %s", rec.GetString("status"), rec.GetString("error"))
	}
	if !strings.Contains(h.log(j), "Waiting for the running backup") {
		t.Errorf("log:\n%s", h.log(j))
	}
}

func TestManualInstallDoesNotWaitForBackups(t *testing.T) {
	h := newHarness(t)
	h.answerInstall()
	release := make(chan struct{})
	defer close(release)
	if _, err := h.jobs.Start("system", "backup.run", "backup:default", func(ctx context.Context, _ *jobs.Job) error { <-release; return nil }); err != nil {
		t.Fatal(err)
	}
	j, _ := h.svc.StartInstall("user:ada", false)
	if rec := h.wait(j); rec.GetString("status") != "succeeded" {
		t.Fatalf("a person's install is not held back: %s %s", rec.GetString("status"), rec.GetString("error"))
	}
}

func TestDockerPackagesAreHeldBeforeAnyUpgrade(t *testing.T) {
	h := newHarness(t)
	h.exec.On(hostexec.Answer{Stdout: "docker-ce\n"}, "apt-mark", "showhold")
	h.exec.On(hostexec.Answer{}, "apt-mark", "hold", "docker-ce-cli", "containerd.io")
	h.exec.On(hostexec.Answer{}, "apt-get", "update")
	h.exec.On(hostexec.Answer{}, "apt-get", "-y", "-o", "Dpkg::Options::=--force-confold", "dist-upgrade")
	h.exec.On(hostexec.Answer{}, "apt-get", "-s", "dist-upgrade")
	h.exec.On(hostexec.Answer{}, "apt-get", "-s", "install", "--only-upgrade", "--allow-change-held-packages", "docker-ce", "docker-ce-cli", "containerd.io")
	j, _ := h.svc.StartInstall("user:ada", false)
	h.wait(j)
	lines := h.lines()
	if lines[1] != "apt-mark hold docker-ce-cli containerd.io" || lines[2] != "apt-get update" {
		t.Errorf("only the missing packages are held, before apt runs: %v", lines)
	}
}

func TestUnattendedConfSecurityOnlyNeverReboots(t *testing.T) {
	deb := UnattendedConf("debian", true)
	ubu := UnattendedConf("ubuntu", true)
	for name, c := range map[string]string{"debian": deb, "ubuntu": ubu} {
		for _, must := range []string{
			`Unattended-Upgrade::Automatic-Reboot "false";`,
			`APT::Periodic::Unattended-Upgrade "1";`,
			`#clear Unattended-Upgrade::Allowed-Origins;`,
			`"docker-ce";`,
		} {
			if !strings.Contains(c, must) {
				t.Errorf("%s conf lacks %s:\n%s", name, must, c)
			}
		}
		if strings.Contains(c, "-updates") {
			t.Errorf("%s conf allows -updates:\n%s", name, c)
		}
	}
	if !strings.Contains(deb, `label=Debian-Security`) || strings.Contains(deb, "distro_id") {
		t.Errorf("debian conf:\n%s", deb)
	}
	// Debian names origins as patterns: in Origins-Pattern (cleared first, its stock list has the plain stable pocket), never in
	// Allowed-Origins, whose entries are `Origin:Suite` and make unattended-upgrade crash on a pattern.
	if !strings.Contains(deb, "#clear Unattended-Upgrade::Origins-Pattern;\nUnattended-Upgrade::Origins-Pattern {\n") || strings.Contains(deb, "Unattended-Upgrade::Allowed-Origins {") {
		t.Errorf("debian conf uses the wrong list:\n%s", deb)
	}
	if !strings.Contains(ubu, `"${distro_id}:${distro_codename}-security";`) {
		t.Errorf("ubuntu conf:\n%s", ubu)
	}
	off := UnattendedConf("ubuntu", false)
	if !strings.Contains(off, `APT::Periodic::Unattended-Upgrade "0";`) || strings.Contains(off, "Allowed-Origins") {
		t.Errorf("off conf:\n%s", off)
	}
}

func TestUnattendedInstallsThePackageAndWritesOnlyItsOwnFile(t *testing.T) {
	h := newHarness(t)
	h.writeHost("/var/lib/dpkg/status", dpkgDebian[:strings.Index(dpkgDebian, "Package: unattended-upgrades")])
	h.writeHost("/etc/apt/apt.conf.d/50unattended-upgrades", "// the person's file\n")
	h.exec.On(hostexec.Answer{}, "apt-get", "update")
	h.exec.On(hostexec.Answer{}, "apt-get", "install", "-y", "--no-install-recommends", "unattended-upgrades")
	if !h.svc.NeedsUnattendedWork() {
		t.Fatal("a missing package and file is work to do")
	}
	j, _ := h.svc.StartUnattended("user:ada")
	if rec := h.wait(j); rec.GetString("status") != "succeeded" {
		t.Fatalf("job: %s %s", rec.GetString("status"), rec.GetString("error"))
	}
	want := []string{"apt-get update", "apt-get install -y --no-install-recommends unattended-upgrades"}
	if got := h.lines(); !reflect.DeepEqual(got, want) {
		t.Errorf("commands = %v", got)
	}
	conf, ok := h.readHost(ConfFile)
	if !ok || conf != UnattendedConf("debian", true) {
		t.Errorf("52yard = %q", conf)
	}
	if mine, _ := h.readHost("/etc/apt/apt.conf.d/50unattended-upgrades"); mine != "// the person's file\n" {
		t.Errorf("the person's file changed: %q", mine)
	}
}

func TestUnattendedOffWritesTheSwitchWithoutInstalling(t *testing.T) {
	h := newHarness(t)
	h.writeHost("/var/lib/dpkg/status", dpkgDebian[:strings.Index(dpkgDebian, "Package: unattended-upgrades")])
	rec := h.call("PUT", "/api/yard/host/updates/settings", h.admin, `{"unattended":false}`)
	h.ok(http.StatusOK, rec)
	deadline := time.Now().Add(5 * time.Second)
	for {
		if conf, ok := h.readHost(ConfFile); ok {
			if conf != UnattendedConf("debian", false) {
				t.Fatalf("52yard = %q", conf)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("52yard was not written")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(h.exec.Calls()) != 0 {
		t.Errorf("turning updates off ran %v", h.lines())
	}
}

func TestSettingsValidationAndAudit(t *testing.T) {
	h := newHarness(t)
	for _, bad := range []string{`{"schedule":{"mode":"weekly"}}`, `{"schedule":{"time":"25:00"}}`, `{"schedule":{"time":"3:30"}}`} {
		if rec := h.call("PUT", "/api/yard/host/updates/settings", h.admin, bad); rec.Code != http.StatusBadRequest {
			t.Errorf("%s = %d", bad, rec.Code)
		}
	}
	rec := h.call("PUT", "/api/yard/host/updates/settings", h.admin, `{"autoRestart":true,"schedule":{"mode":"nightly","time":"04:15"}}`)
	h.ok(http.StatusOK, rec)
	st, _ := h.svc.Settings()
	if !st.AutoRestart || !st.Unattended || st.Schedule.Mode != "nightly" || st.Schedule.Time != "04:15" {
		t.Errorf("settings = %+v", st)
	}
	audits, _ := h.app.FindRecordsByFilter("audit", "action = 'host.updates.settings'", "", 5, 0)
	if len(audits) != 1 {
		t.Errorf("%d audit records for the settings change", len(audits))
	}
	// Defaults: on by default, never automatic restart, no schedule.
	h2 := newHarness(t)
	d, _ := h2.svc.Settings()
	if d.AutoRestart || !d.Unattended || d.Schedule.Mode != "off" || d.Schedule.Time != "03:30" {
		t.Errorf("defaults = %+v", d)
	}
}

func TestOneOffSchedule(t *testing.T) {
	h := newHarness(t)
	if rec := h.call("POST", "/api/yard/host/updates/schedule", h.admin, `{"at":"2020-01-01T00:00:00Z"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("a time in the past = %d", rec.Code)
	}
	if rec := h.call("POST", "/api/yard/host/updates/schedule", h.admin, `{"at":"soon"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("a bad time = %d", rec.Code)
	}
	h.ok(http.StatusOK, h.call("POST", "/api/yard/host/updates/schedule", h.admin, `{"at":"2026-11-03T03:30:00Z"}`))
	if st, _ := h.svc.Settings(); st.Schedule.At == nil || !st.Schedule.At.Equal(time.Date(2026, 11, 3, 3, 30, 0, 0, time.UTC)) {
		t.Errorf("at = %v", st.Schedule.At)
	}
	h.ok(http.StatusOK, h.call("POST", "/api/yard/host/updates/schedule", h.admin, `{"at":null}`))
	if st, _ := h.svc.Settings(); st.Schedule.At != nil {
		t.Errorf("at = %v after clearing", st.Schedule.At)
	}
}
