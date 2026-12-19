// @file service_test.go
// @description Service and endpoint tests against a temporary PocketBase app, the fake host gateways and a temporary host root: what Create writes and runs (exact argv), the testparm gate, the first-use install, validation, authorization and the recycle clean-up.
package shares

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"

	"yard/internal/auth"
	"yard/internal/hostexec"
	"yard/internal/hostfs"
	"yard/internal/jobs"
	"yard/internal/sysbus"
	"yard/internal/testutil"
)

// StaticFolders is a fixed folder list, for tests that need no records.
type StaticFolders []Folder

// List implements Folders.
func (s StaticFolders) List(context.Context) ([]Folder, error) {
	return append([]Folder(nil), s...), nil
}

type harness struct {
	srv    *testutil.Server
	svc    *Service
	exec   *hostexec.Fake
	bus    *sysbus.Fake
	files  *ownerFiles
	root   string
	jobs   *jobs.Runner
	ready  chan struct{}
	admin  string
	member string
	ids    map[string]string // linux name -> user id
	// testparmFails makes `testparm` exit 1.
	testparmFails bool
	now           time.Time
}

// Folder record ids of the harness (explicit, 15 characters, so tests can name them).
const (
	fMedia = "foldermedia0001"
	fTM    = "foldertm0000001"
	fEtc   = "folderetc000001"
)

// seedFolders makes the disks and folders a share can point at, the way the folders feature stores them: a path relative
// to the disk's mount.
func seedFolders(t *testing.T, app core.App) {
	t.Helper()
	dcol, err := app.FindCollectionByNameOrId("disks")
	if err != nil {
		t.Fatal(err)
	}
	fcol, err := app.FindCollectionByNameOrId("folders")
	if err != nil {
		t.Fatal(err)
	}
	disk := map[string]string{}
	for _, d := range []struct{ name, role, mount string }{{"data", "data", "/mnt/data"}, {"backup", "backup", "/mnt/backup"}, {"system", "system", "/"}} {
		rec := core.NewRecord(dcol)
		rec.Set("name", d.name)
		rec.Set("serial", "serial-"+d.name)
		rec.Set("role", d.role)
		rec.Set("mount", d.mount)
		if err := app.Save(rec); err != nil {
			t.Fatal(err)
		}
		disk[d.name] = rec.Id
	}
	for _, f := range []struct{ id, name, disk, path string }{
		{fMedia, "Media", "data", "Media"}, {"folderphotos001", "Photos", "data", "Photos"}, {fTM, "Time Machine", "backup", "TimeMachine"}, {fEtc, "Oops", "system", "etc/samba"},
	} {
		rec := core.NewRecord(fcol)
		rec.Id = f.id
		rec.Set("name", f.name)
		rec.Set("disk", disk[f.disk])
		rec.Set("path", f.path)
		if err := app.Save(rec); err != nil {
			t.Fatal(err)
		}
	}
}

