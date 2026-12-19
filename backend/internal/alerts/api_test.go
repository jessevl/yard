// @file api_test.go
// @description Tests for the alerts endpoints (list, attention, ack, rules), their auth and audit entries, and the admin-only realtime topic.
package alerts

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/subscriptions"
)

func TestEndpointsNeedAnAdmin(t *testing.T) {
	h := newHarness(t, harnessOpts{})
	h.fs.setUsed(95)
	h.eval(t)
	a, _ := h.open(t, "disk:/srv/data")
	paths := []struct{ method, path, body string }{
		{http.MethodGet, "/api/yard/alerts", ""},
		{http.MethodGet, "/api/yard/attention", ""},
		{http.MethodPost, "/api/yard/alerts/" + a.ID + "/ack", ""},
		{http.MethodGet, "/api/yard/alert-rules", ""},
		{http.MethodPut, "/api/yard/alert-rules", "[]"},
		{http.MethodGet, "/api/yard/settings/notifications", ""},
		{http.MethodPut, "/api/yard/settings/notifications", `{"ntfy":{"server":"https://ntfy.sh"},"notifyResolved":true}`},
		{http.MethodPost, "/api/yard/settings/notifications/test", ""},
	}
	for _, p := range paths {
		if rec := h.do(p.method, p.path, "", p.body); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without a session: %d", p.method, p.path, rec.Code)
		}
		if rec := h.do(p.method, p.path, h.shares, p.body); rec.Code != http.StatusForbidden {
			t.Errorf("%s %s as shares-only: %d", p.method, p.path, rec.Code)
		}
		if rec := h.do(p.method, p.path, h.admin, p.body); rec.Code != http.StatusOK {
			t.Errorf("%s %s as admin: %d %s", p.method, p.path, rec.Code, rec.Body)
		}
	}
}

func decode[T any](t *testing.T, body []byte) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(body, &v); err != nil {
		t.Fatalf("%v: %s", err, body)
	}
	return v
}

type alertJSON struct {
	ID, Key, Level, Title, Link, Opened, Resolved, Acked, AckedBy string
}

func (h *harness) alerts(t *testing.T, path string) []alertJSON {
	t.Helper()
	rec := h.do(http.MethodGet, path, h.admin, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
	}
	return decode[[]alertJSON](t, rec.Body.Bytes())
}

func keys(as []alertJSON) string {
	var ks []string
	for _, a := range as {
		ks = append(ks, a.Key)
	}
	return strings.Join(ks, ",")
}

func TestListAttentionAndAck(t *testing.T) {
	h := newHarness(t, harnessOpts{})
	h.eval(t)
	h.fs.setUsed(85) // watch, opened first
	h.eval(t)
	h.clock.Add(2 * time.Minute)
	h.mem.set(MemSample{Total: 100, Available: 1}) // watch, newest
	h.eval(t)                                      // also opens paperless (failed)

	// The order: failed first, then newest.
	att := h.alerts(t, "/api/yard/attention")
	if keys(att) != "container:paperless-webserver-1,memory,disk:/srv/data" {
		t.Fatalf("attention %s", keys(att))
	}
	if att[0].Level != LevelFailed || att[0].Link != "/apps/paperless" || att[0].Opened != "2026-10-22T14:02:00Z" || att[0].Resolved != "" {
		t.Fatalf("attention[0] %+v", att[0])
	}

	h.mem.set(MemSample{Total: 100, Available: 50})
	h.eval(t)
	if got := keys(h.alerts(t, "/api/yard/alerts")); got != "container:paperless-webserver-1,disk:/srv/data" {
		t.Fatalf("open %s", got)
	}
	if got := keys(h.alerts(t, "/api/yard/alerts?state=resolved")); got != "memory" {
		t.Fatalf("resolved %s", got)
	}
	if got := h.alerts(t, "/api/yard/alerts?state=all&limit=2"); len(got) != 2 {
		t.Fatalf("limit: %d", len(got))
	}
	for _, bad := range []string{"?state=closed", "?limit=0", "?limit=201", "?limit=x"} {
		if rec := h.do(http.MethodGet, "/api/yard/alerts"+bad, h.admin, ""); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", bad, rec.Code)
		}
	}

	// Acknowledging takes it off the strip, keeps it open, and is audited.
	disk := att[2]
	rec := h.do(http.MethodPost, "/api/yard/alerts/"+disk.ID+"/ack", h.admin, "")
	if rec.Code != http.StatusOK || decode[alertJSON](t, rec.Body.Bytes()).Acked == "" {
		t.Fatalf("ack: %d %s", rec.Code, rec.Body)
	}
	if got := keys(h.alerts(t, "/api/yard/attention")); got != "container:paperless-webserver-1" {
		t.Fatalf("attention after ack %s", got)
	}
	if n, _ := h.app.CountRecords("audit", dbx.HashExp{"action": "alerts.ack", "target": "alert:" + disk.ID}); n != 1 {
		t.Fatalf("%d audit entries for the ack", n)
	}
	// Getting worse brings it back.
	h.fs.setUsed(95)
	h.eval(t)
	if got := keys(h.alerts(t, "/api/yard/attention")); got != "container:paperless-webserver-1,disk:/srv/data" {
		t.Fatalf("attention after escalation %s", got)
	}

	if rec := h.do(http.MethodPost, "/api/yard/alerts/nope/ack", h.admin, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("ack unknown: %d", rec.Code)
	}
	mem := h.alerts(t, "/api/yard/alerts?state=resolved")[0]
	if rec := h.do(http.MethodPost, "/api/yard/alerts/"+mem.ID+"/ack", h.admin, ""); rec.Code != http.StatusConflict {
		t.Fatalf("ack resolved: %d", rec.Code)
	}
}

