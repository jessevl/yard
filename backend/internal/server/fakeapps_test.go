// @file fakeapps_test.go
// @description The example box starts with an apps record for every managed example project, so update policies can be kept.
package server

import (
	"errors"
	"ganigeorgiev.com/pocketbase/dbx"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"yard/internal/config"
	"yard/internal/updates"
)

func TestExampleBoxAppsHaveRecordsAndKeepAnUpdatePolicy(t *testing.T) {
	s := newTestServer(t, config.Config{}, testFrontend)
	recs, err := s.App.FindAllRecords("apps")
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]string{}
	for _, r := range recs {
		names[r.GetString("slug")] = r.GetString("name")
		if r.GetString("state") != "deployed" || r.GetString("project") != r.GetString("slug") {
			t.Errorf("record %v", r.FieldsData())
		}
	}
	if len(recs) != 9 || names["homeassistant"] != "Home Assistant" || names["uptime-kuma"] != "Uptime Kuma" {
		t.Fatalf("records = %v", names)
	}

	c := updates.NewChecker(s.App, nil, nil, nil)
	if err := c.SetPolicy("immich", updates.PolicyPatch); err != nil {
		t.Errorf("example app policy: %v", err)
	}
	if err := c.SetPolicy("portainer", updates.PolicyOff); !errors.Is(err, updates.ErrNoRecord) {
		t.Errorf("unmanaged app policy: %v", err)
	}
}

func TestExampleBoxAppsHaveComposeFilesAndOnePastUpdate(t *testing.T) {
	root := t.TempDir()
	s := newTestServer(t, config.Config{DataRoot: root}, testFrontend)
	for _, slug := range []string{"immich", "drift", "jellyfin", "paperless"} {
		b, err := os.ReadFile(filepath.Join(root, "fakehost-root", "srv", "yard", "apps", slug, "compose.yml"))
		if err != nil || !strings.Contains(string(b), "services:") {
			t.Errorf("%s compose file: %v", slug, err)
		}
	}
	recs, err := s.App.FindAllRecords("app_versions", dbx.HashExp{"slug": "drift"})
	if err != nil || len(recs) != 1 || recs[0].GetString("result") != "updated" {
		t.Fatalf("history = %v, %v", recs, err)
	}
	if other, _ := s.App.FindAllRecords("app_versions", dbx.NewExp("slug != 'drift'")); len(other) != 0 {
		t.Errorf("unexpected history of other apps: %d", len(other))
	}
}