func newHarness(t *testing.T, sambaInstalled bool) *harness {
	t.Helper()
	h := &harness{ready: make(chan struct{}, 4), ids: map[string]string{}, now: time.Date(2026, 10, 29, 12, 0, 0, 0, time.UTC)}
	h.exec = hostexec.NewFake(hostexec.Options{})
	h.bus = sysbus.NewFake(sysbus.Options{})
	h.root = t.TempDir()
	var err error
	fsys, err := hostfs.New(hostfs.Options{Root: h.root})
	if err != nil {
		t.Fatal(err)
	}
	h.files = &ownerFiles{FS: fsys, owners: map[string]hostfs.Owner{}}
	if !sambaInstalled {
		h.bus.SetUnit(sysbus.UnitStatus{Name: smbUnit, LoadState: "not-found", ActiveState: "inactive", SubState: "dead"})
		h.bus.SetUnit(sysbus.UnitStatus{Name: wsddUnit, LoadState: "not-found", ActiveState: "inactive", SubState: "dead"})
	}
	h.exec.Handle(func(c hostexec.Cmd) (hostexec.Answer, bool) {
		switch {
		case c.Name == "useradd":
			// The host gets the share account, as useradd would make it.
			if err := os.MkdirAll(filepath.Join(h.root, "etc"), 0o755); err != nil {
				t.Error(err)
			}
			passwd := filepath.Join(h.root, "etc", "passwd")
			old, _ := os.ReadFile(passwd)
			if err := os.WriteFile(passwd, append(old, []byte("yardshare:x:990:990::/nonexistent:/usr/sbin/nologin\n")...), 0o644); err != nil {
				t.Error(err)
			}
		case c.Name == "testparm" && h.testparmFails:
			return hostexec.Answer{ExitCode: 1, Stderr: "Unknown parameter encountered: \"bogus\""}, true
		case c.Name == "apt-get" && len(c.Args) > 0 && c.Args[0] == "install":
			pkg := c.Args[len(c.Args)-1]
			if pkg == "samba" {
				h.bus.SetUnit(sysbus.UnitStatus{Name: smbUnit, LoadState: "loaded", ActiveState: "active", SubState: "running", UnitFileState: "enabled"})
			}
			if pkg == "avahi-daemon" {
				h.bus.SetUnit(sysbus.UnitStatus{Name: avahiUnit, LoadState: "loaded", ActiveState: "inactive", SubState: "dead", UnitFileState: "enabled"})
			}
			if pkg == "wsdd2" {
				h.bus.SetUnit(sysbus.UnitStatus{Name: wsddUnit, LoadState: "loaded", ActiveState: "inactive", SubState: "dead", UnitFileState: "disabled"})
			}
		}
		return hostexec.Answer{}, true
	})
	h.srv = testutil.NewServer(t, func(app *tests.TestApp) {
		r, err := jobs.New(app, jobs.Options{DataRoot: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		r.ShutdownOnCleanup(t)
		h.jobs = r
		seedFolders(t, app)
		h.svc = New(app, Options{
			Exec: h.exec, Bus: h.bus, Files: h.files, Jobs: r, Folders: RecordFolders{App: app},
			HostName:   h.bus.Hostname,
			Interfaces: func() []string { return []string{"enp3s0", "lo"} },
			Hosts:      HomeHosts(),
			Sizer:      func(context.Context, Folder) (int64, error) { return 1234, nil },
			OnReady:    func() { h.ready <- struct{}{} },
			Now:        func() time.Time { return h.now },
		})
		app.OnServe().BindFunc(func(se *core.ServeEvent) error {
			h.svc.Routes(se.Router)
			return se.Next()
		})
	})
	var tok string
	h.ids["jelle"], tok = newUser(t, h.srv.App, "jelle", auth.RoleAdmin)
	h.admin = tok
	h.ids["sam"], h.member = newUser(t, h.srv.App, "sam", auth.RoleMember)
	h.ids["alex"], _ = newUser(t, h.srv.App, "alex", auth.RoleMember)
	return h
}

func newUser(t *testing.T, app core.App, name, role string) (id, token string) {
	t.Helper()
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	u := core.NewRecord(users)
	u.Set("linuxName", name)
	u.Set("role", role)
	u.SetPassword("a long password for " + name)
	if err := app.Save(u); err != nil {
		t.Fatal(err)
	}
	token, err = u.NewAuthToken()
	if err != nil {
		t.Fatal(err)
	}
	return u.Id, token
}

func (h *harness) do(method, path, token string, body any) *httptest.ResponseRecorder {
	rd := bytes.NewReader(nil)
	if body != nil {
		raw, _ := json.Marshal(body)
		rd = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, path, rd)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", token)
	}
	return h.srv.Do(req)
}

func (h *harness) media() Input {
	return Input{
		Name: "Media", Folder: fMedia, Browseable: true, RecycleDays: 30,
		Access: []AccessInput{{User: h.ids["jelle"], Level: LevelWrite}, {User: h.ids["sam"], Level: LevelRead}},
	}
}

func (h *harness) read(t *testing.T, hostPath string) string {
	t.Helper()
	b, err := h.files.ReadFile(hostPath)
	if err != nil {
		t.Fatalf("read %s: %v", hostPath, err)
	}
	return string(b)
}

func (h *harness) argv() [][]string {
	var out [][]string
	for _, c := range h.exec.Calls() {
		out = append(out, append([]string{c.Name}, c.Args...))
	}
	return out
}

func TestCreateWritesCheckedConfigAndReloads(t *testing.T) {
	h := newHarness(t, true)
	// The person's own smb.conf must survive untouched.
	own := "[global]\n   workgroup = HOME\n\n[Mine]\n   path = /tmp\n"
	if _, err := h.files.MkdirAll("test", "/etc/samba", 0o755, nil); err != nil {
		t.Fatal(err)
	}
	if err := h.files.WriteFile("test", "/etc/samba/smb.conf", []byte(own), 0o644, nil); err != nil {
		t.Fatal(err)
	}
	v, err := h.svc.Create(context.Background(), "user:abc", h.media())
	if err != nil {
		t.Fatal(err)
	}
	if v.Name != "Media" || v.FolderPath != "/mnt/data/Media" || v.Problem != "" {
		t.Fatalf("view %+v", v)
	}
	if v.Paths.Windows != `\\orchard\Media` || v.Paths.Mac != "smb://orchard.local/Media" {
		t.Errorf("paths %+v", v.Paths)
	}

	conf := h.read(t, ConfPath)
	for _, want := range []string{"[Media]", "path = /mnt/data/Media", "valid users = jelle sam", "write list = jelle", "read list = sam", "vfs objects = recycle",
		"hosts allow = 127.0.0.0/8", "interfaces = enp3s0 lo", "server min protocol = SMB2_10"} {
		if !strings.Contains(conf, want) {
			t.Errorf("yard.conf lacks %q:\n%s", want, conf)
		}
	}
	smb := h.read(t, smbConfPath)
	if !strings.HasPrefix(smb, own) || !strings.Contains(smb, "# BEGIN yard\ninclude = /etc/samba/yard.conf\n# END yard") {
		t.Errorf("smb.conf:\n%s", smb)
	}
	if _, err := h.files.ReadFile(candidatePath); err == nil {
		t.Error("the candidate file was left behind")
	}

	want := [][]string{{"useradd", "--system", "--no-create-home", "--user-group", "--shell", "/usr/sbin/nologin", "yardshare"}, {"testparm", "-s", "/etc/samba/yard.conf.new"}}
	if got := h.argv(); !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("commands %v, want %v", got, want)
	}
	// The first time smb.conf includes yard.conf, running smbd is restarted (it registered itself over mDNS with the package's
	// settings, which a reload would not undo); later changes only reload.
	restarts := 0
	for _, c := range h.bus.Calls() {
		if c.Method == "RestartUnit" && c.Args[len(c.Args)-1] == smbUnit {
			restarts++
		}
	}
	if restarts != 1 {
		t.Errorf("smbd restarted %d times on the first apply", restarts)
	}
	// Macs find it: the SMB service and the device icon, no Time Machine.
	svcs := h.bus.PublishedServices()
	if len(svcs) != 2 || svcs[0].Type != sysbus.ServiceSMB || svcs[0].Name != "orchard" {
		t.Errorf("services %+v", svcs)
	}
	recs, err := h.srv.App.FindRecordsByFilter("audit", "action = 'share.create'", "", 0, 0)
	if err != nil || len(recs) != 1 || recs[0].GetString("actor") != "user:abc" || recs[0].GetString("target") != "Media" {
		t.Errorf("audit %v %v", recs, err)
	}

	// A second, identical apply changes nothing and runs nothing.
	n := len(h.exec.Calls())
	if err := h.svc.Reconcile(context.Background(), "system"); err != nil {
		t.Fatal(err)
	}
	if len(h.exec.Calls()) != n {
		t.Errorf("an unchanged apply ran %v", h.argv()[n:])
	}
	other := h.media()
	other.Name = "Other"
	if _, err := h.svc.Create(context.Background(), "user:abc", other); err != nil {
		t.Fatal(err)
	}
	if got := h.argv(); !slices.EqualFunc(got[len(got)-1:], [][]string{{"smbcontrol", "all", "reload-config"}}, slices.Equal) {
		t.Errorf("a later change should reload, ran %v", got)
	}
}

