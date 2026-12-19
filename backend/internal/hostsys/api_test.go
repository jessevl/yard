// @file api_test.go
// @description Endpoint tests for the host API against a temporary PocketBase app, the fake bus and the fake runner: authorization on every endpoint, exact bus calls and journalctl argv, audit, and the read-only views over fixture trees.
package hostsys

import (
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"

	"yard/internal/auth"
	"yard/internal/disks"
	"yard/internal/fakehost"
	"yard/internal/firstrun"
	"yard/internal/hostexec"
	"yard/internal/sysbus"
	"yard/internal/testutil"
)

type harness struct {
	srv    *testutil.Server
	bus    *sysbus.Fake
	exec   *hostexec.Fake
	audits []sysbus.Record
	box    *fakehost.Box
	admin  string
	other  string
	svc    *Service
}

func user(t *testing.T, app core.App, name, role string) string {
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
	tok, err := u.NewAuthToken()
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

// fixtures is a host: /proc, /sys, /dev and the root, as small trees.
func fixtures(t *testing.T, containerID string) (root, proc, sys, dev fstest.MapFS) {
	t.Helper()
	file := func(name string) *fstest.MapFile { return &fstest.MapFile{Data: readTestdata(t, name)} }
	root = fstest.MapFS{
		"etc/locale.gen":                                          file("locale/locale.gen"),
		"etc/netplan/01-static.yaml":                              file("net/netplan-static.yaml"),
		"etc/netplan/50-cloud-init.yaml":                          file("net/netplan-dhcp.yaml"),
		"etc/resolv.conf":                                         {Data: []byte("nameserver 127.0.0.53\noptions edns0\n")},
		"run/systemd/resolve/resolv.conf":                         {Data: []byte("nameserver 192.168.1.1\nnameserver 1.1.1.1\n")},
		"usr/lib/locale/C.utf8/LC_CTYPE":                          {Data: []byte("x")},
		"usr/lib/locale/locale-archive":                           {Data: []byte("x")},
		"etc/NetworkManager/system-connections/home.nmconnection": file("net/home.nmconnection"),
	}
	proc = fstest.MapFS{
		"cpuinfo":        {Data: []byte("processor\t: 0\nmodel name\t: Intel(R) N100\nphysical id\t: 0\ncore id\t\t: 0\nprocessor\t: 1\nmodel name\t: Intel(R) N100\nphysical id\t: 0\ncore id\t\t: 1\n")},
		"meminfo":        {Data: []byte("MemTotal:       16253124 kB\nMemFree:         9000000 kB\nSwapTotal:       2097148 kB\n")},
		"net/tcp":        file("net/proc-tcp"),
		"net/tcp6":       file("net/proc-tcp6"),
		"net/udp":        file("net/proc-udp"),
		"net/route":      file("net/proc-route"),
		"net/ipv6_route": file("net/proc-ipv6_route"),
		// sshd (22), postgres on loopback (5432), a container's process on 9000 (0x2328), docker-proxy on 9000/udp is absent.
		"311/comm":   {Data: []byte("sshd\n")},
		"311/fd/3":   {Data: []byte("socket:[18311]"), Mode: fs.ModeSymlink | 0o777},
		"311/fd/4":   {Data: []byte("socket:[18313]"), Mode: fs.ModeSymlink | 0o777},
		"311/cgroup": {Data: []byte("0::/system.slice/ssh.service\n")},
		"640/comm":   {Data: []byte("postgres\n")},
		"640/fd/5":   {Data: []byte("socket:[20112]"), Mode: fs.ModeSymlink | 0o777},
		"640/cgroup": {Data: []byte("0::/system.slice/docker-" + containerID + ".scope\n")},
		"900/comm":   {Data: []byte("smbd\n")},
		"900/fd/7":   {Data: []byte("socket:[25001]"), Mode: fs.ModeSymlink | 0o777},
		"900/fd/8":   {Data: []byte("pipe:[1]"), Mode: fs.ModeSymlink | 0o777},
		"900/cgroup": {Data: []byte("0::/system.slice/smbd.service\n")},
		"self/comm":  {Data: []byte("yard\n")},
	}
	sys = fstest.MapFS{
		"bus/pci/devices/0000:00:02.0/class":  {Data: []byte("0x030000\n")},
		"bus/pci/devices/0000:00:02.0/vendor": {Data: []byte("0x8086\n")},
		"bus/pci/devices/0000:00:02.0/device": {Data: []byte("0x46d1\n")},
		"bus/pci/devices/0000:00:02.0/uevent": {Data: []byte("DRIVER=i915\nPCI_CLASS=30000\nPCI_SLOT_NAME=0000:00:02.0\n")},
		"bus/pci/devices/0000:00:1f.3/class":  {Data: []byte("0x040300\n")},
		"bus/pci/devices/0000:00:1f.3/vendor": {Data: []byte("0x8086\n")},
		"bus/pci/devices/0000:01:00.0/class":  {Data: []byte("0x030200\n")},
		"bus/pci/devices/0000:01:00.0/vendor": {Data: []byte("0x10de\n")},
		"bus/pci/devices/0000:01:00.0/device": {Data: []byte("0x2204\n")},
		"class/drm/card0/device/uevent":       {Data: []byte("DRIVER=i915\nPCI_SLOT_NAME=0000:00:02.0\n")},
		"class/drm/renderD128/device/uevent":  {Data: []byte("DRIVER=i915\nPCI_SLOT_NAME=0000:00:02.0\n")},
		"class/drm/card0-HDMI-A-1/status":     {Data: []byte("connected\n")},
		"class/hwmon/hwmon0/name":             {Data: []byte("coretemp\n")},
		"class/hwmon/hwmon0/temp1_input":      {Data: []byte("48000\n")},
		"class/hwmon/hwmon0/temp1_label":      {Data: []byte("Package id 0\n")},
		"class/net/eno1/speed":                {Data: []byte("1000\n")},
		"class/net/wlp2s0/wireless/x":         {Data: []byte("1")},
	}
	dev = fstest.MapFS{"dri/card0": {}, "dri/renderD128": {}}
	return
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{}
	h.bus = sysbus.NewFake(sysbus.Options{Audit: func(r sysbus.Record) { h.audits = append(h.audits, r) }})
	h.box = fakehost.New(func() time.Time { return time.Date(2026, 10, 30, 9, 0, 0, 0, time.UTC) }, hostexec.Options{})
	h.exec = hostexec.NewFake(hostexec.Options{})
	cs, _ := h.box.Docker.Containers(context.Background())
	var cid string
	for _, c := range cs {
		if c.State == "running" {
			cid = c.ID
			break
		}
	}
	root, proc, sys, dev := fixtures(t, cid)
	h.srv = testutil.NewServer(t, func(app *tests.TestApp) {
		h.svc = New(app, Options{
			Bus: h.bus, Exec: h.exec, Identity: firstrun.NewIdentifier(h.bus, nil), Docker: h.box.Docker,
			Devices: func(context.Context) ([]disks.Device, error) {
				return []disks.Device{{Name: "nvme0n1", Path: "/dev/nvme0n1", Type: "disk", Size: 512 << 30, Model: "WD Blue SN570", Serial: "S1", Transport: "nvme"}, {Name: "loop0", Type: "loop", Size: 1 << 20}}, nil
			},
			Root: root, Proc: proc, Sys: sys, Dev: dev,
			Net: func() ([]NetInterface, error) {
				return []NetInterface{
					{Name: "lo", Loopback: true, Up: true, MTU: 65536, Addresses: []string{"127.0.0.1/8"}},
					{Name: "eno1", MAC: "52:54:00:12:34:56", Up: true, MTU: 1500, Addresses: []string{"192.168.1.20/24"}},
					{Name: "wlp2s0", MAC: "52:54:00:aa:bb:cc", MTU: 1500},
					{Name: "veth123abc", Up: true},
					{Name: "docker0", Up: true, Addresses: []string{"172.17.0.1/16"}},
				}, nil
			},
			TailEvery: 20 * time.Millisecond, TailFor: 400 * time.Millisecond,
		})
		app.OnServe().BindFunc(func(se *core.ServeEvent) error {
			h.svc.Routes(se.Router)
			return se.Next()
		})
	})
	h.admin = user(t, h.srv.App, "jelle", auth.RoleAdmin)
	h.other = user(t, h.srv.App, "sam", auth.RoleMember)
	return h
}

func (h *harness) do(method, path, tok string, body any) *httptest.ResponseRecorder {
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest(method, path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	if tok != "" {
		req.Header.Set("Authorization", tok)
	}
	return h.srv.Do(req)
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %s: %v", rec.Body, err)
	}
	return v
}

func TestEveryEndpointNeedsAnAdmin(t *testing.T) {
	h := newHarness(t)
	for _, ep := range []struct{ method, path string }{
		{"GET", "/api/yard/host/system"}, {"PUT", "/api/yard/host/system"}, {"GET", "/api/yard/host/hardware"},
		{"GET", "/api/yard/host/services"}, {"POST", "/api/yard/host/services/docker.service/restart"},
		{"GET", "/api/yard/host/logs"}, {"GET", "/api/yard/host/logs/stream"},
		{"GET", "/api/yard/host/network"}, {"GET", "/api/yard/host/ports"},
	} {
		if rec := h.do(ep.method, ep.path, "", map[string]string{}); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without a token: %d", ep.method, ep.path, rec.Code)
		}
		if rec := h.do(ep.method, ep.path, h.other, map[string]string{}); rec.Code != http.StatusForbidden {
			t.Errorf("%s %s as shares: %d", ep.method, ep.path, rec.Code)
		}
	}
	for _, c := range h.bus.Calls() {
		t.Errorf("an unauthorised request reached the bus: %v", c)
	}
	if len(h.exec.Calls()) != 0 || len(h.audits) != 0 {
		t.Error("an unauthorised request ran a command or changed the host")
	}
}

