// @file jobs_test.go
// @description Tests for the job runner (locks, cancellation, recovery, throttled progress, logs) and its admin endpoints.
package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/subscriptions"

	"yard/internal/auth"
	"yard/internal/testutil"
)

type harness struct {
	srv    *testutil.Server
	r      *Runner
	admin  string
	shares string
}

func newHarness(t *testing.T, opts Options) *harness {
	t.Helper()
	h := &harness{}
	if opts.DataRoot == "" {
		opts.DataRoot = t.TempDir()
	}
	h.srv = testutil.NewServer(t, func(app *tests.TestApp) {
		r, err := New(app, opts)
		if err != nil {
			t.Fatal(err)
		}
		h.r = r
		app.OnServe().BindFunc(func(se *core.ServeEvent) error {
			r.Routes(se.Router)
			return se.Next()
		})
	})
	// Registered after the app's own cleanup, so it runs first: no job outlives its database.
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := h.r.Shutdown(ctx); err != nil {
			t.Error(err)
		}
	})
	h.admin = h.user(t, "jelle", auth.RoleAdmin)
	h.shares = h.user(t, "sam", auth.RoleMember)
	return h
}

func (h *harness) user(t *testing.T, name, role string) string {
	t.Helper()
	users, err := h.srv.App.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	u := core.NewRecord(users)
	u.Set("linuxName", name)
	u.Set("role", role)
	u.SetPassword("a long password for " + name)
	if err := h.srv.App.Save(u); err != nil {
		t.Fatal(err)
	}
	token, err := u.NewAuthToken()
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func (h *harness) do(method, path, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	if token != "" {
		req.Header.Set("Authorization", token)
	}
	return h.srv.Do(req)
}

func (h *harness) wait(t *testing.T, j *Job) View {
	t.Helper()
	select {
	case <-h.r.Done(j.ID):
	case <-time.After(5 * time.Second):
		t.Fatalf("job %s did not finish", j.Kind)
	}
	return h.view(t, j.ID)
}

func (h *harness) view(t *testing.T, id string) View {
	t.Helper()
	rec, err := h.srv.App.FindRecordById(Collection, id)
	if err != nil {
		t.Fatal(err)
	}
	return viewOf(rec)
}

// blocker is a job function that runs until released or cancelled, noting when it starts.
type blocker struct {
	started chan struct{}
	release chan struct{}
}

func newBlocker() *blocker {
	return &blocker{started: make(chan struct{}), release: make(chan struct{})}
}

func (b *blocker) fn(ctx context.Context, j *Job) error {
	close(b.started)
	select {
	case <-b.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func waitClosed(t *testing.T, c <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-c:
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
	}
}

func TestSecondJobOnAResourceQueues(t *testing.T) {
	h := newHarness(t, Options{})
	a, b, other := newBlocker(), newBlocker(), newBlocker()
	ja, err := h.r.Start("user:1", "app.update", "app:x", a.fn)
	if err != nil {
		t.Fatal(err)
	}
	waitClosed(t, a.started, "first job")
	jb, _ := h.r.Start("user:1", "backup.run", "app:x", b.fn)
	jo, _ := h.r.Start("user:1", "app.update", "app:y", other.fn)

	// Another resource runs at once; the same one waits.
	waitClosed(t, other.started, "job on another resource")
	if v := h.view(t, jb.ID); v.Status != string(Queued) {
		t.Fatalf("second job on app:x is %s, want queued", v.Status)
	}
	select {
	case <-b.started:
		t.Fatal("second job started while the first held the lock")
	case <-time.After(50 * time.Millisecond):
	}

	close(a.release)
	if v := h.wait(t, ja); v.Status != string(Succeeded) || v.Progress != 100 {
		t.Fatalf("first job %+v", v)
	}
	waitClosed(t, b.started, "queued job after the lock freed")
	close(b.release)
	close(other.release)
	if v := h.wait(t, jb); v.Status != string(Succeeded) || v.Started == "" || v.Finished == "" {
		t.Fatalf("second job %+v", v)
	}
	h.wait(t, jo)
	if log, _ := os.ReadFile(h.r.LogPath(jb.ID)); !strings.Contains(string(log), "Waiting for 1 earlier job(s) on app:x.") {
		t.Fatalf("queued job's log:\n%s", log)
	}
}

func TestCancel(t *testing.T) {
	h := newHarness(t, Options{})
	running, queued := newBlocker(), newBlocker()
	jr, _ := h.r.Start("user:1", "host.apt_upgrade", "host:apt", running.fn)
	waitClosed(t, running.started, "running job")
	jq, _ := h.r.Start("user:1", "host.apt_upgrade", "host:apt", queued.fn)

	if err := h.r.Cancel(jq.ID); err != nil {
		t.Fatal(err)
	}
	if v := h.wait(t, jq); v.Status != string(Cancelled) || v.Started != "" {
		t.Fatalf("queued job after cancel %+v", v)
	}
	if err := h.r.Cancel(jr.ID); err != nil {
		t.Fatal(err)
	}
	if v := h.wait(t, jr); v.Status != string(Cancelled) || v.Error != "" {
		t.Fatalf("running job after cancel %+v", v)
	}
	select {
	case <-queued.started:
		t.Fatal("cancelled queued job ran")
	default:
	}
	if err := h.r.Cancel(jr.ID); !errors.Is(err, ErrNotActive) {
		t.Fatalf("second cancel: %v", err)
	}
}

func TestFailures(t *testing.T) {
	h := newHarness(t, Options{})
	jf, _ := h.r.Start("system", "backup.run", "", func(context.Context, *Job) error { return errors.New("repository locked") })
	jp, _ := h.r.Start("system", "backup.run", "", func(context.Context, *Job) error { panic("nil map") })
	if v := h.wait(t, jf); v.Status != string(Failed) || v.Error != "repository locked" {
		t.Fatalf("failed job %+v", v)
	}
	if v := h.wait(t, jp); v.Status != string(Failed) || v.Error != "panic: nil map" {
		t.Fatalf("panicking job %+v", v)
	}
}

func TestRecover(t *testing.T) {
	h := newHarness(t, Options{})
	col, _ := h.srv.App.FindCollectionByNameOrId(Collection)
	ids := map[Status]string{}
	for _, s := range []Status{Running, Queued, Succeeded} {
		rec := core.NewRecord(col)
		rec.Set("kind", "app.deploy")
		rec.Set("status", string(s))
		if err := h.srv.App.Save(rec); err != nil {
			t.Fatal(err)
		}
		ids[s] = rec.Id
	}
	if err := os.WriteFile(h.r.LogPath(ids[Running]), []byte("pulling\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	n, err := h.r.Recover()
	if err != nil || n != 2 {
		t.Fatalf("Recover: %d, %v", n, err)
	}
	if v := h.view(t, ids[Running]); v.Status != string(Failed) || v.Error != RestartedRunning || v.Finished == "" {
		t.Fatalf("running job %+v", v)
	}
	if v := h.view(t, ids[Queued]); v.Status != string(Failed) || v.Error != RestartedQueued {
		t.Fatalf("queued job %+v", v)
	}
	if v := h.view(t, ids[Succeeded]); v.Status != string(Succeeded) || v.Error != "" {
		t.Fatalf("finished job changed %+v", v)
	}
	if log, _ := os.ReadFile(h.r.LogPath(ids[Running])); !strings.Contains(string(log), RestartedRunning+".") {
		t.Fatalf("log:\n%s", log)
	}
}

// realtimeClient registers a subscriber to topic, signed in as token's account (or no one).
func realtimeClient(t *testing.T, h *harness, topic, token string) *subscriptions.DefaultClient {
	t.Helper()
	c := subscriptions.NewDefaultClient()
	c.Subscribe(topic)
	if token != "" {
		rec, err := h.srv.App.FindAuthRecordByToken(token, core.TokenTypeAuth)
		if err != nil {
			t.Fatal(err)
		}
		c.Set(apis.RealtimeClientAuthKey, rec)
	}
	h.srv.App.SubscriptionsBroker().Register(c)
	t.Cleanup(func() { h.srv.App.SubscriptionsBroker().Unregister(c.Id()) })
	return c
}

func TestProgressIsThrottledAndBroadcast(t *testing.T) {
	h := newHarness(t, Options{ProgressEvery: 150 * time.Millisecond})
	reported := make(chan struct{})
	var once sync.Once
	var j *Job
	ready := make(chan struct{})
	fn := func(ctx context.Context, job *Job) error {
		<-ready
		for i := 1; i <= 10; i++ {
			job.Progress(float64(i*5), "Pulling images")
		}
		select {
		case <-reported:
		case <-ctx.Done():
		}
		return nil
	}
	// Subscribers need the id, so the job waits for them before it reports.
	j, _ = h.r.Start("user:1", "app.deploy", "", fn)
	admin := realtimeClient(t, h, Topic(j.ID), h.admin)
	shares := realtimeClient(t, h, Topic(j.ID), h.shares)
	anon := realtimeClient(t, h, Topic(j.ID), "")
	close(ready)

	var got []View
	deadline := time.After(5 * time.Second)
	for len(got) == 0 || got[len(got)-1].Status != string(Succeeded) {
		select {
		case m := <-admin.Channel():
			var v View
			if err := json.Unmarshal(m.Data, &v); err != nil || m.Name != Topic(j.ID) {
				t.Fatalf("message %s %s: %v", m.Name, m.Data, err)
			}
			got = append(got, v)
			if v.Progress == 50 {
				once.Do(func() { close(reported) })
			}
		case <-shares.Channel():
			t.Fatal("a shares-only account received a job update")
		case <-anon.Channel():
			t.Fatal("an anonymous client received a job update")
		case <-deadline:
			t.Fatalf("updates so far: %+v", got)
		}
	}
	// Ten reports inside one interval make one save, with the latest values. The running update may have been sent
	// before the subscribers registered, so it isn't counted.
	var progress []View
	for _, v := range got {
		if v.Status == string(Running) && v.Progress > 0 {
			progress = append(progress, v)
		}
	}
	if len(progress) != 1 || progress[0].Progress != 50 || progress[0].Message != "Pulling images" {
		t.Fatalf("progress updates %+v", progress)
	}
}

func TestLog(t *testing.T) {
	h := newHarness(t, Options{FollowEvery: 10 * time.Millisecond})
	b := newBlocker()
	j, _ := h.r.Start("user:1", "app.deploy", "app:x", func(ctx context.Context, j *Job) error {
		j.Logf("pulling %s", "nextcloud:31")
		if err := b.fn(ctx, j); err != nil {
			return err
		}
		j.Logf("line one\nline two\r\n")
		return nil
	})
	waitClosed(t, b.started, "job")

	// Follow while it runs, then let it finish: the stream ends by itself with the job.
	followed := make(chan *httptest.ResponseRecorder)
	go func() { followed <- h.do(http.MethodGet, "/api/yard/jobs/"+j.ID+"/log?follow=1", h.admin) }()
	time.Sleep(50 * time.Millisecond)
	close(b.release)
	var rec *httptest.ResponseRecorder
	select {
	case rec = <-followed:
	case <-time.After(5 * time.Second):
		t.Fatal("followed log did not end with the job")
	}
	body := rec.Body.String()
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "text/event-stream" {
		t.Fatalf("follow: %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	for _, want := range []string{"pulling nextcloud:31\n\n", "line one\n\n", "line two\n\n", "Finished.\n\n", "event: end\ndata: {"} {
		if !strings.Contains(body, want) {
			t.Fatalf("follow body lacks %q:\n%s", want, body)
		}
	}
	if !strings.Contains(body, `"status":"succeeded"`) || strings.Contains(body, "\r") {
		t.Fatalf("end event:\n%s", body)
	}

	// Plain text once it's over.
	rec = h.do(http.MethodGet, "/api/yard/jobs/"+j.ID+"/log", h.admin)
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/plain") {
		t.Fatalf("log: %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	lines := strings.Split(strings.TrimSpace(rec.Body.String()), "\n")
	if len(lines) != 4 || !strings.HasSuffix(lines[0], " pulling nextcloud:31") || !strings.HasSuffix(lines[2], " line two") {
		t.Fatalf("log lines %q", lines)
	}
	if _, err := time.Parse("2006-01-02T15:04:05Z", strings.Fields(lines[0])[0]); err != nil {
		t.Fatalf("line stamp: %v", err)
	}
	if fi, err := os.Stat(h.r.LogPath(j.ID)); err != nil || (fi.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/') {
		t.Fatalf("log file mode: %v %v", fi, err)
	}
}

func TestEndpoints(t *testing.T) {
	h := newHarness(t, Options{})
	done1, _ := h.r.Start("user:1", "app.deploy", "app:x", func(context.Context, *Job) error { return nil })
	h.wait(t, done1)
	done2, _ := h.r.Start("user:1", "backup.run", "app:y", func(context.Context, *Job) error { return nil })
	h.wait(t, done2)
	b := newBlocker()
	running, _ := h.r.Start("user:1", "app.update", "app:x", b.fn)
	waitClosed(t, b.started, "job")

	paths := []struct{ method, path string }{
		{http.MethodGet, "/api/yard/jobs"},
		{http.MethodGet, "/api/yard/jobs/" + done1.ID},
		{http.MethodGet, "/api/yard/jobs/" + done1.ID + "/log"},
		{http.MethodPost, "/api/yard/jobs/" + done1.ID + "/cancel"},
	}
	for _, p := range paths {
		if rec := h.do(p.method, p.path, ""); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without a session: %d", p.method, p.path, rec.Code)
		}
		if rec := h.do(p.method, p.path, h.shares); rec.Code != http.StatusForbidden {
			t.Errorf("%s %s as shares-only: %d", p.method, p.path, rec.Code)
		}
	}

	list := func(query string) []View {
		rec := h.do(http.MethodGet, "/api/yard/jobs"+query, h.admin)
		if rec.Code != http.StatusOK {
			t.Fatalf("list%s: %d %s", query, rec.Code, rec.Body)
		}
		var vs []View
		if err := json.Unmarshal(rec.Body.Bytes(), &vs); err != nil {
			t.Fatal(err)
		}
		return vs
	}
	if vs := list(""); len(vs) != 3 || vs[0].ID != running.ID || vs[2].ID != done1.ID {
		t.Fatalf("list %+v", vs)
	}
	if vs := list("?resource=app:x&limit=1"); len(vs) != 1 || vs[0].ID != running.ID {
		t.Fatalf("filtered list %+v", vs)
	}
	if vs := list("?resource=app:z"); len(vs) != 0 {
		t.Fatalf("empty list %+v", vs)
	}
	for _, bad := range []string{"0", "201", "x"} {
		if rec := h.do(http.MethodGet, "/api/yard/jobs?limit="+bad, h.admin); rec.Code != http.StatusBadRequest {
			t.Errorf("limit=%s: %d", bad, rec.Code)
		}
	}

	rec := h.do(http.MethodGet, "/api/yard/jobs/"+done2.ID, h.admin)
	var v View
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &v) != nil || v.Kind != "backup.run" || v.Status != string(Succeeded) {
		t.Fatalf("get: %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "logPath") {
		t.Fatal("the log path is exposed")
	}
	if rec := h.do(http.MethodGet, "/api/yard/jobs/nope", h.admin); rec.Code != http.StatusNotFound {
		t.Fatalf("missing job: %d", rec.Code)
	}
	if rec := h.do(http.MethodPost, "/api/yard/jobs/"+done1.ID+"/cancel", h.admin); rec.Code != http.StatusConflict {
		t.Fatalf("cancel a finished job: %d", rec.Code)
	}
	if rec := h.do(http.MethodPost, "/api/yard/jobs/"+running.ID+"/cancel", h.admin); rec.Code != http.StatusOK {
		t.Fatalf("cancel: %d %s", rec.Code, rec.Body)
	}
	if v := h.wait(t, running); v.Status != string(Cancelled) {
		t.Fatalf("cancelled job %+v", v)
	}
	entries, err := h.srv.App.FindAllRecords("audit")
	if err != nil || len(entries) != 1 || entries[0].GetString("action") != "job.cancel" || entries[0].GetString("target") != running.ID {
		t.Fatalf("audit %v %v", entries, err)
	}
}

func TestStopRequestedTellsACancelFromAShutdown(t *testing.T) {
	h := newHarness(t, Options{})
	seen := make(chan bool, 2)
	fn := func(ctx context.Context, j *Job) error {
		<-ctx.Done()
		seen <- j.StopRequested()
		return ctx.Err()
	}
	jc, _ := h.r.Start("user:1", "backup.run", "backup:a", fn)
	waitStarted(t, h, jc)
	if err := h.r.Cancel(jc.ID); err != nil {
		t.Fatal(err)
	}
	if !<-seen {
		t.Error("a person's cancel is not reported as one")
	}
	h.wait(t, jc)

	js, _ := h.r.Start("system", "backup.run", "backup:b", fn)
	waitStarted(t, h, js)
	if err := h.r.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if <-seen {
		t.Error("a shutdown is reported as a person's cancel")
	}
}

// waitStarted waits until the job's record says it runs.
func waitStarted(t *testing.T, h *harness, j *Job) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if h.view(t, j.ID).Status == string(Running) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("job %s did not start", j.ID)
}
