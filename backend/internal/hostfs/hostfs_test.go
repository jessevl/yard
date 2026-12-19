// @file hostfs_test.go
// @description Tests for path resolution inside the host root (.. and symlink escapes) and for the audited, atomic writes.
package hostfs

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

type recorder struct{ recs []Record }

func (r *recorder) audit(rec Record) { r.recs = append(r.recs, rec) }

func newFS(t *testing.T) (*FS, *recorder, string) {
	t.Helper()
	root := t.TempDir()
	for _, d := range []string{"etc/samba", "srv/data", "run"} {
		if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(d)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	rec := &recorder{}
	f, err := New(Options{Root: root, Audit: rec.audit})
	if err != nil {
		t.Fatal(err)
	}
	return f, rec, f.Root()
}

func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(filepath.FromSlash(target), link); err != nil {
		t.Skipf("symlinks unavailable here: %v", err)
	}
}

func TestNewRefusesBadRoot(t *testing.T) {
	file := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, root := range []string{"", filepath.Join(t.TempDir(), "missing"), file} {
		if _, err := New(Options{Root: root}); err == nil {
			t.Errorf("root %q accepted", root)
		}
	}
}

func TestResolvePlainPaths(t *testing.T) {
	f, _, root := newFS(t)
	tests := []struct {
		host    string
		want    string // relative to root, slash-separated; "" means an error
		outside bool
	}{
		{host: "/etc/fstab", want: "etc/fstab"},
		{host: "/etc//samba/./yard.conf", want: "etc/samba/yard.conf"},
		{host: "/new/dir/file", want: "new/dir/file"},
		{host: "/", want: ""},
		{host: "etc/fstab"},
		{host: "/etc/../../x", outside: true},
		{host: "/etc/samba/..", outside: true},
		{host: "/etc/\x00"},
	}
	for _, tt := range tests {
		got, err := f.Resolve(tt.host)
		switch {
		case tt.outside:
			if !errors.Is(err, ErrOutsideRoot) {
				t.Errorf("Resolve(%q) = %q, %v; want ErrOutsideRoot", tt.host, got, err)
			}
		case tt.want == "" && tt.host != "/":
			if err == nil {
				t.Errorf("Resolve(%q) = %q; want an error", tt.host, got)
			}
		default:
			want := filepath.Join(root, filepath.FromSlash(tt.want))
			if err != nil || got != want {
				t.Errorf("Resolve(%q) = %q, %v; want %q", tt.host, got, err, want)
			}
		}
	}
}

func TestResolveSymlinks(t *testing.T) {
	f, _, root := newFS(t)
	at := func(p string) string { return filepath.Join(root, filepath.FromSlash(p)) }
	// An absolute target is a host path, so it lands inside the root, not on the container's /etc.
	symlink(t, "/srv/data", at("data"))
	symlink(t, "../srv/data", at("etc/rel"))
	symlink(t, "../../../../..", at("etc/climb"))
	symlink(t, "/", at("srv/top"))
	symlink(t, "/etc/loop2", at("etc/loop1"))
	symlink(t, "/etc/loop1", at("etc/loop2"))
	symlink(t, "/srv/top/../../etc/samba", at("etc/up"))

	tests := []struct {
		host, want string
		outside    bool
		fails      bool
	}{
		{host: "/data/a.txt", want: "srv/data/a.txt"},
		{host: "/etc/rel/a.txt", want: "srv/data/a.txt"},
		{host: "/srv/top/etc/fstab", want: "etc/fstab"},
		{host: "/etc/up/yard.conf", want: "etc/samba/yard.conf"},
		{host: "/etc/climb/etc/passwd", outside: true},
		{host: "/etc/loop1/x", fails: true},
	}
	for _, tt := range tests {
		got, err := f.Resolve(tt.host)
		switch {
		case tt.outside:
			if !errors.Is(err, ErrOutsideRoot) {
				t.Errorf("Resolve(%q) = %q, %v; want ErrOutsideRoot", tt.host, got, err)
			}
		case tt.fails:
			if err == nil {
				t.Errorf("Resolve(%q) = %q; want an error", tt.host, got)
			}
		default:
			if err != nil || got != at(tt.want) {
				t.Errorf("Resolve(%q) = %q, %v; want %q", tt.host, got, err, at(tt.want))
			}
		}
	}
}

func TestWriteThroughSymlinkStaysInRoot(t *testing.T) {
	f, _, root := newFS(t)
	outside := t.TempDir()
	symlink(t, "/srv/data", filepath.Join(root, "etc", "app.conf.d"))
	if err := f.WriteFile("system", "/etc/app.conf.d/x.conf", []byte("x\n"), 0o644, nil); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(root, "srv", "data", "x.conf")); err != nil || string(b) != "x\n" {
		t.Fatalf("written file: %q, %v", b, err)
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Fatal("something was written outside the root")
	}
}

