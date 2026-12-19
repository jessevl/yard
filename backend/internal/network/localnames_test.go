// @file localnames_test.go
// @description Tests of the switch that turns .local names off: the endpoint (on, off, refused without a home domain, admins only), a reconcile that publishes nothing and never sets avahi up, a name another box answers while off, the status, and the home domain's removal turning names back on.
package network

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

type localNamesAnswer struct {
	Status  Status `json:"status"`
	Warning string `json:"warning"`
}

func (e *homeEnv) setLocalNames(t *testing.T, on bool) (int, localNamesAnswer) {
	t.Helper()
	rec := e.do("PUT", "/api/yard/network/local-names", e.adminTok, localNamesBody{On: on})
	var out localNamesAnswer
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func (e *homeEnv) networkStatus(t *testing.T) Status {
	t.Helper()
	st, err := e.svc.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func TestLocalNamesOffNeedsAHomeDomain(t *testing.T) {
	e := newHomeEnv(t)
	if rec := e.do("POST", "/api/yard/routes", e.adminTok, e.immichRoute()); rec.Code != http.StatusCreated {
		t.Fatal(rec.Body)
	}
	rec := e.do("PUT", "/api/yard/network/local-names", e.adminTok, localNamesBody{On: false})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "home domain") {
		t.Fatalf("off without a domain: %d %s", rec.Code, rec.Body)
	}
	if st := e.networkStatus(t); !st.LocalNames || len(st.Names) < 2 {
		t.Errorf("status after a refusal: %+v", st)
	}
	// Turning on needs nothing and is a no-op.
	if code, out := e.setLocalNames(t, true); code != http.StatusOK || !out.Status.LocalNames {
		t.Errorf("on: %d %+v", code, out)
	}
}

func TestLocalNamesOffWithdrawsAndNeverSetsUp(t *testing.T) {
	e := newHomeEnv(t)
	e.save(t, goodBody())
	if rec := e.do("POST", "/api/yard/routes", e.adminTok, e.immichRoute()); rec.Code != http.StatusCreated {
		t.Fatal(rec.Body)
	}
	if got := e.names.Published(); len(got) != 1 || got[0] != "photos.local" {
		t.Fatalf("published before: %v", got)
	}
	code, out := e.setLocalNames(t, false)
	if code != http.StatusOK || out.Status.LocalNames || len(out.Status.Names) != 0 || out.Warning != "" {
		t.Fatalf("off: %d %+v", code, out)
	}
	if got := e.names.Published(); len(got) != 0 {
		t.Errorf("names still published: %v", got)
	}
	before := e.names.publishes
	if before == 0 {
		t.Error("Publish was not called with the empty list")
	}
	// The proxy keeps the .local site: it is only no longer announced.
	if !strings.Contains(e.lastConfig(t), "photos.local") {
		t.Error("the .local site left the proxy config")
	}
	// Apply (Set up local name) does not set avahi up, but still reconciles.
	if rec := e.do("POST", "/api/yard/network/apply", e.adminTok, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("apply: %d %s", rec.Code, rec.Body)
	}
	if len(e.names.ensured) != 0 {
		t.Errorf("Apply set avahi up while off: %v", e.names.ensured)
	}
	if e.names.publishes <= before {
		t.Error("Apply did not reconcile")
	}
	// A name another box answers is no conflict while Yard publishes nothing.
	e.names.answered["drift.local"] = "192.168.1.50"
	rec := e.do("POST", "/api/yard/routes", e.adminTok, RouteInput{Host: "drift.local", Target: "host:8090", Home: true})
	if rec.Code != http.StatusCreated {
		t.Fatalf("a name answered elsewhere while off: %d %s", rec.Code, rec.Body)
	}
	if got := e.names.Published(); len(got) != 0 {
		t.Errorf("a new route published %v while off", got)
	}
	// Back on: the names return and Apply sets avahi up again; a name answered elsewhere is a conflict again.
	if code, out := e.setLocalNames(t, true); code != http.StatusOK || !out.Status.LocalNames || len(out.Status.Names) < 2 {
		t.Fatalf("on: %d %+v", code, out)
	}
	if got := e.names.Published(); len(got) != 2 {
		t.Errorf("published after on: %v", got)
	}
	e.names.answered["tv.local"] = "192.168.1.51"
	if rec := e.do("POST", "/api/yard/routes", e.adminTok, RouteInput{Host: "tv.local", Target: "host:8096", Home: true}); rec.Code != http.StatusConflict {
		t.Errorf("conflict back on: %d", rec.Code)
	}
}

func TestLocalNamesOffIsAuditedAndAdminsOnly(t *testing.T) {
	e := newHomeEnv(t)
	e.save(t, goodBody())
	if rec := e.do("PUT", "/api/yard/network/local-names", e.sharesTk, localNamesBody{On: false}); rec.Code != http.StatusForbidden {
		t.Errorf("member: %d", rec.Code)
	}
	if rec := e.do("PUT", "/api/yard/network/local-names", "", localNamesBody{On: false}); rec.Code != http.StatusUnauthorized {
		t.Errorf("anonymous: %d", rec.Code)
	}
	if st := e.networkStatus(t); !st.LocalNames {
		t.Fatal("a refused request changed the setting")
	}
	e.setLocalNames(t, false)
	e.setLocalNames(t, true)
	for _, action := range []string{"network.localnames.off", "network.localnames.on"} {
		if _, err := e.srv.App.FindFirstRecordByData("audit", "action", action); err != nil {
			t.Errorf("no audit record %s: %v", action, err)
		}
	}
}

func TestRemovingTheHomeDomainTurnsLocalNamesBackOn(t *testing.T) {
	e := newHomeEnv(t)
	e.save(t, goodBody())
	if rec := e.do("POST", "/api/yard/routes", e.adminTok, e.immichRoute()); rec.Code != http.StatusCreated {
		t.Fatal(rec.Body)
	}
	e.setLocalNames(t, false)
	if e.networkStatus(t).LocalNames {
		t.Fatal("not off")
	}
	if rec := e.do("DELETE", "/api/yard/network/home-domain", e.adminTok, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("remove: %d %s", rec.Code, rec.Body)
	}
	if st := e.networkStatus(t); !st.LocalNames || len(st.Names) < 2 {
		t.Errorf("after removing the domain: %+v", st)
	}
	if got := e.names.Published(); len(got) != 1 || got[0] != "photos.local" {
		t.Errorf("published after removal: %v", got)
	}
	settings, _ := e.srv.App.FindFirstRecordByFilter("settings", "id != ''")
	if settings.GetBool("localNamesOff") {
		t.Error("the stored flag was kept")
	}
}

func TestStoredOffFlagWithoutADomainCountsAsOn(t *testing.T) {
	e := newHomeEnv(t)
	settings, _ := e.srv.App.FindFirstRecordByFilter("settings", "id != ''")
	settings.Set("localNamesOff", true)
	if err := e.srv.App.Save(settings); err != nil {
		t.Fatal(err)
	}
	if e.svc.LocalNamesOff() || !e.networkStatus(t).LocalNames {
		t.Error("the flag counted without a home domain")
	}
}