func TestSystemSettings(t *testing.T) {
	h := newHarness(t)
	v := decode[SystemView](t, h.do("GET", "/api/yard/host/system", h.admin, nil))
	if v.Hostname != "orchard" || !v.NTP.Enabled || v.Locale != "en_US.UTF-8" || !slices.Equal(v.Locales, []string{"C.UTF-8", "de_DE.UTF-8", "en_US.UTF-8", "nl_NL.UTF-8"}) {
		t.Fatalf("view %+v", v)
	}
	// Change time zone, NTP and language together; hostname untouched.
	off := false
	rec := h.do("PUT", "/api/yard/host/system", h.admin, SystemChange{Timezone: "UTC", NTP: &off, Locale: "nl_NL.UTF-8"})
	v = decode[SystemView](t, rec)
	if v.Timezone != "UTC" || v.NTP.Enabled || v.Locale != "nl_NL.UTF-8" || v.Hostname != "orchard" {
		t.Fatalf("after %+v", v)
	}
	var changes []string
	for _, c := range h.bus.Calls() {
		if strings.HasPrefix(c.Method, "Set") {
			changes = append(changes, c.Method+" "+strings.Join(c.Args, ","))
			if !strings.HasPrefix(c.Actor, "user:") {
				t.Errorf("%s without an actor", c.Method)
			}
		}
	}
	if want := []string{"SetTimezone UTC", "SetNTP off", "SetLocale nl_NL.UTF-8"}; !slices.Equal(changes, want) {
		t.Fatalf("changes %v, want %v", changes, want)
	}
	if len(h.audits) != 3 || h.audits[1].Action != sysbus.ActionSetNTP {
		t.Fatalf("audit %+v", h.audits)
	}
	// A rename goes through the same identity code as the wizard.
	v = decode[SystemView](t, h.do("PUT", "/api/yard/host/system", h.admin, SystemChange{Hostname: "Pear", PrettyName: "Pear box"}))
	if v.Hostname != "pear" || v.PrettyName != "Pear box" {
		t.Fatalf("rename %+v", v)
	}
}

