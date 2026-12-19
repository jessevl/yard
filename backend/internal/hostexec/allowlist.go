// @file allowlist.go
// @description The host binaries Yard may run, by absolute path. Adding one is a reviewed change with its reason in the commit message (AGENTS.md).
// Used by: internal/hostexec.
//
// Paths are absolute so nothing on the host's PATH can stand in for them. Ubuntu 24.04+ and Debian 12+ merge /bin into
// /usr/bin, so /usr/bin and /usr/sbin cover both.
package hostexec

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
)

// Binary is one allowlisted host binary.
type Binary struct {
	// Path is the absolute path in the host's mount namespace.
	Path string
	// Destructive binaries can lose data (formatting, wiping, deleting users) and need a confirmation token.
	Destructive bool
	// Check, when set, inspects the arguments and returns an error to refuse them (a binary that is only allowed to run one subcommand).
	Check func(args []string) error
	// Frequent entries only read and run every few seconds; a run that worked leaves no audit record.
	Frequent bool
	// Interactive entries run only through Starter.Start under a terminal, never through Run.
	Interactive bool
}

// Allowlist maps a command name to its binary.
type Allowlist map[string]Binary

// Default is the production allowlist. Each entry says which package needs it.
func Default() Allowlist {
	return Allowlist{
		// disks: the block device inventory.
		"lsblk": {Path: "/usr/bin/lsblk"},
		// disks: SMART health, attributes and self-tests (`smartctl -j`, `-t short|long`), and the filesystem UUID after formatting.
		"smartctl": {Path: "/usr/sbin/smartctl"},
		"blkid":    {Path: "/usr/sbin/blkid"},
		// graphics: how busy the NVIDIA card is and what it draws, every ten seconds. Read-only: cardReadingOnly pins the whole argv.
		"nvidia-smi": {Path: "/usr/bin/nvidia-smi", Frequent: true, Check: cardReadingOnly},
		// disks: mount and unmount data disks and USB backup disks in the host namespace. Neither destroys data.
		"mount":  {Path: "/usr/bin/mount"},
		"umount": {Path: "/usr/bin/umount"},
		// disks: erase and format a disk the person chose. Destructive: each needs the confirmation token the UI gets after "erase" is typed.
		"wipefs":    {Path: "/usr/sbin/wipefs", Destructive: true},
		"parted":    {Path: "/usr/sbin/parted", Destructive: true},
		"mkfs.ext4": {Path: "/usr/sbin/mkfs.ext4", Destructive: true},
		"mkfs.xfs":  {Path: "/usr/sbin/mkfs.xfs", Destructive: true},
		// disks: release what the kernel assembled on a disk the person chose to erase: `mdadm --stop /dev/mdN` and `vgchange -an <group>`. Destructive: they need the erase token, and the confirm store accepts them only for the arrays and groups Yard found on that disk. mdadmStop and vgchangeDeactivate pin the whole argv, so no other mdadm or LVM subcommand can run.
		"mdadm":    {Path: "/usr/sbin/mdadm", Destructive: true, Check: mdadmStop},
		"vgchange": {Path: "/usr/sbin/vgchange", Destructive: true, Check: vgchangeDeactivate},
		// disks: which LVM group each physical volume belongs to, so an erase sees a group that only rests on the disk. Read-only (it never writes metadata, and takes no confirmation); pvsReport pins the whole argv.
		"pvs": {Path: "/usr/sbin/pvs", Check: pvsReport},
		// remote: installs Tailscale from its apt repository on request. Not destructive: it adds one package.
		"apt-get": {Path: "/usr/bin/apt-get"},
		// accounts: creates a person's Linux user; shares: creates the no-login `yardshare` system account that owns share folders. Not destructive: it adds an account.
		"useradd": {Path: "/usr/sbin/useradd"},
		// accounts: group membership for sudo and the login shell of adopted shares-only accounts.
		"usermod": {Path: "/usr/sbin/usermod"},
		// accounts: sets the Linux password from stdin, never argv.
		"chpasswd": {Path: "/usr/sbin/chpasswd"},
		// accounts: adds and updates the Samba password from stdin.
		"smbpasswd": {Path: "/usr/bin/smbpasswd"},
		// accounts: lists Samba users to detect changes made outside Yard.
		"pdbedit": {Path: "/usr/bin/pdbedit"},
		// accounts: removes a person's Linux user. Destructive: needs a typed confirmation; Yard never passes -r.
		"userdel": {Path: "/usr/sbin/userdel", Destructive: true},
		// remote: login (`tailscale up`), logout, `tailscale cert` for the *.ts.net certificate Caddy serves and `tailscale set --advertise-routes` for the home domain's one-address route.
		"tailscale": {Path: "/usr/bin/tailscale"},
		// shares: `testparm -s` checks the generated /etc/samba/yard.conf before it goes live. Read-only.
		"testparm": {Path: "/usr/bin/testparm"},
		// shares: `smbcontrol all reload-config` applies a new share list without dropping connections. Not destructive.
		"smbcontrol": {Path: "/usr/bin/smbcontrol"},
		// hostupdates: holds the Docker packages so `apt-get dist-upgrade` never upgrades them, releases the hold for Yard's own Docker update and reads the list of held packages. Only hold, unhold and showhold, only on the Docker packages. Not destructive: a hold changes what apt may upgrade, nothing on disk.
		"apt-mark": {Path: "/usr/bin/apt-mark", Check: holdDockerOnly},
		// hostsys: the journal viewer. Read-only: journalctlRead allows `-o json`, `-u`, `-n`, `-g`, `-b`, `-r`, `--since`, `--until`, `--after-cursor` and `--no-pager`, and refuses vacuum, rotate, flush and follow.
		"journalctl": {Path: "/usr/bin/journalctl", Check: journalctlRead},
		// hostupdates: runs the package step of Yard's Docker update in a host transient unit, `systemd-run --unit=yard-docker-upgrade …`, so it survives the engine stopping Yard's container in the middle of dpkg; also runs a move's rsync as `yard-move-<id>`. systemdRun pins the whole argv: that unit name, apt-get's absolute path, `-f install` or `install --only-upgrade` on Docker packages only. No other unit, command or shell. Not destructive: it only upgrades packages Yard already manages.
		"systemd-run": {Path: "/usr/bin/systemd-run", Check: systemdRun},
		// moves: rsync copies, verifies and resumes mass moves between disks. rsyncMoves pins the flag sets (copy, plan, verify), absolute paths under /mnt, /media and /srv, `--delete` only into an app's files, and refuses `--remove-source-files`, `--rsh` and everything else. Not destructive: the source is never changed; the one deletion is the last pass into an app's own destination.
		"rsync": {Path: "/usr/bin/rsync", Check: rsyncMoves},
		// terminal: the admin's host shell, `login -f <their own Linux user>` under a PTY. Interactive only, argv pinned by loginExact (no -c, no extra arguments, never root), every session audited, keystrokes never.
		"login": {Path: "/usr/bin/login", Interactive: true, Check: loginExact},
	}
}

