// @file graphics.go
// @description The example box's NVIDIA card: what /sys, /proc, the package list and apt say about it, how a setup changes that and what a restart brings, so every state of the graphics card can be seen in development (YARD_FAKE_GRAPHICS, docs/api/graphics.md).
// Used by: New in fakehost.go (apt), internal/host (its files and the restart), internal/server (its /proc and /sys).
package fakehost

import (
	"fmt"
	"io/fs"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing/fstest"
	"time"

	"yard/internal/hostexec"
)

// GraphicsScenarios are the values of YARD_FAKE_GRAPHICS. Without one the card has no driver until a setup ran, and
// the box remembers the setup.
var GraphicsScenarios = []string{"none", "old", "debian", "missing", "fail", "toolkit", "driverold", "stuck", "restart", "ready"}

const (
	fakeDriver     = "620.70.06"
	fakeDriverPkgs = "nvidia-headless-no-dkms-620-server-open linux-modules-nvidia-620-server-open-generic nvidia-utils-620-server"
	fakeSlot       = "0000:01:00.0"
	fakeHook       = "usr/bin/nvidia-container-runtime-hook"
)

// Graphics is the box's card.
type Graphics struct {
	mu   sync.Mutex
	root string
	// card is false for a box without one; device is its PCI id and running the driver that runs, "" for none.
	card            bool
	device, running string
	// source is true once apt offers the container toolkit; failNext fails the next install.
	source, failNext bool
	// slow is how long a setup's apt install takes.
	slow time.Duration
}

func newGraphics(ex *hostexec.Fake) *Graphics {
	g := &Graphics{card: true, device: "0x2531"}
	ex.Chain(g.apt)
	ex.Chain(g.smi)
	return g
}

// Use places the card's files under root (the example box's scratch root) as the scenario says; slow is how long an
// install takes. It reports whether the driver runs: the box then
// counts as started after whatever was installed.
func (g *Graphics) Use(root, scenario string, slow time.Duration) (bool, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.root, g.slow = root, slow
	before := g.installed()
	if scenario == "" {
		if before != "" {
			g.running, g.source = before, true
		}
		return before != "", g.write("usr/share/misc/pci.ids", "10de  NVIDIA Corporation\n\t1c03  GP106 [GeForce GTX 1060 6GB]\n\t2531  GA106 [RTX A2000]\n")
	}
	if !slices.Contains(GraphicsScenarios, scenario) {
		return false, fmt.Errorf("YARD_FAKE_GRAPHICS=%s: not one of %s", scenario, strings.Join(GraphicsScenarios, ", "))
	}
	os.Remove(filepath.Join(root, fakeHook))
	os.Remove(filepath.Join(root, "etc/apt/sources.list.d/nvidia-container-toolkit.list"))
	g.card, g.device, g.running, g.source, g.failNext = scenario != "none", "0x2531", "", false, scenario == "fail"
	id, pkgs, at := "ubuntu", "", time.Now()
	switch scenario {
	case "old":
		g.device = "0x1c03"
	case "debian":
		id = "debian"
	case "toolkit":
		pkgs, g.running = fakeDriverPkgs, fakeDriver
	case "driverold":
		pkgs, g.running = "nvidia-driver-535 nvidia-utils-535", "535.309.01"
	case "stuck":
		pkgs, at = fakeDriverPkgs, time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	case "restart":
		pkgs = fakeDriverPkgs
	case "ready":
		pkgs, g.running = fakeDriverPkgs, fakeDriver
	}
	release := "PRETTY_NAME=\"Ubuntu 24.04.3 LTS\"\nID=ubuntu\nVERSION_CODENAME=noble\n"
	if id == "debian" {
		release = "PRETTY_NAME=\"Debian GNU/Linux 13 (trixie)\"\nID=debian\nVERSION_CODENAME=trixie\n"
	}
	version := fakeDriver
	if scenario == "driverold" {
		version = g.running
	}
	if slices.Contains([]string{"stuck", "restart", "ready"}, scenario) {
		if err := g.write(fakeHook, ""); err != nil {
			return false, err
		}
	}
	for rel, text := range map[string]string{"etc/os-release": release,
		"usr/share/misc/pci.ids": "10de  NVIDIA Corporation\n\t1c03  GP106 [GeForce GTX 1060 6GB]\n\t2531  GA106 [RTX A2000]\n"} {
		if err := g.write(rel, text); err != nil {
			return false, err
		}
	}
	return g.running != "", g.setPackages(strings.Fields(pkgs), version, at)
}

// Boot is a restart of the box: an installed driver runs from now on.
func (g *Graphics) Boot() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if v := g.installed(); g.card && v != "" {
		g.running = v
	}
}

func (g *Graphics) write(rel, text string) error {
	p := filepath.Join(g.root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, []byte(text), 0o644)
}

const fakeStatus = "var/lib/dpkg/status"

