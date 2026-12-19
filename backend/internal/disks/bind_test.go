// @file bind_test.go
// @description Tests of the box-wide Apps disk against the temporary PocketBase app and the example box: PUT /disks/{serial}/use making and removing the /srv/yard/apps bind (folder, fstab line, exact mount and umount commands, audit), the pending answer once apps are installed, the refusals that name apps holding state, the missing-disk guard for paths under /srv/yard/apps, Eject taking the bind down first, and the first-run setup giving a disk the apps.
package disks_test

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"ganigeorgiev.com/pocketbase/dbx"

	"yard/internal/diskguard"
	"yard/internal/disks"
	"yard/internal/fakehost"
)

type useAnswer struct {
	disks.View
	AppsBind string `json:"appsBind"`
	Note     string `json:"note"`
}

// filesOnly sets the disk's recorded use to files, as a disk that was given the Files use alone.
func (r *rig) filesOnly(serial string) {
	r.t.Helper()
	recs, _ := r.app.FindAllRecords("disks", dbx.HashExp{"serial": serial})
	recs[0].Set("use", []string{"files"})
	if err := r.app.Save(recs[0]); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) fstab() string {
	b, err := r.fs.ReadFile("/etc/fstab")
	if err != nil {
		return ""
	}
	return string(b)
}

// trackBind makes /srv/yard/apps a mount point from the first `mount` of it until the next `umount`, as the host would.
func (r *rig) trackBind() {
	r.mountedAt = func(p string) bool {
		mounted := false
		for _, c := range r.box.Exec.Calls() {
			if len(c.Args) == 1 && c.Args[0] == p {
				mounted = c.Name == "mount" || (c.Name != "umount" && mounted)
			}
		}
		return mounted
	}
}

// changes are the mount and umount commands since the baseline, in order.
func (r *rig) changes() []string {
	out := []string{}
	for _, l := range r.ranCommands() {
		if strings.HasPrefix(l, "mount ") || strings.HasPrefix(l, "umount ") {
			out = append(out, l)
		}
	}
	return out
}

func (r *rig) ranLine(want string) bool {
	for _, l := range r.changes() {
		if strings.HasSuffix(l, want) {
			return true
		}
	}
	return false
}

const bindLine = "/mnt/data1/yard-apps /srv/yard/apps none bind,nofail,x-systemd.requires-mounts-for=/mnt/data1 0 0"

