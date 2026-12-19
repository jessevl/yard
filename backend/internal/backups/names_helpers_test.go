// @file names_helpers_test.go
// @description Test setup for restore by name: an app with the `yard.backup.index` label, a destination whose fake restic holds a snapshot with real index samples and their blobs, and a host files root to restore into.
package backups

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"yard/internal/docker"
	"yard/internal/hostfs"
)

const (
	driftData    = "/mnt/data1/apps/drift/data"
	driftStorage = "/host" + driftData + "/storage"
)

// addIndexedApp makes an app "drift" whose container carries the label and has its data folder bind-mounted.
func (h *harness) addIndexedApp(label string) {
	h.t.Helper()
	labels := map[string]string{docker.LabelProject: "drift", docker.LabelService: "drift"}
	if label != "" {
		labels[LabelIndex] = label
	}
	h.eng.containers = append(h.eng.containers, docker.Container{ID: "drift-1", Names: []string{"/drift-1"}, Image: "ghcr.io/jessevl/drift:1", State: "running", Labels: labels})
	d := docker.ContainerDetails{ID: "drift-1", Name: "/drift-1", Mounts: []docker.Mount{{Type: "bind", Source: driftData, Destination: "/app/pb_data"}}}
	d.Config.Image, d.Config.Labels = "ghcr.io/jessevl/drift:1", labels
	h.eng.details["drift-1"] = d
}

var blobRe = regexp.MustCompile(`blobs/[0-9a-f]{2}/[0-9a-f]{2,64}`)

// blobBytes is what the fake repository holds for a blob: not the real bytes (the real run uses those), but different for every blob.
func blobBytes(blob string) []byte { return []byte("bytes of " + blob) }

// indexedSnapshot makes a destination with one snapshot tagged app:drift that holds the given index files (name to
// content) and a blob for every blob they name. It returns the destination and the snapshot id.
func (h *harness) indexedSnapshot(indexes map[string][]byte) (dest, snap string) {
	h.t.Helper()
	dest = h.localDest("local", "/mnt/b")
	var loc string
	for l := range h.fr.repos {
		loc = l
	}
	files := map[string][]byte{}
	for name, b := range indexes {
		files[driftStorage+"/index/"+name] = b
		for _, m := range blobRe.FindAllString(string(b), -1) {
			files[driftStorage+"/"+m] = blobBytes(m)
		}
	}
	files[driftStorage+"/index/README.txt"] = []byte("readme")
	files[driftStorage+"/index/ash2684wmhzmo6v.tsv.attrs"] = []byte("{}")
	files["/host"+driftData+"/data.db"] = []byte("sqlite")
	h.fr.SeedFiles(loc, files)
	h.fr.repos[loc].snaps = append(h.fr.repos[loc].snaps, fakeSnap{ID: strings.Repeat("ab", 32), Time: h.now(), Paths: []string{"/host" + driftData}, Tags: []string{"app:drift", "job:j1"}})
	return dest, strings.Repeat("ab", 32)
}

func sampleBytes(t *testing.T, name string) []byte { return fixture(t, path.Join("names", name)) }

// withHostFS gives the service a host files root in a temp folder and returns it.
func (h *harness) withHostFS() string {
	h.t.Helper()
	root := h.t.TempDir()
	fs, err := hostfs.New(hostfs.Options{Root: root})
	if err != nil {
		h.t.Fatal(err)
	}
	h.svc.o.HostFS = fs
	return root
}

// tree lists every file and folder below dir as relative paths ("a/", "a/b.txt").
func tree(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || p == dir {
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		if d.IsDir() {
			rel += "/"
		}
		out = append(out, rel)
		return nil
	})
	return out
}
