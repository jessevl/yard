// @file parse.go
// @description Pure parsers for the host's account files and tools: /etc/passwd, /etc/shadow (only the change date, never the hash), /etc/group and `pdbedit -L -v`.
// Used by: this package's scan and sync code. Golden-file tests in testdata/ hold real output.
package accounts

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
)

// PasswdEntry is one line of /etc/passwd.
type PasswdEntry struct {
	Name    string
	UID     int
	GID     int
	Comment string
	Home    string
	Shell   string
}

// ParsePasswd reads /etc/passwd. Malformed lines are skipped.
func ParsePasswd(b []byte) []PasswdEntry {
	var out []PasswdEntry
	for _, f := range fields(b, 7) {
		uid, err1 := strconv.Atoi(f[2])
		gid, err2 := strconv.Atoi(f[3])
		if err1 != nil || err2 != nil {
			continue
		}
		out = append(out, PasswdEntry{Name: f[0], UID: uid, GID: gid, Comment: f[4], Home: f[5], Shell: f[6]})
	}
	return out
}

// ShadowEntry is what Yard keeps of an /etc/shadow line: whether the account can log in with a password and when the
// password last changed, plus a fingerprint (a SHA-256 of the hash field, shortened) that changes whenever the
// password does, even twice in one day. The hash itself is dropped at once and never stored.
type ShadowEntry struct {
	Name string
	// Locked: the hash field starts with "!" or "*", or is empty, so no password logs in.
	Locked bool
	// LastChange is the day (since 1970-01-01) the password last changed; -1 when empty.
	LastChange  int
	Fingerprint string
}

// ParseShadow reads /etc/shadow.
func ParseShadow(b []byte) []ShadowEntry {
	var out []ShadowEntry
	for _, f := range fields(b, 9) {
		last := -1
		if n, err := strconv.Atoi(f[2]); err == nil {
			last = n
		}
		sum := sha256.Sum256([]byte(f[1]))
		out = append(out, ShadowEntry{Name: f[0], Locked: f[1] == "" || f[1][0] == '!' || f[1][0] == '*', LastChange: last, Fingerprint: hex.EncodeToString(sum[:8])})
	}
	return out
}

// GroupEntry is one line of /etc/group.
type GroupEntry struct {
	Name    string
	GID     int
	Members []string
}

// ParseGroup reads /etc/group.
func ParseGroup(b []byte) []GroupEntry {
	var out []GroupEntry
	for _, f := range fields(b, 4) {
		gid, err := strconv.Atoi(f[2])
		if err != nil {
			continue
		}
		var members []string
		for _, m := range strings.Split(f[3], ",") {
			if m != "" {
				members = append(members, m)
			}
		}
		out = append(out, GroupEntry{Name: f[0], GID: gid, Members: members})
	}
	return out
}

// fields splits colon-separated lines that have at least n fields, skipping comments and blanks.
func fields(b []byte, n int) [][]string {
	var out [][]string
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || line[0] == '#' {
			continue
		}
		f := strings.Split(line, ":")
		if len(f) >= n {
			out = append(out, f)
		}
	}
	return out
}

// SambaUser is one entry of Samba's user database.
type SambaUser struct {
	Name string
	// PasswordSet is the "Password last set" text exactly as pdbedit printed it. Yard compares it for equality only
	// (a changed value means the password was set again), so time zones and locale never matter.
	PasswordSet string
	// Disabled: the account flags contain D.
	Disabled bool
}

// ParsePdbedit reads `pdbedit -L -v`: blocks of "Key: value" lines separated by a row of dashes.
func ParsePdbedit(b []byte) []SambaUser {
	var out []SambaUser
	var cur SambaUser
	flush := func() {
		if cur.Name != "" {
			out = append(out, cur)
		}
		cur = SambaUser{}
	}
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), " \t\r")
		if strings.HasPrefix(line, "---") {
			flush()
			continue
		}
		key, val, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		val = strings.TrimSpace(val)
		switch strings.TrimSpace(key) {
		case "Unix username":
			cur.Name = val
		case "Password last set":
			cur.PasswordSet = val
		case "Account Flags":
			cur.Disabled = strings.Contains(val, "D")
		}
	}
	flush()
	return out
}
