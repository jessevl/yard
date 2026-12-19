// @file systemdrun_test.go
// @description Tests that systemd-run is allowed for the Docker upgrade unit's exact argv and refused for every other shape.
package hostexec

import (
	"slices"
	"testing"
)

func TestSystemdRunAllowsOnlyTheDockerUpgrade(t *testing.T) {
	bin, ok := Default()["systemd-run"]
	if !ok || bin.Path != "/usr/bin/systemd-run" || bin.Destructive {
		t.Fatalf("entry = %+v, %v", bin, ok)
	}
	good := [][]string{
		UpgradeArgs(true),
		UpgradeArgs(false, "docker-ce"),
		UpgradeArgs(false, DockerPackages...),
	}
	for _, a := range good {
		if err := bin.Check(a); err != nil {
			t.Errorf("%v refused: %v", a, err)
		}
	}
	if got := UpgradeArgs(false, "docker-ce", "containerd.io"); !slices.Equal(got, []string{
		"--unit=yard-docker-upgrade", "--collect", "--wait", "--pipe", "--quiet", "--setenv=DEBIAN_FRONTEND=noninteractive", "--",
		"/usr/bin/apt-get", "-y", "-o", "Dpkg::Options::=--force-confold", "install", "--only-upgrade", "docker-ce", "containerd.io"}) {
		t.Errorf("argv = %v", got)
	}

	head := UpgradeArgs(false)[:len(dockerUpgradeHead)]
	with := func(tail ...string) []string { return append(slices.Clone(head), tail...) }
	bad := map[string][]string{
		"none":                 nil,
		"no packages":          UpgradeArgs(false),
		"other package":        UpgradeArgs(false, "docker-ce", "bash"),
		"other unit":           append([]string{"--unit=evil"}, UpgradeArgs(true)[1:]...),
		"no unit":              UpgradeArgs(true)[1:],
		"extra flag first":     append([]string{"--uid=0"}, UpgradeArgs(true)...),
		"shell":                {"--unit=yard-docker-upgrade", "--collect", "--wait", "--pipe", "--quiet", "--setenv=DEBIAN_FRONTEND=noninteractive", "--", "/bin/sh", "-c", "id"},
		"other command":        {"--unit=yard-docker-upgrade", "--collect", "--wait", "--pipe", "--quiet", "--setenv=DEBIAN_FRONTEND=noninteractive", "--", "/usr/bin/id"},
		"relative apt-get":     append([]string{"--unit=yard-docker-upgrade", "--collect", "--wait", "--pipe", "--quiet", "--setenv=DEBIAN_FRONTEND=noninteractive", "--", "apt-get", "-y", "-o", "Dpkg::Options::=--force-confold"}, "-f", "install"),
		"other env":            {"--unit=yard-docker-upgrade", "--collect", "--wait", "--pipe", "--quiet", "--setenv=LD_PRELOAD=/x", "--", "/usr/bin/apt-get", "-y", "-o", "Dpkg::Options::=--force-confold", "-f", "install"},
		"remove":               with("remove", "docker-ce"),
		"purge":                with("purge", "docker-ce"),
		"dist-upgrade":         with("dist-upgrade"),
		"repair with packages": with("-f", "install", "docker-ce"),
		"repair then remove":   with("-f", "install", "--", "x"),
		"install no upgrade":   with("install", "docker-ce"),
		"extra option":         with("install", "--only-upgrade", "-o", "APT::x=1", "docker-ce"),
		"option as package":    with("install", "--only-upgrade", "--allow-downgrades"),
		"only -f":              with("-f"),
	}
	for name, a := range bad {
		if err := bin.Check(a); err == nil {
			t.Errorf("%s accepted: %v", name, a)
		}
	}
}

func TestSystemdRunThroughTheFakeIsGuarded(t *testing.T) {
	f := NewFake(Options{})
	f.On(Answer{}, "systemd-run", UpgradeArgs(true)...)
	if _, err := f.Run(t.Context(), Cmd{Name: "systemd-run", Args: UpgradeArgs(true)}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Run(t.Context(), Cmd{Name: "systemd-run", Args: []string{"--unit=x", "--", "/bin/sh"}}); err == nil {
		t.Error("an unlisted systemd-run ran")
	}
}
