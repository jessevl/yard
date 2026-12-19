// @file host.go
// @description Everything this package does to the host's account database, behind two gateways: commands through hostexec (useradd, usermod, userdel, chpasswd, smbpasswd, pdbedit) and file reads and SSH key blocks through hostfs. Passwords travel on stdin only.
// Used by: the rest of this package.
//
// Nothing here knows about Yard's records. The rules that keep Yard from touching system accounts live in the callers
// (isHuman) and are checked again by `managed` before any change.
package accounts

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strconv"
	"strings"

	"yard/internal/hostexec"
	"yard/internal/hostfs"
)

const (
	passwdFile = "/etc/passwd"
	shadowFile = "/etc/shadow"
	groupFile  = "/etc/group"
	smbpasswd  = "/usr/bin/smbpasswd"
	nologin    = "/usr/sbin/nologin"
	loginShell = "/bin/bash"
	sudoGroup  = "sudo"
	firstHuman = 1000
	lastHuman  = 59999
	// Hidden share accounts: `yp-<name>`, uids 60600 to 60999. That is above UID_MAX (60000, so useradd never picks
	// it by itself and isHuman is false: "Found on this box" and the people list never show them), and inside the gap that
	// systemd leaves free (60514 to 61183: its homed range ends at 60513, its container range starts at 61184).
	shareUIDFirst = 60600
	shareUIDLast  = 60999
	// ShareAccountPrefix starts the name of every hidden share account.
	ShareAccountPrefix = "yp-"
	// maxPersonName leaves room for the prefix inside Linux's 32-character limit.
	maxPersonName = 29
	maxPassword   = 72 // bcrypt (the Yard record) takes at most 72 bytes
)

// noLoginShells are the shells that mean "can't log in".
var noLoginShells = map[string]bool{"/usr/sbin/nologin": true, "/sbin/nologin": true, "/bin/false": true, "/usr/bin/false": true}

// hostOps runs account work on the host.
type hostOps struct {
	exec hostexec.Runner
	fs   *hostfs.FS
	// noChown leaves new SSH files with the process's own owner.
	noChown bool
}

// snapshot is the host's accounts at one moment.
type snapshot struct {
	passwd map[string]PasswdEntry
	order  []string
	shadow map[string]ShadowEntry
	groups []GroupEntry
	// samba is nil when Samba is not installed.
	samba map[string]SambaUser
}

// isHuman reports whether an /etc/passwd entry is a person's account rather than the system's: uid 1000 to 59999.
// nobody (65534) and everything below 1000 stay out of sight and out of reach.
func isHuman(p PasswdEntry) bool { return p.UID >= firstHuman && p.UID <= lastHuman }

func (h hostOps) read(ctx context.Context) (snapshot, error) {
	s := snapshot{passwd: map[string]PasswdEntry{}, shadow: map[string]ShadowEntry{}}
	b, err := h.fs.ReadFile(passwdFile)
	if err != nil {
		return s, err
	}
	for _, p := range ParsePasswd(b) {
		if _, dup := s.passwd[p.Name]; !dup {
			s.order = append(s.order, p.Name)
		}
		s.passwd[p.Name] = p
	}
	// A box without /etc/shadow readable is not one Yard can manage; fail loudly instead of guessing.
	if b, err = h.fs.ReadFile(shadowFile); err != nil {
		return s, err
	}
	for _, e := range ParseShadow(b) {
		s.shadow[e.Name] = e
	}
	if b, err = h.fs.ReadFile(groupFile); err != nil {
		return s, err
	}
	s.groups = ParseGroup(b)
	if h.sambaInstalled() {
		res, err := h.exec.Run(ctx, hostexec.Cmd{Name: "pdbedit", Args: []string{"-L", "-v"}, Actor: "system"})
		if err != nil {
			return s, fmt.Errorf("list Samba users: %w", err)
		}
		s.samba = map[string]SambaUser{}
		for _, u := range ParsePdbedit(res.Stdout) {
			s.samba[u.Name] = u
		}
	}
	return s, nil
}

