// @file service_test.go
// @description Tests of the disks service and endpoints against a temporary PocketBase app and the example box's stateful fake host: inventory and views, the typed erase confirmation, formatting with exact argv, fstab and mount, mounting as is, eject, ignore, self-tests and the SMART alert source.
package disks_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"

	"yard/internal/auth"
	"yard/internal/confirm"
	"yard/internal/disks"
	"yard/internal/fakehost"
	"yard/internal/hostexec"
	"yard/internal/hostfs"
	"yard/internal/jobs"
	"yard/internal/testutil"
)

type fakeApps struct{ apps []disks.AppMounts }

func (f fakeApps) AppMounts(context.Context) ([]disks.AppMounts, error) { return f.apps, nil }

type fakeUsage struct{ fs []disks.FSUsage }

func (f *fakeUsage) Filesystems() []disks.FSUsage { return f.fs }

type rig struct {
	t      *testing.T
	srv    *testutil.Server
	app    *tests.TestApp
	svc    *disks.Service
	box    *fakehost.Box
	fs     *hostfs.FS
	jobs   *jobs.Runner
	token  string
	apps   *fakeApps
	usage  *fakeUsage
	clock  time.Time
	tokens *confirm.Store
	// audits records every command the host runner let through (hostexec Options.Audit).
	auditMu sync.Mutex
	audits  []hostexec.AuditRecord
	// ready records OnBackupDiskReady calls.
	ready []string
	// diskReady records OnDiskReady calls, by disk name.
	diskReady []string
	// busy answers Options.Busy.
	busy func(serial string) string
	// stopped records the units Eject stopped.
	stopped []string
	// baseline is how many commands ran before the step a test looks at.
	baseline int
	// mountinfo answers Options.MountInfo; empty is a /srv/yard mount that is a slave (rslave).
	mountinfo string
	// installed answers Options.AppsInstalled (nil: apps are installed, so no bind is made); mountedAt answers IsMountPoint (nil: mounted).
	installed func() (bool, error)
	mountedAt func(path string) bool
}

// StopUnit makes the rig the disks service's Units.
func (r *rig) StopUnit(_ context.Context, _, unit string) error {
	r.stopped = append(r.stopped, unit)
	return nil
}

