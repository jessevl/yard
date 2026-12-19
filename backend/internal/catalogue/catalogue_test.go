// @file catalogue_test.go
// @description Tests of the catalogue: the suite apps are its first entries with their files and floors, GET /api/yard/prebuilt maps app states to the five the page shows and answers admins only, the media section is empty, and the suite recipe delegates to the suite service.
package catalogue

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"

	"yard/internal/apps"
	"yard/internal/auth"
	"yard/internal/suite"
	"yard/internal/testutil"
)

type fakeApps struct{ list apps.List }

func (f fakeApps) List(context.Context) (apps.List, error) { return f.list, nil }

type fakePlacer struct{}

func (fakePlacer) PlacementOf(id string) suite.Placement {
	p := suite.Placement{State: &suite.Disk{Serial: "S1", Name: "system"}}
	if id == "drift" {
		p.Files = &suite.Disk{Serial: "S2", Name: "data1"}
	}
	return p
}

type fakeOps struct{ calls []string }

func (f *fakeOps) RefreshClaim(actor, ip, id string) (string, error) {
	f.calls = append(f.calls, "claim:"+id+":"+actor)
	return "j1", nil
}
func (f *fakeOps) ResetPassword(actor, ip, id, pw string) (string, error) {
	f.calls = append(f.calls, "reset:"+id+":"+pw)
	return "j2", nil
}
func (f *fakeOps) SetDBAdmin(actor, ip, id string, on bool) (string, error) {
	f.calls = append(f.calls, "dbadmin:"+id)
	return "j3", nil
}

