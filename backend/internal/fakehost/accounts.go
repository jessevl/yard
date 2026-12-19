// @file accounts.go
// @description The example box's user database: /etc/passwd, /etc/shadow, /etc/group and a Samba user list kept as files under the fake host root, changed by fake useradd, usermod, userdel, chpasswd, smbpasswd, pdbedit and `apt-get install samba`.
// Used by: internal/host (fake wiring), internal/accounts tests.
//
// The files are real files, so the code under test reads them through hostfs exactly as on a real box. Only the
// commands are pretend. Password "hashes" are made of the name, the password and a counter, so two changes always look
// different, like a real salted hash.
package fakehost

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"yard/internal/hostexec"
)

// Accounts is the fake user database.
type Accounts struct {
	root string
	now  func() time.Time

	mu   sync.Mutex
	tick int
}

// NewAccounts returns the database stored under root (the fake host root). It creates the files with the system
// accounts a fresh Ubuntu has; call Seed for the example box's people.
func NewAccounts(root string, now func() time.Time) (*Accounts, error) {
	if now == nil {
		now = time.Now
	}
	a := &Accounts{root: root, now: now}
	if _, err := os.Stat(a.path("etc/passwd")); err == nil {
		return a, nil
	}
	if err := os.MkdirAll(filepath.Join(root, "etc"), 0o755); err != nil {
		return nil, err
	}
	system := []string{"root:x:0:0:root:/root:/bin/bash", "daemon:x:1:1:daemon:/usr/sbin:/usr/sbin/nologin",
		"www-data:x:33:33:www-data:/var/www:/usr/sbin/nologin", "sshd:x:105:65534::/run/sshd:/usr/sbin/nologin",
		"nobody:x:65534:65534:nobody:/nonexistent:/usr/sbin/nologin"}
	var shadow []string
	for _, l := range system {
		shadow = append(shadow, strings.SplitN(l, ":", 2)[0]+":*:20100:0:99999:7:::")
	}
	for path, lines := range map[string][]string{
		"etc/passwd": system, "etc/shadow": shadow,
		"etc/group": {"root:x:0:", "daemon:x:1:", "sudo:x:27:", "nogroup:x:65534:"},
	} {
		if err := a.writeLines(path, lines); err != nil {
			return nil, err
		}
	}
	return a, nil
}

// InstallSamba marks Samba as installed (the file the code looks for) with an empty user list.
func (a *Accounts) InstallSamba() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := os.MkdirAll(filepath.Join(a.root, "usr/bin"), 0o755); err != nil {
		return err
	}
	return os.WriteFile(a.path("usr/bin/smbpasswd"), nil, 0o755)
}

func (a *Accounts) path(p string) string { return filepath.Join(a.root, filepath.FromSlash(p)) }

func (a *Accounts) readLines(p string) []string {
	b, err := os.ReadFile(a.path(p))
	if err != nil {
		return nil
	}
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		if l != "" {
			out = append(out, l)
		}
	}
	return out
}

func (a *Accounts) writeLines(p string, lines []string) error {
	if err := os.MkdirAll(filepath.Dir(a.path(p)), 0o755); err != nil {
		return err
	}
	return os.WriteFile(a.path(p), []byte(strings.Join(lines, "\n")+"\n"), 0o644)
}

func fieldOf(line string, i int) string {
	f := strings.Split(line, ":")
	if i < len(f) {
		return f[i]
	}
	return ""
}

func (a *Accounts) hasUser(name string) bool {
	for _, l := range a.readLines("etc/passwd") {
		if fieldOf(l, 0) == name {
			return true
		}
	}
	return false
}

func (a *Accounts) installed() bool {
	_, err := os.Stat(a.path("usr/bin/smbpasswd"))
	return err == nil
}

func (a *Accounts) hash(name, password string) string {
	a.tick++
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%d", name, password, a.tick)))
	return "$fake$" + hex.EncodeToString(sum[:12])
}

// SetPasswordOutside changes a person's Linux password the way someone logged in as root would: Yard is not asked.
func (a *Accounts) SetPasswordOutside(name, password string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.setLinuxPassword(name, password)
}

