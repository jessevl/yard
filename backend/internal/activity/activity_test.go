// @file activity_test.go
// @description Tests for the activity feed: merging repeats, admin-only broadcasts, paging and access.
package activity

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/subscriptions"

	"yard/internal/auth"
	"yard/internal/testutil"
)

func newServer(t *testing.T) *testutil.Server {
	t.Helper()
	return testutil.NewServer(t, func(app *tests.TestApp) {
		app.OnServe().BindFunc(func(se *core.ServeEvent) error {
			Routes(app, se.Router)
			return se.Next()
		})
	})
}

func user(t *testing.T, app core.App, name, role string) (*core.Record, string) {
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
	return u, token
}

func get(s *testutil.Server, path, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if token != "" {
		req.Header.Set("Authorization", token)
	}
	return s.Do(req)
}

func subscribe(t *testing.T, app core.App, topic string, u *core.Record) *subscriptions.DefaultClient {
	t.Helper()
	c := subscriptions.NewDefaultClient()
	c.Subscribe(topic)
	c.Set(apis.RealtimeClientAuthKey, u)
	app.SubscriptionsBroker().Register(c)
	t.Cleanup(func() { app.SubscriptionsBroker().Unregister(c.Id()) })
	return c
}

func TestRecordMergesRepeatsAndBroadcastsToAdmins(t *testing.T) {
	s := newServer(t)
	admin, _ := user(t, s.App, "jelle", auth.RoleAdmin)
	sam, _ := user(t, s.App, "sam", auth.RoleMember)
	adminC := subscribe(t, s.App, Topic, admin)
	samC := subscribe(t, s.App, Topic, sam)

	e := Event{Kind: "container.restart", Level: Failed, Title: "paperless-webserver restarted", Actor: "system", Key: "container.restart:abc"}
	first, err := Record(s.App, e)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Record(s.App, e)
	if err != nil {
		t.Fatal(err)
	}
	if second.ID != first.ID || second.Count != 2 {
		t.Fatalf("repeat = %+v, want a merge into %s", second, first.ID)
	}
	other, err := Record(s.App, Event{Kind: "container.start", Title: "drift started"})
	if err != nil {
		t.Fatal(err)
	}
	if other.ID == first.ID || other.Count != 1 || other.Level != string(Info) {
		t.Fatalf("unkeyed event = %+v", other)
	}

	var got []View
	for len(got) < 3 {
		select {
		case m := <-adminC.Channel():
			var v View
			if err := json.Unmarshal(m.Data, &v); err != nil || m.Name != Topic {
				t.Fatalf("message %s %s: %v", m.Name, m.Data, err)
			}
			got = append(got, v)
		case <-time.After(2 * time.Second):
			t.Fatalf("admin got %d messages, want 3", len(got))
		}
	}
	// Sends run concurrently, so the order can differ; the merged entry must be among them.
	merged := false
	for _, v := range got {
		merged = merged || (v.ID == first.ID && v.Count == 2)
	}
	if !merged {
		t.Errorf("no merged broadcast in %+v", got)
	}
	select {
	case m := <-samC.Channel():
		t.Fatalf("a shares account received %s", m.Data)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestRecordStartsAFreshEntryAfterTheWindow(t *testing.T) {
	s := newServer(t)
	e := Event{Kind: "container.die", Title: "x exited", Key: "k"}
	first, err := Record(s.App, e)
	if err != nil {
		t.Fatal(err)
	}
	// Age the entry past the window, as if it was first seen six minutes ago.
	if _, err := s.App.DB().NewQuery("UPDATE events SET created = {:c} WHERE id = {:id}").
		Bind(map[string]any{"c": time.Now().UTC().Add(-6 * time.Minute).Format("2006-01-02 15:04:05.000Z"), "id": first.ID}).Execute(); err != nil {
		t.Fatal(err)
	}
	second, err := Record(s.App, e)
	if err != nil {
		t.Fatal(err)
	}
	if second.ID == first.ID || second.Count != 1 {
		t.Fatalf("event after the window = %+v", second)
	}
}

func TestListPagesNewestFirst(t *testing.T) {
	s := newServer(t)
	_, token := user(t, s.App, "jelle", auth.RoleAdmin)
	for _, title := range []string{"one", "two", "three"} {
		if _, err := Record(s.App, Event{Kind: "test", Title: title}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(3 * time.Millisecond) // distinct created times
	}
	var p Page
	res := get(s, "/api/yard/activity?limit=2", token)
	if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &p) != nil {
		t.Fatalf("list = %d %s", res.Code, res.Body)
	}
	if len(p.Items) != 2 || p.Items[0].Title != "three" || p.Items[1].Title != "two" || p.Next != p.Items[1].Created {
		t.Fatalf("page 1 = %+v", p)
	}
	res = get(s, "/api/yard/activity?limit=2&before="+url.QueryEscape(p.Next), token)
	p = Page{}
	if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &p) != nil {
		t.Fatalf("list = %d %s", res.Code, res.Body)
	}
	if len(p.Items) != 1 || p.Items[0].Title != "one" || p.Next != "" {
		t.Fatalf("page 2 = %+v", p)
	}
	for _, bad := range []string{"limit=0", "limit=x", "before=yesterday"} {
		if res := get(s, "/api/yard/activity?"+bad, token); res.Code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", bad, res.Code)
		}
	}
}

func TestListNeedsAnAdmin(t *testing.T) {
	s := newServer(t)
	_, admin := user(t, s.App, "jelle", auth.RoleAdmin)
	_, sam := user(t, s.App, "sam", auth.RoleMember)
	for token, want := range map[string]int{"": http.StatusUnauthorized, sam: http.StatusForbidden, admin: http.StatusOK} {
		if res := get(s, "/api/yard/activity", token); res.Code != want {
			t.Errorf("token %.8q: %d, want %d", token, res.Code, want)
		}
	}
}
