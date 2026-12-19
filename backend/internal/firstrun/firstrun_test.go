// @file firstrun_test.go
// @description Tests for the first-run wizard backend: the identity change through the fake bus (exact calls, audit, follow-up), the progress store, and every endpoint's authorization.
package firstrun

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"

	"yard/internal/auth"
	"yard/internal/sysbus"
	"yard/internal/testutil"
)

type harness struct {
	srv     *testutil.Server
	bus     *sysbus.Fake
	audits  []sysbus.Record
	changed []string
	failure error
	admin   string
	other   string
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{}
	h.bus = sysbus.NewFake(sysbus.Options{Audit: func(r sysbus.Record) { h.audits = append(h.audits, r) }})
	h.srv = testutil.NewServer(t, func(app *tests.TestApp) {
		id := NewIdentifier(h.bus, func(_ context.Context, actor string) error {
			h.changed = append(h.changed, actor)
			return h.failure
		})
		svc := New(app, id)
		app.OnServe().BindFunc(func(se *core.ServeEvent) error {
			svc.Routes(se.Router)
			return se.Next()
		})
	})
	h.admin = user(t, h.srv.App, "jelle", auth.RoleAdmin)
	h.other = user(t, h.srv.App, "sam", auth.RoleMember)
	return h
}

func user(t *testing.T, app core.App, name, role string) string {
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
	tok, err := u.NewAuthToken()
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func (h *harness) do(method, path, tok string, body any) *httptest.ResponseRecorder {
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest(method, path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	if tok != "" {
		req.Header.Set("Authorization", tok)
	}
	return h.srv.Do(req)
}

func TestEveryEndpointNeedsAnAdmin(t *testing.T) {
	h := newHarness(t)
	for _, ep := range []struct{ method, path string }{
		{"GET", "/api/yard/host/identity"}, {"PUT", "/api/yard/host/identity"},
		{"GET", "/api/yard/wizard"}, {"PATCH", "/api/yard/wizard"},
	} {
		if rec := h.do(ep.method, ep.path, "", map[string]string{}); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without a token: %d", ep.method, ep.path, rec.Code)
		}
		if rec := h.do(ep.method, ep.path, h.other, map[string]string{}); rec.Code != http.StatusForbidden {
			t.Errorf("%s %s as shares: %d", ep.method, ep.path, rec.Code)
		}
	}
	if len(h.bus.Calls()) != 0 {
		t.Errorf("an unauthorised request reached the bus: %v", h.bus.Calls())
	}
}

func TestIdentityReadsTheHost(t *testing.T) {
	h := newHarness(t)
	rec := h.do("GET", "/api/yard/host/identity", h.admin, nil)
	var v IdentityView
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &v) != nil {
		t.Fatalf("get: %d %s", rec.Code, rec.Body)
	}
	if v.Hostname != "orchard" || v.PrettyName != "Orchard" || v.Timezone != "Europe/Amsterdam" || !slices.Contains(v.Timezones, "UTC") {
		t.Fatalf("identity %+v", v)
	}
}

func TestSetIdentityCallsTheBusAndFollowsTheHostName(t *testing.T) {
	h := newHarness(t)
	rec := h.do("PUT", "/api/yard/host/identity", h.admin, map[string]string{"hostname": "Pear", "prettyName": "Pear box", "timezone": "UTC"})
	if rec.Code != 200 {
		t.Fatalf("put: %d %s", rec.Code, rec.Body)
	}
	var calls []string
	for _, c := range h.bus.Calls() {
		if strings.HasPrefix(c.Method, "Set") {
			calls = append(calls, c.Method+" "+strings.Join(c.Args, ","))
		}
	}
	want := []string{"SetHostname pear", "SetPrettyHostname Pear box", "SetTimezone UTC", "SetMDNSHostName pear"}
	if !slices.Equal(calls, want) {
		t.Fatalf("calls %v, want %v", calls, want)
	}
	if len(h.audits) != 4 || h.audits[0].Action != sysbus.ActionSetHostname || h.audits[3].Action != sysbus.ActionSetMDNSHostName || h.audits[2].Target != "UTC" {
		t.Fatalf("audit %+v", h.audits)
	}
	if len(h.changed) != 1 || !strings.HasPrefix(h.changed[0], "user:") {
		t.Fatalf("follow-up calls: %v", h.changed)
	}
	if !strings.Contains(rec.Body.String(), `"hostname":"pear"`) || strings.Contains(rec.Body.String(), "warning") {
		t.Fatalf("body %s", rec.Body)
	}
}

