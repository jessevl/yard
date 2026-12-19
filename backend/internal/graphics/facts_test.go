// @file facts_test.go
// @description The pure parts of the graphics card: the card in /sys and its driver in /proc (a real card's files), names from pci.ids, the installed driver, the kernel's metapackage, the branches a real Ubuntu 26.04 offers, the downloads apt announces on 24.04, and every state with its sentence.
package graphics

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"yard/internal/hostupdates"
)

func golden(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// pci is /sys with display devices, as slot → vendor and device.
func pci(cards map[string][2]string) fstest.MapFS {
	m := fstest.MapFS{}
	for slot, c := range cards {
		dir := "bus/pci/devices/" + slot + "/"
		m[dir+"class"] = &fstest.MapFile{Data: []byte("0x030000\n")}
		m[dir+"vendor"] = &fstest.MapFile{Data: []byte(c[0] + "\n")}
		m[dir+"device"] = &fstest.MapFile{Data: []byte(c[1] + "\n")}
	}
	return m
}

func TestFindCard(t *testing.T) {
	intel, old, a2000 := [2]string{"0x8086", "0xa780"}, [2]string{"0x10de", "0x1c03"}, [2]string{"0x10de", "0x2531"}
	for name, c := range map[string]struct {
		sys    fstest.MapFS
		slot   string
		tooOld bool
	}{
		"no card":                       {pci(nil), "", false},
		"intel only":                    {pci(map[string][2]string{"0000:00:02.0": intel}), "", false},
		"a new one":                     {pci(map[string][2]string{"0000:00:02.0": intel, "0000:01:00.0": a2000}), "0000:01:00.0", false},
		"an old one":                    {pci(map[string][2]string{"0000:01:00.0": old}), "0000:01:00.0", true},
		"the new one wins over the old": {pci(map[string][2]string{"0000:01:00.0": old, "0000:02:00.0": a2000}), "0000:02:00.0", false},
		"the first Turing card":         {pci(map[string][2]string{"0000:01:00.0": {"0x10de", "0x1e02"}}), "0000:01:00.0", false},
		"the last Volta card":           {pci(map[string][2]string{"0000:01:00.0": {"0x10de", "0x1db6"}}), "0000:01:00.0", true},
	} {
		got, ok := findCard(c.sys)
		if ok != (c.slot != "") || got.Slot != c.slot || got.tooOld != c.tooOld {
			t.Errorf("%s: %+v %v", name, got, ok)
		}
	}
}

func TestRunningDriver(t *testing.T) {
	proc := fstest.MapFS{"driver/nvidia/version": {Data: golden(t, "proc-version.txt")}, "driver/nvidia/gpus/0000:01:00.0/information": {Data: golden(t, "proc-information.txt")}}
	if v := runningDriver(proc); v != "595.112.07" {
		t.Errorf("version %q", v)
	}
	if m, ok := driverModel(proc, "0000:01:00.0"); !ok || m != "NVIDIA RTX A2000" {
		t.Errorf("model %q %v", m, ok)
	}
	if _, ok := driverModel(proc, "0000:02:00.0"); ok {
		t.Error("a card the driver does not have")
	}
	if v := runningDriver(fstest.MapFS{}); v != "" {
		t.Errorf("no driver: %q", v)
	}
}

func TestPCIName(t *testing.T) {
	ids := []byte("# comment\n10dd  Other\n\t2531  Wrong\n10de  NVIDIA Corporation\n\t2531  GA106 [RTX A2000]\n\t\t1028 151d  Board [x]\n\t2571  GA106\n10df  Emulex\n\t9999  Later\n")
	for id, want := range map[string]string{"0x2531": "NVIDIA RTX A2000", "0x2571": "NVIDIA GA106", "0x9999": "", "0x151d": ""} {
		if got := pciName(ids, id); got != want {
			t.Errorf("%s: %q, want %q", id, got, want)
		}
	}
}

func installed(nameVersion ...string) []hostupdates.Installed {
	var out []hostupdates.Installed
	for _, s := range nameVersion {
		n, v, _ := strings.Cut(s, "=")
		out = append(out, hostupdates.Installed{Name: n, Version: v})
	}
	return out
}

func TestFindDriver(t *testing.T) {
	d := findDriver(installed("bash=5", "nvidia-utils-595-server=595.112.07-0ubuntu0.26.04.1", "linux-modules-nvidia-595-server-open-generic=7.0.0-48.48"))
	if d.Version != "595.112.07" || !d.Server || len(d.Packages) != 2 {
		t.Errorf("server driver: %+v", d)
	}
	if d := findDriver(installed("nvidia-utils-535=535.309.01-0ubuntu1")); d.Version != "535.309.01" || d.Server {
		t.Errorf("desktop driver: %+v", d)
	}
	if d := findDriver(installed("nvidia-driver=550.163.01-2")); d.Version != "550.163.01" || d.Server {
		t.Errorf("debian driver: %+v", d)
	}
	// What other packages leave behind is no driver.
	if d := findDriver(installed("nvidia-settings=510.47-1", "libnvidia-container1=1.20.3-1", "nvidia-firmware-595-server-595.112.07=595.112.07-1")); d.Version != "" {
		t.Errorf("no driver: %+v", d)
	}
}

func TestKernelSuffix(t *testing.T) {
	for name, c := range map[string]struct {
		pkgs          []hostupdates.Installed
		running, want string
	}{
		"server":             {installed("linux-image-generic=6.8.0-85.85", "linux-image-6.8.0-85-generic=6.8.0-85.85"), "6.8.0-85-generic", "generic"},
		"hwe":                {installed("linux-image-generic-hwe-24.04=7.0.0-44.44"), "7.0.0-44-generic", "generic-hwe-24.04"},
		"both, hwe is newer": {installed("linux-image-generic=6.8.0-85.85", "linux-image-generic-hwe-24.04=7.0.0-44.44"), "6.8.0-85-generic", "generic-hwe-24.04"},
		"cloud image":        {installed("linux-image-virtual=6.8.0-85.85"), "6.8.0-85-generic", "generic"},
		"no metapackage":     {installed("linux-image-6.8.0-85-generic=6.8.0-85.85"), "6.8.0-85-generic", "6.8.0-85-generic"},
		"another flavour":    {installed("linux-image-generic=6.8.0-85.85", "linux-image-oracle=6.8.0-1030.30"), "6.8.0-1030-oracle", "oracle"},
		"not Ubuntu's":       {nil, "6.12.48+deb13-amd64", ""},
		"self-built":         {nil, "6.18.2", ""},
	} {
		if got := kernelSuffix(c.pkgs, c.running); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

func TestNewestBranchOnUbuntu2604(t *testing.T) {
	offered := parseURIs(golden(t, "offers-resolute.txt"))
	if len(offered) != 26 {
		t.Fatalf("%d packages", len(offered))
	}
	if b := newestBranch(offered, "generic"); b != 620 {
		t.Errorf("newest %d", b)
	}
	without := func(gone ...string) []download {
		return slices.DeleteFunc(slices.Clone(offered), func(d download) bool {
			return slices.ContainsFunc(gone, func(g string) bool { return strings.Contains(d.Name, g) })
		})
	}
	// 590 is an empty package that brings 595, and never counts as a branch of its own.
	if b := newestBranch(without("620", "615", "-595-"), "generic"); b != 580 {
		t.Errorf("retired branch: %d", b)
	}
	// A branch without modules for this kernel is no use.
	if b := newestBranch(without("modules-nvidia-620", "615"), "generic"); b != 595 {
		t.Errorf("without its modules: %d", b)
	}
	if b := newestBranch(offered, "oracle"); b != 0 {
		t.Errorf("another kernel: %d", b)
	}
	if b := newestBranch(without("620", "615", "595", "580", "590"), "generic"); b != 0 {
		t.Errorf("only old ones: %d", b)
	}
}

func TestParseURIsOnUbuntu2404(t *testing.T) {
	ds := parseURIs(golden(t, "plan-noble.txt"))
	var total int64
	names := map[string]bool{}
	for _, d := range ds {
		total += d.Size
		names[d.Name] = true
	}
	if len(ds) != 14 || !names["linux-modules-nvidia-620-server-open-generic-hwe-24.04"] || !names["nvidia-container-toolkit"] || total < 150_000_000 || total > 250_000_000 {
		t.Errorf("%d packages, %d bytes, %v", len(ds), total, names)
	}
	if ds := parseURIs([]byte("Reading package lists...\nE: Unable to locate package x\n")); ds != nil {
		t.Errorf("no downloads: %v", ds)
	}
}

func TestDecide(t *testing.T) {
	boot := time.Date(2026, 10, 1, 8, 0, 0, 0, time.UTC)
	ok := facts{card: &Card{}, ubuntu: true, running: "595.112.07", installed: installedDriver{Version: "595.112.07", Server: true}, toolkit: true, changed: boot.Add(-time.Hour), booted: boot, docker: boot.Add(16 * time.Second)}
	for name, c := range map[string]struct {
		change func(f *facts)
		want   State
		says   string
	}{
		"no card":                              {func(f *facts) { f.card = nil }, None, ""},
		"too old":                              {func(f *facts) { f.card = &Card{tooOld: true} }, TooOld, "too old"},
		"nothing on Debian":                    {func(f *facts) { f.ubuntu, f.running, f.installed, f.toolkit = false, "", installedDriver{}, false }, Unsupported, "580 or newer"},
		"only the driver on Debian":            {func(f *facts) { f.ubuntu, f.toolkit = false, false }, Unsupported, "Container Toolkit"},
		"set up by hand on Debian":             {func(f *facts) { f.ubuntu = false }, Ready, "can use the card"},
		"no driver":                            {func(f *facts) { f.running, f.installed = "", installedDriver{} }, DriverMissing, "no NVIDIA driver"},
		"old driver runs":                      {func(f *facts) { f.running = "535.309.01" }, DriverOld, "535"},
		"old driver installed":                 {func(f *facts) { f.running, f.installed.Version = "", "535.309.01" }, DriverOld, "does not replace"},
		"no toolkit":                           {func(f *facts) { f.toolkit = false }, ToolkitMissing, "Container Toolkit"},
		"a driver from NVIDIA's installer":     {func(f *facts) { f.installed = installedDriver{} }, Ready, ""},
		"installed after the start":            {func(f *facts) { f.running, f.changed = "", boot.Add(time.Hour) }, Restart, "Restart the server"},
		"installed before, yet not running":    {func(f *facts) { f.running = "" }, NotRunning, "did not start"},
		"updated under the running one":        {func(f *facts) { f.installed.Version = "620.70.06" }, Restart, "updated"},
		"toolkit came after Docker":            {func(f *facts) { f.dockerAfter = boot.Add(time.Minute) }, Restart, "Docker"},
		"Docker started again after the setup": {func(f *facts) { f.dockerAfter, f.docker = boot.Add(time.Minute), boot.Add(2*time.Minute) }, Ready, ""},
		"all there":                            {func(*facts) {}, Ready, ""},
	} {
		f := ok
		c.change(&f)
		if got, msg := decide(f); got != c.want || !strings.Contains(msg, c.says) {
			t.Errorf("%s: %s %q, want %s with %q", name, got, msg, c.want, c.says)
		}
	}
}
