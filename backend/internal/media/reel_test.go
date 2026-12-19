// @file reel_test.go
// @description SABnzbd and Reel in either install order: Reel's categories in SABnzbd, SABnzbd's address and key handed to a Reel that came first, the same /data in both containers (the check names a difference and the job points the apps at one folder), and no new SABnzbd key while Reel holds the old one.
package media

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const reelWithout = "services:\n  reel:\n    image: ghcr.io/jessevl/reel:0.1.0\n    environment:\n      PUID: 1000\n    volumes:\n      - type: bind\n        source: %s\n        target: /data\n        bind:\n          create_host_path: false\n"

func reelAt(src string) string { return strings.Replace(reelWithout, "%s", src, 1) }

func (h *harness) appFile(t *testing.T, slug, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(h.root, "srv", "yard", "apps", slug, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestSABnzbdGetsReelsCategories(t *testing.T) {
	h := newHarness(t)
	h.setup(t, "sabnzbd")
	h.sab.mu.Lock()
	defer h.sab.mu.Unlock()
	if len(h.sab.cats) != 2 || h.sab.cats["reel-series"] != "reel-series" || h.sab.cats["reel-films"] != "reel-films" {
		t.Errorf("categories = %v", h.sab.cats)
	}
	ini, _ := os.ReadFile(filepath.Join(h.root, "srv", "yard", "apps", "sabnzbd", "config", "sabnzbd.ini"))
	if !strings.Contains(string(ini), "complete_dir = /data/usenet/complete") {
		t.Errorf("sabnzbd.ini:\n%s", ini)
	}
}

// Reel first: its compose file has no SABnzbd lines. Setting SABnzbd up afterwards gives it the address and the key
// and uses Reel's tree, so both mount the same /data.
func TestReelFirstThenSABnzbd(t *testing.T) {
	h := newHarness(t)
	h.installPlain(t, "reel", reelAt("/mnt/data/media-stack"))
	h.setup(t, "sabnzbd")
	reel := h.appFile(t, "reel", "compose.yml")
	if !strings.Contains(reel, "REEL_SABNZBD_URL: ${REEL_SABNZBD_URL}") || !strings.Contains(reel, "REEL_SABNZBD_API_KEY: ${REEL_SABNZBD_API_KEY}") {
		t.Errorf("reel's compose file:\n%s", reel)
	}
	env := h.appFile(t, "reel", ".env")
	if !strings.Contains(env, "REEL_SABNZBD_URL=http://sabnzbd:8080") || !strings.Contains(env, "REEL_SABNZBD_API_KEY="+sabKey) {
		t.Errorf("reel's .env:\n%s", env)
	}
	if !strings.Contains(h.appFile(t, "sabnzbd", "compose.yml"), "source: /mnt/data/media-stack") {
		t.Error("SABnzbd does not mount Reel's tree")
	}
	if chk := h.svc.FolderCheck(); chk.Problem != "" || len(chk.Uses) != 2 {
		t.Errorf("check = %+v", chk)
	}
	// A second setup leaves Reel alone (it has the lines already).
	before := h.appFile(t, "reel", "compose.yml")
	h.setup(t, "sabnzbd")
	if h.appFile(t, "reel", "compose.yml") != before {
		t.Error("the second setup changed Reel's compose file")
	}
	h.leaks(t, sabKey)
}

// SABnzbd first: Reel's install gets the address and key from Join (join_test.go), so nothing is left to hand over.
func TestFoldersThatDifferAreNamedAndMatched(t *testing.T) {
	h := newHarness(t)
	h.setup(t, "sabnzbd")
	h.installPlain(t, "reel", reelAt("/mnt/other/media-stack"))
	chk := h.svc.FolderCheck()
	if !strings.Contains(chk.Problem, "SABnzbd uses /mnt/data/media-stack") || !strings.Contains(chk.Problem, "Reel uses /mnt/other/media-stack") || !strings.Contains(chk.Problem, "copied") {
		t.Errorf("problem = %q", chk.Problem)
	}
	if res := h.do("GET", "/api/yard/media/sabnzbd", h.admin, nil); !strings.Contains(res.Body.String(), "Use one folder for both") {
		t.Errorf("the detail does not carry the check: %s", res.Body)
	}
	h.jobOK(t, h.do("POST", "/api/yard/media/folders/match", h.admin, nil), 202)
	if !strings.Contains(h.appFile(t, "sabnzbd", "compose.yml"), "source: /mnt/other/media-stack") {
		t.Error("SABnzbd was not pointed at Reel's folder")
	}
	if h.svc.FolderCheck().Problem != "" {
		t.Error("the apps still differ")
	}
	if res := h.do("POST", "/api/yard/media/folders/match", h.admin, nil); res.Code != 400 {
		t.Errorf("matching what already matches = %d", res.Code)
	}
}

func TestNoNewSABnzbdKeyWhileReelHoldsTheOldOne(t *testing.T) {
	h := newHarness(t)
	h.setup(t, "sabnzbd")
	h.installPlain(t, "reel", reelAt("/mnt/data/media-stack"))
	res := h.do("POST", "/api/yard/media/sabnzbd/key/rotate", h.admin, nil)
	if res.Code != 400 || !strings.Contains(res.Body.String(), "Reel holds SABnzbd's key") {
		t.Errorf("rotate = %d %s", res.Code, res.Body)
	}
}
