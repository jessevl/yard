// @file hostexec_test.go
// @description Tests the guard (allowlist, confirmation), the nsenter argv, the fake's recording and answers, and auditing.
package hostexec

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

var testAllow = Allowlist{
	"lsblk":     {Path: "/usr/bin/lsblk"},
	"mkfs.ext4": {Path: "/usr/sbin/mkfs.ext4", Destructive: true},
}

func TestNsenterArgv(t *testing.T) {
	got := nsenterArgv("/usr/bin/nsenter", "/usr/bin/lsblk", []string{"--json", "--bytes"})
	want := []string{"/usr/bin/nsenter", "--target", "1", "--mount", "--uts", "--ipc", "--net", "--pid", "--", "/usr/bin/lsblk", "--json", "--bytes"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("argv\n got %q\nwant %q", got, want)
	}
}

func TestNotAllowed(t *testing.T) {
	for _, r := range []Runner{NewFake(Options{Allow: testAllow}), NewNsenter(Options{Allow: testAllow})} {
		_, err := r.Run(context.Background(), Cmd{Name: "bash", Args: []string{"-c", "id"}})
		if !errors.Is(err, ErrNotAllowed) {
			t.Fatalf("%T: err %v, want ErrNotAllowed", r, err)
		}
	}
}

func TestDefaultAllowlistIsAbsolute(t *testing.T) {
	for name, bin := range Default() {
		if !strings.HasPrefix(bin.Path, "/usr/") {
			t.Errorf("%s: path %q is not absolute under /usr", name, bin.Path)
		}
	}
}

func TestDestructiveNeedsConfirmation(t *testing.T) {
	accept := func(token string, c Cmd) bool { return token == "ok-123" && c.Line() == "mkfs.ext4 /dev/sdc" }
	f := NewFake(Options{Allow: testAllow, Confirm: accept})
	f.On(Answer{}, "mkfs.ext4", "/dev/sdc")
	ctx := context.Background()

	for _, token := range []string{"", "wrong"} {
		_, err := f.Run(ctx, Cmd{Name: "mkfs.ext4", Args: []string{"/dev/sdc"}, Confirm: token})
		if !errors.Is(err, ErrNeedsConfirmation) {
			t.Fatalf("token %q: err %v, want ErrNeedsConfirmation", token, err)
		}
	}
	// A token for another device must not format this one.
	f.On(Answer{}, "mkfs.ext4", "/dev/sdb")
	if _, err := f.Run(ctx, Cmd{Name: "mkfs.ext4", Args: []string{"/dev/sdb"}, Confirm: "ok-123"}); !errors.Is(err, ErrNeedsConfirmation) {
		t.Fatalf("token reused for another device: err %v", err)
	}
	if len(f.Calls()) != 0 {
		t.Fatalf("refused commands must not be recorded as run: %v", f.Calls())
	}
	if _, err := f.Run(ctx, Cmd{Name: "mkfs.ext4", Args: []string{"/dev/sdc"}, Confirm: "ok-123"}); err != nil {
		t.Fatalf("confirmed command: %v", err)
	}
}

func TestDestructiveRefusedWithoutConfirmer(t *testing.T) {
	f := NewFake(Options{Allow: testAllow})
	f.On(Answer{}, "mkfs.ext4", "/dev/sdc")
	if _, err := f.Run(context.Background(), Cmd{Name: "mkfs.ext4", Args: []string{"/dev/sdc"}, Confirm: "anything"}); !errors.Is(err, ErrNeedsConfirmation) {
		t.Fatalf("err %v, want ErrNeedsConfirmation", err)
	}
}

func TestFakeAnswersAndRecords(t *testing.T) {
	f := NewFake(Options{Allow: testAllow})
	f.On(Answer{Stdout: "out"}, "lsblk", "--json")
	res, err := f.Run(context.Background(), Cmd{Name: "lsblk", Args: []string{"--json"}, Actor: "system"})
	if err != nil || string(res.Stdout) != "out" {
		t.Fatalf("res %+v err %v", res, err)
	}
	calls := f.Calls()
	if len(calls) != 1 || calls[0].Line() != "lsblk --json" {
		t.Fatalf("calls %v", calls)
	}
}

func TestFakeUnexpectedCommand(t *testing.T) {
	f := NewFake(Options{Allow: testAllow})
	f.On(Answer{}, "lsblk", "--json")
	if _, err := f.Run(context.Background(), Cmd{Name: "lsblk", Args: []string{"--json", "--bytes"}}); err == nil || !strings.Contains(err.Error(), "no answer") {
		t.Fatalf("a changed flag must be an unexpected command, err %v", err)
	}
}