func TestTimeMachineIsAnnounced(t *testing.T) {
	h := newHarness(t, true)
	in := Input{Name: "Time Machine", Folder: fTM, Browseable: true, TimeMachine: true, TMQuotaGB: 500,
		Access: []AccessInput{{User: h.ids["alex"], Level: LevelWrite}}}
	if _, err := h.svc.Create(context.Background(), "user:abc", in); err != nil {
		t.Fatal(err)
	}
	conf := h.read(t, ConfPath)
	if !strings.Contains(conf, "fruit:time machine max size = 500G") {
		t.Errorf("no quota:\n%s", conf)
	}
	var adisk *sysbus.Service
	for _, s := range h.bus.PublishedServices() {
		if s.Type == sysbus.ServiceTimeMachine {
			adisk = &s
		}
	}
	if adisk == nil || !slices.Contains(adisk.Text, "dk0=adVN=Time Machine,adVF=0x82") || !slices.Contains(adisk.Text, "sys=waMa=0,adVF=0x100") {
		t.Errorf("adisk %+v", adisk)
	}
}

func TestTestparmFailureKeepsTheOldConfig(t *testing.T) {
	h := newHarness(t, true)
	if _, err := h.svc.Create(context.Background(), "user:abc", h.media()); err != nil {
		t.Fatal(err)
	}
	before := h.read(t, ConfPath)
	h.testparmFails = true
	other := h.media()
	other.Name = "Other"
	v, err := h.svc.Create(context.Background(), "user:abc", other)
	if err == nil || !strings.Contains(err.Error(), "rejected") {
		t.Fatalf("err %v", err)
	}
	if v.ID == "" {
		t.Error("the saved share is not returned with the warning")
	}
	if h.read(t, ConfPath) != before {
		t.Error("yard.conf changed although testparm failed")
	}
	if _, err := h.files.ReadFile(candidatePath); err == nil {
		t.Error("the candidate file was left behind")
	}
	if st := h.svc.Status(context.Background()); !strings.Contains(st.Error, "rejected") {
		t.Errorf("status error %q", st.Error)
	}
	// Once Samba accepts it again, the next apply catches up.
	h.testparmFails = false
	if err := h.svc.Reconcile(context.Background(), "system"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.read(t, ConfPath), "[Other]") {
		t.Error("the share was not applied after the fix")
	}
}