func (h hostOps) sambaInstalled() bool {
	_, err := h.fs.Stat(smbpasswd)
	return err == nil
}

// installSamba installs the samba package. Nothing else about Samba is configured here; shares do that.
func (h hostOps) installSamba(ctx context.Context, actor string) error {
	_, err := h.exec.Run(ctx, hostexec.Cmd{
		Name: "apt-get", Args: []string{"install", "-y", "--no-install-recommends", "samba"},
		Env: []string{"DEBIAN_FRONTEND=noninteractive"}, Actor: actor,
	})
	return err
}

func inGroup(groups []GroupEntry, group, user string) bool {
	for _, g := range groups {
		if g.Name == group {
			for _, m := range g.Members {
				if m == user {
					return true
				}
			}
		}
	}
	return false
}

// groupsOf lists the supplementary groups a user belongs to by membership lines (not the primary group).
func groupsOf(groups []GroupEntry, user string) []string {
	var out []string
	for _, g := range groups {
		for _, m := range g.Members {
			if m == user {
				out = append(out, g.Name)
			}
		}
	}
	return out
}

// validPassword returns why a password can't be used, or "". Newlines would break chpasswd's and smbpasswd's stdin
// format; the length limit is bcrypt's.
func validPassword(pw string) string {
	switch {
	case len(pw) < 10:
		return "Use a password of at least 10 characters."
	case len(pw) > maxPassword:
		return fmt.Sprintf("Use a password of at most %d characters.", maxPassword)
	case strings.ContainsAny(pw, "\r\n\x00"):
		return "The password can't contain line breaks."
	}
	return ""
}

// addUser creates the Linux user. Admins get a home and a login shell; shares-only accounts get neither.
func (h hostOps) addUser(ctx context.Context, actor, name, display string, admin bool, uid int) error {
	args := []string{"-M", "-s", nologin, "-U"}
	if admin {
		args = []string{"-m", "-s", loginShell, "-U"}
	}
	if c := cleanComment(display); c != "" {
		args = append(args, "-c", c)
	}
	if uid > 0 {
		args = append(args, "--uid", strconv.Itoa(uid))
	}
	_, err := h.exec.Run(ctx, hostexec.Cmd{Name: "useradd", Args: append(args, name), Actor: actor})
	return err
}

// setSambaEnabled turns a Samba user on or off (smbpasswd -e / -d). Turning off keeps the user and its password, which is
// why Yard prefers it to removing: removing the system account needs userdel, which only runs after a typed confirmation
// (AGENTS.md), and nothing here should ask for one when somebody simply loses their last share.
func (h hostOps) setSambaEnabled(ctx context.Context, actor, name string, on bool) error {
	flag := "-d"
	if on {
		flag = "-e"
	}
	_, err := h.exec.Run(ctx, hostexec.Cmd{Name: "smbpasswd", Args: []string{flag, name}, Actor: actor})
	return err
}

