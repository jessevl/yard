// @file fakestorage_test.go
// @description The example box starts with the disks and folders, with the storage endpoints behind the admin check.
package server

import (
	"net/http"
	"testing"

	"yard/internal/config"
)

func TestExampleBoxHasDisksAndFolders(t *testing.T) {
	s := newTestServer(t, config.Config{}, testFrontend)
	roles := map[string]string{}
	recs, err := s.App.FindAllRecords("disks")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range recs {
		roles[r.GetString("name")] = r.GetString("role")
	}
	if len(recs) != 3 || roles["data1"] != "data" || roles["data2"] != "data" || roles["backup-usb"] != "backup" {
		t.Fatalf("disks = %v", roles)
	}
	if n, _ := s.App.CountRecords("folders"); n != 8 {
		t.Errorf("%d folders, want 8", n)
	}
	for _, p := range []string{"/api/yard/disks", "/api/yard/folders", "/api/yard/storage/usage", "/api/yard/storage/map"} {
		if rec := s.Get(p); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s without a token: %d", p, rec.Code)
		}
	}
}