func TestFirstShareInstallsSambaAsAJob(t *testing.T) {
	h := newHarness(t, false)
	h.bus.SetUnit(sysbus.UnitStatus{Name: avahiUnit, LoadState: "not-found", ActiveState: "inactive", SubState: "dead"})
	v, err := h.svc.Create(context.Background(), "user:abc", h.media())
	if err != nil {
		t.Fatal(err)
	}
	if v.ID == "" {
		t.Fatal("no share saved")
	}
	st := h.svc.Status(context.Background())
	if st.Setup.State != SetupSettingUp || st.Setup.Job == "" {
		t.Fatalf("setup %+v", st.Setup)
	}
	select {
	case <-h.jobs.Done(st.Setup.Job):
	case <-time.After(10 * time.Second):
		t.Fatal("setup job did not finish")
	}
	select {
	case <-h.ready:
	case <-time.After(5 * time.Second):
		t.Fatal("OnReady was not called")
	}
	var apt [][]string
	for _, a := range h.argv() {
		if a[0] == "apt-get" {
			apt = append(apt, a[1:])
		}
	}
	want := [][]string{
		{"update"},
		{"install", "-y", "--no-install-recommends", "samba"},
		{"install", "-y", "--no-install-recommends", "samba-vfs-modules"},
		{"install", "-y", "--no-install-recommends", "wsdd2"},
		{"install", "-y", "--no-install-recommends", "avahi-daemon"},
	}
	if !slices.EqualFunc(apt, want, slices.Equal) {
		t.Errorf("apt %v, want %v", apt, want)
	}
	var enabled, started []string
	for _, c := range h.bus.Calls() {
		switch c.Method {
		case "EnableUnit":
			enabled = append(enabled, c.Args[len(c.Args)-1])
		case "StartUnit":
			started = append(started, c.Args[len(c.Args)-1])
		}
	}
	for _, u := range []string{smbUnit, wsddUnit, avahiUnit} {
		if !slices.Contains(enabled, u) || !slices.Contains(started, u) {
			t.Errorf("%s: enabled %v started %v", u, enabled, started)
		}
	}
	// The ready callback applies the shares; the test plays it.
	if err := h.svc.Reconcile(context.Background(), "system"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.read(t, ConfPath), "[Media]") {
		t.Error("yard.conf was not written after the install")
	}
}