func TestUnchangedIdentityChangesNothing(t *testing.T) {
	h := newHarness(t)
	rec := h.do("PUT", "/api/yard/host/identity", h.admin, map[string]string{"hostname": "orchard", "prettyName": "Orchard", "timezone": "Europe/Amsterdam"})
	if rec.Code != 200 || len(h.audits) != 0 || len(h.changed) != 0 {
		t.Fatalf("%d, audits %v, follow-ups %v", rec.Code, h.audits, h.changed)
	}
	// Only the time zone: the host name stays, so the .local name is not republished.
	rec = h.do("PUT", "/api/yard/host/identity", h.admin, map[string]string{"timezone": "UTC"})
	if rec.Code != 200 || len(h.audits) != 1 || len(h.changed) != 0 {
		t.Fatalf("%d, audits %v, follow-ups %v", rec.Code, h.audits, h.changed)
	}
}

func TestBadIdentityChangesNothing(t *testing.T) {
	h := newHarness(t)
	for _, body := range []map[string]string{
		{"hostname": "bad.name"}, {"hostname": "-x"}, {"timezone": "Mars/Olympus"}, {"timezone": "../etc"},
		{"hostname": "pear", "timezone": "Mars/Olympus"}, {"prettyName": strings.Repeat("x", 65)}, {"prettyName": "a\nb"},
	} {
		if rec := h.do("PUT", "/api/yard/host/identity", h.admin, body); rec.Code != 400 {
			t.Errorf("%v: %d %s", body, rec.Code, rec.Body)
		}
	}
	if len(h.audits) != 0 || len(h.changed) != 0 {
		t.Fatalf("audits %v, follow-ups %v", h.audits, h.changed)
	}
	if got, _ := h.bus.Hostname(context.Background()); got != "orchard" {
		t.Fatalf("host name %q", got)
	}
}

func TestFollowUpFailureIsAWarningNotALostChange(t *testing.T) {
	h := newHarness(t)
	h.failure = errors.New("avahi is not running")
	rec := h.do("PUT", "/api/yard/host/identity", h.admin, map[string]string{"hostname": "pear"})
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "pear.local and the proxy were not updated") {
		t.Fatalf("put: %d %s", rec.Code, rec.Body)
	}
	if got, _ := h.bus.Hostname(context.Background()); got != "pear" {
		t.Fatalf("host name %q", got)
	}
}

func TestWizardProgressPersists(t *testing.T) {
	h := newHarness(t)
	var st State
	get := func() {
		st = State{}
		rec := h.do("GET", "/api/yard/wizard", h.admin, nil)
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &st) != nil {
			t.Fatalf("get: %d %s", rec.Code, rec.Body)
		}
	}
	get()
	if st.Finished || len(st.Steps) != 6 || st.Steps[StepBring] != StatusTodo || st.Steps[StepName] != StatusTodo {
		t.Fatalf("fresh state %+v", st)
	}
	if rec := h.do("PATCH", "/api/yard/wizard", h.admin, map[string]any{"steps": map[string]string{"name": "done", "disks": "skipped"}}); rec.Code != 200 {
		t.Fatalf("patch: %d %s", rec.Code, rec.Body)
	}
	get()
	if st.Steps[StepName] != StatusDone || st.Steps[StepDisks] != StatusSkipped || st.Steps[StepApp] != StatusTodo || st.Finished {
		t.Fatalf("after patch %+v", st)
	}
	// A later patch keeps the other steps, can reopen one, and can finish the wizard.
	h.do("PATCH", "/api/yard/wizard", h.admin, map[string]any{"steps": map[string]string{"disks": "todo"}, "finished": true})
	get()
	if st.Steps[StepName] != StatusDone || st.Steps[StepDisks] != StatusTodo || !st.Finished {
		t.Fatalf("after second patch %+v", st)
	}
	h.do("PATCH", "/api/yard/wizard", h.admin, map[string]any{"finished": false})
	get()
	if st.Finished || st.Steps[StepName] != StatusDone {
		t.Fatalf("after reopen %+v", st)
	}
}

func TestWizardRefusesUnknownSteps(t *testing.T) {
	h := newHarness(t)
	for _, body := range []map[string]any{
		{"steps": map[string]string{"account": "done"}}, {"steps": map[string]string{"name": "maybe"}},
	} {
		if rec := h.do("PATCH", "/api/yard/wizard", h.admin, body); rec.Code != 400 {
			t.Errorf("%v: %d", body, rec.Code)
		}
	}
}
