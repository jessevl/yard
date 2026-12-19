// @file join_test.go
// @description Join, the media stack as Reel sees it: a first join makes the tree, the folder record and the network as a setup does; later joins take the tree in use (a Reel install counts as one); SABnzbd's address and key come only when Yard installed SABnzbd; a refusal reaches the suite as a suite.Problem.
package media

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"yard/internal/deploy"
	"yard/internal/suite"
)

// installPlain records an app with this compose file, as Yard's deploy does, and waits for its job.
func (h *harness) installPlain(t *testing.T, slug, text string) {
	t.Helper()
	res, err := h.dep.Create(context.Background(), "jelle", "", deploy.CreateRequest{Name: slug, Slug: slug, Compose: text})
	if err != nil {
		t.Fatalf("create %s: %v", slug, err)
	}
	h.await(t, res.JobID)
}

func TestJoinMakesTheTreeAndTheNetworkOnce(t *testing.T) {
	h := newHarness(t)
	if h.svc.Root() != "" {
		t.Fatalf("root before anything = %q", h.svc.Root())
	}
	j, err := h.svc.Join(context.Background(), "jelle", "")
	if err != nil {
		t.Fatal(err)
	}
	if j.Root != "/mnt/data/media-stack" || j.UID != os.Getuid() || j.GID != os.Getgid() || j.SABnzbdURL != "" || j.SABnzbdKey != "" {
		t.Errorf("join = %+v", j)
	}
	if len(h.eng.nets) != 1 || h.eng.nets[0] != "yard-media" {
		t.Errorf("networks made = %v", h.eng.nets)
	}
	if len(h.fol.calls) != 1 || h.fol.calls[0].Name != "Media stack" || h.fol.calls[0].Path != "media-stack" {
		t.Errorf("folder calls = %+v", h.fol.calls)
	}
	for _, d := range []string{"usenet/complete/reel-series", "media/movies"} {
		if fi, err := os.Stat(filepath.Join(h.root, "mnt", "data", "media-stack", d)); err != nil || !fi.IsDir() {
			t.Errorf("%s was not made: %v", d, err)
		}
	}

	// Once Reel mounts a tree, that tree is the one in use: for the next join and for the media setup.
	h.installPlain(t, "reel", "services:\n  reel:\n    image: ghcr.io/jessevl/reel:0.1.0\n    volumes:\n      - type: bind\n        source: /mnt/data/other-tree\n        target: /data\n        bind:\n          create_host_path: false\n")
	if h.svc.Root() != "/mnt/data/other-tree" {
		t.Errorf("root with Reel installed = %q", h.svc.Root())
	}
	j, err = h.svc.Join(context.Background(), "jelle", "")
	if err != nil || j.Root != "/mnt/data/other-tree" {
		t.Errorf("second join = %+v %v", j, err)
	}
	if len(h.fol.calls) != 1 {
		t.Errorf("a second folder was made: %+v", h.fol.calls)
	}
}

func TestJoinHandsOverSABnzbdOnlyWhenYardInstalledIt(t *testing.T) {
	h := newHarness(t)
	// A key without an installed SABnzbd (it was removed) is not handed over.
	if err := h.svc.saveKey("sabnzbd", "0000000000000000000000000sabkey1"); err != nil {
		t.Fatal(err)
	}
	if j, err := h.svc.Join(context.Background(), "jelle", ""); err != nil || j.SABnzbdURL != "" || j.SABnzbdKey != "" {
		t.Errorf("without SABnzbd = %+v %v", j, err)
	}
	h.installPlain(t, "sabnzbd", "services:\n  sabnzbd:\n    image: lscr.io/linuxserver/sabnzbd:5.1.3-ls278\n")
	j, err := h.svc.Join(context.Background(), "jelle", "")
	if err != nil {
		t.Fatal(err)
	}
	if j.SABnzbdURL != "http://sabnzbd:8080" || j.SABnzbdKey != "0000000000000000000000000sabkey1" {
		t.Errorf("with SABnzbd = %q %q", j.SABnzbdURL, j.SABnzbdKey)
	}
}

func TestJoinRefusalIsASuiteProblem(t *testing.T) {
	h := newHarness(t)
	_, err := h.svc.Join(context.Background(), "jelle", "NOPE")
	var p *suite.Problem
	if !errors.As(err, &p) || p.Message != "That disk is not known to Yard." {
		t.Errorf("err = %v", err)
	}
	if len(h.eng.nets) != 0 || len(h.fol.calls) != 0 {
		t.Errorf("a refused join changed something: %v %+v", h.eng.nets, h.fol.calls)
	}
}