func TestSambaInstalledEarlyStillGetsWsddAndAvahi(t *testing.T) {
	h := newHarness(t, true) // as when the first person had Samba installed before any share
	h.bus.SetUnit(sysbus.UnitStatus{Name: wsddUnit, LoadState: "not-found", ActiveState: "inactive", SubState: "dead"})
	if _, err := h.svc.Create(context.Background(), "user:abc", h.media()); err != nil {
		t.Fatal(err)
	}
	st := h.svc.Status(context.Background())
	if st.Setup.Job == "" {
		t.Fatalf("setup %+v", st.Setup)
	}
	select {
	case <-h.jobs.Done(st.Setup.Job):
	case <-time.After(10 * time.Second):
		t.Fatal("setup job did not finish")
	}
	installed := false
	for _, a := range h.argv() {
		if a[0] == "apt-get" && slices.Contains(a, "wsdd2") {
			installed = true
		}
	}
	if !installed {
		t.Errorf("wsdd2 was not installed: %v", h.argv())
	}
	if !strings.Contains(h.read(t, ConfPath), "[Media]") {
		t.Error("the share was not applied while the setup ran")
	}
}

func TestNoShareNoInstall(t *testing.T) {
	h := newHarness(t, false)
	if err := h.svc.Reconcile(context.Background(), "system"); err != nil {
		t.Fatal(err)
	}
	if len(h.exec.Calls()) != 0 || h.svc.Status(context.Background()).Setup.State != "" {
		t.Errorf("installed Samba for nothing: %v", h.argv())
	}
}

func TestFailedInstallIsReportedAndRetriedLater(t *testing.T) {
	h := newHarness(t, false)
	h.exec.On(hostexec.Answer{ExitCode: 100, Stderr: "E: Unable to locate package samba"}, "apt-get", "install", "-y", "--no-install-recommends", "samba")
	h.exec.On(hostexec.Answer{}, "apt-get", "update")
	h.exec.Handle(nil)
	if _, err := h.svc.Create(context.Background(), "user:abc", h.media()); err != nil {
		t.Fatal(err)
	}
	st := h.svc.Status(context.Background())
	select {
	case <-h.jobs.Done(st.Setup.Job):
	case <-time.After(10 * time.Second):
		t.Fatal("setup job did not finish")
	}
	st = h.svc.Status(context.Background())
	if st.Setup.State != SetupFailed || !strings.Contains(st.Setup.Error, "samba") {
		t.Fatalf("setup %+v", st.Setup)
	}
	if err := h.svc.Reconcile(context.Background(), "system"); err == nil {
		t.Error("a failed install within the pause should be reported")
	}
	apt := 0
	for _, a := range h.argv() {
		if a[0] == "apt-get" && a[1] == "install" {
			apt++
		}
	}
	if apt != 1 {
		t.Errorf("apt ran %d times within the pause", apt)
	}
}

