// @file setup.go
// @description "Set up graphics card": one job that refreshes apt's lists, adds NVIDIA's package source when apt does not offer the toolkit yet, and installs the driver and the toolkit. What is there already is kept, so a run after a failure carries on. It ends with the server needing a restart and never restarts anything: swapping nouveau for the NVIDIA driver on a running kernel can send the kernel into an endless load and unload loop, and Docker only learns about the toolkit when it starts.
// Used by: api.go.
package graphics

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"

	"yard/internal/activity"
	"yard/internal/audit"
	"yard/internal/hostexec"
	"yard/internal/jobs"
)

// The toolkit's package source, under the file name NVIDIA's own instructions use: somebody who follows them later
// replaces this file, where a second one for the same source with another key would make apt refuse both.
const (
	toolkitKeyURL = "https://nvidia.github.io/libnvidia-container/gpgkey"
	toolkitKey    = "/usr/share/keyrings/nvidia-container-toolkit-keyring.asc"
	toolkitList   = "/etc/apt/sources.list.d/nvidia-container-toolkit.list"
	toolkitSource = "deb [signed-by=" + toolkitKey + "] https://nvidia.github.io/libnvidia-container/stable/deb/$(ARCH) /\n"
)

// Ubuntu's unit starts NVIDIA's persistence service with persistence switched off. The driver then closes the card
// whenever no program has it open, and a closed card rests at several times the power of an open one.
const (
	persistenceConf = "/etc/systemd/system/nvidia-persistenced.service.d/yard.conf"
	persistenceText = "# Written by Yard: keeps the graphics card open between uses, so that it rests at its lowest power.\n" +
		"[Service]\nExecStart=\nExecStart=/usr/bin/nvidia-persistenced --user nvidia-persistenced --persistence-mode --verbose\n"
)

// The driver's own udev rules load its other modules whenever the driver loads. While nouveau still holds the card the
// driver finds none and unloads, and each unload and load sets the rules off again, several times a second until the
// restart. An empty file of the same name under /run takes the place of those rules and is gone after the restart.
const (
	rulesPause     = "/run/udev/rules.d/71-nvidia.rules"
	rulesPauseText = "# Written by Yard: pauses the NVIDIA driver's rules until the restart that puts the driver to work.\n"
)

// NotNow is the answer to a setup that has nothing to do or cannot run; its text is for a person.
type NotNow struct{ Reason string }

func (e NotNow) Error() string { return e.Reason }

// SetUp starts the setup job.
func (s *Service) SetUp(ctx context.Context, actor, ip string) (*jobs.Job, error) {
	// Two clicks at once must not queue two setups: the second one waits here and then finds the first.
	s.starting.Lock()
	defer s.starting.Unlock()
	st := s.Status(ctx)
	if !st.CanSetUp {
		reason := st.Message
		switch {
		case st.Job != nil && (st.Job.Status == string(jobs.Queued) || st.Job.Status == string(jobs.Running)):
			reason = "The graphics card is being set up already."
		case reason == "":
			reason = "This server has no NVIDIA graphics card."
		}
		return nil, NotNow{reason}
	}
	if err := audit.Log(s.o.App, audit.Entry{Actor: actor, IP: ip, Action: JobSetup, Target: st.Card.Name, Detail: map[string]any{"state": st.State, "slot": st.Card.Slot}}); err != nil {
		return nil, err
	}
	return s.o.Jobs.Start(actor, JobSetup, Lane, func(ctx context.Context, j *jobs.Job) error {
		err := s.setUp(ctx, actor, j)
		if err != nil {
			s.note("host.graphics.failed", activity.Failed, "Setting up the graphics card failed", err.Error(), actor)
			return err
		}
		s.note("host.graphics.installed", activity.Info, "The graphics card is set up; the server needs a restart", "", actor)
		return nil
	})
}

func (s *Service) setUp(ctx context.Context, actor string, j *jobs.Job) error {
	j.Progress(5, "Reading the package list")
	if err := s.run(ctx, j, actor, nil, "update"); err != nil {
		// One broken source elsewhere on the server must not stop this; what matters is found missing below.
		j.Logf("Not every package source could be read. Carrying on with the ones that could.")
	}
	offered, err := s.offers(ctx, actor, toolkitPackage)
	if err != nil {
		return err
	}
	if len(offered) == 0 && !s.gather(ctx).toolkit {
		j.Progress(15, "Adding NVIDIA's package source")
		if err := s.addSource(ctx, actor, j); err != nil {
			return err
		}
	}
	j.Progress(20, "Choosing the driver for this server")
	p, err := s.plan(ctx, actor)
	if err != nil {
		return err
	}
	if p.AddsSource {
		return problem("NVIDIA's package source was added, but it offers no container toolkit for this server.")
	}
	if p.Driver != "" {
		j.Logf("Installing NVIDIA driver %s and what it needs, with Ubuntu's signed modules for this server's kernel.", p.Driver)
	}
	j.Logf("%d packages to download, about %d MB.", p.files, (p.Download+500_000)/1_000_000)
	// Before the install, so that the restart after it already uses the setting. Without the service it does nothing.
	if _, err := s.o.FS.MkdirAll(actor, path.Dir(persistenceConf), 0o755, nil); err != nil {
		return err
	}
	if err := s.o.FS.WriteFile(actor, persistenceConf, []byte(persistenceText), 0o644, nil); err != nil {
		return err
	}
	if p.Driver != "" {
		if _, err := s.o.FS.MkdirAll(actor, path.Dir(rulesPause), 0o755, nil); err != nil {
			return err
		}
		if err := s.o.FS.WriteFile(actor, rulesPause, []byte(rulesPauseText), 0o644, nil); err != nil {
			return err
		}
	}
	j.Progress(25, "Downloading the packages")

	// apt names each package while it fetches, unpacks and sets it up.
	total, seen := max(1, 3*p.files), 0
	step := func(line string) {
		msg := "Installing the packages"
		switch {
		case strings.HasPrefix(line, "Get:"):
			msg = "Downloading the packages"
		case strings.HasPrefix(line, "Unpacking "), strings.HasPrefix(line, "Setting up "):
		default:
			return
		}
		seen++
		j.Progress(25+70*min(1, float64(seen)/float64(total)), msg)
	}
	args := append([]string{"install", "-y", "--no-install-recommends", "--no-remove",
		"-o", "Dpkg::Options::=--force-confold",
		// Wait for another apt (automatic updates) instead of failing at once.
		"-o", "DPkg::Lock::Timeout=300"}, p.Packages...)
	if err := s.run(ctx, j, actor, step, args...); err != nil {
		return installProblem(err)
	}
	j.Progress(100, "Installed")
	j.Logf("Installed. Restart the server to start using the card.")
	return nil
}

