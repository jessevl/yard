// @file filesonly_test.go
// @description Tests that an app-files move carries only the files binds (the yard.files label) and never state: ./data stays, a state folder named on purpose is refused, and an app with no files folder says so.
package moves_test

import (
	"net/http"
	"strings"
	"testing"
)

func TestAppFilesMoveLeavesStateBehind(t *testing.T) {
	r := stateRig(t)
	// State and files both sit on the system disk here; only the files bind is offered for data2.
	r.apps.mu.Lock()
	r.apps.compose = strings.Replace(stateCompose, "/mnt/data1/apps/immich/library", "/srv/yard/apps/immich/library", 1)
	r.apps.mu.Unlock()
	r.mkfiles("/srv/yard/apps/immich/library", map[string]string{"photo.jpg": "p"})
	m, rec := r.plan(`{"kind":"app-files","app":"immich","destDisk":"DATA2"}`)
	if rec.Code != http.StatusOK || !m.Plan.OK {
		t.Fatalf("plan: %d %s", rec.Code, rec.Body)
	}
	if len(m.Sources) != 1 || m.Sources[0] != "/srv/yard/apps/immich/library" {
		t.Errorf("sources = %v, want only the files folder (./data stays)", m.Sources)
	}
	_, rec = r.plan(`{"kind":"app-files","app":"immich","sources":["/srv/yard/apps/immich/data"],"destDisk":"DATA2"}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "app data") {
		t.Errorf("naming the state folder: %d %s", rec.Code, rec.Body)
	}
}

// Without a yard.files label Yard cannot tell state from files, so a folder the person picks moves as asked.
func TestAppFilesMoveOfAnUnlabelledAppTakesTheFolderThePersonPicks(t *testing.T) {
	r := newRig(t)
	r.apps.mu.Lock()
	r.apps.compose = "services:\n  web:\n    image: example/web:1\n    volumes:\n      - /mnt/data1/apps/immich/library:/data\n"
	r.apps.mu.Unlock()
	r.mkfiles("/mnt/data1/apps/immich/library", map[string]string{"photo.jpg": "p"})
	m, rec := r.plan(`{"kind":"app-files","app":"immich","sources":["/mnt/data1/apps/immich/library"],"destDisk":"DATA2"}`)
	if rec.Code != http.StatusOK || len(m.Sources) != 1 {
		t.Fatalf("plan: %d %s", rec.Code, rec.Body)
	}
}

func TestAppFilesMoveWithNoFilesFolderSaysSo(t *testing.T) {
	r := newRig(t)
	r.apps.mu.Lock()
	r.apps.compose = "services:\n  web:\n    image: example/web:1\n    volumes:\n      - /srv/yard/apps/immich/data:/data\n"
	r.apps.mu.Unlock()
	_, rec := r.plan(`{"kind":"app-files","app":"immich","destDisk":"DATA2"}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "no separate files folder") {
		t.Errorf("no files bind: %d %s", rec.Code, rec.Body)
	}
}