// others are the entries of the box's package list that are not the card's.
func (g *Graphics) others() string {
	b, _ := os.ReadFile(filepath.Join(g.root, fakeStatus))
	var out strings.Builder
	for e := range strings.SplitSeq(string(b), "\n\n") {
		if e = strings.TrimSpace(e); e != "" && !strings.Contains(e, "nvidia") {
			out.WriteString(e + "\n\n")
		}
	}
	return out.String()
}

// installed is the version of the installed driver, "" for none.
func (g *Graphics) installed() string {
	b, _ := os.ReadFile(filepath.Join(g.root, fakeStatus))
	_, rest, ok := strings.Cut(string(b), "Package: nvidia-utils-")
	if !ok {
		return ""
	}
	_, v, _ := strings.Cut(rest, "Version: ")
	v, _, _ = strings.Cut(v, "-")
	return v
}

// setPackages makes pkgs the card's packages, installed at the given time.
func (g *Graphics) setPackages(pkgs []string, version string, at time.Time) error {
	text := g.others()
	for _, p := range pkgs {
		text += "Package: " + p + "\nStatus: install ok installed\nVersion: " + version + "-0ubuntu0.24.04.1\n\n"
		list := "var/lib/dpkg/info/" + p + ".list"
		if err := g.write(list, "/.\n"); err != nil {
			return err
		}
		if err := os.Chtimes(filepath.Join(g.root, list), at, at); err != nil {
			return err
		}
	}
	return g.write(fakeStatus, text)
}

const aptFailure = "E: Failed to fetch http://archive.ubuntu.com/ubuntu/pool/restricted/n/nvidia-graphics-drivers-620-server/libnvidia-compute-620-server_620.70.06-0ubuntu0.24.04.1_amd64.deb  Temporary failure resolving 'archive.ubuntu.com'\nE: Unable to fetch some archives, maybe run apt-get update or try with --fix-missing?\n"

type fakeDeb struct {
	name, version string
	size          int64
}

// uri is apt's line for the file under --print-uris.
func (d fakeDeb) uri() string {
	return fmt.Sprintf("'http://archive.ubuntu.com/ubuntu/pool/%[1]s.deb' %[1]s_%[2]s_amd64.deb %[3]d SHA512:00\n", d.name, d.version, d.size)
}

// fakeDebs are the files a setup fetches, with their real sizes on Ubuntu 24.04.
var fakeDebs = []fakeDeb{
	{"nvidia-firmware-620-server-620.70.06", "620.70.06-0ubuntu0.24.04.1", 62969020},
	{"nvidia-kernel-common-620-server", "620.70.06-0ubuntu0.24.04.1", 1323880},
	{"libnvidia-cfg1-620-server", "620.70.06-0ubuntu0.24.04.1", 172694},
	{"libnvidia-compute-620-server", "620.70.06-0ubuntu0.24.04.1", 91529108},
	{"linux-modules-nvidia-620-server-open-6.8.0-85-generic", "6.8.0-85.85", 9219324},
	{"linux-modules-nvidia-620-server-open-generic", "6.8.0-85.85", 6658},
	{"nvidia-compute-utils-620-server", "620.70.06-0ubuntu0.24.04.1", 262094},
	{"nvidia-kernel-source-620-server-open", "620.70.06-0ubuntu0.24.04.1", 9218282},
	{"nvidia-headless-no-dkms-620-server-open", "620.70.06-0ubuntu0.24.04.1", 12500},
	{"nvidia-utils-620-server", "620.70.06-0ubuntu0.24.04.1", 675914},
	{"libnvidia-container1", "1.20.3-1", 1236948},
	{"libnvidia-container-tools", "1.20.3-1", 20804},
	{"nvidia-container-toolkit-base", "1.20.3-1", 6093776},
	{"nvidia-container-toolkit", "1.20.3-1", 1544352},
}

