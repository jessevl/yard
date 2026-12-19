// @file unattended.go
// @description Automatic security updates: makes sure unattended-upgrades is installed and writes Yard's own /etc/apt/apt.conf.d/52yard, which allows security updates only and never restarts the server.
// Used by: api.go (settings), scheduler.go (reconcile at start).
//
// 52yard sorts after Ubuntu's and Debian's own files, so what it sets wins. `#clear` empties the allowed origins (Ubuntu: `Allowed-Origins`; Debian: `Origins-Pattern`) the
// distribution's 50unattended-upgrades lists (which include `-updates`), and 52yard then names the security pocket
// only. The person's 50unattended-upgrades is never read or written. Yard's own file is written whether the setting
// is on or off: off writes the switch that disables the periodic run, which overrides 20auto-upgrades.
package hostupdates

import (
	"bytes"
	"context"
	"fmt"
	"path"
	"strings"

	"yard/internal/jobs"
)

const unattendedPackage = "unattended-upgrades"

// Unattended is the state of automatic security updates on the host.
type Unattended struct {
	Enabled   bool `json:"enabled"`
	Installed bool `json:"installed"`
	// ConfCurrent is true when 52yard holds what the setting calls for.
	ConfCurrent bool `json:"confCurrent"`
}

// distroID returns "ubuntu", "debian" or whatever /etc/os-release says; empty when unreadable.
func (s *Service) distroID() string {
	data, err := s.o.FS.ReadFile(osRelease)
	if err != nil {
		return ""
	}
	for _, l := range strings.Split(string(data), "\n") {
		if v, ok := strings.CutPrefix(l, "ID="); ok {
			return strings.ToLower(strings.Trim(strings.TrimSpace(v), `"'`))
		}
	}
	return ""
}

// UnattendedConf is the content of 52yard for a distribution and a setting.
func UnattendedConf(distro string, enabled bool) string {
	var b strings.Builder
	b.WriteString("// Managed by Yard (Host > Updates). Changes here are overwritten; turn automatic updates on or off in Yard.\n")
	if !enabled {
		b.WriteString("APT::Periodic::Unattended-Upgrade \"0\";\n")
		return b.String()
	}
	b.WriteString("APT::Periodic::Update-Package-Lists \"1\";\n")
	b.WriteString("APT::Periodic::Unattended-Upgrade \"1\";\n")
	b.WriteString("Unattended-Upgrade::Automatic-Reboot \"false\";\n")
	// Security only: forget the origins the distribution allows, then name the security pocket.
	b.WriteString("#clear Unattended-Upgrade::Allowed-Origins;\n")
	switch distro {
	case "debian":
		// Debian's own file lists Origins-Pattern (its stock list includes the plain stable pocket), not Allowed-Origins, and a
		// pattern written inside Allowed-Origins makes unattended-upgrade stop with "not enough values to unpack"
		// on Debian 12, and then no automatic update ever runs.
		b.WriteString("#clear Unattended-Upgrade::Origins-Pattern;\n")
		b.WriteString("Unattended-Upgrade::Origins-Pattern {\n")
		b.WriteString("\t\"origin=Debian,codename=${distro_codename}-security,label=Debian-Security\";\n")
		b.WriteString("};\n")
	default:
		b.WriteString("Unattended-Upgrade::Allowed-Origins {\n")
		b.WriteString("\t\"${distro_id}:${distro_codename}-security\";\n")
		b.WriteString("\t\"${distro_id}ESMApps:${distro_codename}-apps-security\";\n")
		b.WriteString("\t\"${distro_id}ESM:${distro_codename}-infra-security\";\n")
		b.WriteString("};\n")
	}
	// Docker is Yard's to update; the hold already keeps it out, this keeps it out if the hold is ever lost.
	b.WriteString("Unattended-Upgrade::Package-Blacklist {\n")
	b.WriteString("\t\"docker-ce\";\n\t\"docker-ce-cli\";\n\t\"containerd.io\";\n\t\"docker-buildx-plugin\";\n\t\"docker-compose-plugin\";\n")
	b.WriteString("};\n")
	return b.String()
}

func (s *Service) unattendedStatus(_ context.Context, enabled bool) Unattended {
	u := Unattended{Enabled: enabled}
	if inst, err := s.installed(); err == nil {
		for _, p := range inst {
			if p.Name == unattendedPackage {
				u.Installed = true
			}
		}
	}
	if cur, err := s.o.FS.ReadFile(ConfFile); err == nil {
		u.ConfCurrent = bytes.Equal(cur, []byte(UnattendedConf(s.distroID(), enabled)))
	}
	return u
}

// NeedsUnattendedWork is true when the host does not match the setting: the package is missing while it is on, or 52yard differs.
func (s *Service) NeedsUnattendedWork() bool {
	st, err := s.Settings()
	if err != nil {
		return false
	}
	u := s.unattendedStatus(context.Background(), st.Unattended)
	return !u.ConfCurrent || (st.Unattended && !u.Installed)
}

// StartUnattended applies the setting as a job: installs the package when it is on and missing, then writes 52yard.
func (s *Service) StartUnattended(actor string) (*jobs.Job, error) {
	return s.start(actor, KindUnattended, func(ctx context.Context, j *jobs.Job) error { return s.applyUnattended(ctx, j, actor) })
}

func (s *Service) applyUnattended(ctx context.Context, j *jobs.Job, actor string) error {
	st, err := s.Settings()
	if err != nil {
		return err
	}
	if st.Unattended && !s.unattendedStatus(ctx, true).Installed {
		j.Progress(10, "Installing unattended-upgrades")
		if _, err := s.run(ctx, j, actor, "apt-get", "update"); err != nil {
			j.Logf("apt-get update failed (%v); trying the install anyway.", err)
		}
		if _, err := s.run(ctx, j, actor, "apt-get", "install", "-y", "--no-install-recommends", unattendedPackage); err != nil {
			return fmt.Errorf("install %s: %w", unattendedPackage, err)
		}
	}
	j.Progress(80, "Writing "+ConfFile)
	// apt.conf.d exists on every Debian and Ubuntu; the example box starts without it.
	if _, err := s.o.FS.MkdirAll(actor, path.Dir(ConfFile), 0o755, nil); err != nil {
		return fmt.Errorf("create %s: %w", path.Dir(ConfFile), err)
	}
	conf := UnattendedConf(s.distroID(), st.Unattended)
	if err := s.o.FS.WriteFile(actor, ConfFile, []byte(conf), 0o644, nil); err != nil {
		return fmt.Errorf("write %s: %w", ConfFile, err)
	}
	if st.Unattended {
		j.Logf("Automatic security updates are on. They never restart the server.")
	} else {
		j.Logf("Automatic security updates are off.")
	}
	return nil
}