func TestSystemSettingsRefuseBadInput(t *testing.T) {
	h := newHarness(t)
	for name, in := range map[string]SystemChange{
		"locale not installed": {Locale: "fr_FR.UTF-8"},
		"bad locale":           {Locale: "en US; rm"},
		"bad hostname":         {Hostname: "my host"},
		"bad zone":             {Timezone: "Mars/Olympus"},
	} {
		if rec := h.do("PUT", "/api/yard/host/system", h.admin, in); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	for _, c := range h.bus.Calls() {
		if strings.HasPrefix(c.Method, "Set") {
			t.Errorf("refused request still called %s", c.Method)
		}
	}
}

func TestHardware(t *testing.T) {
	h := newHarness(t)
	hw := decode[Hardware](t, h.do("GET", "/api/yard/host/hardware", h.admin, nil))
	if hw.CPU.Model != "Intel N100" || hw.CPU.Cores != 2 || hw.Memory.Total != 16253124*1024 {
		t.Fatalf("cpu/mem %+v %+v", hw.CPU, hw.Memory)
	}
	if len(hw.Disks) != 1 || hw.Disks[0].Kind != "NVMe" {
		t.Fatalf("disks %+v", hw.Disks)
	}
	if len(hw.GPUs) != 2 {
		t.Fatalf("gpus %+v", hw.GPUs)
	}
	igpu, nv := hw.GPUs[0], hw.GPUs[1]
	if igpu.Slot != "0000:00:02.0" || igpu.Vendor != "Intel" || igpu.Class != "VGA" || igpu.Driver != "i915" ||
		!slices.Equal(igpu.Nodes, []string{"/dev/dri/renderD128", "/dev/dri/card0"}) {
		t.Fatalf("igpu %+v", igpu)
	}
	if nv.Vendor != "NVIDIA" || nv.Class != "3D" || len(nv.Nodes) != 0 {
		t.Fatalf("nvidia %+v", nv)
	}
	if len(hw.Sensors.Temps) != 1 || hw.Sensors.Temps[0].Value != 48 || hw.Sensors.Fans == nil {
		t.Fatalf("sensors %+v", hw.Sensors)
	}
}

func TestServices(t *testing.T) {
	h := newHarness(t)
	list := decode[[]ServiceStatus](t, h.do("GET", "/api/yard/host/services", h.admin, nil))
	byUnit := map[string]ServiceStatus{}
	for _, s := range list {
		byUnit[s.Unit] = s
	}
	if len(list) != 7 || byUnit["docker.service"].State != "active" || byUnit["wsdd2.service"].State != "inactive" || byUnit["docker.service"].RestartWarning == "" {
		t.Fatalf("list %+v", list)
	}
	// A service that is not installed disappears.
	h.bus.SetUnit(sysbus.UnitStatus{Name: "wsdd2.service", LoadState: "not-found", ActiveState: "inactive", SubState: "dead"})
	list = decode[[]ServiceStatus](t, h.do("GET", "/api/yard/host/services", h.admin, nil))
	if len(list) != 6 {
		t.Fatalf("list after removal: %d", len(list))
	}
	if rec := h.do("POST", "/api/yard/host/services/wsdd2.service/restart", h.admin, nil); rec.Code != http.StatusNotFound {
		t.Errorf("restart of a missing unit: %d", rec.Code)
	}
	if rec := h.do("POST", "/api/yard/host/services/yard.service/restart", h.admin, nil); rec.Code != http.StatusNotFound {
		t.Errorf("restart of an unmanaged unit: %d", rec.Code)
	}

	// An ordinary service restarts at once.
	st := decode[ServiceStatus](t, h.do("POST", "/api/yard/host/services/smbd.service/restart", h.admin, nil))
	if st.State != "active" {
		t.Fatalf("state %+v", st)
	}
	// Docker needs the confirmation.
	if rec := h.do("POST", "/api/yard/host/services/docker.service/restart", h.admin, nil); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "every app") {
		t.Fatalf("docker without confirm: %d %s", rec.Code, rec.Body)
	}
	decode[ServiceStatus](t, h.do("POST", "/api/yard/host/services/docker.service/restart", h.admin, map[string]bool{"confirm": true}))
	var restarts []string
	for _, c := range h.bus.Calls() {
		if c.Method == "RestartUnit" {
			restarts = append(restarts, strings.Join(c.Args, ""))
		}
	}
	if !slices.Equal(restarts, []string{"smbd.service", "docker.service"}) {
		t.Fatalf("restarts %v", restarts)
	}
	if n := len(h.audits); n != 2 || h.audits[1].Action != sysbus.ActionRestartUnit || h.audits[1].Target != "docker.service" {
		t.Fatalf("audit %+v", h.audits)
	}
}

