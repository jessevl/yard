// @file plan.go
// @description What a setup would install, for the confirmation and for the job: the driver branch and its packages for this kernel, the toolkit, and the download size from apt's own list (`--print-uris`). Only reads: apt-get prints what it would fetch and changes nothing.
// Used by: api.go, setup.go.
package graphics

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"yard/internal/hostexec"
)

const (
	toolkitPackage = "nvidia-container-toolkit"
	// toolkitDownload is about what the toolkit and its libraries take, for a plan made before NVIDIA's source is added.
	toolkitDownload = 9_000_000
)

// Plan is the answer of GET /api/yard/host/graphics/plan.
type Plan struct {
	// Driver is the driver branch that would be installed ("595"), "" when the driver stays as it is or is not known yet.
	Driver string `json:"driver"`
	// NeedsDriver is true when the setup installs a driver, also when apt's list does not name one yet.
	NeedsDriver bool     `json:"needsDriver"`
	Packages    []string `json:"packages"`
	// Download is roughly how many bytes are fetched, 0 when apt cannot say before its package list is read again.
	Download int64 `json:"download"`
	// AddsSource is true when NVIDIA's package source is added for the toolkit.
	AddsSource bool `json:"addsSource"`
	// Problem says why the setup would not work, in plain words; "" when nothing is in the way.
	Problem string `json:"problem"`
	files   int
}

// problem is a failure said in words for a person; the raw output is in the job's log.
type problem string

func (p problem) Error() string { return string(p) }

const (
	errRemoves = problem("Other NVIDIA packages on this server are in the way. Yard does not remove packages it did not install: remove them yourself, then try again.")
	errNoApt   = problem("Yard could not ask apt for the packages. Check Host › Updates, then try again.")
)

// errNoDriver: apt offers no driver for this kernel.
type errNoDriver struct{ kernel string }

func (e errNoDriver) Error() string {
	return fmt.Sprintf("Ubuntu's package sources offer no NVIDIA driver (%d or newer) for this server's kernel, %s. If the “restricted” source is switched off, switch it on and try again.", MinBranch, e.kernel)
}

var aptEnv = []string{"DEBIAN_FRONTEND=noninteractive"}

// offers lists the packages apt could download that match the names or expressions, none when it knows none.
func (s *Service) offers(ctx context.Context, actor string, names ...string) ([]download, error) {
	var all []download
	// One call each: apt fails as a whole when one of the names is unknown.
	for _, n := range names {
		res, err := s.o.Exec.Run(ctx, hostexec.Cmd{Name: "apt-get", Actor: actor, Env: aptEnv, Args: []string{"download", "--print-uris", n}})
		var exit *hostexec.ExitError
		if err != nil && !errors.As(err, &exit) {
			return nil, err
		}
		all = append(all, parseURIs(res.Stdout)...)
	}
	return all, nil
}

// plan works out what is missing and what apt would install for it.
func (s *Service) plan(ctx context.Context, actor string) (Plan, error) {
	p := Plan{Packages: []string{}}
	f := s.gather(ctx)
	if !f.toolkit {
		offered, err := s.offers(ctx, actor, toolkitPackage)
		if err != nil {
			return p, err
		}
		p.AddsSource = len(offered) == 0
	}
	if f.running == "" {
		p.NeedsDriver = true
		info, err := s.o.Bus.SystemInfo(ctx)
		if err != nil {
			return p, err
		}
		suffix := kernelSuffix(s.packages(), info.Kernel)
		if suffix == "" {
			return p, errNoDriver{info.Kernel}
		}
		// A driver that is here already is completed, never swapped for another branch.
		b := branch(f.installed.Version)
		if b == 0 {
			offered, err := s.offers(ctx, actor, "^linux-modules-nvidia-[0-9]+-server-open-"+suffix+"$", "^nvidia-(headless-no-dkms-[0-9]+-server-open|utils-[0-9]+-server)$")
			if err != nil {
				return p, err
			}
			if b = newestBranch(offered, suffix); b == 0 {
				return p, errNoDriver{info.Kernel}
			}
		}
		p.Driver = fmt.Sprint(b)
		p.Packages = append(p.Packages, driverPackages(b, suffix)...)
	}
	// apt can only be asked about packages it knows.
	ask := p.Packages
	if !f.toolkit {
		p.Packages = append(p.Packages, toolkitPackage)
		if p.AddsSource {
			p.Download = toolkitDownload
		} else {
			ask = p.Packages
		}
	}
	if len(ask) == 0 {
		return p, nil
	}
	res, err := s.o.Exec.Run(ctx, hostexec.Cmd{Name: "apt-get", Actor: actor, Env: aptEnv,
		Args: append([]string{"install", "--print-uris", "-y", "--no-install-recommends", "--no-remove"}, ask...)})
	var exit *hostexec.ExitError
	switch {
	case errors.As(err, &exit) && strings.Contains(exit.Stderr, "need to be removed"):
		return p, errRemoves
	case errors.As(err, &exit):
		return p, errNoApt
	case err != nil:
		return p, err
	}
	for _, d := range parseURIs(res.Stdout) {
		p.Download += d.Size
		p.files++
	}
	return p, nil
}

// Preview is the plan for the confirmation. A driver apt does not list yet is no problem there: the setup reads the
// package lists again first.
func (s *Service) Preview(ctx context.Context, actor string) (Plan, error) {
	p, err := s.plan(ctx, actor)
	var said problem
	var none errNoDriver
	switch {
	case errors.As(err, &none):
		return p, nil
	case errors.As(err, &said):
		p.Problem = said.Error()
		return p, nil
	}
	return p, err
}