func TestWriteFile(t *testing.T) {
	f, rec, root := newFS(t)
	const secretish = "password hash = $6$abc\n"
	if err := f.WriteFile("user:abc", "/etc/samba/yard.conf", []byte(secretish), 0o640, nil); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(root, "etc", "samba", "yard.conf")
	b, err := os.ReadFile(p)
	if err != nil || string(b) != secretish {
		t.Fatalf("file: %q, %v", b, err)
	}
	if runtime.GOOS != "windows" {
		if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o640 {
			t.Fatalf("mode %v", fi.Mode().Perm())
		}
	}
	// Replacing it leaves no temporary files behind.
	if err := f.WriteFile("user:abc", "/etc/samba/yard.conf", []byte("v2\n"), 0o640, nil); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(filepath.Dir(p))
	if len(entries) != 1 {
		t.Fatalf("directory holds %d entries, want only yard.conf", len(entries))
	}

	if len(rec.recs) != 2 {
		t.Fatalf("%d audit records, want 2", len(rec.recs))
	}
	r := rec.recs[0]
	if r.Actor != "user:abc" || r.Action != ActionWrite || r.Path != "/etc/samba/yard.conf" || len(r.Hash) != 12 || r.Err != "" {
		t.Fatalf("audit record %+v", r)
	}
	if strings.Contains(r.Hash, "password") || r.Hash == rec.recs[1].Hash {
		t.Fatalf("hash %q should be a short digest that changes with content", r.Hash)
	}

	// A write into a directory that doesn't exist fails, and the failure is audited.
	if err := f.WriteFile("system", "/missing/dir/file", []byte("x"), 0o644, nil); err == nil {
		t.Fatal("write into a missing directory succeeded")
	}
	if last := rec.recs[len(rec.recs)-1]; last.Err == "" || last.Path != "/missing/dir/file" {
		t.Fatalf("failed write audit %+v", last)
	}
	// A refused path is never written nor audited.
	n := len(rec.recs)
	if err := f.WriteFile("system", "/etc/../x", []byte("x"), 0o644, nil); !errors.Is(err, ErrOutsideRoot) {
		t.Fatalf("err %v", err)
	}
	if len(rec.recs) != n {
		t.Fatal("refused path was audited as a write")
	}
}

func TestSetBlock(t *testing.T) {
	f, rec, root := newFS(t)
	p := filepath.Join(root, "etc", "fstab")
	orig := fixture(t, "block/append.in")
	if err := os.WriteFile(p, orig, 0o644); err != nil {
		t.Fatal(err)
	}

	changed, err := f.SetBlock("user:abc", "/etc/fstab", fstabBody)
	if err != nil || !changed {
		t.Fatalf("SetBlock: %v, %v", changed, err)
	}
	if b, _ := os.ReadFile(p); string(b) != string(fixture(t, "block/append.want")) {
		t.Fatalf("fstab:\n%s", b)
	}
	if len(rec.recs) != 1 || rec.recs[0].Action != ActionBlock || rec.recs[0].Path != "/etc/fstab" {
		t.Fatalf("audit %+v", rec.recs)
	}

	// The same block again: no write, no audit.
	changed, err = f.SetBlock("user:abc", "/etc/fstab", fstabBody)
	if err != nil || changed || len(rec.recs) != 1 {
		t.Fatalf("second SetBlock: %v, %v, %d records", changed, err, len(rec.recs))
	}

	// Broken markers: an error, and the file keeps every byte.
	broken := fixture(t, "block/broken-two-blocks.in")
	if err := os.WriteFile(p, broken, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := f.SetBlock("user:abc", "/etc/fstab", fstabBody); !errors.Is(err, ErrBrokenBlock) {
		t.Fatalf("err %v", err)
	}
	if b, _ := os.ReadFile(p); string(b) != string(broken) || len(rec.recs) != 1 {
		t.Fatal("broken file was written or audited")
	}
}

func TestSetBlockCreatesMissingFile(t *testing.T) {
	f, _, root := newFS(t)
	changed, err := f.SetBlock("system", "/etc/new.conf", []string{"a"})
	if err != nil || !changed {
		t.Fatalf("%v, %v", changed, err)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "etc", "new.conf")); string(b) != "# BEGIN yard\na\n# END yard\n" {
		t.Fatalf("file %q", b)
	}
}

func TestEnsureLineKeepsMode(t *testing.T) {
	f, rec, root := newFS(t)
	p := filepath.Join(root, "etc", "samba", "smb.conf")
	if err := os.WriteFile(p, fixture(t, "line/smb.in"), 0o600); err != nil {
		t.Fatal(err)
	}
	changed, err := f.EnsureLine("system", "/etc/samba/smb.conf", "global", "include = /etc/samba/yard.conf")
	if err != nil || !changed {
		t.Fatalf("%v, %v", changed, err)
	}
	if b, _ := os.ReadFile(p); string(b) != string(fixture(t, "line/smb.want")) {
		t.Fatalf("smb.conf:\n%s", b)
	}
	if fi, _ := os.Stat(p); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode().Perm())
	}
	if len(rec.recs) != 1 || rec.recs[0].Action != ActionLine {
		t.Fatalf("audit %+v", rec.recs)
	}
	if _, err := f.EnsureLine("system", "/etc/samba/missing.conf", "global", "x = 1"); !errors.Is(err, ErrNoSection) {
		t.Fatalf("missing file: %v", err)
	}
}

func TestReadFile(t *testing.T) {
	f, _, root := newFS(t)
	if err := os.WriteFile(filepath.Join(root, "etc", "hostname"), []byte("orchard\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if b, err := f.ReadFile("/etc/hostname"); err != nil || string(b) != "orchard\n" {
		t.Fatalf("%q, %v", b, err)
	}
	if _, err := f.ReadFile("/etc/../../hostname"); !errors.Is(err, ErrOutsideRoot) {
		t.Fatalf("err %v", err)
	}
}
