// @file watch_test.go
// @description Tests for the Docker events watcher: the paperless OOM restart entry from the example box, merged repeats, health changes, stop and crash flushes, and the apps/<slug> broadcast.
package apps

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/subscriptions"

	"yard/internal/activity"
	"yard/internal/auth"
	"yard/internal/docker"
	"yard/internal/testutil"
)

// ticking is a clock that moves a second each time it is read, so events get distinct times.
func ticking() func() time.Time {
	var n atomic.Int64
	return func() time.Time { return t0.Add(time.Duration(n.Add(1)) * time.Second) }
}

func entries(t *testing.T, app core.App, kind string) []activity.View {
	t.Helper()
	recs, err := app.FindRecordsByFilter(activity.Collection, "kind = {:k}", "created", 0, 0, map[string]any{"k": kind})
	if err != nil {
		t.Fatal(err)
	}
	var out []activity.View
	for _, r := range recs {
		out = append(out, activity.View{ID: r.Id, Kind: r.GetString("kind"), Level: r.GetString("level"), Title: r.GetString("title"),
			Link: r.GetString("link"), Actor: r.GetString("actor"), Count: r.GetInt("count")})
	}
	return out
}

func TestWatcherRecordsThePaperlessRestartAndMergesRepeats(t *testing.T) {
	app := testutil.NewApp(t)
	u, _ := newUser(t, app, "jelle", auth.RoleAdmin)
	sub := subscriptions.NewDefaultClient()
	sub.Subscribe(Topic("paperless"))
	sub.Set(apis.RealtimeClientAuthKey, u)
	app.SubscriptionsBroker().Register(sub)
	defer app.SubscriptionsBroker().Unregister(sub.Id())

	fake := fakeDocker()
	fake.EventEvery = 5 * time.Millisecond
	s := New(app, fake, StatsFunc(func(string) (Sample, bool) { return Sample{}, false }))
	s.now = ticking()
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); s.Watch(ctx, time.Hour) }()
	defer func() { cancel(); wg.Wait() }()

	// The fake cycles oom, die (137), start, unhealthy; two cycles make one restart entry with a count of 2.
	deadline := time.Now().Add(5 * time.Second)
	var restarts []activity.View
	for time.Now().Before(deadline) {
		if restarts = entries(t, app, "container.restart"); len(restarts) == 1 && restarts[0].Count >= 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(restarts) != 1 || restarts[0].Count < 2 {
		t.Fatalf("restart entries = %+v", restarts)
	}
	r := restarts[0]
	if r.Title != "paperless-webserver restarted: out of memory (exit 137)" || r.Level != "failed" || r.Link != "/apps/paperless" || r.Actor != "system" {
		t.Errorf("restart entry = %+v", r)
	}
	// Unhealthy is reported on the change only, not on every repeat of the same state.
	if h := entries(t, app, "container.unhealthy"); len(h) != 1 || h[0].Title != "paperless-webserver is unhealthy" || h[0].Level != "watch" || h[0].Count != 1 {
		t.Errorf("health entries = %+v", h)
	}
	if st := entries(t, app, "container.start"); len(st) != 0 {
		t.Errorf("a restart also made start entries: %+v", st)
	}

	select {
	case m := <-sub.Channel():
		var a App
		if err := json.Unmarshal(m.Data, &a); err != nil || m.Name != "apps/paperless" || a.Slug != "paperless" || len(a.Containers) != 4 {
			t.Errorf("broadcast %s: %s (%v)", m.Name, m.Data, err)
		}
	case <-time.After(2 * time.Second):
		t.Error("no apps/paperless broadcast")
	}
}

func event(action, id, name string, attrs map[string]string) docker.Event {
	a := map[string]string{"name": name}
	for k, v := range attrs {
		a[k] = v
	}
	return docker.Event{Type: "container", Action: action, Actor: docker.EventActor{ID: id, Attributes: a}}
}