func TestRules(t *testing.T) {
	h := newHarness(t, harnessOpts{})
	rec := h.do(http.MethodGet, "/api/yard/alert-rules", h.admin, "")
	rules := decode[[]Rule](t, rec.Body.Bytes())
	if len(rules) != 8 || rules[0].Key != RuleContainer || rules[0].ForSeconds != 120 || !rules[0].Enabled ||
		rules[1].Thresholds["watchPercent"] != 80 || rules[1].Thresholds["failedPercent"] != 90 ||
		rules[2].ForSeconds != 300 || rules[2].Thresholds["psiSomePercent"] != 20 || rules[2].Thresholds["availablePercent"] != 5 {
		t.Fatalf("seeded rules %+v", rules)
	}

	for _, bad := range []string{
		`[{"key":"nope"}]`,
		`[{"key":"disk_usage","thresholds":{"watchPercent":95}}]`,
		`[{"key":"disk_usage","thresholds":{"failedPercent":101}}]`,
		`[{"key":"disk_usage","thresholds":{"other":1}}]`,
		`[{"key":"container_unhealthy","forSeconds":-1}]`,
		`[{"key":"container_unhealthy","extra":1}]`,
		`{}`,
	} {
		if rec := h.do(http.MethodPut, "/api/yard/alert-rules", h.admin, bad); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", bad, rec.Code, rec.Body)
		}
	}

	// A lower disk threshold opens an alert at the next evaluation.
	h.fs.setUsed(75)
	h.eval(t)
	rec = h.do(http.MethodPut, "/api/yard/alert-rules", h.admin, `[{"key":"disk_usage","thresholds":{"watchPercent":70}}]`)
	if rec.Code != http.StatusOK || decode[[]Rule](t, rec.Body.Bytes())[1].Thresholds["watchPercent"] != 70 {
		t.Fatalf("put: %d %s", rec.Code, rec.Body)
	}
	h.eval(t)
	if _, ok := h.open(t, "disk:/srv/data"); !ok {
		t.Fatal("no alert at the new threshold")
	}
	// Turning a rule off resolves its alerts.
	rec = h.do(http.MethodPut, "/api/yard/alert-rules", h.admin, `[{"key":"disk_usage","enabled":false}]`)
	if rec.Code != http.StatusOK {
		t.Fatalf("disable: %d %s", rec.Code, rec.Body)
	}
	h.eval(t)
	if _, ok := h.open(t, "disk:/srv/data"); ok {
		t.Fatal("a disabled rule's alert is still open")
	}
	if n, _ := h.app.CountRecords("audit", dbx.HashExp{"action": "alerts.rules"}); n != 2 {
		t.Fatalf("%d audit entries for rule changes", n)
	}
}

func (h *harness) realtime(t *testing.T, token string) *subscriptions.DefaultClient {
	t.Helper()
	c := subscriptions.NewDefaultClient()
	c.Subscribe(Topic)
	if token != "" {
		rec, err := h.app.FindAuthRecordByToken(token, core.TokenTypeAuth)
		if err != nil {
			t.Fatal(err)
		}
		c.Set(apis.RealtimeClientAuthKey, rec)
	}
	h.app.SubscriptionsBroker().Register(c)
	t.Cleanup(func() { h.app.SubscriptionsBroker().Unregister(c.Id()) })
	return c
}

func TestRealtimeIsForAdminsOnly(t *testing.T) {
	h := newHarness(t, harnessOpts{})
	admin, shares, anon := h.realtime(t, h.admin), h.realtime(t, h.shares), h.realtime(t, "")
	h.fs.setUsed(95)
	h.eval(t)
	select {
	case m := <-admin.Channel():
		v := decode[struct {
			Action string
			Alert  alertJSON
		}](t, m.Data)
		if m.Name != Topic || v.Action != "opened" || v.Alert.Key != "disk:/srv/data" {
			t.Fatalf("message %s %s", m.Name, m.Data)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the admin got no message")
	}
	select {
	case <-shares.Channel():
		t.Fatal("a shares-only account got an alert")
	case <-anon.Channel():
		t.Fatal("an anonymous client got an alert")
	case <-time.After(200 * time.Millisecond):
	}
}
