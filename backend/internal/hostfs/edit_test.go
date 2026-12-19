// @file edit_test.go
// @description Table tests for the pure edits against fixtures in testdata: Yard's block in fstab and the include line in smb.conf, byte for byte.
package hostfs

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

var fstabBody = []string{
	"UUID=3f6c2a1e-8d4b-4c1a-9f7e-2b5d8c0a1e44 /srv/yard/disks/data ext4 defaults,nofail 0 2",
	"UUID=a91b7e30-55c2-4f0d-b1d8-6e2f4c9a7b13 /srv/yard/disks/backup xfs defaults,nofail 0 2",
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestReplaceBlock(t *testing.T) {
	tests := []struct {
		name    string
		wantErr error
	}{
		{name: "append"},
		{name: "replace"},
		{name: "crlf"},
		{name: "end-at-eof"},
		{name: "no-final-newline"},
		{name: "broken-end-first", wantErr: ErrBrokenBlock},
		{name: "broken-no-end", wantErr: ErrBrokenBlock},
		{name: "broken-two-blocks", wantErr: ErrBrokenBlock},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := fixture(t, "block/"+tt.name+".in")
			got, err := ReplaceBlock(in, fstabBody)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) || got != nil {
					t.Fatalf("got %q, %v; want error %v", got, err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if want := fixture(t, "block/"+tt.name+".want"); string(got) != string(want) {
				t.Fatalf("got\n%q\nwant\n%q", got, want)
			}
			// Applying the same block again changes nothing.
			again, err := ReplaceBlock(got, fstabBody)
			if err != nil || string(again) != string(got) {
				t.Fatalf("second pass changed the file: %q, %v", again, err)
			}
		})
	}
}

func TestReplaceBlockEmptyFile(t *testing.T) {
	got, err := ReplaceBlock(nil, []string{"a"})
	if err != nil || string(got) != "# BEGIN yard\na\n# END yard\n" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestReplaceBlockRefusesBadBody(t *testing.T) {
	for _, body := range [][]string{{"a\nb"}, {"x\r"}, {"# END yard"}, {"  # BEGIN yard "}} {
		if _, err := ReplaceBlock([]byte("x\n"), body); err == nil {
			t.Errorf("body %q accepted", body)
		}
	}
}

func TestEnsureLine(t *testing.T) {
	const include = "include = /etc/samba/yard.conf"
	tests := []struct {
		name      string
		section   string
		unchanged bool
		wantErr   error
	}{
		{name: "smb", section: "global"},
		{name: "smb-crlf", section: "global"},
		{name: "smb-no-final-newline", section: "global"},
		{name: "smb-other-section", section: "global"},
		{name: "smb-present", section: "global", unchanged: true},
		{name: "smb-no-global", section: "global", wantErr: ErrNoSection},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := fixture(t, "line/"+tt.name+".in")
			got, err := EnsureLine(in, tt.section, include)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("err %v, want %v", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			want := in
			if !tt.unchanged {
				want = fixture(t, "line/"+tt.name+".want")
			}
			if string(got) != string(want) {
				t.Fatalf("got\n%q\nwant\n%q", got, want)
			}
			again, err := EnsureLine(got, tt.section, include)
			if err != nil || string(again) != string(got) {
				t.Fatalf("second pass changed the file: %q, %v", again, err)
			}
		})
	}
}

func TestEnsureLineWithoutSection(t *testing.T) {
	tests := []struct{ in, want string }{
		{"", "x = 1\n"},
		{"a\r\nb", "a\r\nb\r\nx = 1\r\n"},
		{"a\n  x = 1  \n", "a\n  x = 1  \n"},
	}
	for _, tt := range tests {
		got, err := EnsureLine([]byte(tt.in), "", "x = 1")
		if err != nil || string(got) != tt.want {
			t.Errorf("EnsureLine(%q) = %q, %v; want %q", tt.in, got, err, tt.want)
		}
	}
	for _, bad := range []string{"", "  ", "a\nb", "# END yard"} {
		if _, err := EnsureLine([]byte("a\n"), "", bad); err == nil {
			t.Errorf("line %q accepted", bad)
		}
	}
}
