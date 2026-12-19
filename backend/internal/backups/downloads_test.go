// @file downloads_test.go
// @description Tests of the one-time download links: an admin asks, the link streams once without a header,
// runs out after two minutes, a folder comes as a zip without a length, and names downloads go the same way.
package backups

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestDownloadLinkIsForAdminsWorksOnceAndRunsOut(t *testing.T) {
	h := newHarness(t)
	dest := h.localDest("local", "/mnt/b")
	j, _ := h.svc.CreateJob(JobInput{Name: "J", Destinations: []string{dest}, Schedule: Schedule{Kind: "daily", Time: "02:00"}, Sources: Sources{Folders: []string{"/mnt/data/docs"}}})
	job, _ := h.svc.StartRun("t", j.ID, TriggerManual, nil)
	h.wait(job)
	pts, _ := h.svc.RestorePoints(context.Background(), "t", dest, "")
	body := func(p string) string {
		b, _ := json.Marshal(DownloadRequest{Destination: dest, Snapshot: pts[0].ID, Path: p})
		return string(b)
	}
	if res := h.call("POST", "/api/yard/backups/downloads", h.token("member"), body("/mnt/data/docs/readme.txt")); res.Code != http.StatusForbidden {
		t.Errorf("member = %d", res.Code)
	}
	if res := h.call("POST", "/api/yard/backups/downloads", "", body("/mnt/data/docs/readme.txt")); res.Code != http.StatusUnauthorized {
		t.Errorf("no one = %d", res.Code)
	}
	admin := h.admin()
	res := h.call("POST", "/api/yard/backups/downloads", admin, body("/mnt/data/docs/readme.txt"))
	var d DownloadTicket
	decode(t, res.Body.Bytes(), &d)
	if res.Code != http.StatusOK || d.Name != "readme.txt" || d.Size != 2048 || d.Folder || !strings.HasPrefix(d.URL, "/api/yard/backups/downloads/") || len(d.URL) < 60 {
		t.Fatalf("prepare %d %s", res.Code, res.Body)
	}
	if a, _ := h.app.FindAllRecords("audit"); !hasAudit(a, "backups.download") {
		t.Error("not audited")
	}
	// The browser opens the link without a header.
	res = h.call("GET", d.URL, "", "")
	if res.Code != http.StatusOK || !strings.Contains(res.Header().Get("Content-Disposition"), "readme.txt") || res.Header().Get("Content-Length") != "2048" ||
		res.Header().Get("Cache-Control") != "no-store" || !strings.Contains(res.Body.String(), "restored from /host/mnt/data/docs/readme.txt") {
		t.Fatalf("open %d %q %q", res.Code, res.Header(), res.Body)
	}
	if res := h.call("GET", d.URL, "", ""); res.Code != http.StatusNotFound || !strings.Contains(res.Body.String(), "used already") {
		t.Errorf("second use = %d %s", res.Code, res.Body)
	}
	if res := h.call("GET", "/api/yard/backups/downloads/made-up", "", ""); res.Code != http.StatusNotFound {
		t.Errorf("made up = %d", res.Code)
	}

	// A folder is a zip, with no length (it is known only at the end).
	res = h.call("POST", "/api/yard/backups/downloads", admin, body("/mnt/data/docs/documents"))
	decode(t, res.Body.Bytes(), &d)
	if !d.Folder || d.Name != "documents.zip" || d.Size != 0 {
		t.Fatalf("folder %s", res.Body)
	}
	res = h.call("GET", d.URL, "", "")
	if res.Code != http.StatusOK || res.Header().Get("Content-Type") != "application/zip" || res.Header().Get("Content-Length") != "" || !strings.HasPrefix(res.Body.String(), "PK") {
		t.Fatalf("folder open %d %q", res.Code, res.Header())
	}

	// A link runs out after two minutes.
	res = h.call("POST", "/api/yard/backups/downloads", admin, body("/mnt/data/docs/readme.txt"))
	decode(t, res.Body.Bytes(), &d)
	h.advance(DownloadTTL + time.Second)
	if res := h.call("GET", d.URL, "", ""); res.Code != http.StatusNotFound {
		t.Errorf("after two minutes = %d", res.Code)
	}

	if res := h.call("POST", "/api/yard/backups/downloads", admin, body("/mnt/data/docs/nothing")); res.Code != http.StatusNotFound {
		t.Errorf("missing = %d %s", res.Code, res.Body)
	}
	if res := h.call("POST", "/api/yard/backups/downloads", admin, body("../etc")); res.Code != http.StatusBadRequest {
		t.Errorf("relative = %d %s", res.Code, res.Body)
	}
}

func TestDownloadLinkByName(t *testing.T) {
	h := newHarness(t)
	h.addIndexedApp("/app/pb_data/storage/index")
	dest, snap := h.indexedSnapshot(driftIndexes(t))
	admin := h.admin()
	req := func(p string) string {
		b, _ := json.Marshal(DownloadRequest{Destination: dest, Snapshot: snap, Names: true, Workspace: "ash2684wmhzmo6v", Path: p})
		return string(b)
	}
	res := h.call("POST", "/api/yard/backups/downloads", admin, req("Docs/Café menu.txt"))
	var d DownloadTicket
	decode(t, res.Body.Bytes(), &d)
	if res.Code != http.StatusOK || d.Name != "Café menu.txt" || d.Folder {
		t.Fatalf("prepare %d %s", res.Code, res.Body)
	}
	res = h.call("GET", d.URL, "", "")
	if res.Code != http.StatusOK || !strings.Contains(res.Header().Get("Content-Disposition"), "Caf%C3%A9%20menu.txt") || res.Header().Get("Content-Length") != "" || !strings.HasPrefix(res.Body.String(), "bytes of blobs/f4/") {
		t.Fatalf("open %d %q %q", res.Code, res.Header(), res.Body)
	}
	res = h.call("POST", "/api/yard/backups/downloads", admin, req("Docs"))
	decode(t, res.Body.Bytes(), &d)
	if res = h.call("GET", d.URL, "", ""); res.Code != http.StatusOK || !d.Folder || d.Name != "Docs.zip" || res.Header().Get("Content-Type") != "application/zip" {
		t.Errorf("zip %d %q", res.Code, res.Header())
	}
}