func TestValidation(t *testing.T) {
	h := newHarness(t, true)
	if _, err := h.svc.Create(context.Background(), "u", h.media()); err != nil {
		t.Fatal(err)
	}
	cases := map[string]func(in *Input){
		"bad name":       func(in *Input) { in.Name = "a]\n[global" },
		"unknown folder": func(in *Input) { in.Folder = "nope" },
		"system folder":  func(in *Input) { in.Folder = fEtc },
		"unknown person": func(in *Input) { in.Access = []AccessInput{{User: "ghost", Level: LevelRead}} },
		"bad level":      func(in *Input) { in.Access = []AccessInput{{User: h.ids["sam"], Level: "admin"}} },
		"person twice": func(in *Input) {
			in.Access = []AccessInput{{User: h.ids["sam"], Level: LevelRead}, {User: h.ids["sam"], Level: LevelWrite}}
		},
		"time machine + guests": func(in *Input) { in.TimeMachine, in.Guests, in.RecycleDays = true, true, 0 },
		"time machine + bin":    func(in *Input) { in.TimeMachine = true },
		"limit without tm":      func(in *Input) { in.TMQuotaGB = 10 },
		"negative bin":          func(in *Input) { in.RecycleDays = -1 },
	}
	for name, mutate := range cases {
		in := h.media()
		in.Name = "Another"
		mutate(&in)
		if _, err := h.svc.Create(context.Background(), "u", in); err == nil || !strings.Contains(err.Error(), "invalid share") {
			t.Errorf("%s: err %v", name, err)
		}
	}
	dup := h.media()
	dup.Name = "MEDIA"
	if rec := h.do("POST", "/api/yard/shares", h.admin, dup); rec.Code != http.StatusConflict {
		t.Errorf("duplicate name: %d %s", rec.Code, rec.Body)
	}
	if n, _ := h.srv.App.CountRecords("shares"); n != 1 {
		t.Errorf("%d shares saved", n)
	}
}

func TestEndpoints(t *testing.T) {
	h := newHarness(t, true)
	rec := h.do("POST", "/api/yard/shares", h.admin, h.media())
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	var saved Saved
	if err := json.Unmarshal(rec.Body.Bytes(), &saved); err != nil || saved.Share.ID == "" || saved.Warning != "" {
		t.Fatalf("saved %+v %v", saved, err)
	}

	// Update: sam gets write, the bin is switched off; his old access row is replaced.
	in := h.media()
	in.RecycleDays = 0
	in.Access = []AccessInput{{User: h.ids["sam"], Level: LevelWrite}}
	rec = h.do("PATCH", "/api/yard/shares/"+saved.Share.ID, h.admin, in)
	if rec.Code != http.StatusOK {
		t.Fatalf("update: %d %s", rec.Code, rec.Body)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &saved); err != nil || len(saved.Share.Access) != 1 || saved.Share.Access[0].LinuxName != "sam" || len(saved.Share.Flags) != 0 {
		t.Fatalf("updated %+v %v", saved, err)
	}
	if n, _ := h.srv.App.CountRecords("share_access"); n != 1 {
		t.Errorf("%d access rows", n)
	}

	rec = h.do("GET", "/api/yard/shares", h.admin, nil)
	var list struct {
		Shares []View `json:"shares"`
		Status Status `json:"status"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || len(list.Shares) != 1 || list.Status.Host != "orchard" {
		t.Fatalf("list %d %s", rec.Code, rec.Body)
	}
	if sz := list.Shares[0].SizeBytes; sz != nil {
		t.Errorf("size before it was measured: %d", *sz)
	}
	h.svc.RefreshSizes(context.Background())
	rec = h.do("GET", "/api/yard/shares", h.admin, nil)
	_ = json.Unmarshal(rec.Body.Bytes(), &list)
	if sz := list.Shares[0].SizeBytes; sz == nil || *sz != 1234 {
		t.Errorf("size %v", sz)
	}

	rec = h.do("GET", "/api/yard/shares/options", h.admin, nil)
	var opts struct {
		Folders []Folder `json:"folders"`
		People  []Person `json:"people"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &opts); err != nil || len(opts.Folders) != 4 || len(opts.People) != 3 {
		t.Fatalf("options %d %s", rec.Code, rec.Body)
	}
	if rec := h.do("POST", "/api/yard/shares/apply", h.admin, nil); rec.Code != http.StatusOK {
		t.Errorf("apply: %d %s", rec.Code, rec.Body)
	}

	if rec := h.do("DELETE", "/api/yard/shares/"+saved.Share.ID, h.admin, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(h.read(t, ConfPath), "[Media]") {
		t.Error("the deleted share is still in yard.conf")
	}
	if n, _ := h.srv.App.CountRecords("share_access"); n != 0 {
		t.Errorf("%d access rows left", n)
	}
	// Withdrawn from the network.
	if len(h.bus.PublishedServices()) != 0 {
		t.Errorf("services %+v", h.bus.PublishedServices())
	}
	if rec := h.do("DELETE", "/api/yard/shares/"+saved.Share.ID, h.admin, nil); rec.Code != http.StatusNotFound {
		t.Errorf("delete again: %d", rec.Code)
	}
}

func TestEndpointsAreAdminOnly(t *testing.T) {
	h := newHarness(t, true)
	endpoints := []struct{ method, path string }{
		{"GET", "/api/yard/shares"}, {"GET", "/api/yard/shares/options"}, {"POST", "/api/yard/shares"},
		{"PATCH", "/api/yard/shares/x"}, {"DELETE", "/api/yard/shares/x"}, {"POST", "/api/yard/shares/apply"},
	}
	for _, ep := range endpoints {
		if rec := h.do(ep.method, ep.path, "", map[string]string{}); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without a token: %d", ep.method, ep.path, rec.Code)
		}
		if rec := h.do(ep.method, ep.path, h.member, map[string]string{}); rec.Code != http.StatusForbidden {
			t.Errorf("%s %s as a shares-only account: %d", ep.method, ep.path, rec.Code)
		}
	}
}

