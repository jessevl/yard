// @file yearly_test.go
// @description Endpoint tests of the box's year against a temporary PocketBase app: records of every source across two years, a stub for the days-up count, the year filter, the 400s and the non-admin refusals.
package yearly

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/types"

	"yard/internal/testutil"
)

type fakeDays struct {
	got  [2]time.Time
	days int
}

func (f *fakeDays) Days(_ context.Context, scope, series string, from, to time.Time, _ *time.Location) (int, error) {
	f.got = [2]time.Time{from, to}
	if scope != "host" || series != "cpu" {
		return 0, nil
	}
	return f.days, nil
}

func at(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 12, 0, 0, 0, time.Local)
}

func seed(t *testing.T, app core.App, collection string, created time.Time, fields map[string]any) {
	t.Helper()
	col, err := app.FindCollectionByNameOrId(collection)
	if err != nil {
		t.Fatal(err)
	}
	r := core.NewRecord(col)
	for k, v := range fields {
		r.Set(k, v)
	}
	if err := app.Save(r); err != nil {
		t.Fatalf("seed %s: %v", collection, err)
	}
	if !created.IsZero() {
		// The create hook stamps "now" on autodate fields, so the age is written straight into the row.
		d, _ := types.ParseDateTime(created.UTC())
		if _, err := app.DB().NewQuery("UPDATE " + collection + " SET created = {:c} WHERE id = {:id}").Bind(dbx.Params{"c": d.String(), "id": r.Id}).Execute(); err != nil {
			t.Fatal(err)
		}
	}
}

func user(t *testing.T, app core.App, name, role string) string {
	t.Helper()
	col, _ := app.FindCollectionByNameOrId("users")
	u := core.NewRecord(col)
	u.Set("linuxName", name)
	u.Set("role", role)
	u.SetPassword("a long password for " + name)
	if err := app.Save(u); err != nil {
		t.Fatal(err)
	}
	tok, err := u.NewAuthToken()
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func TestYearCountsEverySourceAndFiltersByYear(t *testing.T) {
	days := &fakeDays{days: 361}
	var admin, shares string
	now := at(2026, time.November, 1)
	srv := testutil.NewServer(t, func(app *tests.TestApp) {
		app.OnServe().BindFunc(func(se *core.ServeEvent) error {
			routes(app, days, func() time.Time { return now }, se.Router)
			return se.Next()
		})
	})
	app := srv.App
	admin, shares = user(t, app, "jelle", "admin"), user(t, app, "sam", "member")

	for _, y := range []int{2025, 2026} {
		n := 1
		if y == 2026 {
			n = 2
		}
		for i := 0; i < n; i++ {
			seed(t, app, "audit", at(y, time.March, 1+i), map[string]any{"actor": "jelle", "action": "host.power", "target": "restart"})
		}
		seed(t, app, "audit", at(y, time.April, 1), map[string]any{"actor": "jelle", "action": "host.power", "target": "shutdown"})
		seed(t, app, "audit", at(y, time.April, 2), map[string]any{"actor": "jelle", "action": "apps.restart", "target": "restart"})
		for i := 0; i < 3*n; i++ {
			seed(t, app, "app_versions", at(y, time.May, 1+i), map[string]any{"slug": "immich", "kind": "update", "result": "updated"})
		}
		seed(t, app, "app_versions", at(y, time.May, 20), map[string]any{"slug": "immich", "kind": "rollback", "result": "restored"})
		seed(t, app, "app_versions", at(y, time.May, 21), map[string]any{"slug": "immich", "kind": "update", "result": "failed"})
		for i := 0; i < n; i++ {
			seed(t, app, "jobs", at(y, time.June, 1+i), map[string]any{"kind": "host.updates.install", "status": "succeeded"})
		}
		seed(t, app, "jobs", at(y, time.June, 20), map[string]any{"kind": "host.updates.install", "status": "failed"})
		seed(t, app, "jobs", at(y, time.June, 21), map[string]any{"kind": "host.updates.check", "status": "succeeded"})
		for i := 0; i < 4*n; i++ {
			status := "succeeded"
			if i == 1 {
				status = "warning"
			}
			seed(t, app, "backup_runs", time.Time{}, map[string]any{"job": "j", "destination": "d", "status": status, "finishedAt": at(y, time.July, 1+i).UTC()})
		}
		seed(t, app, "backup_runs", time.Time{}, map[string]any{"job": "j", "destination": "d", "status": "failed", "finishedAt": at(y, time.July, 25).UTC()})
		seed(t, app, "backup_runs", time.Time{}, map[string]any{"job": "j", "destination": "d", "status": "running"})
	}
	for i, slug := range []string{"immich", "paperless", "drift"} {
		created := at(2025, time.January, 5)
		if i > 0 {
			created = at(2026, time.February, i)
		}
		seed(t, app, "apps", created, map[string]any{"name": slug, "slug": slug, "source": "compose", "state": "deployed", "project": slug})
	}

	get := func(path, token string) (*httptest.ResponseRecorder, BoxYear) {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		if token != "" {
			req.Header.Set("Authorization", token)
		}
		rec := srv.Do(req)
		var out BoxYear
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec, out
	}

	rec, y := get("/api/yard/year", admin)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var want BoxYear
	want.Year, want.DaysUp, want.Restarts = 2026, 361, 2
	want.Updates.Apps, want.Updates.Host = 6, 2
	want.Backups.OK, want.Backups.Failed = 8, 1
	want.Apps.Total, want.Apps.Added = 3, 2
	if y != want {
		t.Errorf("2026 = %+v\nwant   %+v", y, want)
	}
	if !days.got[0].Equal(time.Date(2026, 1, 1, 0, 0, 0, 0, time.Local)) || !days.got[1].Equal(time.Date(2027, 1, 1, 0, 0, 0, 0, time.Local)) {
		t.Errorf("days range = %v", days.got)
	}

	_, y = get("/api/yard/year?year=2025", admin)
	want = BoxYear{Year: 2025, DaysUp: 361}
	want.Restarts = 1
	want.Updates.Apps, want.Updates.Host = 3, 1
	want.Backups.OK, want.Backups.Failed = 4, 1
	want.Apps.Total, want.Apps.Added = 3, 1
	if y != want {
		t.Errorf("2025 = %+v\nwant   %+v", y, want)
	}

	for _, bad := range []string{"abc", "2019", "2027", "-1", "20x6"} {
		if rec, _ := get("/api/yard/year?year="+bad, admin); rec.Code != http.StatusBadRequest {
			t.Errorf("year=%s: %d", bad, rec.Code)
		}
	}
	if rec, _ := get("/api/yard/year", ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("without a token: %d", rec.Code)
	}
	if rec, _ := get("/api/yard/year", shares); rec.Code != http.StatusForbidden {
		t.Errorf("as shares: %d", rec.Code)
	}
}