// SetSambaPasswordOutside changes a Samba password behind Yard's back.
func (a *Accounts) SetSambaPasswordOutside(name string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.setSamba(name)
}

// AddUserOutside adds a human Linux user the way `adduser` would.
func (a *Accounts) AddUserOutside(name, shell string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.addUser(name, shell, "", true, false, 0)
}

// RemoveUserOutside deletes a Linux user behind Yard's back.
func (a *Accounts) RemoveUserOutside(name string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.delUser(name)
}

// Seed adds the example box's people (the example box) as Linux users, with Samba users for all but the
// old backup account.
func (a *Accounts) Seed() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.hasUser("sam") {
		return nil
	}
	for _, u := range []struct{ name, shell, comment string }{
		{"jelle", "/bin/bash", "Jelle"}, {"sam", "/usr/sbin/nologin", "Sam"}, {"nina", "/usr/sbin/nologin", "Nina"},
		{"printer", "/usr/sbin/nologin", "Printer"}, {"backup-admin", "/bin/bash", "Old backup user"},
	} {
		a.addUser(u.name, u.shell, u.comment, true, false, 0)
		a.setLinuxPassword(u.name, "seed-"+u.name)
	}
	a.addToGroup("sudo", "jelle")
	if err := os.MkdirAll(filepath.Join(a.root, "usr/bin"), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(a.path("usr/bin/smbpasswd"), nil, 0o755); err != nil {
		return err
	}
	for _, n := range []string{"jelle", "sam", "nina", "printer"} {
		a.setSamba(n)
	}
	return nil
}

func (a *Accounts) addUser(name, shell, comment string, home, system bool, want int) {
	// A system account takes the next id below 1000, a person the next from 1000, as useradd does.
	uid, limit := 1000, 60000
	if system {
		uid, limit = 100, 1000
	}
	for _, l := range a.readLines("etc/passwd") {
		if n, err := strconv.Atoi(fieldOf(l, 2)); err == nil && n >= uid && n < limit {
			uid = n + 1
		}
	}
	if want > 0 {
		uid = want
	}
	dir := "/nonexistent"
	if home {
		dir = "/home/" + name
		_ = os.MkdirAll(a.path("home/"+name), 0o755)
	}
	a.append("etc/passwd", fmt.Sprintf("%s:x:%d:%d:%s:%s:%s", name, uid, uid, comment, dir, shell))
	a.append("etc/shadow", fmt.Sprintf("%s:!:%d:0:99999:7:::", name, a.now().Unix()/86400))
	a.append("etc/group", fmt.Sprintf("%s:x:%d:", name, uid))
}

func (a *Accounts) append(p, line string) {
	_ = a.writeLines(p, append(a.readLines(p), line))
}

func (a *Accounts) delUser(name string) {
	for _, p := range []string{"etc/passwd", "etc/shadow", "etc/group"} {
		var keep []string
		for _, l := range a.readLines(p) {
			if fieldOf(l, 0) != name {
				keep = append(keep, l)
			}
		}
		_ = a.writeLines(p, keep)
	}
	a.dropGroupMember(name, nil)
}

func (a *Accounts) setLinuxPassword(name, password string) {
	lines := a.readLines("etc/shadow")
	for i, l := range lines {
		if fieldOf(l, 0) == name {
			f := strings.Split(l, ":")
			f[1] = a.hash(name, password)
			f[2] = strconv.FormatInt(a.now().Unix()/86400, 10)
			lines[i] = strings.Join(f, ":")
		}
	}
	_ = a.writeLines("etc/shadow", lines)
}

func (a *Accounts) addToGroup(group, user string) {
	lines := a.readLines("etc/group")
	for i, l := range lines {
		if fieldOf(l, 0) == group {
			members := splitMembers(fieldOf(l, 3))
			if !slices.Contains(members, user) {
				members = append(members, user)
			}
			f := strings.Split(l, ":")
			f[3] = strings.Join(members, ",")
			lines[i] = strings.Join(f, ":")
		}
	}
	_ = a.writeLines("etc/group", lines)
}