func TestLogsArgvAndPaging(t *testing.T) {
	h := newHarness(t)
	data, err := os.ReadFile("testdata/journal/docker.json")
	if err != nil {
		t.Fatal(err)
	}
	args := []string{"-o", "json", "-n", "5", "--no-pager", "-r", "-u", "docker.service", "-g", `disk full\.`, "-b",
		"--until", "2026-10-30 10:00:00 UTC", "--after-cursor", "s=abc;i=1"} // a cursor that is not journalctl's own loses the lower bound: --since cannot go with --after-cursor
	h.exec.On(hostexec.Answer{Stdout: string(data)}, "journalctl", args...)
	rec := h.do("GET", "/api/yard/host/logs?limit=5&unit=docker.service&q=disk+full.&boot=true&since=2026-10-30T08:00:00Z&until=1793354400&cursor=s%3Dabc%3Bi%3D1", h.admin, nil)
	page := decode[LogPage](t, rec)
	if len(page.Entries) != 5 || page.Next != page.Entries[4].Cursor {
		t.Fatalf("page %d entries, next %q", len(page.Entries), page.Next)
	}
	calls := h.exec.Calls()
	if len(calls) != 1 || calls[0].Name != "journalctl" || !slices.Equal(calls[0].Args, args) {
		t.Fatalf("calls %+v", calls)
	}

	// A short page is the last one; no matches (journalctl exits 1 with no output) is an empty list.
	h.exec.On(hostexec.Answer{Stdout: string(data)}, "journalctl", "-o", "json", "-n", "200", "--no-pager", "-r")
	if page = decode[LogPage](t, h.do("GET", "/api/yard/host/logs", h.admin, nil)); page.Next != "" || len(page.Entries) != 5 {
		t.Fatalf("short page %+v", page.Next)
	}
	h.exec.On(hostexec.Answer{ExitCode: 1}, "journalctl", "-o", "json", "-n", "200", "--no-pager", "-r", "-g", "nothing", "--since", "24 hours ago")
	if page = decode[LogPage](t, h.do("GET", "/api/yard/host/logs?q=nothing", h.admin, nil)); len(page.Entries) != 0 || page.Entries == nil {
		t.Fatalf("empty page %+v", page)
	}
	// A search is literal unless regex=true.
	h.exec.On(hostexec.Answer{}, "journalctl", "-o", "json", "-n", "200", "--no-pager", "-r", "-g", `a\.b\*`, "--since", "24 hours ago")
	decode[LogPage](t, h.do("GET", "/api/yard/host/logs?q=a.b*", h.admin, nil))
	h.exec.On(hostexec.Answer{}, "journalctl", "-o", "json", "-n", "200", "--no-pager", "-r", "-g", "a.b*", "--since", "24 hours ago")
	decode[LogPage](t, h.do("GET", "/api/yard/host/logs?q=a.b*&regex=true", h.admin, nil))
}

