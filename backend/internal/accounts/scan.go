// @file scan.go
// @description Finding changes made outside Yard and human Linux users Yard doesn't know yet. System accounts are counted and never listed.
// Used by: api.go (list, scan, accept), the nightly check in server wiring.
//
// Each person's record keeps the baselines from the last time Yard set their password (a fingerprint of the Linux
// hash, Samba's "Password last set" text). A scan compares them with the host and stores which differences it found in
// the record's externalChange field, so the flag survives restarts and the UI can show it without a scan.
package accounts

import (
	"context"
	"sort"
	"strings"

	"yard/internal/activity"
	"yard/internal/audit"
)

// flagText is the sentence for each code. The codes are stored; the sentences are not.
var flagText = map[string]string{
	"missing":       "This person’s account on the server is gone. Someone removed it outside Yard.",
	"uid":           "This account’s number on the server was changed outside Yard.",
	"shell":         "This account can now sign in to the server itself, which it has no Linux login for. It was changed outside Yard.",
	"password":      "The password was changed outside Yard, so it no longer matches the shares. Set it here again and it works everywhere.",
	"samba":         "The password for the shares was changed outside Yard, so it no longer matches. Set the password here again and it works everywhere.",
	"samba-missing": "This person can’t open the shares yet. Set a password here and they can.",
	"sudo":          "This person’s admin rights on the server differ from what Yard set. They were changed outside Yard.",
	"partial":       "A password change only partly worked. Set the password again.",
	"restored":      "This person came back from a backup of Yard’s settings. Set their password here so they can open the shares again.",
}

func flagsOf(stored string) []Flag {
	out := []Flag{}
	for _, c := range strings.Split(stored, ",") {
		if msg, ok := flagText[c]; ok {
			out = append(out, Flag{Code: c, Message: msg})
		}
	}
	return out
}

func splitKeys(s string) []string {
	out := []string{}
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// diff returns the codes for what differs between a person's baselines and the host. The Linux checks apply to people
// who have a Linux user, the Samba checks to people who have a Samba user.
func diff(r record, snap snapshot) []string {
	name := r.GetString("linuxName")
	var codes []string
	if r.GetBool("linuxUser") {
		p, ok := snap.passwd[name]
		if !ok {
			return []string{"missing"}
		}
		if uid := r.GetInt("uid"); uid != 0 && uid != p.UID {
			codes = append(codes, "uid")
		}
		if !r.GetBool("login") && !noLoginShells[p.Shell] {
			codes = append(codes, "shell")
		}
		if fp := r.GetString("pwFingerprint"); fp != "" && !r.GetBool("linuxPending") {
			if sh, ok := snap.shadow[name]; !ok || sh.Fingerprint != fp {
				codes = append(codes, "password")
			}
		}
		if r.GetBool("login") && r.GetBool("sudo") != inGroup(snap.groups, sudoGroup, name) {
			codes = append(codes, "sudo")
		}
	}
	if acct := r.GetString("sambaUser"); acct != "" && snap.samba != nil && !r.GetBool("smbPending") {
		u, ok := snap.samba[acct]
		switch {
		case !ok:
			codes = append(codes, "samba-missing")
		case u.Disabled:
			// Turned off because the person has no share: nothing to report.
		case r.GetString("smbChanged") != "" && u.PasswordSet != r.GetString("smbChanged"):
			codes = append(codes, "samba")
		}
	}
	return codes
}

// Found is a human Linux user Yard doesn't manage yet.
type Found struct {
	LinuxName string `json:"linuxName"`
	Name      string `json:"name"`
	UID       int    `json:"uid"`
	Shell     string `json:"shell"`
	Home      string `json:"home"`
	// CanLogIn: the account has a login shell. Adopting it as a member or an admin without a login turns the shell off.
	CanLogIn bool `json:"canLogIn"`
}

// ScanResult is what a scan found.
type ScanResult struct {
	Found []Found
	// System counts the accounts that are hidden and never touched.
	System int
}

// Scan compares every person with the host, updates their flags, and lists the human users Yard doesn't know.
func (s *Service) Scan(ctx context.Context, actor string) (ScanResult, snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.scanLocked(ctx, actor)
}

func (s *Service) scanLocked(ctx context.Context, actor string) (ScanResult, snapshot, error) {
	snap, err := s.host.read(ctx)
	if err != nil {
		return ScanResult{}, snap, err
	}
	recs, err := s.records()
	if err != nil {
		return ScanResult{}, snap, err
	}
	known := map[string]bool{}
	for _, r := range recs {
		if r.GetBool("linuxUser") {
			known[r.GetString("linuxName")] = true
		}
		if err := s.applyFlags(r, snap, actor); err != nil {
			return ScanResult{}, snap, err
		}
	}
	var res ScanResult
	for _, name := range snap.order {
		p := snap.passwd[name]
		switch {
		case known[name]:
		case isHuman(p):
			res.Found = append(res.Found, Found{
				LinuxName: name, Name: firstComment(p.Comment, name), UID: p.UID, Shell: p.Shell, Home: p.Home, CanLogIn: !noLoginShells[p.Shell],
			})
		default:
			res.System++
		}
	}
	sort.Slice(res.Found, func(i, j int) bool { return res.Found[i].UID < res.Found[j].UID })
	return res, snap, nil
}

// firstComment is the display name from the GECOS field ("Jelle,,,"), else the user name.
func firstComment(gecos, fallback string) string {
	if n := strings.TrimSpace(strings.SplitN(gecos, ",", 2)[0]); n != "" {
		return n
	}
	return fallback
}

// applyFlags stores the differences found, keeping a "partial" flag until a password change succeeds. A flag that is
// new is audited and shown in the activity feed, once.
func (s *Service) applyFlags(r record, snap snapshot, actor string) error {
	codes := diff(r, snap)
	if strings.Contains(r.GetString("externalChange"), "partial") {
		// The half-done password change explains why the passwords differ; say that once instead of blaming someone else.
		kept := []string{"partial"}
		for _, c := range codes {
			if c != "password" && c != "samba" {
				kept = append(kept, c)
			}
		}
		codes = kept
	}
	next := strings.Join(codes, ",")
	prev := r.GetString("externalChange")
	if next == prev {
		return nil
	}
	r.Set("externalChange", next)
	if err := s.app.Save(r); err != nil {
		return err
	}
	if next == "" {
		return nil
	}
	name := r.GetString("linuxName")
	if err := audit.Log(s.app, audit.Entry{Actor: actor, Action: "people.outside_change", Target: "person:" + name, Detail: map[string]any{"flags": codes}}); err != nil {
		return err
	}
	_, err := activity.Record(s.app, activity.Event{
		Kind: "people.outside_change", Level: activity.Watch, Title: displayName(r) + "'s account was changed outside Yard",
		Detail: "See People to review it.", Link: "/people", Actor: "system", Key: "people:" + r.Id,
	})
	return err
}