// dropGroupMember removes user from every group except those in keep (a nil keep removes it from all).
func (a *Accounts) dropGroupMember(user string, keep []string) {
	lines := a.readLines("etc/group")
	for i, l := range lines {
		f := strings.Split(l, ":")
		if len(f) < 4 || slices.Contains(keep, f[0]) {
			continue
		}
		var members []string
		for _, m := range splitMembers(f[3]) {
			if m != user {
				members = append(members, m)
			}
		}
		f[3] = strings.Join(members, ",")
		lines[i] = strings.Join(f, ":")
	}
	_ = a.writeLines("etc/group", lines)
}

func splitMembers(s string) []string {
	var out []string
	for _, m := range strings.Split(s, ",") {
		if m != "" {
			out = append(out, m)
		}
	}
	return out
}

// Samba users are lines "name|password-set text".
func (a *Accounts) setSamba(name string) {
	a.tick++
	stamp := a.now().UTC().Add(time.Duration(a.tick) * time.Second).Format("Mon, 02 Jan 2006 15:04:05 UTC")
	var out []string
	found := false
	for _, l := range a.readLines("var/lib/samba/fake-users") {
		if strings.SplitN(l, "|", 2)[0] == name {
			flag := ""
			if strings.HasSuffix(l, "|D") {
				flag = "|D" // a new password leaves the account on or off, like smbpasswd -a on an existing user
			}
			l, found = name+"|"+stamp+flag, true
		}
		out = append(out, l)
	}
	if !found {
		out = append(out, name+"|"+stamp)
	}
	_ = a.writeLines("var/lib/samba/fake-users", out)
}

func (a *Accounts) hasSamba(name string) bool {
	for _, l := range a.readLines("var/lib/samba/fake-users") {
		if strings.SplitN(l, "|", 2)[0] == name {
			return true
		}
	}
	return false
}

// setSambaDisabled flips the D flag of a Samba user (smbpasswd -d and -e); the flag is a third field of its line.
func (a *Accounts) setSambaDisabled(name string, off bool) {
	var out []string
	for _, l := range a.readLines("var/lib/samba/fake-users") {
		f := strings.Split(l, "|")
		if f[0] == name {
			l = f[0] + "|" + f[1]
			if off {
				l += "|D"
			}
		}
		out = append(out, l)
	}
	_ = a.writeLines("var/lib/samba/fake-users", out)
}

func (a *Accounts) delSamba(name string) {
	var out []string
	for _, l := range a.readLines("var/lib/samba/fake-users") {
		if strings.SplitN(l, "|", 2)[0] != name {
			out = append(out, l)
		}
	}
	_ = a.writeLines("var/lib/samba/fake-users", out)
}