func TestWatcherFlushesStopsAndCrashes(t *testing.T) {
	app := testutil.NewApp(t)
	s := New(app, fakeDocker(), nil)
	now := t0
	w := &watcher{s: s, now: func() time.Time { return now }, pending: map[string]*pendingDie{}, oom: map[string]time.Time{}, killed: map[string]time.Time{}, health: map[string]string{}}
	ctx := context.Background()
	jf := map[string]string{docker.LabelProject: "jellyfin", docker.LabelService: "jellyfin", docker.LabelWorkingDir: "/srv/yard/apps/jellyfin"}

	// A requested stop: kill, die, stop and no start.
	w.handle(ctx, event("kill", "a", "jellyfin-jellyfin-1", jf))
	w.handle(ctx, event("die", "a", "jellyfin-jellyfin-1", mergeAttrs(jf, "exitCode", "0")))
	w.handle(ctx, event("stop", "a", "jellyfin-jellyfin-1", jf))
	// A crash of a plain container nobody restarts.
	w.handle(ctx, event("die", "b", "watchtower", map[string]string{"exitCode": "1"}))
	w.flush(ctx, false)
	if n := len(entries(t, app, "container.stop")) + len(entries(t, app, "container.die")); n != 0 {
		t.Fatalf("flushed %d entries inside the restart window", n)
	}
	now = now.Add(restartWindow + time.Second)
	w.flush(ctx, false)
	if st := entries(t, app, "container.stop"); len(st) != 1 || st[0].Title != "jellyfin-jellyfin stopped" || st[0].Level != "info" || st[0].Link != "/apps/jellyfin" {
		t.Errorf("stop entries = %+v", st)
	}
	if d := entries(t, app, "container.die"); len(d) != 1 || d[0].Title != "watchtower exited: exit 1" || d[0].Level != "failed" || d[0].Link != "/apps/watchtower" {
		t.Errorf("die entries = %+v", d)
	}

	// A requested restart (kill, die, stop, start, restart) is one info entry without a reason.
	w.handle(ctx, event("kill", "a", "jellyfin-jellyfin-1", jf))
	w.handle(ctx, event("die", "a", "jellyfin-jellyfin-1", mergeAttrs(jf, "exitCode", "143")))
	w.handle(ctx, event("stop", "a", "jellyfin-jellyfin-1", jf))
	w.handle(ctx, event("start", "a", "jellyfin-jellyfin-1", jf))
	w.handle(ctx, event("restart", "a", "jellyfin-jellyfin-1", jf))
	if r := entries(t, app, "container.restart"); len(r) != 1 || r[0].Title != "jellyfin-jellyfin restarted" || r[0].Level != "info" {
		t.Errorf("restart entries = %+v", r)
	}
	// Healthy again after unhealthy is news; the first healthy is not.
	w.handle(ctx, event("health_status: healthy", "a", "jellyfin-jellyfin-1", jf))
	w.handle(ctx, event("health_status: unhealthy", "a", "jellyfin-jellyfin-1", jf))
	w.handle(ctx, event("health_status: healthy", "a", "jellyfin-jellyfin-1", jf))
	if h := entries(t, app, "container.healthy"); len(h) != 1 || h[0].Title != "jellyfin-jellyfin is healthy again" || h[0].Count != 1 {
		t.Errorf("healthy entries = %+v", h)
	}
	if h := entries(t, app, "container.unhealthy"); len(h) != 1 || h[0].Level != "watch" {
		t.Errorf("unhealthy entries = %+v", h)
	}
	// Yard's own containers get entries without a link.
	w.handle(ctx, event("start", "y", "yard", map[string]string{LabelRunSchema: "1"}))
	if st := entries(t, app, "container.start"); len(st) != 1 || st[0].Link != "" {
		t.Errorf("yard start = %+v", st)
	}
}

func mergeAttrs(m map[string]string, kv ...string) map[string]string {
	out := map[string]string{}
	for k, v := range m {
		out[k] = v
	}
	for i := 0; i+1 < len(kv); i += 2 {
		out[kv[i]] = kv[i+1]
	}
	return out
}