func TestLogsRefuseBadQueries(t *testing.T) {
	h := newHarness(t)
	for _, q := range []string{"unit=docker", "unit=../x.service", "limit=0", "limit=5000", "limit=x", "since=yesterday", "cursor=a%20b", "q=" + strings.Repeat("x", 151)} {
		if rec := h.do("GET", "/api/yard/host/logs?"+q, h.admin, nil); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", q, rec.Code)
		}
	}
	if len(h.exec.Calls()) != 0 {
		t.Fatalf("a refused query ran journalctl: %v", h.exec.Calls())
	}
}

func TestLiveLogsFollowByCursorAndEnd(t *testing.T) {
	h := newHarness(t)
	data, _ := os.ReadFile("testdata/journal/docker.json")
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	e1 := ParseJournal([]byte(lines[0]))[0]
	e2 := ParseJournal([]byte(lines[1]))[0]
	// The newest entry is the starting point, then entries after its cursor arrive once.
	h.exec.On(hostexec.Answer{Stdout: lines[0]}, "journalctl", "-o", "json", "-n", "1", "--no-pager", "-r")
	h.exec.On(hostexec.Answer{Stdout: lines[1] + "\n"}, "journalctl", "-o", "json", "--no-pager", "-u", "ssh.service", "-g", "Accepted", "-b", "--after-cursor", e1.Cursor)
	h.exec.On(hostexec.Answer{}, "journalctl", "-o", "json", "--no-pager", "-u", "ssh.service", "-g", "Accepted", "-b", "--after-cursor", e2.Cursor)

	rec := h.do("GET", "/api/yard/host/logs/stream?unit=ssh.service&q=Accepted&boot=true", h.admin, nil)
	body := rec.Body.String()
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "text/event-stream" {
		t.Fatalf("stream: %d %s", rec.Code, rec.Header())
	}
	if strings.Count(body, "event: log") != 1 || !strings.Contains(body, "Accepted publickey") || strings.Contains(body, "ignoring event") {
		t.Fatalf("body %q", body)
	}
	if !strings.Contains(body, "event: end") {
		t.Fatalf("stream did not end on its own: %q", body)
	}
	for i, c := range h.exec.Calls() {
		if slices.Contains(c.Args, "-f") || slices.Contains(c.Args, "--follow") {
			t.Fatalf("follow used: %v", c.Args)
		}
		// The start must not be the newest match: that scans the whole journal when nothing matches and leaves
		// the stream without a cursor. Only the polls after it carry the filters.
		if i == 0 && (slices.Contains(c.Args, "-g") || slices.Contains(c.Args, "-u") || slices.Contains(c.Args, "-b")) {
			t.Fatalf("the starting point is filtered: %v", c.Args)
		}
	}
}

