// @file guard_test.go
// @description Restoring an app whose data disk is not mounted answers 409 naming the disk and starts no job.
package backups

import (
	"net/http"
	"strings"
	"testing"
)

func TestRestoreAppAnswers409WhileADiskIsMissing(t *testing.T) {
	h := newHarness(t)
	admin := h.admin()
	h.addApp("immich")
	res := h.call("POST", "/api/yard/backups/destinations", admin, `{"name":"Local","kind":"local","config":{"path":"/mnt/usb1/backups"}}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("destination = %d %s", res.Code, res.Body)
	}
	var d Destination
	decode(t, res.Body.Bytes(), &d)

	h.svc.o.DiskGuard = func(paths []string) []string {
		for _, p := range paths {
			if strings.HasPrefix(p, "/mnt/data/") {
				return []string{"data1"}
			}
		}
		return nil
	}
	before, _ := h.app.FindAllRecords("jobs")
	res = h.call("POST", "/api/yard/backups/restore/app", admin, `{"destination":"`+d.ID+`","snapshot":"abc","app":"immich","confirm":"immich"}`)
	if res.Code != http.StatusConflict || !strings.Contains(res.Body.String(), "Disk data1 is not ready. Connect it, then try again.") {
		t.Fatalf("restore = %d %s", res.Code, res.Body)
	}
	if after, _ := h.app.FindAllRecords("jobs"); len(after) != len(before) {
		t.Error("a job was started")
	}
}

// A file restore in place, or into a folder, on a disk that is not mounted is refused before a job starts: it would be
// written into the empty mount point on the system disk.
func TestRestoreFilesAnswers409WhileADiskIsMissing(t *testing.T) {
	h := newHarness(t)
	admin := h.admin()
	res := h.call("POST", "/api/yard/backups/destinations", admin, `{"name":"Local","kind":"local","config":{"path":"/mnt/usb1/backups"}}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("destination = %d %s", res.Code, res.Body)
	}
	var d Destination
	decode(t, res.Body.Bytes(), &d)
	h.svc.o.DiskGuard = func(paths []string) []string {
		for _, p := range paths {
			if strings.HasPrefix(p, "/mnt/data/") {
				return []string{"data1"}
			}
		}
		return nil
	}
	before, _ := h.app.FindAllRecords("jobs")
	for name, body := range map[string]string{
		"in place":    `{"destination":"` + d.ID + `","snapshot":"abc","paths":["/mnt/data/docs/a.txt"],"confirm":"overwrite"}`,
		"into folder": `{"destination":"` + d.ID + `","snapshot":"abc","paths":["/mnt/other/a.txt"],"target":"/mnt/data/restored"}`,
	} {
		res = h.call("POST", "/api/yard/backups/restore/files", admin, body)
		if res.Code != http.StatusConflict || !strings.Contains(res.Body.String(), "Disk data1 is not ready.") {
			t.Errorf("%s: restore = %d %s", name, res.Code, res.Body)
		}
	}
	if after, _ := h.app.FindAllRecords("jobs"); len(after) != len(before) {
		t.Error("a job was started")
	}
	// A folder on a disk that is there is not held up.
	res = h.call("POST", "/api/yard/backups/restore/files", admin, `{"destination":"`+d.ID+`","snapshot":"abc","paths":["/mnt/other/a.txt"],"target":"/mnt/other/restored"}`)
	if res.Code == http.StatusConflict {
		t.Errorf("a present disk was refused: %s", res.Body)
	}
}
