// @file media_env_test.go
// @description The environment the recipe tests run in: a MediaEnv whose apps are the replay servers of testutil and whose files are a temporary host root.
package catalogue

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"yard/internal/hostfs"
)

// testEnv is a MediaEnv whose apps are the given servers. keys are what Yard "holds".
type testEnv struct {
	MediaEnv
	root   string
	events []string
}

func newTestEnv(t *testing.T, urls map[string]string, keys map[string]string) *testEnv {
	t.Helper()
	root := t.TempDir()
	fsys, err := hostfs.New(hostfs.Options{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	te := &testEnv{root: root}
	te.MediaEnv = MediaEnv{
		Client: &http.Client{},
		URL:    func(id string) string { return urls[id] },
		Key: func(id string) (string, error) {
			if k, ok := keys[id]; ok {
				return k, nil
			}
			return "", os.ErrNotExist
		},
		ConfigDir: func(id string) string { return "/srv/yard/apps/" + id + "/config" },
		Files:     fsys,
		Owner:     func() (hostfs.Owner, error) { return hostfs.Owner{UID: os.Getuid(), GID: os.Getgid()}, nil },
		Stop:      func(_ context.Context, id string) error { te.events = append(te.events, "stop "+id); return nil },
		Start:     func(_ context.Context, id string) error { te.events = append(te.events, "start "+id); return nil },
		Names:     func(id string) []string { return []string{id + ".local"} },
	}
	return te
}

func (te *testEnv) file(t *testing.T, hostPath string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(te.root, hostPath))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func inst(slug string) Instance {
	return Instance{Slug: slug, Actor: "user:test", User: "yard", Password: "Yard-Test-Pass1"}
}
