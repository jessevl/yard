// @file restore_everything_test.go
// @description Tests for restoring settings on a running box and restoring everything one run holds: confirmations, refusals, the order apps, folders, settings, and one failing part not stopping the others.
package backups

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"yard/internal/auth"
	"yard/internal/hostexec"
	"yard/internal/jobs"
)

// everythingRun makes one run with an app, a folder and settings in a destination and returns the destination and run.
func everythingRun(t *testing.T, h *harness) (string, RunView) {
	t.Helper()
	h.addApp("immich")
	dest := h.localDest("local", "/mnt/b")
	j, err := h.svc.CreateJob(JobInput{Name: "All", Destinations: []string{dest}, Schedule: Schedule{Kind: "daily", Time: "02:00"},
		Sources: Sources{Apps: []AppSource{{Slug: "immich"}}, Folders: []string{"/mnt/data/docs"}, Settings: true}})
	if err != nil {
		t.Fatal(err)
	}
	job, err := h.svc.StartRun("t", j.ID, TriggerManual, nil)
	if err != nil {
		t.Fatal(err)
	}
	if rec := h.wait(job); rec.GetString("status") == "failed" {
		t.Fatalf("%s %s", rec.GetString("error"), readLog(t, h, job.ID))
	}
	runs, err := h.svc.Runs(j.ID, 5)
	if err != nil || len(runs) != 1 || len(runs[0].Snapshots) != 3 {
		t.Fatalf("%v %+v", err, runs)
	}
	return dest, runs[0]
}

func settingsOnRestore(t *testing.T, h *harness) {
	h.fr.OnRestore = func(target string, includes []string) {
		if !strings.Contains(target, "restore-pending") {
			return
		}
		p := under(target, h.svc.stagingDir("settings"))
		_ = os.MkdirAll(p, 0o755)
		_ = os.WriteFile(filepath.Join(p, SettingsArchive), zipOf(t, map[string]string{"data.db": "NEW"}), 0o600)
	}
}

func settingsID(r RunView) string {
	for _, s := range r.Snapshots {
		if s.Source == "settings" {
			return s.ID
		}
	}
	return ""
}

