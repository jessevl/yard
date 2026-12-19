// @file api_test.go
// @description Endpoint tests for update state, check now, policy, start update, History and rollback against a temporary PocketBase app, with the access check on every route.
package updates

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/auth"
	"yard/internal/hostexec"
)

func apiUser(t *testing.T, app core.App, name, role string) string {
	t.Helper()
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	u := core.NewRecord(users)
	u.Set("linuxName", name)
	u.Set("role", role)
	u.SetPassword("a long password for " + name)
	if err := app.Save(u); err != nil {
		t.Fatal(err)
	}
	token, err := u.NewAuthToken()
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func (h *flowHarness) call(method, path, token, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", token)
	}
	return h.srv.Do(req)
}

func TestUpdateEndpointsNeedAnAdmin(t *testing.T) {
	h := newFlowHarness(t)
	shares := apiUser(t, h.app, "sam", auth.RoleMember)
	routes := []struct{ method, path, body string }{
		{"GET", "/api/yard/updates", ""},
		{"POST", "/api/yard/updates/check", ""},
		{"GET", "/api/yard/apps/immich/updates", ""},
		{"PUT", "/api/yard/apps/immich/update-policy", `{"policy":"off"}`},
		{"PUT", "/api/yard/apps/immich/skip-update", `{"skip":true}`},
		{"POST", "/api/yard/apps/immich/update", ""},
		{"GET", "/api/yard/apps/immich/history", ""},
		{"POST", "/api/yard/apps/immich/rollback", `{"version":"x"}`},
	}
	for _, r := range routes {
		if got := h.call(r.method, r.path, "", r.body).Code; got != http.StatusUnauthorized {
			t.Errorf("%s %s without sign-in = %d", r.method, r.path, got)
		}
		if got := h.call(r.method, r.path, shares, r.body).Code; got != http.StatusForbidden {
			t.Errorf("%s %s as shares = %d", r.method, r.path, got)
		}
	}
	if len(h.commands()) != 0 {
		t.Error("a refused request ran a command")
	}
}

func TestCheckNowAndState(t *testing.T) {
	h := newFlowHarness(t)
	admin := apiUser(t, h.app, "jelle", auth.RoleAdmin)
	h.rd.point("immich-app/immich-server:v1", digest("9"))
	h.rd.point("library/postgres:16", digest("b"))

	var out struct {
		Apps []State `json:"apps"`
	}
	res := h.call("POST", "/api/yard/updates/check", admin, `{"slug":"immich"}`)
	if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &out) != nil || len(out.Apps) != 1 || !out.Apps[0].Available {
		t.Fatalf("check one = %d %s", res.Code, res.Body)
	}
	if res := h.call("POST", "/api/yard/updates/check", admin, `{"slug":"nothing"}`); res.Code != http.StatusNotFound {
		t.Errorf("unknown app = %d", res.Code)
	}

	var all struct {
		Apps      []State `json:"apps"`
		Available int     `json:"available"`
	}
	if res := h.call("GET", "/api/yard/updates", admin, ""); res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &all) != nil || all.Available != 1 || len(all.Apps) != 1 {
		t.Fatalf("list = %d %s", res.Code, res.Body)
	}
	var one State
	if res := h.call("GET", "/api/yard/apps/immich/updates", admin, ""); res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &one) != nil || one.Slug != "immich" || len(one.Images) != 2 {
		t.Fatalf("get = %d %s", res.Code, res.Body)
	}
	// An app never checked still answers, with the default policy.
	if res := h.call("GET", "/api/yard/apps/untouched/updates", admin, ""); res.Code != 200 || !strings.Contains(res.Body.String(), `"policy":"ask"`) {
		t.Errorf("unchecked app = %d %s", res.Code, res.Body)
	}
}