func newRig(t *testing.T) *rig {
	t.Helper()
	r := &rig{t: t, apps: &fakeApps{}, usage: &fakeUsage{}, clock: time.Date(2026, 10, 29, 12, 0, 0, 0, time.UTC)}
	r.tokens = confirm.New(func() time.Time { return r.clock })
	r.box = fakehost.New(func() time.Time { return r.clock }, hostexec.Options{Confirm: r.tokens.Check, Audit: func(a hostexec.AuditRecord) {
		r.auditMu.Lock()
		defer r.auditMu.Unlock()
		r.audits = append(r.audits, a)
	}})
	var err error
	r.fs, err = hostfs.New(hostfs.Options{Root: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.fs.MkdirAll("test", "/etc", 0o755, nil); err != nil {
		t.Fatal(err)
	}
	r.box.UseFiles(r.fs.ReadFile)
	r.srv = testutil.NewServer(t, func(app *tests.TestApp) {
		r.app = app
		r.jobs, err = jobs.New(app, jobs.Options{DataRoot: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		r.jobs.ShutdownOnCleanup(t)
		r.svc = disks.New(app, disks.Options{Exec: r.box.Exec, FS: r.fs, Jobs: r.jobs, Usage: r.usage, Confirm: r.tokens, Apps: r.apps, Units: r,
			AppsInstalled: func(context.Context) (bool, error) {
				if r.installed == nil {
					return true, nil
				}
				return r.installed()
			},
			IsMountPoint: func(p string) bool { return r.mountedAt == nil || r.mountedAt(p) },
			MountInfo: func() ([]byte, error) {
				if r.mountinfo != "" {
					return []byte(r.mountinfo), nil
				}
				return []byte("40 30 8:1 /srv/yard /srv/yard rw,relatime master:1 - ext4 /dev/sda1 rw\n"), nil
			},
			OnBackupDiskReady: func(serial string) { r.ready = append(r.ready, serial) },
			OnDiskReady:       func(v disks.View) { r.diskReady = append(r.diskReady, v.Name+"@"+v.Mount) },
			Busy: func(serial string) string {
				if r.busy == nil {
					return ""
				}
				return r.busy(serial)
			},
			Now: func() time.Time { return r.clock }, Sleep: func(context.Context, time.Duration) error { return nil }})
		app.OnServe().BindFunc(func(se *core.ServeEvent) error {
			r.svc.Routes(se.Router)
			return se.Next()
		})
	})
	users, _ := r.app.FindCollectionByNameOrId("users")
	u := core.NewRecord(users)
	u.Set("linuxName", "jelle")
	u.Set("role", auth.RoleAdmin)
	u.SetPassword("a long password for jelle")
	if err := r.app.Save(u); err != nil {
		t.Fatal(err)
	}
	r.token, _ = u.NewAuthToken()
	if err := r.svc.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *rig) do(method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", r.token)
	return r.srv.Do(req)
}

func (r *rig) wait(rec *httptest.ResponseRecorder) jobs.View {
	r.t.Helper()
	if rec.Code != http.StatusAccepted {
		r.t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var out struct {
		JobID string `json:"jobId"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	select {
	case <-r.jobs.Done(out.JobID):
	case <-time.After(20 * time.Second):
		r.t.Fatal("job did not finish")
	}
	job, err := r.app.FindRecordById("jobs", out.JobID)
	if err != nil {
		r.t.Fatal(err)
	}
	return jobs.View{Status: job.GetString("status"), Error: job.GetString("error")}
}

func (r *rig) seed(serial, name, role, mount, uuid, fs string, managed bool) *core.Record {
	col, _ := r.app.FindCollectionByNameOrId("disks")
	rec := core.NewRecord(col)
	rec.Set("serial", serial)
	rec.Set("name", name)
	rec.Set("role", role)
	rec.Set("mount", mount)
	rec.Set("uuid", uuid)
	rec.Set("fs", fs)
	rec.Set("managed", managed)
	if err := r.app.Save(rec); err != nil {
		r.t.Fatal(err)
	}
	return rec
}

func (r *rig) ranCommands() []string {
	var out []string
	for _, c := range r.box.Exec.Calls()[r.baseline:] {
		out = append(out, c.Line())
	}
	return out
}

func find(vs []disks.View, serial string) (disks.View, bool) {
	for _, v := range vs {
		if v.Serial == serial {
			return v, true
		}
	}
	return disks.View{}, false
}

func TestInventoryAndViews(t *testing.T) {
	r := newRig(t)
	if err := r.svc.RefreshSmart(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	vs := r.svc.Views()
	sys, ok := find(vs, fakehost.SerialSystem)
	if !ok || sys.Role != disks.RoleSystem || sys.Mount != "/" || sys.Kind != "NVMe" || sys.WearUsed != 4 || sys.Health != "ok" {
		t.Fatalf("system disk: %+v", sys)
	}
	if sys.Findings == nil {
		t.Error("a healthy disk's findings must be an empty list, not null: the screens map over it")
	}
	blank, _ := find(vs, fakehost.SerialNew)
	if !blank.New || blank.HasData || blank.Role != "" || blank.Kind != "HDD" {
		t.Errorf("blank disk: %+v", blank)
	}
	// Unrecorded disks that are mounted are new too, but never touched.
	if d1, _ := find(vs, fakehost.SerialData1); !d1.New || !d1.Mounted || !d1.HasData {
		t.Errorf("data1 before recording: %+v", d1)
	}
	// The USB bridge needs -d sat: both attempts show in the commands.
	usb, _ := find(vs, fakehost.SerialBackup)
	if usb.Kind != "USB" || !usb.SmartSupported || usb.Temperature == nil || *usb.Temperature != 31 {
		t.Errorf("usb: %+v", usb)
	}
	cmds := strings.Join(r.ranCommands(), "\n")
	if !strings.Contains(cmds, "smartctl -j -a -n standby /dev/sdd") || !strings.Contains(cmds, "smartctl -j -a -n standby -d sat /dev/sdd") {
		t.Errorf("usb commands:\n%s", cmds)
	}
}

func TestListRequiresAdmin(t *testing.T) {
	r := newRig(t)
	req := httptest.NewRequest(http.MethodGet, "/api/yard/disks", nil)
	if rec := r.srv.Do(req); rec.Code != http.StatusUnauthorized {
		t.Errorf("without a token: %d", rec.Code)
	}
	rec := r.do(http.MethodGet, "/api/yard/disks", "")
	var body struct {
		Disks   []disks.View
		Summary disks.Summary
	}
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &body) != nil || len(body.Disks) != 5 || body.Summary.New != 4 {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	if rec := r.do(http.MethodGet, "/api/yard/disks/nope", ""); rec.Code != http.StatusNotFound {
		t.Errorf("unknown disk: %d", rec.Code)
	}
}

func TestFormatNeedsTypedConfirmation(t *testing.T) {
	r := newRig(t)
	body := `{"mode":"format","name":"data3","fs":"ext4"}`
	// No token: refused before anything runs.
	if rec := r.do(http.MethodPost, "/api/yard/disks/"+fakehost.SerialNew+"/setup", body); rec.Code != http.StatusBadRequest {
		t.Fatalf("setup without confirmation: %d %s", rec.Code, rec.Body)
	}
	// The blank disk needs no typed word; a disk with data does.
	if rec := r.do(http.MethodPost, "/api/yard/disks/"+fakehost.SerialData1+"/erase-confirmation", `{"typed":"yes"}`); rec.Code != http.StatusConflict {
		t.Errorf("mounted disk: %d %s", rec.Code, rec.Body) // mounted, so refused before the typed word is even compared
	}
	if rec := r.do(http.MethodPost, "/api/yard/disks/"+fakehost.SerialBackup+"/erase-confirmation", `{"typed":"yes"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("wrong word: %d %s", rec.Code, rec.Body)
	}
	if rec := r.do(http.MethodPost, "/api/yard/disks/"+fakehost.SerialBackup+"/erase-confirmation", `{"typed":"erase"}`); rec.Code != 200 {
		t.Errorf("right word: %d %s", rec.Code, rec.Body)
	}
	// A token for one disk does not work for another.
	rec := r.do(http.MethodPost, "/api/yard/disks/"+fakehost.SerialNew+"/erase-confirmation", `{"typed":""}`)
	var tok struct{ Token string }
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &tok) != nil || tok.Token == "" {
		t.Fatalf("blank disk token: %d %s", rec.Code, rec.Body)
	}
	other := `{"mode":"format","name":"data3","confirm":"` + tok.Token + `"}`
	if rec := r.do(http.MethodPost, "/api/yard/disks/"+fakehost.SerialBackup+"/setup", other); rec.Code != http.StatusBadRequest {
		t.Errorf("token reused on another disk: %d", rec.Code)
	}
	for _, c := range r.ranCommands() {
		if strings.HasPrefix(c, "wipefs") || strings.HasPrefix(c, "mkfs") || strings.HasPrefix(c, "parted") {
			t.Errorf("destructive command ran without confirmation: %s", c)
		}
	}
}

func TestFormatAndMountNewDisk(t *testing.T) {
	r := newRig(t)
	tok := r.eraseToken(fakehost.SerialNew, "")
	rec := r.do(http.MethodPost, "/api/yard/disks/"+fakehost.SerialNew+"/setup", `{"mode":"format","name":"data3","fs":"xfs","confirm":"`+tok+`"}`)
	if got := r.wait(rec); got.Status != "succeeded" {
		t.Fatalf("job: %+v", got)
	}
	want := []string{
		"apt-get install -y --no-install-recommends parted xfsprogs",
		"wipefs --all /dev/sdc",
		"parted --script /dev/sdc mklabel gpt mkpart data3 xfs 1MiB 100%",
		"mkfs.xfs -f -L data3 /dev/sdc1",
		"blkid -s UUID -o value /dev/sdc1",
		"mount /mnt/data3",
	}
	cmds := r.ranCommands()
	pos := 0
	for _, c := range cmds {
		if pos < len(want) && c == want[pos] {
			pos++
		}
	}
	if pos != len(want) {
		t.Errorf("commands missing %q in order:\n%s", want[pos], strings.Join(cmds, "\n"))
	}
	v, _ := r.svc.ViewOf(fakehost.SerialNew)
	if v.New || v.Role != disks.RoleData || v.Name != "data3" || v.Mount != "/mnt/data3" || !v.Mounted || v.FS != "xfs" {
		t.Errorf("view after setup: %+v", v)
	}
	fstab, err := r.fs.ReadFile("/etc/fstab")
	if err != nil {
		t.Fatal(err)
	}
	if es := disks.BlockEntries(fstab); len(es) != 1 || es[0].Mount != "/mnt/data3" || es[0].FS != "xfs" || !strings.Contains(string(fstab), "nofail") {
		t.Errorf("fstab:\n%s", fstab)
	}
	if _, err := r.fs.Stat("/mnt/data3"); err != nil {
		t.Errorf("mount point not created: %v", err)
	}
	// The setup is audited by its gateways: the endpoint and the destructive commands.
	if n, _ := r.app.CountRecords("audit"); n == 0 {
		t.Error("nothing audited")
	}
}

func (r *rig) eraseToken(serial, typed string) string {
	r.t.Helper()
	rec := r.do(http.MethodPost, "/api/yard/disks/"+serial+"/erase-confirmation", `{"typed":"`+typed+`"}`)
	var out struct{ Token string }
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		r.t.Fatalf("erase token: %d %s", rec.Code, rec.Body)
	}
	return out.Token
}

func TestEjectRefusesWhileAnAppUsesTheDisk(t *testing.T) {
	r := newRig(t)
	rec := r.seed(fakehost.SerialData2, "data2", disks.RoleData, "/mnt/data2", fakehost.UUIDData2, "ext4", true)
	r.apps.apps = []disks.AppMounts{{Slug: "jellyfin", Name: "Jellyfin", Paths: []string{"/mnt/data2/media"}}}
	if err := r.svc.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	out := r.do(http.MethodPost, "/api/yard/disks/"+fakehost.SerialData2+"/eject", "")
	if out.Code != http.StatusConflict || !strings.Contains(out.Body.String(), "Jellyfin") {
		t.Fatalf("eject with an app on it: %d %s", out.Code, out.Body)
	}
	r.apps.apps = nil
	if out := r.do(http.MethodPost, "/api/yard/disks/"+fakehost.SerialData2+"/eject", ""); out.Code != http.StatusNoContent {
		t.Fatalf("eject: %d %s", out.Code, out.Body)
	}
	got, _ := r.app.FindRecordById("disks", rec.Id)
	if !got.GetBool("ejected") {
		t.Error("not marked ejected")
	}
	if !strings.Contains(strings.Join(r.ranCommands(), "\n"), "umount /mnt/data2") {
		t.Error("umount did not run")
	}
	if strings.Join(r.stopped, " ") != "mnt-data2.mount" {
		t.Errorf("mount unit not parked after the unmount: %v", r.stopped)
	}
	// An ejected disk stays unmounted while it is plugged in, even after a poll; mounting it again is the person's call.
	if err := r.svc.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if v, _ := r.svc.ViewOf(fakehost.SerialData2); v.Mounted {
		t.Error("remounted after eject")
	}
}

func TestBackupDiskMountsOnAttach(t *testing.T) {
	r := newRig(t)
	r.seed(fakehost.SerialBackup, "backup-usb", disks.RoleBackup, "/mnt/backup-usb", fakehost.UUIDBackup, "ext4", true)
	if err := r.svc.SyncFstab("system"); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if v, _ := r.svc.ViewOf(fakehost.SerialBackup); !v.Mounted || v.Mount != "/mnt/backup-usb" || v.Role != disks.RoleBackup {
		t.Errorf("backup disk not mounted on attach: %+v", v)
	}
}

// A backup disk that becomes mounted is announced once, so backups can catch up missed runs; a disk that stays mounted is not.
func TestBackupDiskReadyIsAnnouncedOncePerAttach(t *testing.T) {
	r := newRig(t)
	r.seed(fakehost.SerialBackup, "backup-usb", disks.RoleBackup, "/mnt/backup-usb", fakehost.UUIDBackup, "ext4", true)
	if err := r.svc.SyncFstab("system"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := r.svc.Refresh(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if len(r.ready) != 1 || r.ready[0] != fakehost.SerialBackup {
		t.Errorf("announced %v, want the backup disk once", r.ready)
	}
}

// A data disk that becomes mounted is announced too, with its name and mount, so apps can start again; the backup
// hook stays as it was.
func TestDataDiskReadyIsAnnouncedOncePerMount(t *testing.T) {
	r := newRig(t)
	r.seed(fakehost.SerialData1, "data1", disks.RoleData, "/mnt/data1", fakehost.UUIDData1, "ext4", true)
	r.seed(fakehost.SerialBackup, "backup-usb", disks.RoleBackup, "/mnt/backup-usb", fakehost.UUIDBackup, "ext4", true)
	if err := r.svc.SyncFstab("system"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := r.svc.Refresh(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	slices.Sort(r.diskReady)
	if want := []string{"backup-usb@/mnt/backup-usb", "data1@/mnt/data1"}; !slices.Equal(r.diskReady, want) {
		t.Errorf("announced %v, want %v once each", r.diskReady, want)
	}
	if len(r.ready) != 1 || r.ready[0] != fakehost.SerialBackup {
		t.Errorf("backup hook %v, want the backup disk once", r.ready)
	}
}

func TestMountAsIsAndKeep(t *testing.T) {
	r := newRig(t)
	// data1 is mounted already: keep it where it is, without touching fstab.
	rec := r.do(http.MethodPost, "/api/yard/disks/"+fakehost.SerialData1+"/setup", `{"mode":"keep","name":"data1"}`)
	if got := r.wait(rec); got.Status != "succeeded" {
		t.Fatalf("keep: %+v", got)
	}
	v, _ := r.svc.ViewOf(fakehost.SerialData1)
	if v.Role != disks.RoleData || v.Managed || v.Mount != "/mnt/data1" || v.Name != "data1" {
		t.Errorf("kept disk: %+v", v)
	}
	if _, err := r.fs.ReadFile("/etc/fstab"); err == nil {
		t.Error("fstab written for a disk Yard does not manage")
	}
	// The USB disk has an ext4 filesystem: mount it as it is under /mnt.
	rec = r.do(http.MethodPost, "/api/yard/disks/"+fakehost.SerialBackup+"/setup", `{"mode":"mount","name":"usb1","role":"backup"}`)
	if got := r.wait(rec); got.Status != "succeeded" {
		t.Fatalf("mount: %+v", got)
	}
	if v, _ := r.svc.ViewOf(fakehost.SerialBackup); !v.Mounted || v.Role != disks.RoleBackup || v.Mount != "/mnt/usb1" {
		t.Errorf("mounted disk: %+v", v)
	}
	// A blank disk has nothing to mount as it is.
	rec = r.do(http.MethodPost, "/api/yard/disks/"+fakehost.SerialNew+"/setup", `{"mode":"mount","name":"data3"}`)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("mounting a blank disk: %d %s", rec.Code, rec.Body)
	}
}

func TestSetupRefusesBadNamesAndTheSystemDisk(t *testing.T) {
	r := newRig(t)
	for _, name := range []string{"", "Data", "1disk", "system", "has space", "waytoolonganame"} {
		rec := r.do(http.MethodPost, "/api/yard/disks/"+fakehost.SerialBackup+"/setup", `{"mode":"mount","name":"`+name+`"}`)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("name %q: %d", name, rec.Code)
		}
	}
	rec := r.do(http.MethodPost, "/api/yard/disks/"+fakehost.SerialSystem+"/setup", `{"mode":"mount","name":"nvme"}`)
	if rec.Code != http.StatusConflict {
		t.Errorf("system disk: %d %s", rec.Code, rec.Body)
	}
	if rec := r.do(http.MethodPost, "/api/yard/disks/"+fakehost.SerialSystem+"/erase-confirmation", `{"typed":"erase"}`); rec.Code != http.StatusConflict {
		t.Errorf("erase token for the system disk: %d", rec.Code)
	}
}

func TestIgnoreAndUnignore(t *testing.T) {
	r := newRig(t)
	if rec := r.do(http.MethodPost, "/api/yard/disks/"+fakehost.SerialNew+"/ignore", `{"ignore":true}`); rec.Code != http.StatusNoContent {
		t.Fatalf("ignore: %d %s", rec.Code, rec.Body)
	}
	if v, _ := r.svc.ViewOf(fakehost.SerialNew); v.New || v.Role != disks.RoleIgnored {
		t.Errorf("ignored: %+v", v)
	}
	if rec := r.do(http.MethodPost, "/api/yard/disks/"+fakehost.SerialNew+"/ignore", `{"ignore":false}`); rec.Code != http.StatusNoContent {
		t.Fatalf("unignore: %d", rec.Code)
	}
	if v, _ := r.svc.ViewOf(fakehost.SerialNew); !v.New {
		t.Errorf("not new again: %+v", v)
	}
}

func TestSelfTestAndSchedule(t *testing.T) {
	r := newRig(t)
	r.seed(fakehost.SerialData2, "data2", disks.RoleData, "/mnt/data2", fakehost.UUIDData2, "ext4", false)
	ctx := context.Background()
	if err := r.svc.RefreshSmart(ctx, ""); err != nil {
		t.Fatal(err)
	}
	if rec := r.do(http.MethodPost, "/api/yard/disks/"+fakehost.SerialData2+"/test", `{"kind":"long"}`); rec.Code != http.StatusNoContent {
		t.Fatalf("test: %d %s", rec.Code, rec.Body)
	}
	if !strings.Contains(strings.Join(r.ranCommands(), "\n"), "smartctl -t long /dev/sdb") {
		t.Error("smartctl -t long did not run")
	}
	if v, _ := r.svc.ViewOf(fakehost.SerialData2); !v.TestRunning {
		t.Error("test not shown as running")
	}
	// The list carries the disk's own plan.
	if v, _ := r.svc.ViewOf(fakehost.SerialData2); v.Tests == nil || !v.Tests.Short.Enabled || v.Tests.NextShort == nil {
		t.Errorf("view has no test plan: %+v", v.Tests)
	}
	if rec := r.do(http.MethodPost, "/api/yard/disks/"+fakehost.SerialData2+"/test", `{"kind":"short"}`); rec.Code != http.StatusConflict {
		t.Errorf("second test while one runs: %d", rec.Code)
	}
	if rec := r.do(http.MethodPost, "/api/yard/disks/"+fakehost.SerialData2+"/test", `{"kind":"conveyance"}`); rec.Code != http.StatusBadRequest && rec.Code != http.StatusConflict {
		t.Errorf("bad kind: %d", rec.Code)
	}
	body := `{"short":{"enabled":true,"weekday":3,"hour":4},"long":{"enabled":false,"day":15,"hour":1}}`
	rec := r.do(http.MethodPut, "/api/yard/disks/"+fakehost.SerialData2+"/schedule", body)
	var sch disks.Schedule
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &sch) != nil || sch.Short.Weekday != 3 || sch.Long.Enabled {
		t.Fatalf("schedule: %d %s", rec.Code, rec.Body)
	}
	if rec := r.do(http.MethodPut, "/api/yard/disks/"+fakehost.SerialData2+"/schedule", `{"short":{"hour":30},"long":{"day":1}}`); rec.Code != http.StatusBadRequest {
		t.Errorf("bad schedule: %d", rec.Code)
	}
	// After the fake test ends, its result is in the history.
	r.clock = r.clock.Add(10 * time.Minute)
	_ = r.svc.RefreshSmart(ctx, fakehost.SerialData2)
	rec = r.do(http.MethodGet, "/api/yard/disks/"+fakehost.SerialData2, "")
	var d disks.Detail
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &d) != nil || d.Smart == nil || len(d.Smart.Tests) < 2 || d.Smart.Tests[0].Type != "Extended offline" || d.Schedule == nil {
		t.Fatalf("detail: %d %s", rec.Code, rec.Body)
	}
}

func TestSmartFindingsBecomeAlertIssues(t *testing.T) {
	r := newRig(t)
	rec := r.seed(fakehost.SerialData2, "data2", disks.RoleData, "/mnt/data2", fakehost.UUIDData2, "ext4", false)
	// The first reading is the baseline: eight old remaps are not news.
	ctx := context.Background()
	if err := r.svc.RefreshSmart(ctx, fakehost.SerialData2); err != nil {
		t.Fatal(err)
	}
	if issues, _ := r.svc.DiskIssues(); len(issues) != 0 {
		t.Fatalf("issues at baseline: %+v", issues)
	}
	// The example box's data2: the baseline said 0, the disk says 8.
	got, _ := r.app.FindRecordById("disks", rec.Id)
	got.Set("smartBaseline", disks.Baseline{Base: disks.Watched{At: r.clock.AddDate(0, 0, -28)}})
	if err := r.app.Save(got); err != nil {
		t.Fatal(err)
	}
	issues, _ := r.svc.DiskIssues()
	if len(issues) != 1 || issues[0].Key != "smart:"+fakehost.SerialData2+":reallocated" || issues[0].Level != "watch" ||
		issues[0].Title != "data2: 8 sectors were remapped" || !strings.Contains(issues[0].Detail, "replace it if the number grows") || issues[0].Link != "/storage?open="+fakehost.SerialData2 {
		t.Fatalf("issues: %+v", issues)
	}
	v, _ := r.svc.ViewOf(fakehost.SerialData2)
	if v.Health != "watch" || len(v.Findings) != 1 {
		t.Errorf("view: %+v", v)
	}
}

func TestSmartMissingAndInstall(t *testing.T) {
	r := newRig(t)
	// Remove smartctl from the fake box, as on a host without smartmontools.
	r.box.Disks.RemoveSmartmontools()
	_ = r.svc.RefreshSmart(context.Background(), "")
	rec := r.do(http.MethodGet, "/api/yard/disks", "")
	var body struct{ SmartMissing bool }
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if !body.SmartMissing {
		t.Fatalf("not reported missing: %s", rec.Body)
	}
	if got := r.wait(r.do(http.MethodPost, "/api/yard/disks/smart/install", "")); got.Status != "succeeded" {
		t.Fatalf("install: %+v", got)
	}
	cmds := strings.Join(r.ranCommands(), "\n")
	if !strings.Contains(cmds, "apt-get install -y --no-install-recommends smartmontools") {
		t.Errorf("commands:\n%s", cmds)
	}
	rec = r.do(http.MethodGet, "/api/yard/disks", "")
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if body.SmartMissing {
		t.Error("still missing after the install")
	}
}

func TestForgetDetachedDisk(t *testing.T) {
	r := newRig(t)
	r.seed("GONE-1", "old", disks.RoleData, "/mnt/old", "u", "ext4", true)
	if rec := r.do(http.MethodDelete, "/api/yard/disks/GONE-1", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("forget: %d %s", rec.Code, rec.Body)
	}
	if rec := r.do(http.MethodDelete, "/api/yard/disks/"+fakehost.SerialData2, ""); rec.Code != http.StatusNotFound && rec.Code != http.StatusConflict {
		t.Errorf("forgetting an attached unrecorded disk: %d", rec.Code)
	}

}

// A restored database names disks by serial. A present disk whose serial changed is matched by its UUID, Yard's fstab
// block lists every managed disk (all nofail), and a disk that is not here is kept and reported as waiting.
func TestRestoreRecordsMatchesPresentDisksByUUIDAndKeepsTheRest(t *testing.T) {
	r := newRig(t)
	rec := r.seed("OLD-ENCLOSURE-SERIAL", "data2", disks.RoleData, "/mnt/data2", fakehost.UUIDData2, "ext4", true)
	r.seed("GONE-1", "old-backup", disks.RoleBackup, "/mnt/old-backup", "11111111-2222-3333-4444-555555555555", "ext4", true)
	got, err := r.svc.RestoreRecords(context.Background(), "system")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Rebound) != 1 || got.Rebound[0] != "data2" || len(got.Waiting) != 1 || got.Waiting[0] != "old-backup" {
		t.Errorf("report %+v", got)
	}
	fresh, _ := r.app.FindRecordById("disks", rec.Id)
	if fresh.GetString("serial") != fakehost.SerialData2 {
		t.Errorf("serial %q was not rebound", fresh.GetString("serial"))
	}
	fstab, err := r.fs.ReadFile("/etc/fstab")
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{fakehost.UUIDData2 + " /mnt/data2", "11111111-2222-3333-4444-555555555555 /mnt/old-backup", "nofail"} {
		if !strings.Contains(string(fstab), w) {
			t.Errorf("fstab block lacks %q: %s", w, fstab)
		}
	}
	for _, c := range r.ranCommands() {
		if strings.HasPrefix(c, "mkfs") || strings.HasPrefix(c, "wipefs") || strings.HasPrefix(c, "parted") || strings.Contains(c, "old-backup") {
			t.Errorf("a restore must not format or mount a missing disk: %q", c)
		}
	}
}

// The system disk can be reported under a new key. Refresh must follow it: a second record called
// "system" would fail on the unique name and end every disk job with that error.
func TestSystemDiskRecordFollowsADifferentKey(t *testing.T) {
	r := newRig(t)
	if err := r.svc.RefreshSmart(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	rec, err := r.app.FindFirstRecordByData(disks.Collection, "serial", fakehost.SerialSystem)
	if err != nil {
		t.Fatal(err)
	}
	rec.Set("serial", "noserial-old-key")
	if err := r.app.Save(rec); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.Refresh(context.Background()); err != nil {
		t.Fatalf("refresh with the system disk under a new key: %v", err)
	}
	sys, err := r.app.FindAllRecords(disks.Collection, nil)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, x := range sys {
		if x.GetString("role") == disks.RoleSystem {
			n++
			if x.GetString("serial") != fakehost.SerialSystem {
				t.Errorf("the system record kept the old key %q", x.GetString("serial"))
			}
		}
	}
	if n != 1 {
		t.Errorf("%d system records", n)
	}
}

// A sleeping disk is left asleep: the last reading stays, marked as asleep, and nothing counts as an error.
func TestSmartReadKeepsLastReadingOfASleepingDisk(t *testing.T) {
	r := newRig(t)
	r.seed(fakehost.SerialData2, "data2", disks.RoleData, "/mnt/data2", fakehost.UUIDData2, "ext4", false)
	ctx := context.Background()
	if err := r.svc.RefreshSmart(ctx, fakehost.SerialData2); err != nil {
		t.Fatal(err)
	}
	r.box.Disks.SetAsleep(fakehost.SerialData2, true)
	if err := r.svc.RefreshSmart(ctx, fakehost.SerialData2); err != nil {
		t.Fatalf("a sleeping disk is not an error: %v", err)
	}
	asleepInList := func() bool {
		rec := r.do(http.MethodGet, "/api/yard/disks", "")
		var list struct {
			Disks []disks.View `json:"disks"`
		}
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &list) != nil {
			t.Fatalf("list: %d %s", rec.Code, rec.Body)
		}
		for _, v := range list.Disks {
			if v.Serial == fakehost.SerialData2 {
				return v.Asleep
			}
		}
		t.Fatal("disk not in the list")
		return false
	}
	if !asleepInList() {
		t.Error("GET /api/yard/disks did not show asleep: true")
	}
	rec := r.do(http.MethodGet, "/api/yard/disks/"+fakehost.SerialData2, "")
	var d disks.Detail
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &d) != nil || d.Smart == nil {
		t.Fatalf("detail: %d %s", rec.Code, rec.Body)
	}
	if !d.Smart.Asleep || !d.Smart.Supported || d.Smart.Reallocated != 8 {
		t.Errorf("asleep detail did not keep the last reading: %+v", d.Smart)
	}
	if v, _ := r.svc.ViewOf(fakehost.SerialData2); !v.SmartSupported || !v.Asleep {
		t.Error("the disk lost its health while asleep, or the list does not say it sleeps")
	}
	// Awake again: a fresh reading clears the mark.
	r.box.Disks.SetAsleep(fakehost.SerialData2, false)
	_ = r.svc.RefreshSmart(ctx, fakehost.SerialData2)
	rec = r.do(http.MethodGet, "/api/yard/disks/"+fakehost.SerialData2, "")
	d = disks.Detail{}
	_ = json.Unmarshal(rec.Body.Bytes(), &d)
	if d.Smart == nil || d.Smart.Asleep {
		t.Errorf("still asleep after waking: %+v", d.Smart)
	}
	if asleepInList() {
		t.Error("the list still says asleep after waking")
	}
}

func TestAMoveHoldsTheDisk(t *testing.T) {
	r := newRig(t)
	r.seedData(fakehost.SerialData2, "data2", "/mnt/data2", fakehost.UUIDData2)
	r.busy = func(serial string) string {
		if serial == fakehost.SerialData2 {
			return "A move is copying files to or from this disk (Photos to data2)."
		}
		return ""
	}
	for name, out := range map[string]*httptest.ResponseRecorder{
		"eject":  r.do(http.MethodPost, "/api/yard/disks/"+fakehost.SerialData2+"/eject", ""),
		"use":    r.putUse(fakehost.SerialData2, `{"use":["apps"]}`),
		"forget": r.do(http.MethodDelete, "/api/yard/disks/"+fakehost.SerialData2, ""),
	} {
		if out.Code != http.StatusConflict || !strings.Contains(out.Body.String(), "A move is copying") {
			t.Errorf("%s while a move runs: %d %s", name, out.Code, out.Body)
		}
	}
	r.busy = nil
	if out := r.putUse(fakehost.SerialData2, `{"use":["apps"]}`); out.Code != http.StatusOK {
		t.Errorf("use after the move: %d %s", out.Code, out.Body)
	}
}

func TestMountUnitNames(t *testing.T) {
	for path, want := range map[string]string{
		"/mnt/vmdata1": "mnt-vmdata1.mount",
		"/mnt/my-disk": `mnt-my\x2ddisk.mount`,
		"/mnt/a b/":    `mnt-a\x20b.mount`,
		"/":            "-.mount",
	} {
		if got := disks.MountUnit(path); got != want {
			t.Errorf("MountUnit(%q) = %q, want %q", path, got, want)
		}
	}
}