func TestExitErrorKeepsOutput(t *testing.T) {
	f := NewFake(Options{Allow: testAllow})
	f.On(Answer{Stdout: "partial", Stderr: "lsblk: bad usage", ExitCode: 2}, "lsblk", "--nope")
	res, err := f.Run(context.Background(), Cmd{Name: "lsblk", Args: []string{"--nope"}})
	var exit *ExitError
	if !errors.As(err, &exit) || exit.Code != 2 || !strings.Contains(err.Error(), "bad usage") {
		t.Fatalf("err %v", err)
	}
	if string(res.Stdout) != "partial" || res.ExitCode != 2 {
		t.Fatalf("result lost: %+v", res)
	}
}

func TestAuditNeverHoldsStdin(t *testing.T) {
	var recs []AuditRecord
	allow := Allowlist{"chpasswd": {Path: "/usr/sbin/chpasswd"}}
	f := NewFake(Options{Allow: allow, Audit: func(r AuditRecord) { recs = append(recs, r) }})
	f.On(Answer{}, "chpasswd")
	if _, err := f.Run(context.Background(), Cmd{Name: "chpasswd", Stdin: []byte("sam:hunter2\n"), Actor: "user:abc"}); err != nil {
		t.Fatal(err)
	}
	if len(recs) != 1 || recs[0].Actor != "user:abc" || recs[0].Line != "chpasswd" {
		t.Fatalf("audit %+v", recs)
	}
	if strings.Contains(recs[0].Line+recs[0].Err, "hunter2") {
		t.Fatalf("stdin leaked into the audit record: %+v", recs[0])
	}
}

func TestFakeHandleAnswersUnlistedCommands(t *testing.T) {
	f := NewFake(Options{Allow: LocalDefault()})
	f.On(Answer{Stdout: "exact"}, "docker", "compose", "ps")
	f.Handle(func(c Cmd) (Answer, bool) {
		if len(c.Args) > 1 && c.Args[1] == "up" {
			return Answer{Stdout: "handled"}, true
		}
		return Answer{}, false
	})
	if res, err := f.Run(t.Context(), Cmd{Name: "docker", Args: []string{"compose", "ps"}}); err != nil || string(res.Stdout) != "exact" {
		t.Fatalf("exact answer wins: %q %v", res.Stdout, err)
	}
	if res, err := f.Run(t.Context(), Cmd{Name: "docker", Args: []string{"compose", "up"}}); err != nil || string(res.Stdout) != "handled" {
		t.Fatalf("handler: %q %v", res.Stdout, err)
	}
	if _, err := f.Run(t.Context(), Cmd{Name: "docker", Args: []string{"compose", "down"}}); err == nil {
		t.Fatal("an unanswered command must fail")
	}
}

func TestFakeChainKeepsEveryHandlerAndHandleReplaces(t *testing.T) {
	f := NewFake(Options{Allow: LocalDefault()})
	only := func(arg, out string) func(Cmd) (Answer, bool) {
		return func(c Cmd) (Answer, bool) {
			if len(c.Args) > 1 && c.Args[1] == arg {
				return Answer{Stdout: out}, true
			}
			return Answer{}, false
		}
	}
	f.Chain(only("a", "from a"))
	f.Chain(only("b", "from b"))
	for arg, want := range map[string]string{"a": "from a", "b": "from b"} {
		if res, err := f.Run(t.Context(), Cmd{Name: "docker", Args: []string{"compose", arg}}); err != nil || string(res.Stdout) != want {
			t.Fatalf("%s: %q %v", arg, res.Stdout, err)
		}
	}
	f.Handle(only("c", "from c"))
	if _, err := f.Run(t.Context(), Cmd{Name: "docker", Args: []string{"compose", "a"}}); err == nil {
		t.Fatal("Handle must replace the chain")
	}
}

