// @file packages.go
// @description Pure functions on the host's packages: which NVIDIA driver is installed, which metapackage follows this server's kernel, the newest driver branch apt offers and the downloads apt announces (`--print-uris`).
// Used by: status.go, plan.go.
package graphics

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"yard/internal/hostupdates"
)

// installedDriver is the NVIDIA driver in the host's package list.
type installedDriver struct {
	// Version is NVIDIA's ("595.112.07"), without the distribution's revision; "" when no driver is installed.
	Version string
	// Server is true for Ubuntu's server driver, the one Yard installs; Yard only completes such a driver.
	Server bool
	// Packages are the driver's packages whose install time says when the driver last changed.
	Packages []string
}

// utilsPackage is the package every driver of Ubuntu brings; Debian's is named nvidia-driver.
var utilsPackage = regexp.MustCompile(`^nvidia-(?:utils-\d+(-server)?|driver)$`)

func findDriver(pkgs []hostupdates.Installed) installedDriver {
	var d installedDriver
	for _, p := range pkgs {
		if m := utilsPackage.FindStringSubmatch(p.Name); m != nil {
			v, _, _ := strings.Cut(p.Version, "-")
			d.Version, d.Server = v, m[1] != ""
			d.Packages = append(d.Packages, p.Name)
		} else if strings.HasPrefix(p.Name, "linux-modules-nvidia-") {
			d.Packages = append(d.Packages, p.Name)
		}
	}
	return d
}

// kernelFlavour is the last part of a kernel release: "generic" for "6.8.0-85-generic".
var kernelFlavour = regexp.MustCompile(`^\d[\d.]*-\d+-([a-z][a-z0-9-]*)$`)

// kernelSuffix is the end of the name of the linux-modules-nvidia metapackage that follows this server's kernel
// updates: "generic", "generic-hwe-24.04", "oracle"… It comes from the installed kernel metapackage
// (linux-image-<suffix>) of the running flavour. With several, the newest kernel's wins, because that one starts
// after the restart. A server without a metapackage gets the running release itself ("6.8.0-85-generic"), whose
// modules are packaged too. "" when the release is not one of Ubuntu's.
func kernelSuffix(pkgs []hostupdates.Installed, running string) string {
	m := kernelFlavour.FindStringSubmatch(running)
	if m == nil {
		return ""
	}
	flavour, best := m[1], hostupdates.Installed{}
	for _, p := range pkgs {
		suffix, ok := strings.CutPrefix(p.Name, "linux-image-")
		if !ok {
			continue
		}
		// Cloud images have the generic kernel under the name "virtual".
		if rest, virtual := strings.CutPrefix(suffix, "virtual"); virtual && flavour == "generic" {
			suffix = "generic" + rest
		}
		if suffix != flavour && !strings.HasPrefix(suffix, flavour+"-") {
			continue
		}
		if best.Name == "" || compareVersions(p.Version, best.Version) > 0 {
			best = hostupdates.Installed{Name: suffix, Version: p.Version}
		}
	}
	if best.Name == "" {
		return running
	}
	return best.Name
}

var digits = regexp.MustCompile(`\d+`)

// compareVersions orders versions of one package by their numbers, left to right.
func compareVersions(a, b string) int {
	return slices.CompareFunc(digits.FindAllString(a, -1), digits.FindAllString(b, -1), func(x, y string) int {
		return cmp.Or(cmp.Compare(len(strings.TrimLeft(x, "0")), len(strings.TrimLeft(y, "0"))), strings.Compare(strings.TrimLeft(x, "0"), strings.TrimLeft(y, "0")))
	})
}

// download is one file apt would fetch.
type download struct {
	Name    string
	Version string
	Size    int64
}

// uriLine is apt's `--print-uris` line: 'http://…' name_version_arch.deb size HASH:…
var uriLine = regexp.MustCompile(`^'[^']+' ([^_\s]+)_([^_\s]+)_[^_\s]+\.deb (\d+)\b`)

func parseURIs(out []byte) []download {
	var ds []download
	for line := range strings.Lines(string(out)) {
		if m := uriLine.FindStringSubmatch(line); m != nil {
			size, _ := strconv.ParseInt(m[3], 10, 64)
			ds = append(ds, download{Name: m[1], Version: m[2], Size: size})
		}
	}
	return ds
}

// newestBranch picks the newest driver branch (MinBranch or newer) that apt offers whole: the modules for this
// kernel, the driver and its tools. Ubuntu keeps retired branches as empty packages that pull in a newer one; those
// carry the newer driver's version or have a newer branch beside them, so the newest whole branch is a real one.
func newestBranch(offered []download, suffix string) int {
	has := map[string]string{}
	for _, d := range offered {
		has[d.Name] = d.Version
	}
	best := 0
	for _, d := range offered {
		n, ok := strings.CutPrefix(d.Name, "nvidia-headless-no-dkms-")
		n, open := strings.CutSuffix(n, "-server-open")
		b, err := strconv.Atoi(n)
		if !ok || !open || err != nil || b < MinBranch || b <= best || branch(d.Version) != b {
			continue
		}
		whole := true
		for _, p := range driverPackages(b, suffix) {
			whole = whole && has[p] != ""
		}
		if whole {
			best = b
		}
	}
	return best
}

// driverPackages are the packages of one driver branch: the driver without its source build, Ubuntu's signed modules
// for this kernel (so no compiler is needed and Secure Boot accepts them) and the tools.
func driverPackages(branch int, suffix string) []string {
	b := strconv.Itoa(branch)
	return []string{"nvidia-headless-no-dkms-" + b + "-server-open", "linux-modules-nvidia-" + b + "-server-open-" + suffix, "nvidia-utils-" + b + "-server"}
}