func TestSetPolicy(t *testing.T) {
	h := newFlowHarness(t)
	addAppRecord(t, h.app, "immich")
	admin := apiUser(t, h.app, "jelle", auth.RoleAdmin)
	res := h.call("PUT", "/api/yard/apps/immich/update-policy", admin, `{"policy":"patch"}`)
	if res.Code != 200 || !strings.Contains(res.Body.String(), `"policy":"patch"`) {
		t.Fatalf("set = %d %s", res.Code, res.Body)
	}
	if st, _ := h.up.o.Checker.State("immich"); st.Policy != PolicyPatch {
		t.Errorf("stored = %+v", st)
	}
	if auditCount(t, h.app, "app.update_policy") != 1 {
		t.Error("the change was not audited")
	}
	if res := h.call("PUT", "/api/yard/apps/immich/update-policy", admin, `{"policy":"whenever"}`); res.Code != http.StatusBadRequest {
		t.Errorf("bad policy = %d", res.Code)
	}
	stored, _ := h.app.FindFirstRecordByData("apps", "slug", "immich")
	if stored.GetString("updatePolicy") != "patch" {
		t.Errorf("apps.updatePolicy = %q", stored.GetString("updatePolicy"))
	}
	if res := h.call("PUT", "/api/yard/apps/ghost/update-policy", admin, `{"policy":"off"}`); res.Code != http.StatusNotFound {
		t.Errorf("unknown app = %d", res.Code)
	}
}

func TestStartUpdateAndHistory(t *testing.T) {
	h := newFlowHarness(t)
	admin := apiUser(t, h.app, "jelle", auth.RoleAdmin)
	h.fake.On(ok(), "docker", h.base("pull")...)
	h.fake.On(ok(), "docker", h.base("up", "-d", "--wait", "--wait-timeout", "300")...)
	h.run.onRun = func(c hostexec.Cmd) {
		switch c.Args[len(c.Args)-1] {
		case "pull":
			h.pullNewServer()
		case "300":
			h.recreate(newServer)
		}
	}

	res := h.call("POST", "/api/yard/apps/immich/update", admin, "")
	var started struct {
		JobID string `json:"jobId"`
	}
	if res.Code != http.StatusAccepted || json.Unmarshal(res.Body.Bytes(), &started) != nil || started.JobID == "" {
		t.Fatalf("start = %d %s", res.Code, res.Body)
	}
	waitIdle(t, h)
	if res := h.call("POST", "/api/yard/apps/ghost/update", admin, ""); res.Code != http.StatusNotFound {
		t.Errorf("unknown app = %d", res.Code)
	}

	var hist []HistoryRecord
	res = h.call("GET", "/api/yard/apps/immich/history", admin, "")
	if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &hist) != nil || len(hist) != 1 {
		t.Fatalf("history = %d %s", res.Code, res.Body)
	}
	r := hist[0]
	if r.Result != "updated" || r.JobID != started.JobID || len(r.From) != 2 || len(r.To) != 2 || r.CreatedBy == "" {
		t.Errorf("record = %+v", r)
	}
	// The old server image is still on the box (untagged), so going back is offered.
	if !r.CanRollback {
		t.Error("canRollback should be true while the old images are present")
	}
	if res := h.call("GET", "/api/yard/apps/immich/history?limit=0", admin, ""); res.Code != http.StatusBadRequest {
		t.Errorf("bad limit = %d", res.Code)
	}
	if res := h.call("GET", "/api/yard/apps/other/history", admin, ""); res.Code != 200 || strings.TrimSpace(res.Body.String()) != "[]" {
		t.Errorf("empty history = %d %s", res.Code, res.Body)
	}
}

func TestRollbackEndpoint(t *testing.T) {
	h := newFlowHarness(t)
	admin := apiUser(t, h.app, "jelle", auth.RoleAdmin)
	if res := h.call("POST", "/api/yard/apps/immich/rollback", admin, `{}`); res.Code != http.StatusBadRequest {
		t.Errorf("no version = %d", res.Code)
	}
	if res := h.call("POST", "/api/yard/apps/immich/rollback", admin, `{"version":"nope"}`); res.Code != http.StatusNotFound {
		t.Errorf("unknown version = %d", res.Code)
	}
}