// LocalDefault is the allowlist of the local runner: binaries bundled in Yard's image, at their paths inside it.
func LocalDefault() Allowlist {
	return Allowlist{
		// apps: `docker compose …` deploys, recreates and pulls Yard-managed compose projects. Besides the compose
		// subcommand only Compass's two network calls are allowed, argv pinned: joining Compass to an app's own
		// network with the alias "compass" and taking it off again, without recreating Compass. Everything else Docker
		// does goes through the Engine API client.
		"docker": {Path: "/usr/local/bin/docker", Check: dockerLocal},
		// backups: restic runs against /host paths.
		"restic": {Path: "/usr/local/bin/restic"},
	}
}

// composeOnly allows `docker compose …` and nothing else.
func composeOnly(args []string) error {
	if len(args) == 0 || args[0] != "compose" {
		return errors.New("only `docker compose` may run")
	}
	return nil
}

// compassAppNetwork is an app's own network with Compass, yard-compass-<app slug>.
var compassAppNetwork = regexp.MustCompile(`^yard-compass-[a-z0-9][a-z0-9-]{0,39}$`)

// dockerLocal allows `docker compose …`, `docker network connect --alias compass yard-compass-<app> yard-compass` and
// `docker network disconnect yard-compass-<app> yard-compass`, and nothing else.
func dockerLocal(args []string) error {
	if composeOnly(args) == nil {
		return nil
	}
	switch {
	case len(args) == 6 && args[0] == "network" && args[1] == "connect" && args[2] == "--alias" && args[3] == "compass" &&
		compassAppNetwork.MatchString(args[4]) && args[5] == "yard-compass":
		return nil
	case len(args) == 4 && args[0] == "network" && args[1] == "disconnect" && compassAppNetwork.MatchString(args[2]) && args[3] == "yard-compass":
		return nil
	}
	return errors.New("only `docker compose` and Compass's network connect and disconnect may run")
}

// DockerPackages are the packages Yard holds in apt and upgrades itself: the engine, its CLI, containerd and the
// two plugins from Docker's apt repository.
var DockerPackages = []string{"docker-ce", "docker-ce-cli", "containerd.io", "docker-buildx-plugin", "docker-compose-plugin"}

// holdDockerOnly allows `apt-mark showhold`, and `apt-mark hold|unhold` followed only by Docker packages.
func holdDockerOnly(args []string) error {
	if len(args) == 0 {
		return errors.New("apt-mark needs a subcommand")
	}
	switch args[0] {
	case "showhold":
		if len(args) != 1 {
			return errors.New("showhold takes no arguments")
		}
		return nil
	case "hold", "unhold":
		if len(args) < 2 {
			return errors.New(args[0] + " needs at least one package")
		}
		for _, p := range args[1:] {
			if !slices.Contains(DockerPackages, p) {
				return fmt.Errorf("%s may only name Docker packages, not %q", args[0], p)
			}
		}
		return nil
	}
	return fmt.Errorf("apt-mark %s is not allowed", args[0])
}

var (
	mdDevice = regexp.MustCompile(`^/dev/md[0-9]+$`)
	// lvmGroupName is what LVM allows in a volume group name; it never starts with a dash, so it cannot pass as an option.
	lvmGroupName = regexp.MustCompile(`^[A-Za-z0-9_+.][A-Za-z0-9_+.-]{0,127}$`)
)

// mdadmStop allows `mdadm --stop /dev/mdN` and nothing else.
func mdadmStop(args []string) error {
	if len(args) != 2 || args[0] != "--stop" || !mdDevice.MatchString(args[1]) {
		return errors.New("mdadm may only run `--stop /dev/mdN`")
	}
	return nil
}

// PvsArgs is the one argv `pvs` may run: a JSON report of every physical volume and its group.
var PvsArgs = []string{"--reportformat", "json", "-o", "pv_name,vg_name"}

// pvsReport allows exactly PvsArgs and nothing else.
func pvsReport(args []string) error {
	if !slices.Equal(args, PvsArgs) {
		return errors.New("pvs may only run `--reportformat json -o pv_name,vg_name`")
	}
	return nil
}

// vgchangeDeactivate allows `vgchange -an <group>` and nothing else.
func vgchangeDeactivate(args []string) error {
	if len(args) != 2 || args[0] != "-an" || !lvmGroupName.MatchString(args[1]) {
		return errors.New("vgchange may only run `-an <group>`")
	}
	return nil
}
