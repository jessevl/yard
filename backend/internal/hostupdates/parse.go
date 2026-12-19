// @file parse.go
// @description Pure parsers for the host's package state: the Inst and Remv lines of `apt-get -s dist-upgrade`, the installed packages in /var/lib/dpkg/status, and kernel release comparison.
// Used by: check.go, docker.go.
//
// apt prints one line per package it would install: `Inst name [old] (new origin, origin [arch]) []`. A package that is
// not installed yet has no `[old]`; the trailing `[]` appears when apt lists broken dependencies. An origin reads
// `Vendor:release/suite`, so Ubuntu's security pocket is `Ubuntu:24.04/noble-security` and Debian's is
// `Debian-Security:12/stable-security`. testdata/ubuntu2404-simulate.txt and debian12-simulate.txt follow apt's documented format; the *-real-simulate.txt files are captured output.
package hostupdates

import (
	"bufio"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Package is one pending change.
type Package struct {
	Name string `json:"name"`
	// Old is the installed version; empty for a package that is new (a newer kernel image installs beside the old one).
	Old string `json:"old"`
	New string `json:"new"`
	// Security is true when a `-security` pocket (Ubuntu) or Debian-Security offers this version.
	Security bool     `json:"security"`
	Origins  []string `json:"origins"`
	Arch     string   `json:"arch"`
}

// Simulation is what `apt-get -s dist-upgrade` said.
type Simulation struct {
	Packages []Package `json:"packages"`
	// Removals are packages dist-upgrade would remove (an old kernel, a replaced library). Shown, never hidden.
	Removals []string `json:"removals"`
}

var (
	instLine = regexp.MustCompile(`^Inst (\S+)(?: \[([^\]]+)\])? \((\S+) (.*) \[([^\]]*)\]\)`)
	remvLine = regexp.MustCompile(`^Remv (\S+)`)
)

// ParseSimulation reads the output of `apt-get -s dist-upgrade`. Lines it does not know are ignored, so apt's notes and
// summary never break the listing. Packages come sorted: security first, then by name.
func ParseSimulation(out []byte) Simulation {
	sim := Simulation{Packages: []Package{}, Removals: []string{}}
	seen := map[string]bool{}
	sc := bufio.NewScanner(strings.NewReader(string(out)))
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if m := remvLine.FindStringSubmatch(line); m != nil {
			sim.Removals = append(sim.Removals, m[1])
			continue
		}
		m := instLine.FindStringSubmatch(line)
		if m == nil || seen[m[1]] {
			continue
		}
		seen[m[1]] = true
		p := Package{Name: m[1], Old: m[2], New: m[3], Arch: m[5], Origins: []string{}}
		for o := range strings.SplitSeq(m[4], ",") {
			if o = strings.TrimSpace(o); o != "" {
				p.Origins = append(p.Origins, o)
			}
		}
		p.Security = slices.ContainsFunc(p.Origins, isSecurityOrigin)
		sim.Packages = append(sim.Packages, p)
	}
	slices.SortFunc(sim.Packages, func(a, b Package) int {
		if a.Security != b.Security {
			if a.Security {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})
	return sim
}

// isSecurityOrigin is true for `Ubuntu:24.04/noble-security`, `UbuntuESM:24.04/noble-infra-security` and
// `Debian-Security:12/stable-security` (or `…/bookworm-security`).
func isSecurityOrigin(origin string) bool {
	vendor, suite, _ := strings.Cut(origin, "/")
	return strings.HasSuffix(suite, "-security") || strings.EqualFold(strings.SplitN(vendor, ":", 2)[0], "Debian-Security")
}

// Counts summarises a package list.
type Counts struct {
	Total    int `json:"total"`
	Security int `json:"security"`
	Regular  int `json:"regular"`
}

// Count tallies packages.
func Count(ps []Package) Counts {
	c := Counts{Total: len(ps)}
	for _, p := range ps {
		if p.Security {
			c.Security++
		} else {
			c.Regular++
		}
	}
	return c
}

// Installed is a package that /var/lib/dpkg/status lists as fully installed.
type Installed struct {
	Name    string
	Version string
}

// ParseDpkgStatus returns the installed packages of a dpkg status file. Packages that are removed but keep their
// configuration (`deinstall ok config-files`) are not installed.
func ParseDpkgStatus(data []byte) []Installed {
	var out []Installed
	var cur Installed
	installed := false
	flush := func() {
		if cur.Name != "" && installed {
			out = append(out, cur)
		}
		cur, installed = Installed{}, false
	}
	sc := bufio.NewScanner(strings.NewReader(string(data)))
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case line == "":
			flush()
		case strings.HasPrefix(line, "Package: "):
			cur.Name = strings.TrimPrefix(line, "Package: ")
		case strings.HasPrefix(line, "Status: "):
			installed = strings.HasSuffix(line, " ok installed")
		case strings.HasPrefix(line, "Version: "):
			cur.Version = strings.TrimPrefix(line, "Version: ")
		}
	}
	flush()
	return out
}

var kernelRelease = regexp.MustCompile(`^(\d+(?:\.\d+)*)-(\d+)-(.+)$`)

type release struct {
	nums   []int
	abi    int
	flavor string
}

func parseRelease(s string) (release, bool) {
	m := kernelRelease.FindStringSubmatch(s)
	if m == nil {
		return release{}, false
	}
	r := release{flavor: m[3]}
	for p := range strings.SplitSeq(m[1], ".") {
		n, _ := strconv.Atoi(p)
		r.nums = append(r.nums, n)
	}
	r.abi, _ = strconv.Atoi(m[2])
	return r, true
}

func (a release) newerThan(b release) bool {
	if c := slices.Compare(a.nums, b.nums); c != 0 {
		return c > 0
	}
	return a.abi > b.abi
}

// NewestKernel returns the newest installed kernel release of the same flavour as the running one ("6.8.0-48-generic"),
// or "" when the running release is not understood. Debian's `linux-image-6.1.0-27-amd64` and Ubuntu's
// `linux-image-6.8.0-48-generic` both carry the release in the package name; metapackages such as `linux-image-amd64`
// do not and are skipped.
func NewestKernel(installed []Installed, running string) string {
	run, ok := parseRelease(running)
	if !ok {
		return ""
	}
	best, bestName := run, running
	for _, p := range installed {
		rel, found := strings.CutPrefix(p.Name, "linux-image-")
		if !found {
			continue
		}
		r, ok := parseRelease(rel)
		if !ok || r.flavor != run.flavor || !r.newerThan(best) {
			continue
		}
		best, bestName = r, rel
	}
	return bestName
}
