// @file confirm.go
// @description Confirmation tokens for destructive host commands (AGENTS.md, Host Safety). One store serves two kinds, so a token for one purpose can never authorise another: a command token is bound to one exact command line and works once (userdel); a disk token is bound to one whole-disk target and works for the wipefs/parted/mkfs.* steps of erasing that disk until it expires, and for mdadm --stop and vgchange -an on exactly the arrays and groups registered with Release.
// Used by: internal/host (hands Check to both runners as hostexec Options.Confirm); internal/accounts (Issue, after the person's name was typed); internal/disks (IssueTarget and Valid, after "erase" was typed); internal/apps (IssueTarget and Consume, after a volume name or "delete volumes" was typed).
//
// Tokens live in memory on purpose: a restart of Yard invalidates every pending confirmation.
package confirm

import (
	"crypto/rand"
	"encoding/hex"
	"slices"
	"strings"
	"sync"
	"time"

	"yard/internal/hostexec"
)

// ActionEraseDisk is the action of tokens for wipefs, parted and mkfs.* on one disk.
const ActionEraseDisk = "disk.erase"

// Actions of tokens for the Docker pages: removing one volume (target: its name) and pruning the unused
// ones (target: TargetUnusedVolumes). A volume holds data that no restore point may cover, so both need a typed word first.
const (
	ActionVolumeRemove  = "docker.volume.remove"
	ActionVolumePrune   = "docker.volume.prune"
	TargetUnusedVolumes = "unused-volumes"
)

// TargetHost is the target of tokens for the power actions (host.reboot, host.poweroff), checked by sysbus.
const TargetHost = "host"

// TTL is how long a command token stays valid after it was issued.
const TTL = 2 * time.Minute

// TargetTTL is how long a disk token lives; erasing a disk is a wipe, a partition table and a format, and the person
// may be slow to confirm the later steps.
const TargetTTL = 10 * time.Minute

type entry struct {
	// line is set for a command token: the one command it allows, once.
	line string
	// action and target are set for a target token.
	action, target string
	// release lists the md arrays (/dev/mdN) and LVM group names that Yard planned to release from the target disk
	// (Release); only these may be named by mdadm --stop and vgchange -an under this token.
	release []string
	expires time.Time
}

// Store issues and checks tokens.
type Store struct {
	now    func() time.Time
	mu     sync.Mutex
	tokens map[string]entry
}

// New returns an empty store; now is time.Now outside tests.
func New(now func() time.Time) *Store {
	if now == nil {
		now = time.Now
	}
	return &Store{now: now, tokens: map[string]entry{}}
}

func newToken() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func (s *Store) put(tok string, e entry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	for k, old := range s.tokens {
		if !now.Before(old.expires) {
			delete(s.tokens, k)
		}
	}
	s.tokens[tok] = e
}

// Issue returns a token that allows exactly the command c (name and arguments) once. Callers issue one only after the
// person has typed the confirmation the screen asked for.
func (s *Store) Issue(c hostexec.Cmd) (string, error) {
	tok, err := newToken()
	if err != nil {
		return "", err
	}
	s.put(tok, entry{line: c.Line(), expires: s.now().Add(TTL)})
	return tok, nil
}

// IssueTarget mints a token for action on target (a whole-disk path such as /dev/sdc). Callers check the person's typed
// confirmation first.
func (s *Store) IssueTarget(action, target string) (string, time.Time) {
	tok, err := newToken()
	if err != nil {
		panic("confirm: no randomness: " + err.Error()) // the process cannot make a safe token; crashing is safer than a guessable one
	}
	exp := s.now().Add(TargetTTL)
	s.put(tok, entry{action: action, target: target, expires: exp})
	return tok, exp
}

// Valid reports whether token is a live target token for exactly this action and target.
func (s *Store) Valid(token, action, target string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.tokens[token]
	return ok && e.line == "" && s.now().Before(e.expires) && e.action == action && e.target == target
}

// Consume is Valid that also spends the token, so the one confirmation allows one action: a second try needs the
// person to type the word again. A token for another action or target is not spent by a wrong attempt.
func (s *Store) Consume(token, action, target string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.tokens[token]
	if !ok || e.line != "" || !s.now().Before(e.expires) || e.action != action || e.target != target {
		return false
	}
	delete(s.tokens, token)
	return true
}

// Release records the arrays and LVM groups that erasing the disk first releases. The token must be a live disk-erase
// token for exactly that disk; without this call it authorises neither mdadm nor vgchange, so the token of one disk can never
// stop another disk's array or deactivate a group Yard did not find on it.
func (s *Store) Release(token, disk string, names []string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.tokens[token]
	if !ok || e.line != "" || !s.now().Before(e.expires) || e.action != ActionEraseDisk || e.target != disk {
		return false
	}
	e.release = append([]string(nil), names...)
	s.tokens[token] = e
	return true
}

// Check is hostexec.Options.Confirm. A command token is accepted for its exact command once (any failed attempt burns
// it); a disk token is accepted for a wipefs, parted or mkfs.* command that names its disk or one of the disk's
// partitions. Neither kind is accepted for the other's commands.
func (s *Store) Check(token string, c hostexec.Cmd) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.tokens[token]
	if !ok {
		return false
	}
	if e.line != "" {
		delete(s.tokens, token)
		return !s.now().After(e.expires) && e.line == c.Line()
	}
	if !s.now().Before(e.expires) || e.action != ActionEraseDisk {
		return false
	}
	if c.Name == "mdadm" || c.Name == "vgchange" {
		return releasesOnly(c, e.release)
	}
	if !diskCommand(c.Name) {
		return false
	}
	for _, a := range c.Args {
		if onDisk(a, e.target) {
			return true
		}
	}
	return false
}

// releasesOnly is true when every argument of an mdadm or vgchange command that is not an option names something Yard
// registered with Release, and there is at least one.
func releasesOnly(c hostexec.Cmd, allowed []string) bool {
	n := 0
	for _, a := range c.Args {
		if strings.HasPrefix(a, "-") {
			continue
		}
		if !slices.Contains(allowed, a) {
			return false
		}
		n++
	}
	return n > 0
}

func diskCommand(name string) bool {
	return name == "wipefs" || name == "parted" || strings.HasPrefix(name, "mkfs.")
}

// onDisk is true for the disk itself and for its partitions: /dev/sdb, /dev/sdb1, /dev/nvme0n1p2, not /dev/sdbb.
func onDisk(arg, disk string) bool {
	if arg == disk {
		return true
	}
	rest, ok := strings.CutPrefix(arg, disk)
	if !ok || rest == "" {
		return false
	}
	rest = strings.TrimPrefix(rest, "p")
	if rest == "" {
		return false
	}
	for _, r := range rest {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