func TestPurgeRecycleRemovesOldFilesOnly(t *testing.T) {
	h := newHarness(t, true)
	if _, err := h.svc.Create(context.Background(), "u", h.media()); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(h.root, "mnt/data/Media/.recycle/sam/photos")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	oldFile, newFile := filepath.Join(bin, "old.jpg"), filepath.Join(bin, "new.jpg")
	for _, f := range []string{oldFile, newFile} {
		if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// "Now" is the test clock; the old file was deleted 40 days before it, the new one yesterday.
	if err := os.Chtimes(oldFile, h.now.Add(-40*24*time.Hour), h.now.Add(-40*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(newFile, h.now.Add(-24*time.Hour), h.now.Add(-24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	n, err := h.svc.PurgeRecycle(context.Background(), "system")
	if err != nil || n != 1 {
		t.Fatalf("removed %d, err %v", n, err)
	}
	if _, err := os.Stat(oldFile); err == nil {
		t.Error("the old file is still there")
	}
	if _, err := os.Stat(newFile); err != nil {
		t.Error("the recent file was removed")
	}
}

func TestMissingFolderIsNotServed(t *testing.T) {
	h := newHarness(t, true)
	if _, err := h.svc.Create(context.Background(), "u", h.media()); err != nil {
		t.Fatal(err)
	}
	h.svc.opts.Folders = StaticFolders{}
	views, err := h.svc.List(context.Background())
	if err != nil || len(views) != 1 || views[0].Problem == "" {
		t.Fatalf("views %+v %v", views, err)
	}
	if err := h.svc.Reconcile(context.Background(), "system"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(h.read(t, ConfPath), "[Media]") {
		t.Error("a share without a folder is still served")
	}
}

func TestSharesAreAnnouncedAgainAfterAvahiRestarted(t *testing.T) {
	h := newHarness(t, true)
	ctx := context.Background()
	if _, err := h.svc.Create(ctx, "user:abc", h.media()); err != nil {
		t.Fatal(err)
	}
	if len(h.bus.PublishedServices()) == 0 {
		t.Fatal("nothing announced")
	}
	publishes := func() int {
		n := 0
		for _, c := range h.bus.Calls() {
			if c.Method == "PublishServices" {
				n++
			}
		}
		return n
	}
	before := publishes()
	// An unchanged reconcile does not announce again.
	if err := h.svc.Reconcile(ctx, "system"); err != nil {
		t.Fatal(err)
	}
	if publishes() != before {
		t.Fatal("an unchanged reconcile announced again")
	}
	// An upgrade restarts avahi-daemon and its announcements are gone; the next reconcile brings them back.
	h.bus.RestartAvahi()
	if err := h.svc.Reconcile(ctx, "system"); err != nil {
		t.Fatal(err)
	}
	if publishes() != before+1 || len(h.bus.PublishedServices()) != 2 {
		t.Fatalf("after restart: %d publishes, services %+v", publishes()-before, h.bus.PublishedServices())
	}
}