func TestAptMarkOnlyHoldsDockerPackages(t *testing.T) {
	f := NewFake(Options{})
	ok := [][]string{
		{"showhold"},
		{"hold", "docker-ce", "docker-ce-cli", "containerd.io", "docker-buildx-plugin", "docker-compose-plugin"},
		{"unhold", "docker-ce"},
	}
	for _, args := range ok {
		f.On(Answer{}, "apt-mark", args...)
		if _, err := f.Run(context.Background(), Cmd{Name: "apt-mark", Args: args}); err != nil {
			t.Errorf("apt-mark %v refused: %v", args, err)
		}
	}
	bad := [][]string{
		nil,
		{"hold"},
		{"hold", "openssh-server"},
		{"hold", "docker-ce", "bash"},
		{"unhold", "yard"},
		{"showhold", "docker-ce"},
		{"auto", "docker-ce"},
		{"manual", "docker-ce"},
		{"hold", "-f", "docker-ce"},
	}
	for _, args := range bad {
		if _, err := f.Run(context.Background(), Cmd{Name: "apt-mark", Args: args}); !errors.Is(err, ErrNotAllowed) {
			t.Errorf("apt-mark %v = %v, want ErrNotAllowed", args, err)
		}
	}
}

func TestMdadmAndVgchangeArePinnedAndDestructive(t *testing.T) {
	allow := Default()
	for _, name := range []string{"mdadm", "vgchange"} {
		if !allow[name].Destructive || allow[name].Path == "" || allow[name].Path[0] != '/' {
			t.Errorf("%s must be an absolute, destructive entry: %+v", name, allow[name])
		}
	}
	f := NewFake(Options{Confirm: func(string, Cmd) bool { return true }})
	good := []Cmd{
		{Name: "mdadm", Args: []string{"--stop", "/dev/md126"}},
		{Name: "vgchange", Args: []string{"-an", "ubuntu-vg"}},
	}
	for _, c := range good {
		c.Confirm = "tok"
		f.On(Answer{}, c.Name, c.Args...)
		if _, err := f.Run(context.Background(), c); err != nil {
			t.Errorf("%s refused: %v", c.Line(), err)
		}
	}
	bad := []Cmd{
		{Name: "mdadm", Args: []string{"--stop", "/dev/sda"}},
		{Name: "mdadm", Args: []string{"--stop", "/dev/md1", "/dev/md2"}},
		{Name: "mdadm", Args: []string{"--zero-superblock", "/dev/md1"}},
		{Name: "mdadm", Args: []string{"--assemble", "--scan"}},
		{Name: "mdadm", Args: nil},
		{Name: "vgchange", Args: []string{"-ay", "vg1"}},
		{Name: "vgchange", Args: []string{"-an", "--force"}},
		{Name: "vgchange", Args: []string{"-an", "vg1", "vg2"}},
		{Name: "vgchange", Args: []string{"-an", "-f"}},
		{Name: "vgchange", Args: []string{"-an"}},
	}
	for _, c := range bad {
		c.Confirm = "tok"
		if _, err := f.Run(context.Background(), c); !errors.Is(err, ErrNotAllowed) {
			t.Errorf("%s = %v, want ErrNotAllowed", c.Line(), err)
		}
	}
	// Without a token they are refused even with a good argv.
	for _, c := range good {
		if _, err := f.Run(context.Background(), c); !errors.Is(err, ErrNeedsConfirmation) {
			t.Errorf("%s without a token = %v, want ErrNeedsConfirmation", c.Line(), err)
		}
	}
}

func TestPvsIsReadOnlyAndPinnedToOneArgv(t *testing.T) {
	allow := Default()
	if b := allow["pvs"]; b.Destructive || b.Path != "/usr/sbin/pvs" {
		t.Errorf("pvs must be an absolute, non-destructive entry: %+v", b)
	}
	f := NewFake(Options{})
	f.On(Answer{Stdout: "{}"}, "pvs", PvsArgs...)
	if _, err := f.Run(context.Background(), Cmd{Name: "pvs", Args: PvsArgs}); err != nil {
		t.Errorf("the report was refused: %v", err)
	}
	for _, args := range [][]string{
		nil,
		{"--reportformat", "json"},
		{"--reportformat", "json", "-o", "pv_name,vg_name", "--all"},
		{"--reportformat", "json", "-o", "pv_name"},
		{"-o", "pv_name,vg_name", "--reportformat", "json"},
		{"-ff", "--reportformat", "json", "-o", "pv_name,vg_name"},
		{"--reportformat", "json", "-o", "pv_name,vg_name", "/dev/sda1"},
	} {
		if _, err := f.Run(context.Background(), Cmd{Name: "pvs", Args: args}); !errors.Is(err, ErrNotAllowed) {
			t.Errorf("pvs %v = %v, want ErrNotAllowed", args, err)
		}
	}
}
