// @file dbadmin_test.go
// @description Tests of the "Database admin" switch: the exact compose and .env before and after, in both directions, for Harbour, Drift and Lighthouse; the recreate command; the audit entry; the list fields; and the endpoint's rules (401, 403, 404, 400); every bundled app has the switch since Lighthouse moved to PocketBase, so the 422 for an app without one has no bundled case.
package suite

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

func setDBAdmin(h *harness, id, token string, enabled bool) (int, string) {
	res := h.do("POST", "/api/yard/suite/"+id+"/db-admin", token, map[string]any{"enabled": enabled})
	return res.Code, res.Body.String()
}

// dbAdminState reads the app's two list fields.
func dbAdminState(t *testing.T, h *harness, id string) (available, on bool) {
	t.Helper()
	var out struct {
		Apps []struct {
			ID               string `json:"id"`
			DBAdminAvailable bool   `json:"dbAdminAvailable"`
			DBAdmin          bool   `json:"dbAdmin"`
		} `json:"apps"`
	}
	if err := json.Unmarshal(h.do("GET", "/api/yard/suite", h.admin, nil).Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	for _, a := range out.Apps {
		if a.ID == id {
			return a.DBAdminAvailable, a.DBAdmin
		}
	}
	t.Fatalf("%s is not listed", id)
	return false, false
}

func TestDBAdminSwitchesOnAndOffForTheAppsOnPocketBase(t *testing.T) {
	for _, id := range []string{"harbour", "drift", "lighthouse"} {
		t.Run(id, func(t *testing.T) {
			app := newFakeApp(t, okAnswer)
			h := newHarness(t, map[string]int{id: app.port()})
			h.installApp(t, id)
			a, _ := Find(id)
			name := a.Prefix + "_ALLOW_ADMIN_UI"
			beforeCompose, err := h.dep.ComposeText(id)
			if err != nil {
				t.Fatal(err)
			}
			beforeEnv := h.envOf(t, id)
			if strings.Contains(beforeCompose, name) || strings.Contains(beforeEnv, name) {
				t.Fatal("the switch starts on")
			}
			if avail, on := dbAdminState(t, h, id); !avail || on {
				t.Errorf("before: available %v on %v", avail, on)
			}

			code, body := setDBAdmin(h, id, h.ownerToken(t), true)
			if code != http.StatusAccepted {
				t.Fatalf("on = %d: %s", code, body)
			}
			if job := h.await(t, jobIDOf(t, body)); job.GetString("kind") != JobDBAdmin || job.GetString("status") != "succeeded" {
				t.Fatalf("job %s %s: %s", job.GetString("kind"), job.GetString("status"), job.GetString("error"))
			}
			wantCompose := withEnvLine(beforeCompose, name)
			if got, _ := h.dep.ComposeText(id); got != wantCompose || !strings.Contains(got, "      "+name+": ${"+name+"}\n") {
				t.Errorf("compose after on:\n%s", got)
			}
			if rest := strings.Replace(h.envOf(t, id), name+"=true\n", "", 1); rest != beforeEnv || !strings.Contains(h.envOf(t, id), name+"=true\n") {
				t.Errorf(".env after on:\n%s\nwas:\n%s", h.envOf(t, id), beforeEnv)
			}
			if avail, on := dbAdminState(t, h, id); !avail || !on {
				t.Errorf("after on: available %v on %v", avail, on)
			}
			ups := h.upsBy[id]
			last := ups[len(ups)-1]
			if !strings.Contains(last.Env, name+"=true") || !strings.Contains(last.Compose, name+": ${"+name+"}") {
				t.Error("the recreate did not carry the switch")
			}
			assertRecreate(t, h, id)

			code, body = setDBAdmin(h, id, h.ownerToken(t), false)
			if code != http.StatusAccepted {
				t.Fatalf("off = %d: %s", code, body)
			}
			if job := h.await(t, jobIDOf(t, body)); job.GetString("status") != "succeeded" {
				t.Fatalf("off job %s: %s", job.GetString("status"), job.GetString("error"))
			}
			if got, _ := h.dep.ComposeText(id); got != beforeCompose {
				t.Errorf("compose after off differs from before:\n%s", got)
			}
			if got := h.envOf(t, id); got != beforeEnv {
				t.Errorf(".env after off:\n%s\nwant:\n%s", got, beforeEnv)
			}
			if _, on := dbAdminState(t, h, id); on {
				t.Error("still on after off")
			}
			assertRecreate(t, h, id)

			recs, err := h.srv.App.FindRecordsByFilter("audit", "action = 'suite.db-admin'", "created", 0, 0)
			if err != nil || len(recs) != 2 {
				t.Fatalf("audit %v %v", recs, err)
			}
			for i, want := range []bool{true, false} {
				var detail map[string]any
				if err := json.Unmarshal([]byte(recs[i].GetString("detail")), &detail); err != nil {
					t.Fatal(err)
				}
				if recs[i].GetString("target") != "app:"+id || detail["app"] != id || detail["enabled"] != want {
					t.Errorf("audit %d: %s %v", i, recs[i].GetString("target"), detail)
				}
			}
		})
	}
}

// assertRecreate checks that the newest docker call was `compose up -d --wait --remove-orphans` for the app's own
// project and directory.
func assertRecreate(t *testing.T, h *harness, id string) {
	t.Helper()
	calls := h.exec.Calls()
	c := calls[len(calls)-1]
	if c.Name != "docker" || len(c.Args) < 5 || c.Args[0] != "compose" || c.Args[1] != "-p" || c.Args[3] != "--project-directory" || filepath.Base(c.Args[4]) != id {
		t.Fatalf("last call %s %v", c.Name, c.Args)
	}
	if tail := c.Args[len(c.Args)-4:]; !slices.Equal(tail, []string{"up", "-d", "--wait", "--remove-orphans"}) {
		t.Errorf("recreate argv ends %v", tail)
	}
}

func TestDBAdminEndpointRules(t *testing.T) {
	app := newFakeApp(t, okAnswer)
	h := newHarness(t, map[string]int{"harbour": app.port()})
	if code, _ := setDBAdmin(h, "harbour", "", true); code != 401 {
		t.Errorf("no session = %d", code)
	}
	if code, _ := setDBAdmin(h, "harbour", h.other, true); code != 403 {
		t.Errorf("shares account = %d", code)
	}
	if code, _ := setDBAdmin(h, "nextcloud", h.ownerToken(t), true); code != 404 {
		t.Errorf("unknown app = %d", code)
	}
	owner := h.ownerToken(t)
	if code, _ := setDBAdmin(h, "harbour", owner, true); code != 404 {
		t.Errorf("not installed = %d", code)
	}
	h.installApp(t, "harbour")
	if code, _ := setDBAdmin(h, "harbour", h.admin, true); code != 403 {
		t.Errorf("an admin who is not the owner = %d, want 403", code)
	}
	if res := h.do("POST", "/api/yard/suite/harbour/db-admin", owner, map[string]any{}); res.Code != 400 {
		t.Errorf("no enabled = %d", res.Code)
	}
	if recs, _ := h.srv.App.FindRecordsByFilter("audit", "action = 'suite.db-admin'", "", 0, 0); len(recs) != 0 {
		t.Errorf("refused requests were audited: %d", len(recs))
	}
}

func TestDashboardAppsAreTheOnesOnPocketBase(t *testing.T) {
	if got := DashboardApps(); !slices.Equal(got, []string{"harbour", "drift", "lighthouse", "reel"}) {
		t.Errorf("DashboardApps = %v", got)
	}
}

// newDBAdminFake is an app that answers the suite's dbadmin routes and records what Yard sent.
func newDBAdminFake(t *testing.T) (*httptest.Server, *[]suiteReq, *sync.Mutex) {
	var mu sync.Mutex
	var reqs []suiteReq
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/setup/claim" {
			okAnswer(0, w, r)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		reqs = append(reqs, suiteReq{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization"), body})
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/suite/dbadmin" && r.Method == "PUT":
			_, _ = w.Write([]byte(`{"email":"dbadmin@drift.yard.local"}`))
		case r.URL.Path == "/api/suite/dbadmin" && r.Method == "DELETE":
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &reqs, &mu
}

func TestDBAdminLoginPushesANewPasswordOnceAndStoresNone(t *testing.T) {
	srv, reqs, mu := newDBAdminFake(t)
	u, _ := url.Parse(srv.URL)
	_, p, _ := net.SplitHostPort(u.Host)
	port, _ := strconv.Atoi(p)
	h := newHarness(t, map[string]int{"drift": port})
	withYard(h, "https://orchard.local")
	installAt(t, h, "drift", "")
	h.svc.Flush()
	owner := h.ownerToken(t)
	login := func(tok string) (int, map[string]any, string) {
		res := h.do("POST", "/api/yard/suite/drift/db-admin/login", tok, nil)
		var out map[string]any
		_ = json.Unmarshal(res.Body.Bytes(), &out)
		return res.Code, out, res.Body.String()
	}
	if code, _, _ := login(""); code != 401 {
		t.Errorf("no session = %d", code)
	}
	if code, _, _ := login(h.other); code != 403 {
		t.Errorf("a member = %d", code)
	}
	if code, _, _ := login(h.admin); code != 403 {
		t.Errorf("an admin who is not the owner = %d", code)
	}
	if code, _, _ := login(owner); code != http.StatusConflict {
		t.Errorf("with the switch off = %d, want 409", code)
	}
	if code, body := setDBAdmin(h, "drift", owner, true); code != http.StatusAccepted {
		t.Fatalf("on = %d: %s", code, body)
	} else if job := h.await(t, jobIDOf(t, body)); job.GetString("status") != "succeeded" {
		t.Fatalf("on job: %s", job.GetString("error"))
	}
	code, out, raw := login(owner)
	pw, _ := out["password"].(string)
	if code != 200 || out["email"] != "dbadmin@drift.yard.local" || len(pw) < 24 {
		t.Fatalf("login = %d %s", code, raw)
	}
	_, out2, _ := login(owner)
	if out2["password"] == pw {
		t.Error("two logins gave the same password")
	}
	mu.Lock()
	var puts []suiteReq
	for _, r := range *reqs {
		if r.Path == "/api/suite/dbadmin" && r.Method == "PUT" {
			puts = append(puts, r)
		}
	}
	mu.Unlock()
	if len(puts) != 2 || puts[0].Body["password"] != pw || !strings.HasPrefix(puts[0].Auth, "Suite ") {
		t.Fatalf("pushes = %+v", puts)
	}
	// Yard keeps no password: not in the audit, the jobs or the app's files.
	recs, _ := h.srv.App.FindRecordsByFilter("audit", "action = 'suite.db-admin-password'", "", 0, 0)
	if len(recs) != 2 {
		t.Errorf("audit entries = %d, want 2", len(recs))
	}
	for _, coll := range []string{"audit", "jobs"} {
		all, _ := h.srv.App.FindAllRecords(coll)
		for _, r := range all {
			if b, _ := json.Marshal(r); strings.Contains(string(b), pw) {
				t.Errorf("the password is stored in %s", coll)
			}
		}
	}
	for _, text := range []string{h.envOf(t, "drift")} {
		if strings.Contains(text, pw) {
			t.Error("the password is in the app's .env")
		}
	}
	// Off removes the app's superuser.
	if code, body := setDBAdmin(h, "drift", owner, false); code != http.StatusAccepted {
		t.Fatalf("off = %d", code)
	} else if job := h.await(t, jobIDOf(t, body)); job.GetString("status") != "succeeded" {
		t.Fatalf("off job: %s", job.GetString("error"))
	}
	mu.Lock()
	var dels int
	for _, r := range *reqs {
		if r.Path == "/api/suite/dbadmin" && r.Method == "DELETE" {
			dels++
		}
	}
	mu.Unlock()
	if dels != 1 {
		t.Errorf("DELETE /api/suite/dbadmin sent %d times, want 1", dels)
	}
}
