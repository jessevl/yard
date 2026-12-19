// @file uids.go
// @description Hands out UIDs that were never used before: a removed person's UID is kept in a high-water mark, and new people get an explicit --uid above everything seen, so useradd cannot give the old UID to a new person who would then own the old person's files.
// Used by: create.go, provision.go and restore.go (every useradd), remove.go (records the removed UID).
//
// The mark lives in Yard's data folder (uid-high), next to the database and covered by the settings backup. It only
// ever rises. UIDs are chosen within UID_MIN..UID_MAX from the host's /etc/login.defs; when none is left above the
// mark the account is created without --uid and useradd picks (the old behaviour).
package accounts

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const uidMarkFile = "uid-high"

// loginDefsUIDs reads UID_MIN and UID_MAX from /etc/login.defs, with Debian's defaults when they are not set.
func (s *Service) loginDefsUIDs() (lo, hi int) {
	lo, hi = firstHuman, 60000
	b, err := s.host.fs.ReadFile("/etc/login.defs")
	if err != nil {
		return lo, hi
	}
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 2 || strings.HasPrefix(f[0], "#") {
			continue
		}
		n, err := strconv.Atoi(f[1])
		if err != nil {
			continue
		}
		switch f[0] {
		case "UID_MIN":
			lo = n
		case "UID_MAX":
			hi = n
		}
	}
	return lo, hi
}

func (s *Service) uidMarkPath() string { return filepath.Join(s.app.DataDir(), uidMarkFile) }

// uidMark is the highest UID Yard has handed out or seen removed.
func (s *Service) uidMark() int {
	b, err := os.ReadFile(s.uidMarkPath())
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	return n
}

// raiseUIDMark records uid when it is above the mark. A failure to write only costs the extra safety: the highest
// UID on the host and in the records is still taken into account.
func (s *Service) raiseUIDMark(uid int) {
	if uid <= s.uidMark() {
		return
	}
	_ = os.WriteFile(s.uidMarkPath(), []byte(strconv.Itoa(uid)+"\n"), 0o600)
}

// nextUID is the UID for a new person: above the mark, every UID in /etc/passwd and every UID in Yard's records,
// and within UID_MIN..UID_MAX. It is 0 (let useradd choose) when the range is used up. The mark is raised at once,
// so two creations never get the same one; the caller holds s.mu.
func (s *Service) nextUID() int {
	lo, hi := s.loginDefsUIDs()
	top := max(s.uidMark(), lo-1)
	if b, err := s.host.fs.ReadFile(passwdFile); err == nil {
		for _, p := range ParsePasswd(b) {
			if p.UID >= lo && p.UID <= hi {
				top = max(top, p.UID)
			}
		}
	}
	if recs, err := s.app.FindAllRecords("users"); err == nil {
		for _, r := range recs {
			if u := r.GetInt("uid"); u >= lo && u <= hi {
				top = max(top, u)
			}
		}
	}
	if top+1 > hi {
		return 0
	}
	s.raiseUIDMark(top + 1)
	return top + 1
}