func TestNetworkIsReadOnlyAndComplete(t *testing.T) {
	h := newHarness(t)
	n := decode[Network](t, h.do("GET", "/api/yard/host/network", h.admin, nil))
	if !n.ReadOnly || n.DNSSource != "systemd-resolved" || !slices.Equal(n.DNS, []string{"192.168.1.1", "1.1.1.1"}) {
		t.Fatalf("dns %+v", n)
	}
	names := []string{}
	by := map[string]Interface{}
	for _, i := range n.Interfaces {
		names = append(names, i.Name)
		by[i.Name] = i
	}
	if !slices.Equal(names, []string{"lo", "eno1", "wlp2s0", "docker0"}) {
		t.Fatalf("interfaces %v (veth must be hidden)", names)
	}
	eno := by["eno1"]
	if eno.Kind != "ethernet" || eno.State != "up" || eno.SpeedMbps != 1000 || !eno.Default || eno.Config == nil || eno.Config.Source != "netplan" || eno.Config.Method != "static" || eno.Config.Gateway != "192.168.1.1" {
		t.Fatalf("eno1 %+v %+v", eno, eno.Config)
	}
	if by["wlp2s0"].Kind != "wifi" || by["docker0"].Kind != "bridge" || by["lo"].Kind != "loopback" || by["docker0"].Config != nil {
		t.Fatalf("kinds %+v", by)
	}
	if len(n.Routes) != 3 || n.Routes[0].Gateway != "192.168.1.1" {
		t.Fatalf("routes %+v", n.Routes)
	}
	// No route or method can change the network.
	for _, m := range []string{"PUT", "POST", "PATCH", "DELETE"} {
		if rec := h.do(m, "/api/yard/host/network", h.admin, map[string]string{}); rec.Code < 400 {
			t.Errorf("%s /host/network answered %d", m, rec.Code)
		}
	}
	if len(h.exec.Calls()) != 0 {
		t.Fatal("reading the network ran a command")
	}
}

func TestPortsNameTheirOwners(t *testing.T) {
	h := newHarness(t)
	ls := decode[[]Listener](t, h.do("GET", "/api/yard/host/ports", h.admin, nil))
	find := func(proto string, port int) Listener {
		for _, l := range ls {
			if l.Protocol == proto && l.Port == port {
				return l
			}
		}
		t.Fatalf("no %s/%d in %+v", proto, port, ls)
		return Listener{}
	}
	ssh := find("tcp", 22)
	if ssh.Process != "sshd" || ssh.PID != 311 || !ssh.Public || ssh.Address != "0.0.0.0" || find("tcp6", 22).PID != 311 {
		t.Fatalf("ssh %+v", ssh)
	}
	pg := find("tcp", 5432)
	if pg.Public || pg.Process != "postgres" || pg.Container == "" {
		t.Fatalf("postgres %+v", pg)
	}
	if smb := find("tcp", 445); smb.Process != "smbd" || smb.Container != "" {
		t.Fatalf("smb %+v", smb)
	}
	// A socket nobody in /proc owns is still listed.
	if un := find("tcp", 9000); un.PID != 0 || un.Process != "" {
		t.Fatalf("unowned %+v", un)
	}
	if find("tcp6", 8080).Public {
		t.Fatal("::1 is not public")
	}
	if udp := find("udp", 5353); udp.Protocol != "udp" {
		t.Fatalf("udp %+v", udp)
	}
}

