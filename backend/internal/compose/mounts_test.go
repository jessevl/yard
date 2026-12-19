// @file mounts_test.go
// @description Golden tests for AddMounts: comments and order stay, a second run changes nothing, a changed source replaces the old one.
package compose

import (
	"flag"
	"os"
	"path/filepath"
	"testing"
)

var updateMounts = flag.Bool("update-mounts", false, "rewrite the mounts .golden files")

func TestAddMountsGolden(t *testing.T) {
	cases := []struct {
		name, file string
		mounts     []Mount
	}{
		{"comments", "testdata/mounts-comments.yml", []Mount{
			{Service: "app", Target: "/app/pb_data/storage", Source: "/mnt/data/apps/app/storage"},
			{Service: "app", Target: "/app/pb_data/mail", Source: "/mnt/data/apps/app/mail"},
			{Service: "worker", Target: "/w", Source: "/mnt/data/apps/app/w"},
		}},
		{"drift", "../suite/files/drift.yml", []Mount{{Service: "drift", Target: "/app/pb_data/storage", Source: "/mnt/data/apps/drift/storage"}}},
		{"harbour", "../suite/files/harbour.yml", []Mount{{Service: "harbour", Target: "/app/pb_data/mailcache", Source: "/mnt/data/apps/harbour/mailcache"}}},
		{"lighthouse", "../suite/files/lighthouse.yml", []Mount{{Service: "lighthouse", Target: "/data/books", Source: "/mnt/data/apps/lighthouse/books"}}},
		// Reel's ${MEDIA_ROOT}:/data becomes the guarded bind of the media tree.
		{"reel", "../suite/files/reel.yml", []Mount{{Service: "reel", Target: "/data", Source: "/mnt/data/media-stack"}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in, err := os.ReadFile(c.file)
			if err != nil {
				t.Fatal(err)
			}
			out, err := AddMounts(string(in), c.mounts)
			if err != nil {
				t.Fatal(err)
			}
			g := filepath.Join("testdata", "mounts-"+c.name+".golden")
			if *updateMounts {
				if err := os.WriteFile(g, []byte(out), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(g)
			if err != nil {
				t.Fatalf("%v (run with -update-mounts)", err)
			}
			if out != string(want) {
				t.Errorf("differs from %s:\n%s", g, out)
			}
			// Idempotent, and the result is still a valid, analysable file.
			again, err := AddMounts(out, c.mounts)
			if err != nil || again != out {
				t.Errorf("second run changed the text (err %v):\n%s", err, again)
			}
			if a := Analyze(t.Context(), out, Options{}); !a.Valid {
				t.Errorf("result is not valid: %+v", a.Errors)
			}
			// A different source replaces, never duplicates.
			m2 := append([]Mount(nil), c.mounts...)
			m2[0].Source = "/mnt/other/apps/x/y"
			moved, err := AddMounts(out, m2)
			if err != nil {
				t.Fatal(err)
			}
			if got, old := countOf(moved, m2[0].Source), countOf(moved, c.mounts[0].Source); got != 1 || old != 0 {
				t.Errorf("replace: new source %d times, old %d times:\n%s", got, old, moved)
			}
		})
	}
}

func countOf(s, sub string) int {
	n := 0
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			n++
		}
	}
	return n
}

func TestAddMountsRefuses(t *testing.T) {
	flow := "services:\n  a:\n    image: x:1\n    volumes: [\"./d:/d\"]\n"
	if _, err := AddMounts(flow, []Mount{{Service: "a", Target: "/x", Source: "/mnt/x"}}); err == nil {
		t.Error("flow-style volumes should be refused")
	}
	if _, err := AddMounts("services:\n  a:\n    image: x:1\n", []Mount{{Service: "b", Target: "/x", Source: "/mnt/x"}}); err == nil {
		t.Error("unknown service should be refused")
	}
	if _, err := AddMounts("services:\n  a:\n    image: x:1\n", []Mount{{Service: "a", Target: "/x", Source: "/mnt/x y: z"}}); err == nil {
		t.Error("unsafe path should be refused")
	}
	quoted := "services:\n  a:\n    image: x:1\n    volumes:\n      - \"./d:/x\"\n"
	if _, err := AddMounts(quoted, []Mount{{Service: "a", Target: "/x", Source: "/mnt/x"}}); err == nil {
		t.Error("a quoted short entry for the target should be refused")
	}
}
