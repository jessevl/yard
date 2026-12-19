// @file browse_test.go
// @description Tests of GET /api/yard/moves/browse: child folders with entry counts, refusals of `..` and links out of the disk, unmounted disks, and the admin gate.
package moves_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"yard/internal/moves"
)

func (r *rig) browse(disk, path string) (*httptest.ResponseRecorder, moves.Listing) {
	rec := r.do(http.MethodGet, "/api/yard/moves/browse?disk="+url.QueryEscape(disk)+"&path="+url.QueryEscape(path), "")
	var l moves.Listing
	_ = json.Unmarshal(rec.Body.Bytes(), &l)
	return rec, l
}

func TestBrowseListsChildFoldersWithCounts(t *testing.T) {
	r := newRig(t)
	r.mkfiles("/mnt/usb", map[string]string{"Photos/a.jpg": "a", "Photos/b/c.jpg": "c", "docs/x.txt": "x", "loose.txt": "l", "lost+found/y": "y"})
	rec, l := r.browse("USB1", "")
	if rec.Code != http.StatusOK || len(l.Folders) != 2 || l.Folders[0].Name != "docs" || l.Folders[0].Entries != 1 || l.Folders[1].Name != "Photos" || l.Folders[1].Entries != 2 {
		t.Fatalf("browse = %d %s", rec.Code, rec.Body)
	}
	if _, l := r.browse("USB1", "Photos"); len(l.Folders) != 1 || l.Folders[0].Name != "b" || l.Path != "Photos" {
		t.Errorf("sub = %+v", l)
	}
}

func TestBrowseRefusesWhatLeavesTheDisk(t *testing.T) {
	r := newRig(t)
	r.mkfiles("/mnt/usb", map[string]string{"Photos/a.jpg": "a"})
	r.mkfiles("/mnt/data1", map[string]string{"secret/x": "x"})
	if err := os.Symlink("/mnt/data1", filepath.Join(r.root, "mnt/usb/out")); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"..", "Photos/../..", "../data1", "out/secret"} {
		if rec, _ := r.browse("USB1", p); rec.Code != http.StatusBadRequest {
			t.Errorf("path %q: %d %s", p, rec.Code, rec.Body)
		}
	}
	if _, l := r.browse("USB1", ""); len(l.Folders) != 1 {
		t.Errorf("a link to another disk is listed: %+v", l.Folders)
	}
	if rec, _ := r.browse("NOPE", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("unknown disk: %d", rec.Code)
	}
	if rec, _ := r.browse("USB1", "missing"); rec.Code != http.StatusNotFound {
		t.Errorf("missing folder: %d", rec.Code)
	}
	r.setMounted("USB1", false)
	if rec, _ := r.browse("USB1", ""); rec.Code != http.StatusConflict {
		t.Errorf("unmounted: %d", rec.Code)
	}
}

func TestBrowseNeedsAnAdmin(t *testing.T) {
	r := newRig(t)
	req := httptest.NewRequest(http.MethodGet, "/api/yard/moves/browse?disk=USB1", nil)
	if rec := r.srv.Do(req); rec.Code != http.StatusUnauthorized {
		t.Errorf("no token: %d", rec.Code)
	}
}