func TestLogSearchRangeDefaultsToTheLastDay(t *testing.T) {
	h := newHarness(t)
	for _, c := range []struct{ query, since string }{
		{"q=x", "24 hours ago"}, {"q=x&range=24h", "24 hours ago"}, {"q=x&range=7d", "7 days ago"}, {"q=x&range=30d", "30 days ago"}, {"q=x&range=all", ""},
	} {
		args := []string{"-o", "json", "-n", "200", "--no-pager", "-r", "-g", "x"}
		if c.since != "" {
			args = append(args, "--since", c.since)
		}
		h.exec.On(hostexec.Answer{}, "journalctl", args...)
		if rec := h.do("GET", "/api/yard/host/logs?"+c.query, h.admin, nil); rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", c.query, rec.Code, rec.Body.String())
		}
	}
	// Without a search the list is not bounded: it is cheap, and a window would hide old entries for no reason.
	h.exec.On(hostexec.Answer{}, "journalctl", "-o", "json", "-n", "200", "--no-pager", "-r", "-u", "docker.service")
	if rec := h.do("GET", "/api/yard/host/logs?unit=docker.service", h.admin, nil); rec.Code != http.StatusOK {
		t.Fatalf("unit only: %d", rec.Code)
	}
	if rec := h.do("GET", "/api/yard/host/logs?q=x&range=forever", h.admin, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad range: %d", rec.Code)
	}
}

// journalctl refuses --since with --after-cursor, so a continuation becomes --until at the cursor's own time (the 24 hour window
// and any explicit since stay) and the entries up to the cursor are dropped.
func TestLogsContinuationKeepsTheWindowWithoutAfterCursor(t *testing.T) {
	h := newHarness(t)
	data, err := os.ReadFile("testdata/journal/docker.json")
	if err != nil {
		t.Fatal(err)
	}
	all := ParseJournal([]byte(data))
	if len(all) < 3 {
		t.Fatalf("fixture has %d entries", len(all))
	}
	// A cursor as journalctl writes it: t= is the wall clock in hex microseconds.
	cur := "s=abc;i=1;b=2;m=3;t=" + strconv.FormatInt(time.Date(2026, 10, 30, 12, 0, 0, 500000000, time.UTC).UnixMicro(), 16) + ";x=4"
	// The answer starts with the cursor's own entry.
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	first := strings.Replace(lines[0], ParseJournal([]byte(lines[0]))[0].Cursor, cur, 1)
	second := ParseJournal([]byte(lines[1]))[0].Cursor
	h.exec.On(hostexec.Answer{Stdout: first + "\n" + strings.Join(lines[1:4], "\n")}, "journalctl", "-o", "json", "-n", "4", "--no-pager", "-r", "-g", "x", "--since", "24 hours ago", "--until", "2026-10-30 12:00:00.500000 UTC")
	rec := h.do("GET", "/api/yard/host/logs?limit=3&q=x&cursor="+url.QueryEscape(cur), h.admin, nil)
	page := decode[LogPage](t, rec)
	if rec.Code != 200 || len(page.Entries) != 3 || page.Entries[0].Cursor != second {
		t.Fatalf("page = %d, %d entries, first %q, calls %+v", rec.Code, len(page.Entries), page.Entries[0].Cursor, h.exec.Calls())
	}
	if page.Next != page.Entries[2].Cursor {
		t.Errorf("next = %q", page.Next)
	}
	for _, c := range h.exec.Calls() {
		if slices.Contains(c.Args, "--after-cursor") {
			t.Errorf("--after-cursor with --since: %v", c.Args)
		}
	}
}