// An app Yard has no record of (a project that merely sits in the apps directory) keeps the default policy and cannot be given one.
func TestPolicyOfAnAppWithoutARecord(t *testing.T) {
	h := newFlowHarness(t)
	admin := apiUser(t, h.app, "jelle", auth.RoleAdmin)
	if res := h.call("PUT", "/api/yard/apps/immich/update-policy", admin, `{"policy":"off"}`); res.Code != http.StatusConflict {
		t.Errorf("set = %d %s", res.Code, res.Body)
	}
	if st, _ := h.up.o.Checker.State("immich"); st.Policy != PolicyAsk {
		t.Errorf("policy = %s", st.Policy)
	}
}

func TestSkipThisVersion(t *testing.T) {
	h := newFlowHarness(t)
	addAppRecord(t, h.app, "immich")
	admin := apiUser(t, h.app, "jelle", auth.RoleAdmin)
	h.rd.point("immich-app/immich-server:v1", digest("9"))
	h.rd.point("library/postgres:16", digest("b"))
	if st, err := h.up.o.Checker.CheckApp(context.Background(), "immich"); err != nil || !st.Available {
		t.Fatalf("first check = %+v, %v", st, err)
	}
	res := h.call("PUT", "/api/yard/apps/immich/skip-update", admin, `{"skip":true}`)
	var st State
	if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &st) != nil || st.Available {
		t.Fatalf("skip = %d %s", res.Code, res.Body)
	}
	skipped := 0
	for _, i := range st.Images {
		if i.SkippedVersion {
			skipped++
		}
	}
	if skipped == 0 || auditCount(t, h.app, "app.update_skip") != 1 {
		t.Errorf("skipped images = %d, audits = %d", skipped, auditCount(t, h.app, "app.update_skip"))
	}
	// The next check keeps skipping the same digest.
	if st, err := h.up.o.Checker.CheckApp(context.Background(), "immich"); err != nil || st.Available {
		t.Errorf("recheck offered a skipped version: %+v, %v", st, err)
	}
	// A newer digest appears: offered again.
	h.rd.point("immich-app/immich-server:v1", digest("8"))
	h.rd.point("library/postgres:16", digest("c"))
	if st, err := h.up.o.Checker.CheckApp(context.Background(), "immich"); err != nil || !st.Available {
		t.Errorf("a newer version was not offered: %+v, %v", st, err)
	}
	// Skip, then undo.
	h.call("PUT", "/api/yard/apps/immich/skip-update", admin, `{"skip":true}`)
	res = h.call("PUT", "/api/yard/apps/immich/skip-update", admin, `{"skip":false}`)
	if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &st) != nil || !st.Available {
		t.Fatalf("undo = %d %s", res.Code, res.Body)
	}
	if res := h.call("PUT", "/api/yard/apps/ghost/skip-update", admin, `{"skip":true}`); res.Code != http.StatusConflict {
		t.Errorf("no record = %d", res.Code)
	}
}

func TestMajorUpdateRequest(t *testing.T) {
	h := newFlowHarness(t)
	admin := apiUser(t, h.app, "jelle", auth.RoleAdmin)
	versionBox(t, h, fileOld, minorMove())
	// {"major": true} with no newer major is a conflict, and starts nothing.
	rec, _ := h.up.o.Checker.record("immich")
	rec.Set("images", []ImageStatus{{Service: "server", Image: oldTag, Available: true, Target: "1.2.0", Newer: Newer{Minor: "1.2.0"}}})
	_ = h.app.Save(rec)
	if res := h.call("POST", "/api/yard/apps/immich/update", admin, `{"major":true}`); res.Code != http.StatusConflict {
		t.Errorf("major without a major = %d %s", res.Code, res.Body)
	}
	if res := h.call("POST", "/api/yard/apps/immich/update", admin, `{"major":`); res.Code != http.StatusBadRequest {
		t.Errorf("bad body = %d", res.Code)
	}
	if n := countJobs(t, h.app); n != 0 {
		t.Errorf("jobs = %d", n)
	}
}
