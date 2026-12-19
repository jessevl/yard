// @file service_test.go
// @description The storage map endpoint against a temporary PocketBase app: it needs an admin, and answers the documented shape built from the sources.
package storagemap_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"

	"yard/internal/auth"
	"yard/internal/storagemap"
	"yard/internal/testutil"
)

func TestEndpoint(t *testing.T) {
	now := time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)
	night := time.Date(2026, 11, 8, 3, 0, 0, 0, time.UTC)
	ten := uint64(10e9)
	svc := storagemap.New(storagemap.Sources{
		Now: func() time.Time { return now },
		Disks: func() []storagemap.Disk {
			return []storagemap.Disk{{Serial: "vda", Name: "system", Role: "system", Use: []string{"apps"}, Mount: "/", Size: 64e9, Used: 20e9, HasUsage: true, Attached: true, Mounted: true}}
		},
		Usage: func(context.Context) ([]storagemap.Folder, []storagemap.App, error) {
			return nil, []storagemap.App{{Slug: "drift", Name: "Drift", Places: []storagemap.Place{{Path: "/srv/yard/apps/drift/data", Bytes: &ten}}}}, nil
		},
		Shares: func(context.Context) ([]storagemap.Share, error) { return nil, nil },
		Backups: func(context.Context) ([]storagemap.Cover, []storagemap.Job, error) {
			return []storagemap.Cover{{Kind: "app", Ref: "drift", JobIDs: []string{"j1"}, Covered: true}},
				[]storagemap.Job{{ID: "j1", Name: "Daily", LastSuccess: &night}}, nil
		},
	})
	var app *tests.TestApp
	srv := testutil.NewServer(t, func(a *tests.TestApp) {
		app = a
		a.OnServe().BindFunc(func(se *core.ServeEvent) error {
			svc.Routes(se.Router)
			return se.Next()
		})
	})
	if rec := srv.Get("/api/yard/storage/map"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("without a token: %d", rec.Code)
	}
	users, _ := app.FindCollectionByNameOrId("users")
	u := core.NewRecord(users)
	u.Set("linuxName", "jelle")
	u.Set("role", auth.RoleAdmin)
	u.SetPassword("a long password for jelle")
	if err := app.Save(u); err != nil {
		t.Fatal(err)
	}
	token, _ := u.NewAuthToken()
	req := httptest.NewRequest(http.MethodGet, "/api/yard/storage/map", nil)
	req.Header.Set("Authorization", token)
	rec := srv.Do(req)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin: %d %s", rec.Code, rec.Body)
	}
	var m storagemap.Map
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	if len(m.Disks) != 1 || len(m.Disks[0].Parts) != 2 || m.Disks[0].Free != 44e9 {
		t.Fatalf("disks: %+v", m.Disks)
	}
	p := m.Disks[0].Parts
	if p[0].Kind != "app" || p[0].Ref != "drift" || p[0].Backup.State != "covered" || p[1].Kind != "other" || p[1].Label != "Ubuntu, Docker and other files" {
		t.Errorf("parts: %+v", p)
	}
	if m.Summary.Sentence != "Everything that matters is backed up." || m.Summary.Worst != "covered" {
		t.Errorf("summary: %+v", m.Summary)
	}
}