func TestRestoreSettingsOnARunningBox(t *testing.T) {
	h := newHarness(t)
	dest, run := everythingRun(t, h)
	admin := h.admin()
	settingsOnRestore(t, h)
	body := func(snap, confirm string) string {
		return `{"destination":"` + dest + `","snapshot":"` + snap + `","confirm":"` + confirm + `"}`
	}
	if c := h.call("POST", "/api/yard/backups/restore/settings", h.token(auth.RoleMember), body(settingsID(run), ConfirmSettings)).Code; c != http.StatusForbidden {
		t.Errorf("member = %d", c)
	}
	if c := h.call("POST", "/api/yard/backups/restore/settings", admin, body(settingsID(run), "yes")).Code; c != http.StatusBadRequest {
		t.Errorf("wrong confirm = %d", c)
	}
	var appSnap string
	for _, s := range run.Snapshots {
		if s.Source == "app:immich" {
			appSnap = s.ID
		}
	}
	if c := h.call("POST", "/api/yard/backups/restore/settings", admin, body(appSnap, ConfirmSettings)).Code; c != http.StatusBadRequest {
		t.Errorf("an app restore point = %d", c)
	}
	if h.svc.PendingRestore() {
		t.Fatal("a refused request staged something")
	}
	res := h.call("POST", "/api/yard/backups/restore/settings", admin, body(settingsID(run), ConfirmSettings))
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"restartRequired":true`) {
		t.Fatalf("%d %s", res.Code, res.Body)
	}
	if !h.svc.PendingRestore() {
		t.Fatal("nothing staged")
	}
	raw, _ := os.ReadFile(filepath.Join(h.root, "restore-pending", "pending.json"))
	var p pendingRestore
	_ = json.Unmarshal(raw, &p)
	if p.RecoveryKey != h.box.RecoveryKey() {
		t.Errorf("the box's own key should be recorded")
	}
}

func TestRestoreEverythingRefusals(t *testing.T) {
	h := newHarness(t)
	dest, run := everythingRun(t, h)
	other := h.localDest("other", "/mnt/c")
	admin := h.admin()
	post := func(token, dst, runID, confirm string, parts ...string) int {
		b, _ := json.Marshal(map[string]any{"destination": dst, "run": runID, "parts": parts, "confirm": confirm})
		return h.call("POST", "/api/yard/backups/restore/everything", token, string(b)).Code
	}
	before := len(h.resticCalls("restore"))
	if c := post(h.token(auth.RoleMember), dest, run.ID, ConfirmEverything, "settings"); c != http.StatusForbidden {
		t.Errorf("member = %d", c)
	}
	if c := post(admin, dest, run.ID, "yes", "settings"); c != http.StatusBadRequest {
		t.Errorf("wrong confirm = %d", c)
	}
	if c := post(admin, dest, run.ID, ConfirmEverything); c != http.StatusBadRequest {
		t.Errorf("no parts = %d", c)
	}
	if c := post(admin, dest, run.ID, ConfirmEverything, "app:paperless"); c != http.StatusBadRequest {
		t.Errorf("a part the run does not hold = %d", c)
	}
	if c := post(admin, dest, run.ID, ConfirmEverything, "settings", "settings"); c != http.StatusBadRequest {
		t.Errorf("a part twice = %d", c)
	}
	if c := post(admin, other, run.ID, ConfirmEverything, "settings"); c != http.StatusNotFound {
		t.Errorf("a run of another destination = %d", c)
	}
	if c := post(admin, dest, "nope", ConfirmEverything, "settings"); c != http.StatusNotFound {
		t.Errorf("no such run = %d", c)
	}
	if len(h.resticCalls("restore")) != before {
		t.Error("a refused request restored something")
	}
}

func TestRestoreEverythingPutsAppsThenFoldersThenSettings(t *testing.T) {
	h := newHarness(t)
	dest, run := everythingRun(t, h)
	settingsOnRestore(t, h)
	before, composeBefore := len(h.resticCalls("restore")), len(h.composeCalls())
	// Parts are sent in the wrong order on purpose.
	j, restart, err := h.svc.StartRestoreEverything("t", EverythingRequest{Destination: dest, Run: run.ID, Confirm: ConfirmEverything,
		Parts: []string{"settings", "folder:/mnt/data/docs", "app:immich"}})
	if err != nil || !restart {
		t.Fatalf("%v %v", err, restart)
	}
	if rec := h.wait(j); rec.GetString("status") != "succeeded" {
		t.Fatalf("%s %s", rec.GetString("error"), readLog(t, h, j.ID))
	}
	rs := h.resticCalls("restore")[before:]
	if len(rs) != 3 {
		t.Fatalf("restore calls %q", rs)
	}
	if !hasArg(rs[0], "--target", "/") || slices.Contains(rs[0], "/host/mnt/data/docs") {
		t.Errorf("app first: %q", rs[0])
	}
	if !hasArg(rs[1], "--target", "/", "--include", "/host/mnt/data/docs") {
		t.Errorf("folder second: %q", rs[1])
	}
	if !hasArg(rs[2], "--target", filepath.Join(h.root, "restore-pending", "files")) {
		t.Errorf("settings last: %q", rs[2])
	}
	if cc := h.composeCalls()[composeBefore:]; len(cc) == 0 || !strings.HasSuffix(cc[len(cc)-1], " start") {
		t.Errorf("the app must be started again: %q", cc)
	}
	log := readLog(t, h, j.ID)
	for _, want := range []string{"app:immich: put back", "folder:/mnt/data/docs: put back", "settings: put back"} {
		if !strings.Contains(log, want) {
			t.Errorf("log lacks %q", want)
		}
	}
	if !h.svc.PendingRestore() {
		t.Error("settings were not staged")
	}
}

func TestRestoreEverythingGoesOnAfterAFailedPart(t *testing.T) {
	h := newHarness(t)
	dest, run := everythingRun(t, h)
	settingsOnRestore(t, h)
	h.fr.Fail = func(c hostexec.Cmd, sub string) *hostexec.Answer {
		if sub == "restore" && slices.Contains(c.Args, "/host/mnt/data/docs") {
			return &hostexec.Answer{ExitCode: 1, Stderr: "boom"}
		}
		return nil
	}
	j, _, err := h.svc.StartRestoreEverything("t", EverythingRequest{Destination: dest, Run: run.ID, Confirm: ConfirmEverything,
		Parts: []string{"app:immich", "folder:/mnt/data/docs", "settings"}})
	if err != nil {
		t.Fatal(err)
	}
	rec := h.wait(j)
	if rec.GetString("status") != "failed" {
		t.Fatalf("status %s", rec.GetString("status"))
	}
	log := readLog(t, h, j.ID)
	for _, want := range []string{"app:immich: put back", "folder:/mnt/data/docs: failed", "settings: put back"} {
		if !strings.Contains(log, want) {
			t.Errorf("log lacks %q:\n%s", want, log)
		}
	}
	if !h.svc.PendingRestore() {
		t.Error("the part after the failed one did not run")
	}
}

// A folder whose disk is not mounted is not restored into the empty mount point; the other parts go on.
func TestRestoreEverythingSkipsAFolderOnAMissingDisk(t *testing.T) {
	h := newHarness(t)
	dest, run := everythingRun(t, h)
	h.svc.o.DiskGuard = func(paths []string) []string {
		for _, p := range paths {
			if strings.HasPrefix(p, "/mnt/data/") {
				return []string{"data"}
			}
		}
		return nil
	}
	before := len(h.resticCalls("restore"))
	j, _, err := h.svc.StartRestoreEverything("t", EverythingRequest{Destination: dest, Run: run.ID, Confirm: ConfirmEverything,
		Parts: []string{"folder:/mnt/data/docs"}})
	if err != nil {
		t.Fatal(err)
	}
	if rec := h.wait(j); rec.GetString("status") != "failed" {
		t.Fatalf("status %s", rec.GetString("status"))
	}
	if rs := h.resticCalls("restore")[before:]; len(rs) != 0 {
		t.Errorf("restored onto a missing disk: %q", rs)
	}
}

// An app that is being updated is not restored under the update.
func TestRestoreEverythingRefusesAnAppThatIsBusy(t *testing.T) {
	h := newHarness(t)
	dest, run := everythingRun(t, h)
	release := make(chan struct{})
	busy, err := h.jobs.Start("t", "app.update", "app:immich", func(ctx context.Context, _ *jobs.Job) error {
		select {
		case <-release:
		case <-ctx.Done():
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { close(release); h.wait(busy) }()
	for deadline := time.Now().Add(5 * time.Second); !h.svc.appBusy("immich") && time.Now().Before(deadline); {
		time.Sleep(10 * time.Millisecond)
	}
	_, _, err = h.svc.StartRestoreEverything("t", EverythingRequest{Destination: dest, Run: run.ID, Confirm: ConfirmEverything, Parts: []string{"app:immich"}})
	if err == nil || !strings.Contains(err.Error(), "being updated") {
		t.Errorf("err %v", err)
	}
}