func newServer(t *testing.T, l apps.List) (*testutil.Server, string, string) {
	t.Helper()
	entries, err := SuiteEntries(&fakeOps{})
	if err != nil {
		t.Fatal(err)
	}
	srv := testutil.NewServer(t, func(app *tests.TestApp) {
		app.OnServe().BindFunc(func(se *core.ServeEvent) error {
			New(entries, fakeApps{l}, fakePlacer{}).Routes(se.Router)
			return se.Next()
		})
	})
	users, err := srv.App.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	tok := func(name, role string) string {
		u := core.NewRecord(users)
		u.Set("linuxName", name)
		u.Set("role", role)
		u.SetPassword("a long password for " + name)
		if err := srv.App.Save(u); err != nil {
			t.Fatal(err)
		}
		s, err := u.NewAuthToken()
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	return srv, tok("jelle", auth.RoleAdmin), tok("sam", auth.RoleMember)
}

func get(srv *testutil.Server, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/api/yard/prebuilt", nil)
	if token != "" {
		req.Header.Set("Authorization", token)
	}
	return srv.Do(req)
}

func TestSuiteAppsAreTheFirstEntries(t *testing.T) {
	entries, err := SuiteEntries(nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 4 {
		t.Fatalf("entries = %d", len(entries))
	}
	byID := map[string]Entry{}
	for _, e := range entries {
		byID[e.ID] = e
		if e.Section != SectionYard || len(e.Compose) == 0 || e.Floor == "" || e.Recipe == nil || e.InstallPath != "/api/yard/suite/"+e.ID+"/install" {
			t.Errorf("entry %s: %+v", e.ID, e)
		}
	}
	want := map[string][]string{"drift": {"/app/pb_data/storage"}, "harbour": {"/app/pb_data/mailcache"}, "lighthouse": {"/data/books"}, "reel": {"/data"}}
	for id, files := range want {
		if !reflect.DeepEqual(byID[id].Files, files) {
			t.Errorf("%s files = %v, want %v", id, byID[id].Files, files)
		}
	}
}

func TestListStatesVersionAndPlacement(t *testing.T) {
	srv, admin, _ := newServer(t, apps.List{Apps: []apps.App{
		{Slug: "harbour", Managed: true, State: apps.Waiting, WaitingFor: []string{"data1"}, Version: "0.1.4"},
		{Slug: "drift", Managed: true, State: apps.Running, Version: "0.1.9"},
		{Slug: "lighthouse", Managed: true, State: apps.Unhealthy},
		{Slug: "other", Managed: true, State: apps.Running},
	}})
	res := get(srv, admin)
	if res.Code != http.StatusOK {
		t.Fatalf("status %d: %s", res.Code, res.Body)
	}
	var out struct {
		Entries []View `json:"entries"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	got := map[string]View{}
	for _, v := range out.Entries {
		got[v.ID] = v
	}
	if len(got) != 4 || got["reel"].State != StateNotInstalled {
		t.Fatalf("entries = %+v", out.Entries)
	}
	if got["harbour"].State != StateWaiting || !reflect.DeepEqual(got["harbour"].WaitingFor, []string{"data1"}) || got["harbour"].Version != "0.1.4" {
		t.Errorf("harbour = %+v", got["harbour"])
	}
	if got["drift"].State != StateRunning || got["drift"].Placement.Files == nil || got["drift"].Placement.Files.Name != "data1" || got["drift"].Placement.State.Name != "system" {
		t.Errorf("drift = %+v", got["drift"])
	}
	if got["lighthouse"].State != StateAttention {
		t.Errorf("lighthouse = %+v", got["lighthouse"])
	}
	if got["lighthouse"].Section != SectionYard || got["lighthouse"].Minimum == "" {
		t.Errorf("lighthouse = %+v", got["lighthouse"])
	}
}

func TestNotInstalledAndInstallingStates(t *testing.T) {
	srv, admin, _ := newServer(t, apps.List{Apps: []apps.App{{Slug: "drift", Managed: true, State: apps.Deploying}}})
	var out struct {
		Entries []View `json:"entries"`
	}
	if err := json.Unmarshal(get(srv, admin).Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	for _, v := range out.Entries {
		want := StateNotInstalled
		if v.ID == "drift" {
			want = StateInstalling
		}
		if v.State != want || v.Version != "latest" {
			t.Errorf("%s = %s %s, want %s", v.ID, v.State, v.Version, want)
		}
	}
}

func TestMediaSectionIsEmptyForNow(t *testing.T) {
	srv, admin, _ := newServer(t, apps.List{})
	var out struct {
		Entries []View `json:"entries"`
	}
	if err := json.Unmarshal(get(srv, admin).Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	for _, v := range out.Entries {
		if v.Section == SectionMedia {
			t.Errorf("media entry %s in the Yard section", v.ID)
		}
	}
}

func TestOnlyAnAdminReadsIt(t *testing.T) {
	srv, _, other := newServer(t, apps.List{})
	if c := get(srv, "").Code; c != http.StatusUnauthorized && c != http.StatusForbidden {
		t.Errorf("anonymous = %d", c)
	}
	if c := get(srv, other).Code; c != http.StatusForbidden {
		t.Errorf("non-admin = %d", c)
	}
}

func TestSuiteRecipeDelegatesToTheSuite(t *testing.T) {
	ops := &fakeOps{}
	entries, err := SuiteEntries(ops)
	if err != nil {
		t.Fatal(err)
	}
	inst := Instance{Slug: "drift", Actor: "user:jelle"}
	r := entries[1].Recipe
	if err := r.Prepare(context.Background(), inst); err != nil {
		t.Error(err)
	}
	if err := r.Configure(context.Background(), inst); err != nil {
		t.Error(err)
	}
	if err := r.ResetPassword(context.Background(), inst, "", "a new password"); err != nil {
		t.Error(err)
	}
	if err := r.(suiteRecipe).SetDBAdmin(context.Background(), inst, true); err != nil {
		t.Error(err)
	}
	want := []string{"claim:drift:user:jelle", "reset:drift:a new password", "dbadmin:drift"}
	if !reflect.DeepEqual(ops.calls, want) {
		t.Errorf("calls = %v, want %v", ops.calls, want)
	}
}
