// @file parse_test.go
// @description Golden-file tests for the apt simulation parser, the dpkg status parser and the kernel comparison, using Ubuntu 24.04 and Debian 12 output.
package hostupdates

import (
	"os"
	"testing"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func find(t *testing.T, ps []Package, name string) Package {
	t.Helper()
	for _, p := range ps {
		if p.Name == name {
			return p
		}
	}
	t.Fatalf("package %s not listed", name)
	return Package{}
}

func TestParseUbuntu2404(t *testing.T) {
	sim := ParseSimulation(fixture(t, "ubuntu2404-simulate.txt"))
	if len(sim.Packages) != 15 {
		t.Fatalf("%d packages, want 15 (10 upgraded, 5 new)", len(sim.Packages))
	}
	c := Count(sim.Packages)
	if c.Security != 13 || c.Regular != 2 {
		t.Errorf("counts = %+v, want 13 security and 2 regular (coreutils, tzdata)", c)
	}
	libc := find(t, sim.Packages, "libc6")
	if libc.Old != "2.39-0ubuntu8.2" || libc.New != "2.39-0ubuntu8.3" || !libc.Security || libc.Arch != "amd64" {
		t.Errorf("libc6 = %+v", libc)
	}
	if len(libc.Origins) != 2 || libc.Origins[1] != "Ubuntu:24.04/noble-security" {
		t.Errorf("libc6 origins = %v", libc.Origins)
	}
	if p := find(t, sim.Packages, "coreutils"); p.Security {
		t.Error("coreutils comes from noble-updates only, not security")
	}
	if p := find(t, sim.Packages, "tzdata"); p.Security || p.Arch != "all" {
		t.Errorf("tzdata = %+v", p)
	}
	if p := find(t, sim.Packages, "linux-image-6.8.0-48-generic"); p.Old != "" || p.New != "6.8.0-48.48" {
		t.Errorf("a new kernel has no old version: %+v", p)
	}
	if !sim.Packages[0].Security || sim.Packages[len(sim.Packages)-1].Security {
		t.Error("security packages come first")
	}
	if len(sim.Removals) != 0 {
		t.Errorf("removals = %v", sim.Removals)
	}
}

func TestParseDebian12(t *testing.T) {
	sim := ParseSimulation(fixture(t, "debian12-simulate.txt"))
	if len(sim.Packages) != 9 {
		t.Fatalf("%d packages, want 9", len(sim.Packages))
	}
	c := Count(sim.Packages)
	if c.Security != 7 || c.Regular != 2 {
		t.Errorf("counts = %+v, want 7 security and 2 regular (bash, tzdata)", c)
	}
	for _, n := range []string{"libc6", "openssh-server", "openssh-client", "libcurl4", "curl", "linux-image-amd64", "linux-image-6.1.0-27-amd64"} {
		if !find(t, sim.Packages, n).Security {
			t.Errorf("%s should be security", n)
		}
	}
	if bash := find(t, sim.Packages, "bash"); bash.Security || bash.Old != "5.2.15-2+b2" || bash.Origins[0] != "Debian:12.7/stable" {
		t.Errorf("bash = %+v", bash)
	}
	if got := find(t, sim.Packages, "openssh-client"); got.Old != "1:9.2p1-2+deb12u3" || got.New != "1:9.2p1-2+deb12u4" {
		t.Errorf("epoch versions: %+v", got)
	}
	if len(sim.Removals) != 1 || sim.Removals[0] != "linux-image-6.1.0-23-amd64" {
		t.Errorf("removals = %v", sim.Removals)
	}
}

func TestParseIgnoresNoise(t *testing.T) {
	sim := ParseSimulation([]byte("E: Unable to locate package x\nInst broken line\nNOTE: This is only a simulation!\n"))
	if len(sim.Packages) != 0 || len(sim.Removals) != 0 {
		t.Errorf("parsed noise: %+v", sim)
	}
}

func TestSecurityOrigins(t *testing.T) {
	for origin, want := range map[string]bool{
		"Ubuntu:24.04/noble-security":          true,
		"UbuntuESM:24.04/noble-infra-security": true,
		"Debian-Security:12/stable-security":   true,
		"Debian-Security:12/bookworm-security": true,
		"Debian:12.7/stable":                   false,
		"Ubuntu:24.04/noble-updates":           false,
		"Ubuntu:24.04/noble-proposed":          false,
		"Docker:bookworm/bookworm":             false,
	} {
		if got := isSecurityOrigin(origin); got != want {
			t.Errorf("isSecurityOrigin(%q) = %v", origin, got)
		}
	}
}

func TestParseDpkgStatusAndKernel(t *testing.T) {
	inst := ParseDpkgStatus(fixture(t, "dpkg-status-sample.txt"))
	names := map[string]string{}
	for _, p := range inst {
		names[p.Name] = p.Version
	}
	if names["docker-ce"] != "5:27.3.1-1~debian.12~bookworm" {
		t.Errorf("docker-ce = %q", names["docker-ce"])
	}
	if _, ok := names["docker-buildx-plugin"]; ok {
		t.Error("a package with only its configuration left is not installed")
	}
	if len(inst) != 7 {
		t.Errorf("%d installed, want 7", len(inst))
	}
	if got := NewestKernel(inst, "6.1.0-25-amd64"); got != "6.1.0-27-amd64" {
		t.Errorf("newest = %q", got)
	}
	if got := NewestKernel(inst, "6.1.0-27-amd64"); got != "6.1.0-27-amd64" {
		t.Errorf("running the newest = %q, want the running release", got)
	}
	if got := NewestKernel(inst, "6.1.0-27-cloud-amd64"); got != "6.1.0-27-cloud-amd64" {
		t.Errorf("another flavour is not compared: %q", got)
	}
	if got := NewestKernel(inst, "garbage"); got != "" {
		t.Errorf("unparseable running kernel = %q", got)
	}
	if got := NewestKernel([]Installed{{Name: "linux-image-6.8.0-100-generic"}, {Name: "linux-image-6.8.0-9-generic"}}, "6.8.0-9-generic"); got != "6.8.0-100-generic" {
		t.Errorf("numeric comparison: %q", got)
	}
}

// A dist-upgrade simulation from a real Ubuntu 24.04 (arm64) box: security-less (the pockets were
// identical), a package that is new, and Inst lines that end in a dependency block `[apt-utils:arm64 ]` or `[a on b] [c ]`.
func TestParseRealUbuntu2404Arm64(t *testing.T) {
	sim := ParseSimulation(fixture(t, "ubuntu2404-arm64-real-simulate.txt"))
	if len(sim.Packages) != 123 || len(sim.Removals) != 0 {
		t.Fatalf("%d packages and %d removals, want 123 and 0", len(sim.Packages), len(sim.Removals))
	}
	if c := Count(sim.Packages); c.Security != 0 || c.Regular != 123 {
		t.Errorf("counts = %+v", c)
	}
	apt := find(t, sim.Packages, "apt")
	if apt.Old != "2.7.14build2" || apt.New != "2.8.3" || apt.Arch != "arm64" || len(apt.Origins) != 1 || apt.Origins[0] != "Ubuntu:24.04/noble-updates" {
		t.Errorf("apt (with a dependency block) = %+v", apt)
	}
	if p := find(t, sim.Packages, "libext2fs2t64"); p.New != "1.47.0-2.4~exp1ubuntu4.1" || p.Arch != "arm64" {
		t.Errorf("libext2fs2t64 (two dependency blocks) = %+v", p)
	}
	if p := find(t, sim.Packages, "ethtool"); p.Old != "" || p.New != "1:6.7-1build1" || len(p.Origins) != 1 || p.Origins[0] != "Ubuntu:24.04/noble" {
		t.Errorf("ethtool (new, from the release pocket) = %+v", p)
	}
	if p := find(t, sim.Packages, "base-files"); p.Old != "13ubuntu10" || p.New != "13ubuntu10.5" {
		t.Errorf("base-files = %+v", p)
	}
}

// A simulation from a real Debian 12 (arm64) box, with Debian 12 as oldstable: the security pocket is
// `Debian-Security:12/oldstable-security`, not the `stable-security` of the hand-written fixture. One of the five (unzip) was
// installed one version back on purpose, so the box had a security update to list.
func TestParseRealDebian12Oldstable(t *testing.T) {
	sim := ParseSimulation(fixture(t, "debian12-arm64-real-simulate.txt"))
	if len(sim.Packages) != 5 || len(sim.Removals) != 0 {
		t.Fatalf("%d packages and %d removals, want 5 and 0", len(sim.Packages), len(sim.Removals))
	}
	if c := Count(sim.Packages); c.Security != 5 || c.Regular != 0 {
		t.Errorf("counts = %+v, want all security", c)
	}
	unzip := find(t, sim.Packages, "unzip")
	if unzip.Old != "6.0-28" || unzip.New != "6.0-28+deb12u1" || unzip.Arch != "arm64" || !unzip.Security ||
		len(unzip.Origins) != 1 || unzip.Origins[0] != "Debian-Security:12/oldstable-security" {
		t.Errorf("unzip = %+v", unzip)
	}
	if p := find(t, sim.Packages, "tzdata"); p.Arch != "all" || p.New != "2026f-0+deb12u1" || !p.Security {
		t.Errorf("tzdata = %+v", p)
	}
}
