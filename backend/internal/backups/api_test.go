// @file api_test.go
// @description Endpoint tests (authorization on every route, destination and job flows, masking of secrets) and the recovery key flow: list a settings backup with the key alone, stage it and swap it in.
package backups

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"yard/internal/auth"
	"yard/internal/secrets"
)

func TestEveryBackupEndpointNeedsAnAdmin(t *testing.T) {
	h := newHarness(t)
	shares := h.token(auth.RoleMember)
	routes := []struct{ method, path, body string }{
		{"GET", "/api/yard/backups", ""}, {"GET", "/api/yard/backups/disks", ""},
		{"GET", "/api/yard/backups/destinations", ""}, {"POST", "/api/yard/backups/destinations", `{}`},
		{"PUT", "/api/yard/backups/destinations/x", `{}`}, {"DELETE", "/api/yard/backups/destinations/x", ""},
		{"POST", "/api/yard/backups/destinations/x/test", ""}, {"POST", "/api/yard/backups/destinations/x/check", ""},
		{"GET", "/api/yard/backups/destinations/x/history", ""},
		{"GET", "/api/yard/backups/destinations/x/restore-points", ""},
		{"GET", "/api/yard/backups/destinations/x/restore-points/s/files", ""},
		{"GET", "/api/yard/backups/destinations/x/restore-points/s/download?path=/a", ""},
		{"GET", "/api/yard/backups/jobs", ""}, {"POST", "/api/yard/backups/jobs", `{}`},
		{"PUT", "/api/yard/backups/jobs/x", `{}`}, {"DELETE", "/api/yard/backups/jobs/x", ""},
		{"POST", "/api/yard/backups/jobs/x/run", ""}, {"GET", "/api/yard/backups/jobs/x/runs", ""},
		{"GET", "/api/yard/backups/destinations/x/restore-points/s/names", ""}, {"GET", "/api/yard/backups/destinations/x/restore-points/s/names/list?workspace=w", ""},
		{"GET", "/api/yard/backups/destinations/x/restore-points/s/names/download?workspace=w&path=a", ""}, {"POST", "/api/yard/backups/restore/names", `{}`},
		{"POST", "/api/yard/backups/restore/files", `{}`}, {"POST", "/api/yard/backups/restore/app", `{}`},
		{"POST", "/api/yard/backups/restore/settings", `{}`}, {"POST", "/api/yard/backups/restore/everything", `{}`},
		{"GET", "/api/yard/backups/coverage", ""}, {"PUT", "/api/yard/backups/coverage/ignored", `{}`},
		{"GET", "/api/yard/backups/recovery-key", ""}, {"POST", "/api/yard/backups/recovery-key/confirm", ""},
		{"POST", "/api/yard/backups/recover/list", `{}`}, {"POST", "/api/yard/backups/recover/stage", `{}`},
		{"POST", "/api/yard/backups/recover/restart", ""},
	}
	for _, r := range routes {
		if got := h.call(r.method, r.path, "", r.body).Code; got != http.StatusUnauthorized {
			t.Errorf("%s %s without sign-in = %d", r.method, r.path, got)
		}
		if got := h.call(r.method, r.path, shares, r.body).Code; got != http.StatusForbidden {
			t.Errorf("%s %s as shares = %d", r.method, r.path, got)
		}
	}
	if len(h.local.Calls()) != 0 {
		t.Error("a refused request ran a command")
	}
}

func decode(t *testing.T, body []byte, v any) {
	t.Helper()
	if err := json.Unmarshal(body, v); err != nil {
		t.Fatalf("%v in %s", err, body)
	}
}

