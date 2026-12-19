// @file confirm_test.go
// @description Tests that command tokens are bound to one command, work once and expire; that disk tokens are bound to one disk and action; and that a token for one purpose never authorises the other.
package confirm

import (
	"testing"
	"time"

	"yard/internal/hostexec"
)

func TestTokenIsBoundSingleUseAndExpires(t *testing.T) {
	now := time.Date(2026, 10, 29, 10, 0, 0, 0, time.UTC)
	s := New(func() time.Time { return now })
	cmd := hostexec.Cmd{Name: "userdel", Args: []string{"sam"}}

	tok, err := s.Issue(cmd)
	if err != nil {
		t.Fatal(err)
	}
	if s.Check(tok, hostexec.Cmd{Name: "userdel", Args: []string{"nina"}}) {
		t.Fatal("token accepted for another user")
	}
	// A wrong-command attempt burns the token.
	if s.Check(tok, cmd) {
		t.Fatal("token survived a failed attempt")
	}

	tok, _ = s.Issue(cmd)
	if !s.Check(tok, cmd) {
		t.Fatal("valid token refused")
	}
	if s.Check(tok, cmd) {
		t.Fatal("token worked twice")
	}

	tok, _ = s.Issue(cmd)
	now = now.Add(TTL + time.Second)
	if s.Check(tok, cmd) {
		t.Fatal("expired token accepted")
	}
}

func TestTokenForOnePurposeCannotAuthoriseAnother(t *testing.T) {
	s := New(nil)
	userdel := hostexec.Cmd{Name: "userdel", Args: []string{"sam"}}
	wipe := hostexec.Cmd{Name: "wipefs", Args: []string{"--all", "/dev/sdb"}}

	diskTok, _ := s.IssueTarget(ActionEraseDisk, "/dev/sdb")
	if s.Check(diskTok, userdel) {
		t.Error("a disk-erase token authorised userdel")
	}
	// Even a command that names the disk is refused when it is not an erase step.
	if s.Check(diskTok, hostexec.Cmd{Name: "mount", Args: []string{"/dev/sdb", "/mnt"}}) {
		t.Error("a disk-erase token authorised mount")
	}
	if !s.Check(diskTok, wipe) {
		t.Error("the disk token should still work after refusals (it is not single use)")
	}

	cmdTok, _ := s.Issue(userdel)
	if s.Check(cmdTok, wipe) {
		t.Error("a userdel token authorised wipefs")
	}
	cmdTok, _ = s.Issue(wipe)
	if s.Valid(cmdTok, ActionEraseDisk, "/dev/sdb") {
		t.Error("a command token passed as a disk token")
	}
}

func TestTokenBoundToDisk(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s := New(func() time.Time { return now })
	tok, _ := s.IssueTarget(ActionEraseDisk, "/dev/sdb")

	ok := []hostexec.Cmd{
		{Name: "wipefs", Args: []string{"--all", "/dev/sdb"}},
		{Name: "mkfs.ext4", Args: []string{"-F", "/dev/sdb1"}},
		{Name: "parted", Args: []string{"--script", "/dev/sdb", "mklabel", "gpt"}},
	}
	for _, c := range ok {
		if !s.Check(tok, c) {
			t.Errorf("%s refused", c.Line())
		}
	}
	bad := []hostexec.Cmd{
		{Name: "wipefs", Args: []string{"--all", "/dev/sdc"}},
		{Name: "wipefs", Args: []string{"--all", "/dev/sdbb"}},
		{Name: "wipefs", Args: []string{"--all", "/dev/sdb1x"}},
		{Name: "wipefs", Args: []string{"--all"}},
	}
	for _, c := range bad {
		if s.Check(tok, c) {
			t.Errorf("%s accepted", c.Line())
		}
	}
	if s.Check("nope", ok[0]) || s.Check("", ok[0]) {
		t.Error("unknown token accepted")
	}
	if !s.Valid(tok, ActionEraseDisk, "/dev/sdb") || s.Valid(tok, ActionEraseDisk, "/dev/sdc") || s.Valid(tok, "other", "/dev/sdb") {
		t.Error("Valid does not bind action and target")
	}
	now = now.Add(TargetTTL)
	if s.Check(tok, ok[0]) || s.Valid(tok, ActionEraseDisk, "/dev/sdb") {
		t.Error("expired token accepted")
	}
}

