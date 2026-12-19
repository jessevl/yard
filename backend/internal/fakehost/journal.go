// @file journal.go
// @description The example box's journal: answers `journalctl -o json` with a few dozen believable entries, honouring -n, -r, -u, -g and --after-cursor, so the log viewer can be built and screenshotted without a Linux server.
// Used by: New (chained onto the box's runner).
package fakehost

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"yard/internal/hostexec"
)

type journalLine struct {
	unit, ident, msg string
	prio             int
}

var journalScript = []journalLine{
	{"docker.service", "dockerd", `msg="Container health status changed" container=immich-server status=healthy`, 6},
	{"ssh.service", "sshd", "Accepted publickey for jelle from 192.168.1.50 port 51514 ssh2", 5},
	{"smbd.service", "smbd", "[2026/10/30 09:12:01] Connection from 192.168.1.45 accepted", 6},
	{"", "kernel", "EXT4-fs (sdb1): mounted filesystem with ordered data mode", 6},
	{"avahi-daemon.service", "avahi-daemon", "Registering new address record for 192.168.1.20 on enp1s0.IPv4.", 6},
	{"docker.service", "dockerd", `msg="Restart event" container=paperless-redis-1`, 4},
	{"tailscaled.service", "tailscaled", "magicsock: derp-9 connected; connGen=1", 6},
	{"ssh.service", "sshd", "Failed password for invalid user admin from 203.0.113.9 port 40022 ssh2", 4},
	{"smbd.service", "smbd", "smbd_audit: unable to open /srv/yard/files/locked: Permission denied", 3},
	{"cron.service", "CRON", "(root) CMD (command -v debian-sa1 > /dev/null && debian-sa1 1 1)", 6},
}

const fakeJournalLen = 60

// journalHandler answers journalctl for the example box.
func journalHandler(now func() time.Time) func(hostexec.Cmd) (hostexec.Answer, bool) {
	return func(c hostexec.Cmd) (hostexec.Answer, bool) {
		if c.Name != "journalctl" {
			return hostexec.Answer{}, false
		}
		var unit, grep, cursor string
		reverse, limit := false, 200
		for i := 0; i < len(c.Args); i++ {
			next := func() string {
				i++
				if i < len(c.Args) {
					return c.Args[i]
				}
				return ""
			}
			switch c.Args[i] {
			case "-r":
				reverse = true
			case "-n":
				limit, _ = strconv.Atoi(next())
			case "-u":
				unit = next()
			case "-g":
				grep = next()
			case "--after-cursor":
				cursor = next()
			case "-o", "--since", "--until":
				next()
			}
		}
		var re *regexp.Regexp
		if grep != "" {
			var err error
			if re, err = regexp.Compile("(?i)" + grep); err != nil {
				return hostexec.Answer{Stderr: "Failed to compile regular expression", ExitCode: 1}, true
			}
		}
		after := 0
		if cursor != "" {
			_, n, _ := strings.Cut(cursor, "i=")
			after, _ = strconv.Atoi(n)
		}
		base := now().UTC()
		var picked []map[string]string
		for k := 1; k <= fakeJournalLen; k++ {
			idx := k
			if reverse {
				idx = fakeJournalLen + 1 - k
			}
			if cursor != "" && ((!reverse && idx <= after) || (reverse && idx >= after)) {
				continue
			}
			l := journalScript[idx%len(journalScript)]
			if (unit != "" && l.unit != unit) || (re != nil && !re.MatchString(l.msg)) {
				continue
			}
			ts := base.Add(-time.Duration(fakeJournalLen-idx) * 3 * time.Minute)
			e := map[string]string{
				"__CURSOR": fmt.Sprintf("s=fake;i=%d", idx), "__REALTIME_TIMESTAMP": strconv.FormatInt(ts.UnixMicro(), 10),
				"SYSLOG_IDENTIFIER": l.ident, "PRIORITY": strconv.Itoa(l.prio), "MESSAGE": l.msg, "_BOOT_ID": "fakebootid", "_PID": strconv.Itoa(300 + idx),
			}
			if l.unit != "" {
				e["_SYSTEMD_UNIT"] = l.unit
			}
			picked = append(picked, e)
			if len(picked) == limit {
				break
			}
		}
		var out strings.Builder
		for _, e := range picked {
			b, _ := json.Marshal(e)
			out.Write(b)
			out.WriteByte('\n')
		}
		if len(picked) == 0 {
			return hostexec.Answer{ExitCode: 1}, true // journalctl -g with no match
		}
		return hostexec.Answer{Stdout: out.String()}, true
	}
}