func TestDestinationAndJobEndpoints(t *testing.T) {
	h := newHarness(t)
	admin := h.admin()
	res := h.call("POST", "/api/yard/backups/destinations", admin,
		`{"name":"Hetzner Object Storage","kind":"s3","config":{"endpoint":"https://fsn1.your-objectstorage.com","bucket":"orchard","region":"fsn1"},"credentials":{"accessKey":"AKIA","secretKey":"very-secret"}}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", res.Code, res.Body)
	}
	if strings.Contains(res.Body.String(), "very-secret") || strings.Contains(res.Body.String(), "AKIA") {
		t.Errorf("credentials leaked in the answer: %s", res.Body)
	}
	var d Destination
	decode(t, res.Body.Bytes(), &d)
	list := h.call("GET", "/api/yard/backups/destinations", admin, "")
	if strings.Contains(list.Body.String(), "very-secret") || !strings.Contains(list.Body.String(), `"hasCredentials":true`) {
		t.Errorf("list %s", list.Body)
	}
	// A wrong endpoint answer is a sentence, not a stack trace.
	h.fr.Fail = nil
	if res := h.call("POST", "/api/yard/backups/destinations", admin, `{"name":"x","kind":"local","config":{"path":"nope"}}`); res.Code != http.StatusBadRequest || !strings.Contains(res.Body.String(), "full path") {
		t.Errorf("bad path = %d %s", res.Code, res.Body)
	}

	// The default job picked the destination up; a job of our own, then run it.
	jobRes := h.call("POST", "/api/yard/backups/jobs", admin, `{"name":"Docs","sources":{"folders":["/mnt/data/docs"]},"destinations":["`+d.ID+`"],"schedule":{"kind":"daily","time":"03:15"}}`)
	if jobRes.Code != http.StatusCreated {
		t.Fatalf("job = %d %s", jobRes.Code, jobRes.Body)
	}
	var j BackupJob
	decode(t, jobRes.Body.Bytes(), &j)
	run := h.call("POST", "/api/yard/backups/jobs/"+j.ID+"/run", admin, "")
	if run.Code != http.StatusAccepted {
		t.Fatalf("run = %d %s", run.Code, run.Body)
	}
	var started struct {
		JobID string `json:"jobId"`
	}
	decode(t, run.Body.Bytes(), &started)
	rec, _ := h.app.FindRecordById("jobs", started.JobID)
	if rec == nil {
		t.Fatal("no jobs record")
	}
	<-h.jobs.Done(started.JobID)
	runs := h.call("GET", "/api/yard/backups/jobs/"+j.ID+"/runs", admin, "")
	var rr struct {
		Runs []RunView `json:"runs"`
	}
	decode(t, runs.Body.Bytes(), &rr)
	if len(rr.Runs) != 1 || rr.Runs[0].Status != "succeeded" || rr.Runs[0].JobID != started.JobID {
		t.Errorf("runs %s", runs.Body)
	}
	pts := h.call("GET", "/api/yard/backups/destinations/"+d.ID+"/restore-points", admin, "")
	if pts.Code != 200 || !strings.Contains(pts.Body.String(), "folder:/mnt/data/docs") {
		t.Errorf("restore points %d %s", pts.Code, pts.Body)
	}
	// Restoring over existing files needs the typed word.
	if res := h.call("POST", "/api/yard/backups/restore/files", admin, `{"destination":"`+d.ID+`","snapshot":"abc","paths":["/mnt/data/docs/a.txt"]}`); res.Code != http.StatusBadRequest {
		t.Errorf("restore without confirmation = %d", res.Code)
	}
	if res := h.call("POST", "/api/yard/backups/restore/app", admin, `{"destination":"`+d.ID+`","snapshot":"abc","app":"immich","confirm":"yes"}`); res.Code != http.StatusBadRequest {
		t.Errorf("app restore without the app's name = %d", res.Code)
	}
	if res := h.call("DELETE", "/api/yard/backups/destinations/"+d.ID, admin, ""); res.Code != http.StatusBadRequest {
		t.Errorf("deleting a destination in use = %d", res.Code)
	}
	if res := h.call("POST", "/api/yard/backups/jobs/nope/run", admin, ""); res.Code != http.StatusNotFound {
		t.Errorf("unknown job = %d", res.Code)
	}
	// The changes were audited.
	if n, _ := h.app.CountRecords("audit", nil); n < 3 {
		t.Errorf("audit records: %d", n)
	}
}

func TestRecoveryKeyEndpointsAndWarning(t *testing.T) {
	h := newHarness(t)
	admin := h.admin()
	res := h.call("GET", "/api/yard/backups/recovery-key", admin, "")
	var info RecoveryKeyInfo
	decode(t, res.Body.Bytes(), &info)
	if info.Key != h.box.RecoveryKey() || info.ConfirmedAt != nil || !strings.Contains(info.Warning, "cannot be read") {
		t.Errorf("%+v", info)
	}
	if res.Header().Get("Cache-Control") != "no-store" {
		t.Error("the key must not be cached")
	}
	res = h.call("POST", "/api/yard/backups/recovery-key/confirm", admin, "")
	decode(t, res.Body.Bytes(), &info)
	if info.ConfirmedAt == nil {
		t.Errorf("not confirmed: %s", res.Body)
	}
	// The overview never carries the key itself.
	if ov := h.call("GET", "/api/yard/backups", admin, ""); strings.Contains(ov.Body.String(), h.box.RecoveryKey()) {
		t.Error("overview leaks the recovery key")
	}
	if n, _ := h.app.CountRecords("audit", nil); n < 2 {
		t.Errorf("viewing the key must be audited: %d", n)
	}
}

func zipOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for n, c := range files {
		w, _ := zw.Create(n)
		_, _ = w.Write([]byte(c))
	}
	_ = zw.Close()
	return buf.Bytes()
}

func TestSettingsBackupRestoresOnANewBoxWithTheRecoveryKeyAlone(t *testing.T) {
	h := newHarness(t)
	dest := h.localDest("usb-less local", "/mnt/b")
	h.svc.attachSystemJob(dest)
	sys, _ := h.app.FindFirstRecordByData(ColJobs, "system", true)
	job, err := h.svc.StartRun("t", sys.Id, TriggerManual, nil)
	if err != nil {
		t.Fatal(err)
	}
	if rec := h.wait(job); rec.GetString("status") != "succeeded" {
		t.Fatalf("%s %s", rec.GetString("error"), readLog(t, h, job.ID))
	}

	// "A new box": another secret key box, the same repository, only the recovery key and the address.
	in := RecoverInput{RecoveryKey: h.box.RecoveryKey(), Destination: DestinationInput{Kind: KindLocal, Config: DestConfig{Path: "/mnt/b"}}}
	pts, err := h.svc.RecoverList(context.Background(), in)
	if err != nil || len(pts) != 1 || pts[0].Source != "settings" {
		t.Fatalf("%v %+v", err, pts)
	}
	other, _ := secrets.New(bytes.Repeat([]byte{9}, 32))
	bad := in
	bad.RecoveryKey = other.RecoveryKey()
	if _, err := h.svc.RecoverList(context.Background(), bad); !errors.Is(err, ErrWrongPassword) {
		t.Errorf("a different key must not open the repository: %v", err)
	}
	typo := in
	typo.RecoveryKey = strings.Replace(in.RecoveryKey, in.RecoveryKey[:1], "-", 1)
	var inv *Invalid
	if _, err := h.svc.RecoverList(context.Background(), typo); !errors.As(err, &inv) {
		t.Errorf("a typo in the key: %v", err)
	}

	// Staging puts the database copy and the apps next to the running system, not over it.
	h.fr.OnRestore = func(target string, includes []string) {
		p := under(target, h.svc.stagingDir("settings"))
		_ = os.MkdirAll(p, 0o755)
		_ = os.WriteFile(filepath.Join(p, SettingsArchive), zipOf(t, map[string]string{"data.db": "NEW DATABASE", "storage/x.txt": "x"}), 0o600)
		apps := filepath.Join(under(target, h.svc.o.AppsDir), "paperless")
		_ = os.MkdirAll(apps, 0o755)
		_ = os.WriteFile(filepath.Join(apps, "compose.yml"), []byte("services: {}"), 0o644)
		host := under(target, "/host/etc")
		_ = os.MkdirAll(host, 0o755)
		_ = os.WriteFile(filepath.Join(host, "shadow"), []byte("ann:$6$s$h:1:::\n"), 0o600)
	}
	if err := h.svc.RecoverStage(context.Background(), in, pts[0].ID); err != nil {
		t.Fatal(err)
	}
	if !h.svc.PendingRestore() {
		t.Fatal("nothing pending")
	}
	if rs := h.resticCalls("restore"); !hasArg(rs[0], "--target", filepath.Join(h.root, "restore-pending", "files")) {
		t.Errorf("staging target %q", rs)
	}

	pb := filepath.Join(h.root, "newbox", "pb_data")
	_ = os.MkdirAll(pb, 0o755)
	_ = os.WriteFile(filepath.Join(pb, "data.db"), []byte("OLD DATABASE"), 0o644)
	keyFile := filepath.Join(h.root, "newbox", "secret.key")
	if err := secrets.WriteKey(keyFile, bytes.Repeat([]byte{1}, 32)); err != nil {
		t.Fatal(err)
	}
	appsDir := filepath.Join(h.root, "apps")
	_ = os.MkdirAll(filepath.Join(appsDir, "existing"), 0o755)
	applied, err := ApplyPendingRestore(PendingOptions{RecoveryDir: filepath.Join(h.root, "restore-pending"), PBDataDir: pb, KeyFile: keyFile, AppsDir: filepath.ToSlash(appsDir)})
	if err != nil || !applied {
		t.Fatalf("%v %v", applied, err)
	}
	if b, _ := os.ReadFile(filepath.Join(pb, "data.db")); string(b) != "NEW DATABASE" {
		t.Errorf("database %q", b)
	}
	box, err := secrets.LoadOrCreate(keyFile)
	if err != nil || box.Derive("x") != h.box.Derive("x") {
		t.Errorf("the recovered key must be the old box's: %v", err)
	}
	if m, _ := filepath.Glob(pb + ".before-restore-*"); len(m) != 1 {
		t.Errorf("the old database must be kept: %v", m)
	}
	if m, _ := filepath.Glob(keyFile + ".before-restore-*"); len(m) != 1 {
		t.Errorf("the old key must be kept: %v", m)
	}
	if _, err := os.Stat(filepath.Join(appsDir, "paperless", "compose.yml")); err != nil {
		t.Errorf("app not restored: %v", err)
	}
	if h.svc.PendingRestore() {
		t.Error("still pending after the swap")
	}
	// The host files wait for the host step, which reads what it needs and then removes them (they hold password hashes).
	if !h.svc.RestoredHostPending() {
		t.Error("the host step must know a restore happened")
	}
	if b, err := h.svc.RestoredHostFile("/etc/shadow"); err != nil || string(b) != "ann:$6$s$h:1:::\n" {
		t.Errorf("staged shadow %q %v", b, err)
	}
	if err := h.svc.FinishRestoredHost(); err != nil || h.svc.RestoredHostPending() {
		t.Errorf("finish: %v", err)
	}
	if again, err := ApplyPendingRestore(PendingOptions{RecoveryDir: filepath.Join(h.root, "restore-pending"), PBDataDir: pb, KeyFile: keyFile, AppsDir: filepath.ToSlash(appsDir)}); again || err != nil {
		t.Errorf("must run once: %v %v", again, err)
	}
}

func TestUnzipRefusesPathsOutsideTheTarget(t *testing.T) {
	dir := t.TempDir()
	zp := filepath.Join(dir, "x.zip")
	_ = os.WriteFile(zp, zipOf(t, map[string]string{"../evil.txt": "x"}), 0o600)
	if err := unzipTo(zp, filepath.Join(dir, "out")); err == nil {
		t.Error("zip slip accepted")
	}
	if _, err := os.Stat(filepath.Join(dir, "evil.txt")); err == nil {
		t.Error("file escaped")
	}
}

// A brand-new box has no /srv/yard/apps. The restore must make it: moving the app folders in comes after the database and
// key were swapped, so a failure there would stop the host step.
func TestApplyPendingRestoreCreatesTheAppsFolderOnAFreshBox(t *testing.T) {
	root := t.TempDir()
	rec := filepath.Join(root, "restore-pending")
	appsDir := filepath.Join(root, "apps")
	box, err := secrets.LoadOrCreate(filepath.Join(root, "old.key"))
	if err != nil {
		t.Fatal(err)
	}
	pending := fmt.Sprintf(`{"recoveryKey":%q}`, box.RecoveryKey())
	archive := filepath.Join(under(filepath.Join(rec, "files"), filepath.Join(root, "backup-cache")), SettingsArchive)
	_ = os.MkdirAll(filepath.Dir(archive), 0o755)
	_ = os.WriteFile(archive, zipOf(t, map[string]string{"data.db": "NEW DATABASE"}), 0o600)
	app := filepath.Join(under(filepath.Join(rec, "files"), appsDir), "drift")
	_ = os.MkdirAll(app, 0o755)
	_ = os.WriteFile(filepath.Join(app, "compose.yml"), []byte("services: {}"), 0o644)
	_ = os.WriteFile(filepath.Join(rec, "pending.json"), []byte(pending), 0o600)
	applied, err := ApplyPendingRestore(PendingOptions{RecoveryDir: rec, PBDataDir: filepath.Join(root, "pb_data"), KeyFile: filepath.Join(root, "secret.key"), AppsDir: filepath.ToSlash(appsDir)})
	if err != nil || !applied {
		t.Fatalf("%v %v", applied, err)
	}
	if _, err := os.Stat(filepath.Join(appsDir, "drift", "compose.yml")); err != nil {
		t.Errorf("app not restored: %v", err)
	}
}

// A restore that fails after the database swap must not leave pending.json behind, or the swap would repeat at every start.
func TestAFailedSettingsRestoreIsUndoneSetAsideAndReportedOnce(t *testing.T) {
	h := newHarness(t)
	root := h.root
	rec := filepath.Join(root, "restore-pending")
	box, err := secrets.LoadOrCreate(filepath.Join(root, "old.key"))
	if err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(under(filepath.Join(rec, "files"), filepath.Join(root, "backup-cache")), SettingsArchive)
	_ = os.MkdirAll(filepath.Dir(archive), 0o755)
	_ = os.WriteFile(archive, zipOf(t, map[string]string{"data.db": "NEW DATABASE"}), 0o600)
	app := filepath.Join(under(filepath.Join(rec, "files"), filepath.Join(root, "apps")), "drift")
	_ = os.MkdirAll(app, 0o755)
	_ = os.WriteFile(filepath.Join(rec, "pending.json"), []byte(fmt.Sprintf(`{"recoveryKey":%q,"snapshot":"abc"}`, box.RecoveryKey())), 0o600)

	pb := filepath.Join(root, "pb_data")
	_ = os.MkdirAll(pb, 0o755)
	_ = os.WriteFile(filepath.Join(pb, "data.db"), []byte("OLD DATABASE"), 0o644)
	keyFile := filepath.Join(root, "secret.key")
	oldKey := bytes.Repeat([]byte{7}, 32)
	if err := secrets.WriteKey(keyFile, oldKey); err != nil {
		t.Fatal(err)
	}
	// The apps folder cannot be made (a file is in the way): the failure comes after the database and key were swapped.
	blocker := filepath.Join(root, "apps")
	_ = os.WriteFile(blocker, []byte("in the way"), 0o644)
	opts := PendingOptions{RecoveryDir: rec, PBDataDir: pb, KeyFile: keyFile, AppsDir: filepath.ToSlash(blocker), Now: h.now}

	applied, err := ApplyPendingRestore(opts)
	if err == nil || applied {
		t.Fatalf("applied %v err %v", applied, err)
	}
	if b, _ := os.ReadFile(filepath.Join(pb, "data.db")); string(b) != "OLD DATABASE" {
		t.Errorf("the old database must be back: %q", b)
	}
	if got, _ := os.ReadFile(keyFile); !bytes.Equal(bytes.TrimSpace(got), bytes.TrimSpace(mustKeyBytes(t, oldKey))) {
		t.Error("the old key must be back")
	}
	aside, _ := filepath.Glob(rec + ".failed-*")
	if len(aside) != 1 {
		t.Fatalf("the staged folder should be set aside: %v", aside)
	}
	if _, err := os.Stat(filepath.Join(aside[0], "pending.json")); err != nil {
		t.Errorf("the staged data must be kept: %v", err)
	}
	if _, err := os.Stat(archive); err == nil {
		t.Error("the staging folder should be gone from its place")
	}
	// The next start is a normal one.
	if again, err := ApplyPendingRestore(opts); again || err != nil {
		t.Errorf("must not repeat: %v %v", again, err)
	}
	// The person is told, once, with a link to Backups.
	h.svc.ReportFailedRestore()
	h.svc.ReportFailedRestore()
	evs, _ := h.app.FindAllRecords("events")
	n := 0
	for _, e := range evs {
		if e.GetString("kind") == "backup.restore-failed" {
			n++
			if e.GetString("link") != "/backups" || e.GetString("level") != "failed" || !strings.Contains(e.GetString("detail"), ".failed-") {
				t.Errorf("event %+v", e.PublicExport())
			}
		}
	}
	if n != 1 {
		t.Errorf("%d events", n)
	}
}

func mustKeyBytes(t *testing.T, key []byte) []byte {
	t.Helper()
	p := filepath.Join(t.TempDir(), "k")
	if err := secrets.WriteKey(p, key); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	return b
}

func TestARestoreAStartBeganButNeverFinishedIsNotRepeated(t *testing.T) {
	root := t.TempDir()
	rec := filepath.Join(root, "restore-pending")
	_ = os.MkdirAll(rec, 0o755)
	box, _ := secrets.LoadOrCreate(filepath.Join(root, "k"))
	_ = os.WriteFile(filepath.Join(rec, "pending.json"), []byte(fmt.Sprintf(`{"recoveryKey":%q,"attempts":1}`, box.RecoveryKey())), 0o600)
	pb := filepath.Join(root, "pb_data")
	applied, err := ApplyPendingRestore(PendingOptions{RecoveryDir: rec, PBDataDir: pb, KeyFile: filepath.Join(root, "secret.key"), AppsDir: filepath.Join(root, "apps")})
	if applied || err == nil || !strings.Contains(err.Error(), "earlier start") {
		t.Fatalf("%v %v", applied, err)
	}
	if m, _ := filepath.Glob(rec + ".failed-*"); len(m) != 1 {
		t.Errorf("set aside: %v", m)
	}
	if _, err := os.Stat(pb); err == nil {
		t.Error("the database must not be touched")
	}
}