// apt answers the apt-get calls of a graphics card setup.
func (g *Graphics) apt(c hostexec.Cmd) (hostexec.Answer, bool) {
	if c.Name != "apt-get" || len(c.Args) < 2 {
		return hostexec.Answer{}, false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	line := strings.Join(c.Args, " ")
	if strings.HasPrefix(line, "update -o") && strings.Contains(line, "nvidia-container-toolkit.list") {
		g.source = true
		return hostexec.Answer{Stdout: "Get:1 https://nvidia.github.io/libnvidia-container/stable/deb/amd64  InRelease [1,477 B]\nGet:2 https://nvidia.github.io/libnvidia-container/stable/deb/amd64  Packages [29.9 kB]\nReading package lists...\n"}, true
	}
	if !strings.Contains(line, "nvidia") {
		return hostexec.Answer{}, false
	}
	// What the command is about: the driver's files when it names them, and the toolkit's.
	var about []fakeDeb
	for _, d := range fakeDebs {
		toolkit := strings.Contains(d.name, "container")
		if toolkit && g.source && strings.Contains(line, "nvidia-container-toolkit") || !toolkit && strings.Contains(line, "nvidia-utils") {
			about = append(about, d)
		}
	}
	var out strings.Builder
	switch {
	case c.Args[0] == "download":
		// The last argument is a name or an expression, as apt-get takes both.
		want, err := regexp.Compile("^(?:" + c.Args[len(c.Args)-1] + ")$")
		if err != nil {
			return hostexec.Answer{ExitCode: 100, Stderr: "E: " + err.Error() + "\n"}, true
		}
		for _, d := range fakeDebs {
			if want.MatchString(d.name) && (g.source || !strings.Contains(d.name, "container")) {
				out.WriteString(d.uri())
			}
		}
		if out.Len() == 0 {
			return hostexec.Answer{ExitCode: 100, Stderr: "E: Unable to locate package " + c.Args[len(c.Args)-1] + "\n"}, true
		}
	case slices.Contains(c.Args, "--print-uris"):
		for _, d := range about {
			out.WriteString(d.uri())
		}
	case c.Args[0] == "install":
		// The card can still be read meanwhile.
		slow := g.slow
		g.mu.Unlock()
		time.Sleep(slow)
		g.mu.Lock()
		for n, d := range about {
			fmt.Fprintf(&out, "Get:%d http://archive.ubuntu.com/ubuntu noble-updates/restricted amd64 %s amd64 %s\n", n+1, d.name, d.version)
		}
		if g.failNext {
			g.failNext = false
			return hostexec.Answer{Stdout: out.String(), Stderr: aptFailure, ExitCode: 100}, true
		}
		for _, verb := range []string{"Unpacking", "Setting up"} {
			for _, d := range about {
				fmt.Fprintf(&out, "%s %s (%s) ...\n", verb, d.name, d.version)
			}
		}
		if strings.Contains(line, "nvidia-utils") {
			if err := g.setPackages(strings.Fields(fakeDriverPkgs), fakeDriver, time.Now()); err != nil {
				return hostexec.Answer{ExitCode: 100, Stderr: err.Error()}, true
			}
		}
		if strings.Contains(line, "nvidia-container-toolkit") {
			if err := g.write(fakeHook, ""); err != nil {
				return hostexec.Answer{ExitCode: 100, Stderr: err.Error()}, true
			}
		}
	default:
		return hostexec.Answer{}, false
	}
	return hostexec.Answer{Stdout: out.String()}, true
}

// smi answers the reading of the card: a quiet one, with a little use now and then.
func (g *Graphics) smi(c hostexec.Cmd) (hostexec.Answer, bool) {
	if c.Name != "nvidia-smi" {
		return hostexec.Answer{}, false
	}
	x := float64(time.Now().Unix())
	use := max(0, 60*math.Sin(x/97)-35)
	return hostexec.Answer{Stdout: fmt.Sprintf("%.0f, 5060, 6138, %.0f, %.2f, 70.00\n", use, 42+use/3, 7.5+0.15*math.Sin(x/40)+1.6*use)}, true
}

// Proc is proc with the running driver's files.
func (g *Graphics) Proc(proc fs.FS) fs.FS {
	return liveFS(func() fs.FS {
		g.mu.Lock()
		defer g.mu.Unlock()
		if g.running == "" {
			return proc
		}
		return overlay(proc, map[string]string{
			"driver/nvidia/version":                           "NVRM version: NVIDIA UNIX Open Kernel Module for x86_64  " + g.running + "  Release Build  (dvs-builder@U22)\n",
			"driver/nvidia/gpus/" + fakeSlot + "/information": "Model: \t\t NVIDIA RTX A2000\nIRQ:   \t\t 48\nBus Location: \t 0000:01:00.0\n",
			"driver/nvidia/gpus/" + fakeSlot + "/power":       "Runtime D3 status:          Disabled by default\nVideo Memory:               Active\n",
		})
	})
}

// Sys is sys with the card.
func (g *Graphics) Sys(sys fs.FS) fs.FS {
	return liveFS(func() fs.FS {
		g.mu.Lock()
		defer g.mu.Unlock()
		if !g.card {
			return sys
		}
		dir, driver := "bus/pci/devices/"+fakeSlot+"/", "nouveau"
		if g.running != "" {
			driver = "nvidia"
		}
		return overlay(sys, map[string]string{dir + "class": "0x030000\n", dir + "vendor": "0x10de\n", dir + "device": g.device + "\n", dir + "uevent": "DRIVER=" + driver + "\nPCI_SLOT_NAME=" + fakeSlot + "\n"})
	})
}

// overlay is base (one of Tree's) with more files.
func overlay(base fs.FS, files map[string]string) fs.FS {
	m, ok := base.(fstest.MapFS)
	if !ok {
		return base
	}
	m = maps.Clone(m)
	for name, text := range files {
		m[name] = &fstest.MapFile{Data: []byte(text)}
	}
	return m
}

// liveFS is a file system that is looked up again at every call.
type liveFS func() fs.FS

func (l liveFS) Open(name string) (fs.File, error)      { return l().Open(name) }
func (l liveFS) ReadLink(name string) (string, error)   { return fs.ReadLink(l(), name) }
func (l liveFS) Lstat(name string) (fs.FileInfo, error) { return fs.Lstat(l(), name) }