func TestNvmePartitions(t *testing.T) {
	s := New(nil)
	tok, _ := s.IssueTarget(ActionEraseDisk, "/dev/nvme1n1")
	if !s.Check(tok, hostexec.Cmd{Name: "mkfs.ext4", Args: []string{"/dev/nvme1n1p1"}}) {
		t.Error("nvme partition refused")
	}
	if s.Check(tok, hostexec.Cmd{Name: "mkfs.ext4", Args: []string{"/dev/nvme1n1p"}}) {
		t.Error("bare p accepted")
	}
}

func TestConsumeSpendsATokenOnce(t *testing.T) {
	now := time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)
	s := New(func() time.Time { return now })
	tok, _ := s.IssueTarget(ActionVolumeRemove, "pgdata")
	if s.Consume(tok, ActionVolumeRemove, "other") || s.Consume(tok, ActionVolumePrune, "pgdata") || s.Consume("nope", ActionVolumeRemove, "pgdata") {
		t.Fatal("a token was accepted for another target or action")
	}
	if !s.Consume(tok, ActionVolumeRemove, "pgdata") {
		t.Fatal("a live token was refused")
	}
	if s.Consume(tok, ActionVolumeRemove, "pgdata") {
		t.Error("a token worked twice")
	}
	tok, _ = s.IssueTarget(ActionVolumePrune, TargetUnusedVolumes)
	now = now.Add(TargetTTL)
	if s.Consume(tok, ActionVolumePrune, TargetUnusedVolumes) {
		t.Error("an expired token was accepted")
	}
	// A target token never authorises a host command.
	tok, _ = s.IssueTarget(ActionVolumeRemove, "/dev/sdb")
	if s.Check(tok, hostexec.Cmd{Name: "wipefs", Args: []string{"--all", "/dev/sdb"}}) {
		t.Error("a volume token authorised wipefs")
	}
}

func TestReleaseTokenAllowsOnlyRegisteredArraysAndGroups(t *testing.T) {
	s := New(nil)
	tok, _ := s.IssueTarget(ActionEraseDisk, "/dev/sdb")
	stop := hostexec.Cmd{Name: "mdadm", Args: []string{"--stop", "/dev/md126"}}
	vg := hostexec.Cmd{Name: "vgchange", Args: []string{"-an", "vg1"}}
	if s.Check(tok, stop) || s.Check(tok, vg) {
		t.Fatal("a disk token authorised a release before anything was registered")
	}
	if s.Release(tok, "/dev/sdc", []string{"/dev/md126"}) {
		t.Fatal("a token for sdb registered a release for sdc")
	}
	if !s.Release(tok, "/dev/sdb", []string{"/dev/md126", "vg1"}) {
		t.Fatal("the release was not registered")
	}
	if !s.Check(tok, stop) || !s.Check(tok, vg) {
		t.Error("registered release steps refused")
	}
	if s.Check(tok, hostexec.Cmd{Name: "mdadm", Args: []string{"--stop", "/dev/md0"}}) || s.Check(tok, hostexec.Cmd{Name: "vgchange", Args: []string{"-an", "ubuntu-vg"}}) {
		t.Error("an array or group nobody registered was authorised")
	}
	if s.Check(tok, hostexec.Cmd{Name: "mdadm", Args: []string{"--stop"}}) {
		t.Error("a command naming nothing was authorised")
	}
	cmdTok, _ := s.Issue(stop)
	if s.Release(cmdTok, "/dev/sdb", []string{"/dev/md126"}) {
		t.Error("a command token took a release")
	}
}