func TestGivingTheAppsMakesTheBindWhileNoAppIsInstalled(t *testing.T) {
	r := newRig(t)
	r.seedData(fakehost.SerialData1, "data1", "/mnt/data1", fakehost.UUIDData1)
	r.filesOnly(fakehost.SerialData1)
	r.trackBind()
	r.installed = func() (bool, error) { return false, nil }
	if err := r.svc.SyncFstab("test"); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	r.baseline = len(r.box.Exec.Calls())

	rec := r.putUse(fakehost.SerialData1, `{"use":["apps","files"]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("put: %d %s", rec.Code, rec.Body)
	}
	var out useAnswer
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out.AppsBind != disks.BindMade || !out.AppsBound || !strings.Contains(out.Note, "/srv/yard/apps now comes from data1") {
		t.Errorf("answer: %+v", out)
	}
	if !strings.Contains(r.fstab(), bindLine+"\n# END yard") {
		t.Errorf("fstab has no bind line:\n%s", r.fstab())
	}
	if _, err := r.fs.Stat("/mnt/data1/yard-apps"); err != nil {
		t.Errorf("the folder on the disk was not made: %v", err)
	}
	if !reflect.DeepEqual(r.changes(), []string{"mount /srv/yard/apps"}) {
		t.Errorf("commands: %q", r.changes())
	}
	if n, _ := r.app.CountRecords("audit", dbx.HashExp{"action": "disk.apps-bind"}); n != 1 {
		t.Errorf("disk.apps-bind audit records: %d", n)
	}
	// Yard's state stays in /srv/yard and a bound /srv/yard/apps means state is on that disk.
	if p := r.svc.StoragePlaces(); p.Apps == nil || p.Apps.Serial != fakehost.SerialData1 {
		t.Errorf("places: %+v", p.Apps)
	}
	if got := r.svc.BindedMount(); got != "/mnt/data1" {
		t.Errorf("bound mount = %q", got)
	}
	// The disk's own fstab line survives a later rewrite of the block.
	if err := r.svc.SyncFstab("test"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.fstab(), bindLine) || !strings.Contains(r.fstab(), "UUID="+fakehost.UUIDData1) {
		t.Errorf("sync lost a line:\n%s", r.fstab())
	}
}

// Yard's own mount of /srv/yard is private (a container made before rslave): the bind would never reach it, so nothing is written.
func TestGivingTheAppsIsRefusedWhileYardsMountOfSrvYardIsPrivate(t *testing.T) {
	r := newRig(t)
	r.seedData(fakehost.SerialData1, "data1", "/mnt/data1", fakehost.UUIDData1)
	r.filesOnly(fakehost.SerialData1)
	r.trackBind()
	r.installed = func() (bool, error) { return false, nil }
	r.mountinfo = "40 30 8:1 /srv/yard /srv/yard rw,relatime - ext4 /dev/sda1 rw\n"
	r.baseline = len(r.box.Exec.Calls())
	rec := r.putUse(fakehost.SerialData1, `{"use":["apps","files"]}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "Yard's container cannot see a disk bound under /srv/yard yet. Update Yard first, then choose the Apps disk again.") {
		t.Fatalf("409: %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(r.fstab(), "/srv/yard/apps") || len(r.ranCommands()) != 0 {
		t.Errorf("the host was touched: %q\n%s", r.ranCommands(), r.fstab())
	}
	if _, err := r.fs.Stat("/mnt/data1/yard-apps"); err == nil {
		t.Error("the folder was made")
	}
	if got := r.viewOf(fakehost.SerialData1).Use; !reflect.DeepEqual(got, []string{"files"}) {
		t.Errorf("use = %v", got)
	}
}

func TestPropagatesTo(t *testing.T) {
	const slave = "41 30 8:1 /srv/yard /srv/yard rw,relatime master:3 - ext4 /dev/sda1 rw\n"
	const shared = "41 30 8:1 /srv/yard /srv/yard rw,relatime shared:7 - ext4 /dev/sda1 rw\n"
	const private = "41 30 8:1 /srv/yard /srv/yard rw,relatime - ext4 /dev/sda1 rw\n"
	const root = "30 1 8:1 / / rw,relatime shared:1 - ext4 /dev/sda1 rw\n"
	for name, c := range map[string]struct {
		info string
		want bool
	}{
		"slave":                         {root + slave, true},
		"shared":                        {root + shared, true},
		"private":                       {root + private, false},
		"private under a shared root":   {root + private, false},
		"no own mount, the shared root": {root, true},
		"nothing":                       {"", false},
		"the longest mount decides":     {slave + "42 41 8:1 /srv/yard/apps /srv/yard/apps rw - ext4 x rw\n", true},
	} {
		if got := disks.PropagatesTo([]byte(c.info), "/srv/yard"); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

func TestGivingTheAppsWithAppsInstalledMakesNoBind(t *testing.T) {
	r := newRig(t)
	r.seedData(fakehost.SerialData1, "data1", "/mnt/data1", fakehost.UUIDData1)
	r.filesOnly(fakehost.SerialData1)
	r.trackBind()
	r.installed = func() (bool, error) { return true, nil }
	r.baseline = len(r.box.Exec.Calls())
	rec := r.putUse(fakehost.SerialData1, `{"use":["apps","files"]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("put: %d %s", rec.Code, rec.Body)
	}
	var out useAnswer
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out.AppsBind != disks.BindPending || out.AppsBound || !strings.Contains(out.Note, "Move app data") || !strings.Contains(out.Note, "only once") {
		t.Errorf("answer: %+v", out)
	}
	if strings.Contains(r.fstab(), "/srv/yard/apps") || len(r.changes()) != 0 {
		t.Errorf("a bind was made: %q\n%s", r.changes(), r.fstab())
	}
	if got := r.viewOf(fakehost.SerialData1).Use; !reflect.DeepEqual(got, []string{"apps", "files"}) {
		t.Errorf("use = %v", got)
	}
	// New apps still go to the system disk.
	if p := r.svc.StoragePlaces(); p.Apps == nil || p.Apps.Serial != fakehost.SerialSystem {
		t.Errorf("places: %+v", p.Apps)
	}
}

func TestTakingTheAppsAwayRemovesTheBind(t *testing.T) {
	r := newRig(t)
	r.seedData(fakehost.SerialData1, "data1", "/mnt/data1", fakehost.UUIDData1)
	r.filesOnly(fakehost.SerialData1)
	r.trackBind()
	r.installed = func() (bool, error) { return false, nil }
	if rec := r.putUse(fakehost.SerialData1, `{"use":["apps","files"]}`); rec.Code != 200 {
		t.Fatalf("give: %d %s", rec.Code, rec.Body)
	}
	r.baseline = len(r.box.Exec.Calls())
	rec := r.putUse(fakehost.SerialData1, `{"use":["files"]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("take: %d %s", rec.Code, rec.Body)
	}
	var out useAnswer
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out.AppsBind != disks.BindRemoved || out.AppsBound {
		t.Errorf("answer: %+v", out)
	}
	if strings.Contains(r.fstab(), "/srv/yard/apps") || !strings.Contains(r.fstab(), "UUID="+fakehost.UUIDData1) {
		t.Errorf("fstab:\n%s", r.fstab())
	}
	if !reflect.DeepEqual(r.changes(), []string{"umount /srv/yard/apps"}) {
		t.Errorf("commands: %q", r.changes())
	}
	if !contains(r.stopped, "srv-yard-apps.mount") {
		t.Errorf("units stopped: %v", r.stopped)
	}
	if n, _ := r.app.CountRecords("audit", dbx.HashExp{"action": "disk.apps-bind"}); n != 2 {
		t.Errorf("disk.apps-bind audit records: %d", n)
	}
}

func TestTakingTheAppsAwayIsRefusedWhileAppsLiveOnTheBind(t *testing.T) {
	r := newRig(t)
	r.seedData(fakehost.SerialData1, "data1", "/mnt/data1", fakehost.UUIDData1)
	r.filesOnly(fakehost.SerialData1)
	r.trackBind()
	r.installed = func() (bool, error) { return false, nil }
	if rec := r.putUse(fakehost.SerialData1, `{"use":["apps","files"]}`); rec.Code != 200 {
		t.Fatalf("give: %d %s", rec.Code, rec.Body)
	}
	r.installed = func() (bool, error) { return true, nil }
	r.apps.apps = []disks.AppMounts{{Slug: "drift", Name: "Drift", Paths: []string{"/srv/yard/apps/drift/data"}}}
	r.baseline = len(r.box.Exec.Calls())
	rec := r.putUse(fakehost.SerialData1, `{"use":["files"]}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "Drift keeps app data on this disk") || !strings.Contains(rec.Body.String(), "Move app data") {
		t.Fatalf("409: %d %s", rec.Code, rec.Body)
	}
	if !strings.Contains(r.fstab(), bindLine) || len(r.changes()) != 0 {
		t.Errorf("a refused change touched the host: %q", r.changes())
	}
}

// State is told from files: an app's state on a disk stops it losing apps, its files do not.
func TestTakingTheAppsAwayIsRefusedWhileAnAppKeepsStateThere(t *testing.T) {
	r := newRig(t)
	r.seedData(fakehost.SerialData1, "data1", "/mnt/data1", fakehost.UUIDData1)
	r.apps.apps = []disks.AppMounts{
		{Slug: "drift", Name: "Drift", Paths: []string{"/mnt/data1/apps/drift/data", "/mnt/data1/apps/drift/storage"}, Files: []string{"/mnt/data1/apps/drift/storage"}},
		{Slug: "harbour", Name: "Harbour", Paths: []string{"/mnt/data1/apps/harbour/mail"}, Files: []string{"/mnt/data1/apps/harbour/mail"}},
	}
	rec := r.putUse(fakehost.SerialData1, `{"use":["files"]}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "Drift keeps app data on this disk") || strings.Contains(rec.Body.String(), "Harbour") {
		t.Fatalf("409: %d %s", rec.Code, rec.Body)
	}
	if got := r.viewOf(fakehost.SerialData1).Use; !reflect.DeepEqual(got, []string{"apps", "files"}) {
		t.Errorf("a refused change was stored: %v", got)
	}
	r.apps.apps = r.apps.apps[1:]
	if rec := r.putUse(fakehost.SerialData1, `{"use":["files"]}`); rec.Code != 200 {
		t.Errorf("only files left: %d %s", rec.Code, rec.Body)
	}
}

func TestGivingTheAppsToADiskThatIsNotMountedIsRefused(t *testing.T) {
	r := newRig(t)
	r.seedData(fakehost.SerialData1, "data1", "/mnt/data1", fakehost.UUIDData1)
	r.filesOnly(fakehost.SerialData1)
	r.trackBind()
	r.installed = func() (bool, error) { return false, nil }
	if err := r.svc.Eject(context.Background(), "test", fakehost.SerialData1); err != nil {
		t.Fatal(err)
	}
	r.baseline = len(r.box.Exec.Calls())
	rec := r.putUse(fakehost.SerialData1, `{"use":["apps","files"]}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "not ready") {
		t.Fatalf("409: %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(r.fstab(), "/srv/yard/apps") || len(r.changes()) != 0 {
		t.Errorf("host touched: %q", r.changes())
	}
}

func TestGuardCountsTheBoundDiskForPathsUnderTheAppsFolder(t *testing.T) {
	r := newRig(t)
	r.seedData(fakehost.SerialData1, "data1", "/mnt/data1", fakehost.UUIDData1)
	r.filesOnly(fakehost.SerialData1)
	r.trackBind()
	r.installed = func() (bool, error) { return false, nil }
	if rec := r.putUse(fakehost.SerialData1, `{"use":["apps","files"]}`); rec.Code != 200 {
		t.Fatalf("give: %d %s", rec.Code, rec.Body)
	}
	paths := []string{"/srv/yard/apps/drift", "/srv/yard/apps/drift/data"}
	if got := r.svc.Missing(paths); len(got) != 0 {
		t.Errorf("everything mounted: %v", got)
	}
	// /srv/yard/apps is not a mount point: deploying would write onto the system disk.
	r.mountedAt = func(p string) bool { return p != "/srv/yard/apps" }
	if got := r.svc.Missing(paths); !reflect.DeepEqual(got, []string{"unseen:data1"}) {
		t.Errorf("bind missing: %v", got)
	}
	if err := diskguard.Func(r.svc.Missing).Check(paths); err == nil || err.Error() != "Disk data1 is ready, but Yard cannot see its apps folder. Restart Yard." {
		t.Errorf("message: %v", err)
	}
	// A path outside the apps folder is not blamed on it.
	if got := r.svc.Missing([]string{"/srv/yard/other"}); len(got) != 0 {
		t.Errorf("unrelated path: %v", got)
	}
	// The disk itself is away (ejected): its name, once.
	r.mountedAt = nil
	r.apps.apps = nil
	if err := r.svc.Eject(context.Background(), "test", fakehost.SerialData1); err != nil {
		t.Fatal(err)
	}
	if got := r.svc.Missing(paths); !reflect.DeepEqual(got, []string{"data1"}) {
		t.Errorf("disk away: %v", got)
	}
	if p := r.svc.StoragePlaces(); p.Apps != nil || !strings.Contains(p.Reason, "Disk data1, which holds the apps' data, is not ready") {
		t.Errorf("places while away: %+v", p)
	}
}

func TestGuardWithoutABindLeavesAppsPathsAlone(t *testing.T) {
	r := newRig(t)
	r.mountedAt = func(string) bool { return false }
	if got := r.svc.Missing([]string{"/srv/yard/apps/drift/data"}); len(got) != 0 {
		t.Errorf("no bind configured: %v", got)
	}
}

func TestEjectTakesTheBindDownFirstAndRefusesWhileAppsRunOnIt(t *testing.T) {
	r := newRig(t)
	r.seedData(fakehost.SerialData1, "data1", "/mnt/data1", fakehost.UUIDData1)
	r.filesOnly(fakehost.SerialData1)
	r.trackBind()
	r.installed = func() (bool, error) { return false, nil }
	if rec := r.putUse(fakehost.SerialData1, `{"use":["apps","files"]}`); rec.Code != 200 {
		t.Fatalf("give: %d %s", rec.Code, rec.Body)
	}
	r.apps.apps = []disks.AppMounts{{Slug: "drift", Name: "Drift", Paths: []string{"/srv/yard/apps/drift/data"}}}
	if err := r.svc.Eject(context.Background(), "test", fakehost.SerialData1); err == nil || !strings.Contains(err.Error(), "Drift still use") {
		t.Fatalf("eject with an app on the bind: %v", err)
	}
	r.apps.apps = nil
	r.baseline = len(r.box.Exec.Calls())
	if err := r.svc.Eject(context.Background(), "test", fakehost.SerialData1); err != nil {
		t.Fatal(err)
	}
	want := []string{"umount /srv/yard/apps", "umount /mnt/data1"}
	if got := r.changes(); !reflect.DeepEqual(got, want) {
		t.Errorf("commands: %q, want %q", got, want)
	}
	// The line stays: the bind comes back when the disk does.
	if !strings.Contains(r.fstab(), bindLine) {
		t.Error("eject removed the bind line")
	}
}

func TestTheBindComesBackWhenItsDiskIsMountedAgain(t *testing.T) {
	r := newRig(t)
	r.seedData(fakehost.SerialData1, "data1", "/mnt/data1", fakehost.UUIDData1)
	r.filesOnly(fakehost.SerialData1)
	r.trackBind()
	r.installed = func() (bool, error) { return false, nil }
	if rec := r.putUse(fakehost.SerialData1, `{"use":["apps","files"]}`); rec.Code != 200 {
		t.Fatalf("give: %d %s", rec.Code, rec.Body)
	}
	if err := r.svc.Eject(context.Background(), "test", fakehost.SerialData1); err != nil {
		t.Fatal(err)
	}
	r.mountedAt = func(p string) bool { return p != "/srv/yard/apps" }
	r.baseline = len(r.box.Exec.Calls())
	if rec := r.do(http.MethodPost, "/api/yard/disks/"+fakehost.SerialData1+"/mount", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("mount: %d %s", rec.Code, rec.Body)
	}
	want := []string{"mount /mnt/data1", "mount /srv/yard/apps"}
	if got := r.changes(); !reflect.DeepEqual(got, want) {
		t.Errorf("commands: %q, want %q", got, want)
	}
}

func TestForgetRefusesTheDiskTheAppsComeFrom(t *testing.T) {
	r := newRig(t)
	// A disk that is away (not in the box) whose folder the fstab block binds onto /srv/yard/apps.
	r.seed("GONE-1", "old", disks.RoleData, "/mnt/old", "11111111-2222-3333-4444-555555555555", "ext4", true)
	block := "# BEGIN yard\n/mnt/old/yard-apps /srv/yard/apps none bind,nofail,x-systemd.requires-mounts-for=/mnt/old 0 0\n# END yard\n"
	if err := r.fs.WriteFile("test", "/etc/fstab", []byte(block), 0o644, nil); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.Forget("test", "GONE-1"); err == nil || !strings.Contains(err.Error(), "/srv/yard/apps comes from this disk") {
		t.Errorf("forget: %v", err)
	}
}

func TestSetupForAppsGivesTheBindOnlyWhenAppsAreNamedAndNoneIsInstalled(t *testing.T) {
	for _, c := range []struct {
		name, use string
		installed bool
		bound     bool
	}{
		{"apps named, none installed", `"use":["apps"],`, false, true},
		{"apps named, one installed", `"use":["apps"],`, true, false},
		{"files only", `"use":["files"],`, false, false},
		{"use not named (the default, both)", ``, false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t)
			r.trackBind()
			r.installed = func() (bool, error) { return c.installed, nil }
			tok := r.eraseToken(fakehost.SerialNew, "")
			rec := r.do(http.MethodPost, "/api/yard/disks/"+fakehost.SerialNew+"/setup", `{"mode":"format","name":"fast","fs":"ext4",`+c.use+`"confirm":"`+tok+`"}`)
			if got := r.wait(rec); got.Status != "succeeded" {
				t.Fatalf("job: %+v", got)
			}
			line := "/mnt/fast/yard-apps /srv/yard/apps none bind,nofail,x-systemd.requires-mounts-for=/mnt/fast 0 0"
			if has := strings.Contains(r.fstab(), line); has != c.bound {
				t.Errorf("bind line present = %v, want %v:\n%s", has, c.bound, r.fstab())
			}
			if has := r.ranLine("mount /srv/yard/apps"); has != c.bound {
				t.Errorf("mount of the bind ran = %v, want %v: %q", has, c.bound, r.changes())
			}
		})
	}
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}