// cleanComment makes a display name safe for the GECOS field: no colons, commas or control characters.
func cleanComment(s string) string {
	return strings.Map(func(r rune) rune {
		if r == ':' || r == ',' || r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, strings.TrimSpace(s))
}

func (h hostOps) setLinuxPassword(ctx context.Context, actor, name, password string) error {
	_, err := h.exec.Run(ctx, hostexec.Cmd{Name: "chpasswd", Stdin: []byte(name + ":" + password + "\n"), Actor: actor})
	return err
}

// setSambaPassword adds or updates the Samba user (smbpasswd -s -a reads the password twice from stdin).
func (h hostOps) setSambaPassword(ctx context.Context, actor, name, password string) error {
	_, err := h.exec.Run(ctx, hostexec.Cmd{Name: "smbpasswd", Args: []string{"-s", "-a", name}, Stdin: []byte(password + "\n" + password + "\n"), Actor: actor})
	return err
}

// removeSamba uses pdbedit, not smbpasswd -x: it runs after userdel, and smbpasswd refuses a user whose Unix account is
// gone ("Failed to find a Unix account"), which left the Samba user behind.
func (h hostOps) removeSamba(ctx context.Context, actor, name string) error {
	_, err := h.exec.Run(ctx, hostexec.Cmd{Name: "pdbedit", Args: []string{"-x", "-u", name}, Actor: actor})
	return err
}

func (h hostOps) setShell(ctx context.Context, actor, name, shell string) error {
	_, err := h.exec.Run(ctx, hostexec.Cmd{Name: "usermod", Args: []string{"-s", shell, name}, Actor: actor})
	return err
}

// setSudo makes the user a member of the sudo group or not. Leaving rewrites the whole supplementary list
// (usermod -G) without sudo, because the allowlisted tools have no "remove from one group".
func (h hostOps) setSudo(ctx context.Context, actor string, snap snapshot, name string, on bool) error {
	if on {
		_, err := h.exec.Run(ctx, hostexec.Cmd{Name: "usermod", Args: []string{"-aG", sudoGroup, name}, Actor: actor})
		return err
	}
	var keep []string
	for _, g := range groupsOf(snap.groups, name) {
		if g != sudoGroup {
			keep = append(keep, g)
		}
	}
	_, err := h.exec.Run(ctx, hostexec.Cmd{Name: "usermod", Args: []string{"-G", strings.Join(keep, ","), name}, Actor: actor})
	return err
}

// writeKeys puts keys into the "# BEGIN yard" block of the person's authorized_keys, creating ~/.ssh (700) and the
// file (600) with the person as owner when they are missing. Keys outside the block are never touched (AGENTS.md).
func (h hostOps) writeKeys(actor string, p PasswdEntry, keys []string) error {
	if p.Home == "" || !strings.HasPrefix(p.Home, "/") || path.Clean(p.Home) != p.Home {
		return fmt.Errorf("%s has no usable home directory", p.Name)
	}
	var owner *hostfs.Owner
	if !h.noChown {
		owner = &hostfs.Owner{UID: p.UID, GID: p.GID}
	}
	dir := p.Home + "/.ssh"
	file := dir + "/authorized_keys"
	if _, err := h.fs.Stat(p.Home); err != nil {
		return fmt.Errorf("home directory %s: %w", p.Home, err)
	}
	if _, err := h.fs.MkdirAll(actor, dir, 0o700, owner); err != nil {
		return err
	}
	if _, err := h.fs.Stat(file); errors.Is(err, fs.ErrNotExist) {
		if err := h.fs.WriteFile(actor, file, nil, 0o600, owner); err != nil {
			return err
		}
	}
	_, err := h.fs.SetBlock(actor, file, keys)
	return err
}

// hostexecChpasswdHash is `chpasswd -e` for a hash restored from a settings backup; the hash goes on stdin.
func hostexecChpasswdHash(actor, name, hash string) hostexec.Cmd {
	return hostexec.Cmd{Name: "chpasswd", Args: []string{"-e"}, Stdin: []byte(name + ":" + hash + "\n"), Actor: actor}
}

// isShareAccount reports whether an /etc/passwd entry is one of Yard's hidden share accounts: the prefix and a uid in the
// reserved range. Both must hold, so a person's own login called yp-something is never mistaken for one.
func isShareAccount(p PasswdEntry) bool {
	return strings.HasPrefix(p.Name, ShareAccountPrefix) && p.UID >= shareUIDFirst && p.UID <= shareUIDLast
}

// shareAccountName is the hidden share account of a person.
func shareAccountName(person string) string { return ShareAccountPrefix + person }

// nextShareUID is the first free uid of the reserved range, or 0 when it is used up.
func nextShareUID(snap snapshot) int {
	used := map[int]bool{}
	for _, p := range snap.passwd {
		used[p.UID] = true
	}
	for uid := shareUIDFirst; uid <= shareUIDLast; uid++ {
		if !used[uid] {
			return uid
		}
	}
	return 0
}

// addShareAccount creates a hidden share account: no home, shell nologin, no password (the shadow entry stays locked,
// so PAM never lets it in), uid from the reserved range. Its Samba password is set separately, from the person's.
func (h hostOps) addShareAccount(ctx context.Context, actor, name, display string, uid int) error {
	return h.addUser(ctx, actor, name, display, false, uid)
}