// addSource writes NVIDIA's package source and reads only that one, so a broken source elsewhere cannot fail it.
func (s *Service) addSource(ctx context.Context, actor string, j *jobs.Job) error {
	have, err := s.o.FS.ReadFile(toolkitList)
	if err == nil && string(have) != toolkitSource {
		return problem("There is a package source for the NVIDIA Container Toolkit already (" + toolkitList + "), but apt gets nothing from it. Yard leaves that file alone: repair or remove it, then try again.")
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	j.Logf("Downloading the key of NVIDIA's package source from %s", toolkitKeyURL)
	key, err := s.o.Fetch(ctx, toolkitKeyURL)
	if err != nil {
		j.Logf("%v", err)
		return problem("The key of NVIDIA's package source could not be downloaded. Check this server's internet connection, then try again.")
	}
	// apt reads an armoured key when the file is named .asc, so no gpg is needed on the server.
	if !strings.HasPrefix(string(key), "-----BEGIN PGP PUBLIC KEY BLOCK-----") {
		return problem("What NVIDIA's site sent is not a key, so its package source was not added. Try again later.")
	}
	for _, f := range []struct {
		name string
		text []byte
	}{{toolkitKey, key}, {toolkitList, []byte(toolkitSource)}} {
		if _, err := s.o.FS.MkdirAll(actor, path.Dir(f.name), 0o755, nil); err != nil {
			return err
		}
		if err := s.o.FS.WriteFile(actor, f.name, f.text, 0o644, nil); err != nil {
			return err
		}
	}
	if err := s.run(ctx, j, actor, nil, "update", "-o", "Dir::Etc::sourcelist=sources.list.d/nvidia-container-toolkit.list", "-o", "Dir::Etc::sourceparts=-", "-o", "APT::Get::List-Cleanup=0"); err != nil {
		return installProblem(err)
	}
	return nil
}

// run runs apt-get with its output in the job's log, and each line to step.
func (s *Service) run(ctx context.Context, j *jobs.Job, actor string, step func(string), args ...string) error {
	// needrestart would restart services by itself after the install; the whole server restarts anyway.
	c := hostexec.Cmd{Name: "apt-get", Actor: actor, Env: append([]string{"NEEDRESTART_SUSPEND=1"}, aptEnv...), Args: args}
	j.Logf("$ %s", c.Line())
	c.OnStdoutLine = func(b []byte) {
		line := string(b)
		// dpkg counts through its database in twenty lines per package.
		if strings.HasPrefix(line, "(Reading database") {
			return
		}
		j.Logf("%s", line)
		if step != nil {
			step(line)
		}
	}
	res, err := s.o.Exec.Run(ctx, c)
	if out := strings.TrimSpace(string(res.Stderr)); out != "" {
		j.Logf("%s", out)
	}
	return err
}

// installProblem says what went wrong in words; apt's own are in the log.
func installProblem(err error) error {
	var exit *hostexec.ExitError
	if !errors.As(err, &exit) {
		return err
	}
	for _, p := range []struct{ has, says string }{
		{"dpkg was interrupted", "An earlier package change on this server was cut off halfway. Run “sudo dpkg --configure -a” in Host › Terminal, then try again."},
		{"Could not get lock", "Another program is installing packages. Try again when it is done."},
		{"enough free space", "There is not enough free space on the system disk."},
		{"No space left", "There is not enough free space on the system disk."},
		{"need to be removed", string(errRemoves)},
		{"NO_PUBKEY", "NVIDIA's package source is signed with another key than the one it publishes, so nothing was installed."},
		{"Failed to fetch", "Not every package could be downloaded. Check this server's internet connection, then try again."},
	} {
		if strings.Contains(exit.Stderr, p.has) {
			return problem(p.says)
		}
	}
	return problem(fmt.Sprintf("The packages could not be installed (apt-get stopped with code %d). The log says why.", exit.Code))
}

// note puts a line in the activity feed.
func (s *Service) note(kind string, level activity.Level, title, detail, actor string) {
	if _, err := activity.Record(s.o.App, activity.Event{Kind: kind, Level: level, Title: title, Detail: detail, Link: "/host/compass", Actor: actor, Key: kind}); err != nil {
		s.o.App.Logger().Warn("record graphics activity", "kind", kind, "error", err)
	}
}