// Handle answers the account commands; it returns false for anything else so other handlers can take over.
func (a *Accounts) Handle(c hostexec.Cmd) (hostexec.Answer, bool) {
	switch c.Name {
	case "useradd", "usermod", "userdel", "chpasswd", "smbpasswd", "pdbedit":
	case "apt-get":
		if !slices.Contains(c.Args, "install") || !slices.Contains(c.Args, "samba") {
			return hostexec.Answer{}, false
		}
		if err := a.InstallSamba(); err != nil {
			return hostexec.Answer{ExitCode: 100, Stderr: err.Error()}, true
		}
		return hostexec.Answer{Stdout: "samba installed\n"}, true
	default:
		return hostexec.Answer{}, false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	fail := func(msg string) (hostexec.Answer, bool) {
		return hostexec.Answer{ExitCode: 1, Stderr: msg + "\n"}, true
	}
	args := c.Args
	last := ""
	if len(args) > 0 {
		last = args[len(args)-1]
	}
	switch c.Name {
	case "useradd":
		if a.hasUser(last) {
			return fail("useradd: user '" + last + "' already exists")
		}
		shell, comment, home, system := "/bin/sh", "", false, false
		want := 0
		for i, arg := range args {
			switch arg {
			case "-m":
				home = true
			case "--system":
				system = true
			case "-s", "--shell":
				shell = args[i+1]
			case "-c":
				comment = args[i+1]
			case "--uid":
				want, _ = strconv.Atoi(args[i+1])
			}
		}
		a.addUser(last, shell, comment, home, system, want)
	case "usermod":
		if !a.hasUser(last) {
			return fail("usermod: user '" + last + "' does not exist")
		}
		for i, arg := range args {
			switch arg {
			case "-s":
				a.setShell(last, args[i+1])
			case "-aG":
				if !a.hasGroup(args[i+1]) {
					return fail("usermod: group '" + args[i+1] + "' does not exist")
				}
				a.addToGroup(args[i+1], last)
			case "-G":
				keep := splitMembers(args[i+1])
				a.dropGroupMember(last, keep)
				for _, g := range keep {
					a.addToGroup(g, last)
				}
			}
		}
	case "userdel":
		if slices.Contains(args, "-r") {
			return fail("userdel: Yard never removes home directories")
		}
		if !a.hasUser(last) {
			return fail("userdel: user '" + last + "' does not exist")
		}
		a.delUser(last)
	case "chpasswd":
		name, pw, ok := strings.Cut(strings.TrimRight(string(c.Stdin), "\n"), ":")
		if !ok || !a.hasUser(name) {
			return fail("chpasswd: (user '" + name + "') pam_chauthtok() failed")
		}
		a.setLinuxPassword(name, pw)
	case "smbpasswd":
		if !a.installed() {
			return hostexec.Answer{ExitCode: 127, Stderr: "smbpasswd: not found\n"}, true
		}
		if slices.Contains(args, "-d") || slices.Contains(args, "-e") {
			if !a.hasSamba(last) {
				return fail("Failed to find entry for user " + last + ".")
			}
			a.setSambaDisabled(last, slices.Contains(args, "-d"))
			return hostexec.Answer{}, true
		}
		if slices.Contains(args, "-x") {
			// Like the real smbpasswd, which needs the Unix account to still exist (Yard uses pdbedit -x after userdel).
			if !a.hasUser(last) {
				return fail("Failed to find a Unix account for " + last)
			}
			a.delSamba(last)
			return hostexec.Answer{}, true
		}
		if !a.hasUser(last) {
			return fail("Failed to add entry for user " + last + ".")
		}
		a.setSamba(last)
	case "pdbedit":
		if !a.installed() {
			return hostexec.Answer{ExitCode: 127, Stderr: "pdbedit: not found\n"}, true
		}
		if slices.Contains(args, "-x") {
			a.delSamba(last)
			return hostexec.Answer{}, true
		}
		var sb strings.Builder
		for _, l := range a.readLines("var/lib/samba/fake-users") {
			name, set, _ := strings.Cut(l, "|")
			flags := "[U          ]"
			if rest, ok := strings.CutSuffix(set, "|D"); ok {
				set, flags = rest, "[DU         ]"
			}
			fmt.Fprintf(&sb, "Unix username:        %s\nNT username:          \nAccount Flags:        %s\nFull Name:            %s\nPassword last set:    %s\nPassword must change: never\n---------------\n", name, flags, name, set)
		}
		return hostexec.Answer{Stdout: sb.String()}, true
	}
	return hostexec.Answer{}, true
}

func (a *Accounts) hasGroup(name string) bool {
	for _, l := range a.readLines("etc/group") {
		if fieldOf(l, 0) == name {
			return true
		}
	}
	return false
}

func (a *Accounts) setShell(name, shell string) {
	lines := a.readLines("etc/passwd")
	for i, l := range lines {
		if fieldOf(l, 0) == name {
			f := strings.Split(l, ":")
			f[6] = shell
			lines[i] = strings.Join(f, ":")
		}
	}
	_ = a.writeLines("etc/passwd", lines)
}

// UseAccounts gives the box a user database under root (the fake host root) with the example people, and teaches
// its command runner the account commands. Call it once, with the same root the host files are served from.
func (b *Box) UseAccounts(root string) error {
	acc, err := NewAccounts(root, b.now)
	if err != nil {
		return err
	}
	if err := acc.Seed(); err != nil {
		return err
	}
	b.Exec.Chain(acc.Handle)
	b.Accounts = acc
	return nil
}
