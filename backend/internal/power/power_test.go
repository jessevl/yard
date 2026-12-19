// @file power_test.go
// @description Tests for power: the stop order and the reboot call, apps started again after boot, a refused reboot, the schedule (time zone, days, busy retry, give-up, once a day) and the endpoints' authorization, confirmation and busy rules.
package power

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"

	"yard/internal/auth"
	"yard/internal/confirm"
	"yard/internal/docker"
	"yard/internal/jobs"
	"yard/internal/sysbus"
	"yard/internal/testutil"
)

// engine is a Docker engine with a fixed container list that records stops and starts.
type engine struct {
	docker.Engine
	mu      sync.Mutex
	list    []docker.Container
	events  []string
	failOn  string
	offline bool
	// status overrides a container's Status line (for health checks), by ID.
	status map[string]string
}

func (e *engine) Containers(context.Context) ([]docker.Container, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.offline {
		return nil, errors.New("docker is down")
	}
	out := slices.Clone(e.list)
	for i := range out {
		if s, ok := e.status[out[i].ID]; ok {
			out[i].Status = s
		}
	}
	return out, nil
}

func (e *engine) StopContainer(_ context.Context, id string, _ time.Duration) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.events = append(e.events, "stop "+id)
	if id == e.failOn {
		return errors.New("stuck")
	}
	return nil
}

func (e *engine) StartContainer(_ context.Context, id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.events = append(e.events, "start "+id)
	return nil
}

func (e *engine) log() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.events)
}

func ctr(id, project, service, dependsOn, state string) docker.Container {
	labels := map[string]string{}
	if project != "" {
		labels[docker.LabelProject], labels[docker.LabelService] = project, service
	}
	if dependsOn != "" {
		labels["com.docker.compose.depends_on"] = dependsOn
	}
	return docker.Container{ID: id, Names: []string{"/" + id}, State: state, Labels: labels}
}

func containers() []docker.Container {
	system := ctr("yard", "", "", "", "running")
	system.Labels["yard.run.schema"] = "1"
	return []docker.Container{
		ctr("paperless-db", "paperless", "db", "", "running"),
		ctr("paperless-redis", "paperless", "redis", "", "running"),
		ctr("paperless-web", "paperless", "web", "db:service_started:false,redis:service_started:false", "running"),
		ctr("immich-db", "immich", "db", "", "running"),
		ctr("immich-app", "immich", "app", "db:service_healthy:true", "running"),
		ctr("standalone", "", "", "", "running"),
		ctr("old-stopped", "oldapp", "x", "", "exited"),
		system,
	}
}

// failingBus refuses to reboot, to test that the apps come back.
type failingBus struct{ sysbus.Bus }

func (failingBus) Reboot(context.Context, string, string) error { return errors.New("polkit said no") }

type harness struct {
	srv    *testutil.Server
	svc    *Service
	docker *engine
	bus    *sysbus.Fake
	runner *jobs.Runner
	now    time.Time
	audits []sysbus.Record
	admin  string
	other  string
	tokens *confirm.Store
}

func newHarness(t *testing.T, wrap func(sysbus.Bus) sysbus.Bus) *harness {
	t.Helper()
	h := &harness{docker: &engine{list: containers()}, now: time.Date(2026, 10, 30, 3, 0, 0, 0, time.UTC)}
	h.tokens = confirm.New(func() time.Time { return h.now })
	h.bus = sysbus.NewFake(sysbus.Options{
		Audit:   func(r sysbus.Record) { h.audits = append(h.audits, r) },
		Confirm: func(token, action string) bool { return h.tokens.Valid(token, action, confirm.TargetHost) },
	})
	var bus sysbus.Bus = h.bus
	if wrap != nil {
		bus = wrap(h.bus)
	}
	h.srv = testutil.NewServer(t, func(app *tests.TestApp) {
		r, err := jobs.New(app, jobs.Options{DataRoot: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		r.ShutdownOnCleanup(t)
		h.runner = r
		h.svc = New(app, Options{Docker: h.docker, Bus: bus, Confirm: h.tokens, Jobs: r, Now: func() time.Time { return h.now },
			ResumeAttempts: 2, ResumeEvery: time.Millisecond})
		app.OnServe().BindFunc(func(se *core.ServeEvent) error {
			h.svc.Routes(se.Router)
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

func TestRestartCleanlyStopsInReverseDependencyOrder(t *testing.T) {
	h := newHarness(t, nil)
	if err := h.svc.RestartCleanly(context.Background(), "user:abc", "an update needs it"); err != nil {
		t.Fatal(err)
	}
	// Per app, dependents before what they depend on; apps by name; loose containers last; Yard's own and stopped ones never.
	want := []string{
		"stop immich-app", "stop immich-db",
		"stop paperless-web", "stop paperless-redis", "stop paperless-db",
		"stop standalone",
	}
	if got := h.docker.log(); !slices.Equal(got, want) {
		t.Fatalf("stops\n%v\nwant\n%v", got, want)
	}
	if h.bus.Power() != "reboot" {
		t.Fatalf("power = %q", h.bus.Power())
	}
	var sawReboot bool
	for _, c := range h.bus.Calls() {
		if c.Method == "Reboot" {
			sawReboot = true
			if c.Actor != "user:abc" {
				t.Errorf("reboot actor %q", c.Actor)
			}
		}
	}
	if !sawReboot || len(h.audits) != 1 || h.audits[0].Action != sysbus.ActionReboot {
		t.Fatalf("audit %+v", h.audits)
	}
	// The record of what to start again is in the start order, the reverse of the stop order.
	st, err := h.svc.read()
	if err != nil || st.Pending == nil || st.Pending.Action != "restart" || st.Pending.Reason != "an update needs it" {
		t.Fatalf("pending %+v, %v", st.Pending, err)
	}
	var names []string
	for _, c := range st.Pending.Containers {
		names = append(names, c.Name)
	}
	if !slices.Equal(names, []string{"standalone", "paperless-db", "paperless-redis", "paperless-web", "immich-db", "immich-app"}) {
		t.Fatalf("pending order %v", names)
	}
	// Audit entry in Yard's log says why.
	recs, _ := h.srv.App.FindAllRecords("audit")
	found := false
	for _, r := range recs {
		found = found || (r.GetString("action") == "host.power" && strings.Contains(r.GetString("detail"), "an update needs it"))
	}
	if !found {
		t.Fatal("no host.power audit record")
	}
}

func TestResumeStartsAppsAgainOnceAndOnlyOnce(t *testing.T) {
	h := newHarness(t, nil)
	if err := h.svc.RestartCleanly(context.Background(), "system", "test"); err != nil {
		t.Fatal(err)
	}
	h.docker.mu.Lock()
	h.docker.events = nil
	h.docker.mu.Unlock()

	// After boot Docker answers late: Resume waits for it.
	h.docker.offline = true
	go func() {
		time.Sleep(2 * time.Millisecond)
		h.docker.mu.Lock()
		h.docker.offline = false
		h.docker.mu.Unlock()
	}()
	h.svc.opts.ResumeAttempts = 200
	h.svc.Resume(context.Background())
	want := []string{"start standalone", "start paperless-db", "start paperless-redis", "start paperless-web", "start immich-db", "start immich-app"}
	if got := h.docker.log(); !slices.Equal(got, want) {
		t.Fatalf("starts %v", got)
	}
	h.svc.Resume(context.Background())
	if len(h.docker.log()) != len(want) {
		t.Fatal("a second Resume started containers again")
	}
	if st, _ := h.svc.read(); st.Pending != nil {
		t.Fatal("pending not cleared")
	}
	// The feed says the apps are back.
	recs, _ := h.srv.App.FindAllRecords("events")
	if len(recs) == 0 {
		t.Fatal("no activity entry")
	}
}

func TestResumeIgnoresAStaleRestartButNotAShutdown(t *testing.T) {
	h := newHarness(t, nil)
	if err := h.svc.RestartCleanly(context.Background(), "system", "old"); err != nil {
		t.Fatal(err)
	}
	h.now = h.now.Add(30 * time.Hour)
	before := len(h.docker.log())
	h.svc.Resume(context.Background())
	if len(h.docker.log()) != before {
		t.Fatal("started apps from a restart 30 hours ago")
	}

	h2 := newHarness(t, nil)
	if err := h2.svc.ShutDownCleanly(context.Background(), "system", "holiday"); err != nil {
		t.Fatal(err)
	}
	if h2.bus.Power() != "poweroff" {
		t.Fatalf("power %q", h2.bus.Power())
	}
	h2.now = h2.now.Add(10 * 24 * time.Hour)
	before = len(h2.docker.log())
	h2.svc.Resume(context.Background())
	if len(h2.docker.log()) == before {
		t.Fatal("apps were not started at the first boot after a shutdown")
	}
}

func TestRefusedRebootBringsAppsBack(t *testing.T) {
	h := newHarness(t, func(b sysbus.Bus) sysbus.Bus { return failingBus{b} })
	err := h.svc.RestartCleanly(context.Background(), "system", "test")
	if err == nil || !strings.Contains(err.Error(), "polkit said no") {
		t.Fatalf("err %v", err)
	}
	log := h.docker.log()
	if len(log) != 12 || log[6] != "start standalone" {
		t.Fatalf("events %v", log)
	}
	if st, _ := h.svc.read(); st.Pending != nil {
		t.Fatal("pending kept after apps were started again")
	}
}

func TestAContainerThatWillNotStopDoesNotBlockTheRestart(t *testing.T) {
	h := newHarness(t, nil)
	h.docker.failOn = "immich-db"
	if err := h.svc.RestartCleanly(context.Background(), "system", "test"); err != nil {
		t.Fatal(err)
	}
	if h.bus.Power() != "reboot" {
		t.Fatal("did not reboot")
	}
}

func TestScheduleRunsOnceADayInTheHostTimeZone(t *testing.T) {
	h := newHarness(t, nil)
	enable := func(days ...int) {
		if _, err := h.svc.update(func(st *state) {
			st.Schedule = Schedule{Enabled: true, Time: "04:00", Days: days}
		}); err != nil {
			t.Fatal(err)
		}
	}
	tick := func(at time.Time) bool {
		t.Helper()
		ran, err := h.svc.Tick(context.Background(), at)
		if err != nil {
			t.Fatal(err)
		}
		return ran
	}
	utc := func(hh, mm int) time.Time { return time.Date(2026, 10, 30, hh, mm, 0, 0, time.UTC) }

	// Disabled: nothing.
	if tick(utc(5, 0)) {
		t.Fatal("ran while disabled")
	}
	enable()
	// The fake host is on Europe/Amsterdam (UTC+1 on 30 October), so 04:00 local is 03:00 UTC.
	if tick(utc(2, 59)) {
		t.Fatal("ran before its time")
	}
	if !tick(utc(3, 0)) || h.bus.Power() != "reboot" {
		t.Fatal("did not run at 04:00 local")
	}
	// Never twice in a day.
	if tick(utc(3, 5)) || tick(utc(20, 0)) {
		t.Fatal("ran twice in a day")
	}
	// A weekday filter: 31 October 2026 is a Saturday (6); only Sundays (0) is not today.
	h2 := newHarness(t, nil)
	h2.svc.update(func(st *state) { st.Schedule = Schedule{Enabled: true, Time: "04:00", Days: []int{0}} })
	if ran, _ := h2.svc.Tick(context.Background(), utc(5, 0)); ran {
		t.Fatal("ran on a day that is not chosen")
	}
	h2.svc.update(func(st *state) { st.Schedule.Days = []int{5} }) // Friday is 30 October
	if ran, _ := h2.svc.Tick(context.Background(), utc(5, 0)); !ran {
		t.Fatal("did not run on its day")
	}
}

func TestScheduleWaitsForABusyHostThenGivesUp(t *testing.T) {
	h := newHarness(t, nil)
	if _, err := h.svc.update(func(st *state) { st.Schedule = Schedule{Enabled: true, Time: "04:00", Days: []int{}} }); err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	j, err := h.runner.Start("system", "backup.run", "backup:nightly", func(ctx context.Context, _ *jobs.Job) error {
		<-release
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { close(release); <-h.runner.Done(j.ID) }()

	at := func(hh, mm int) time.Time { return time.Date(2026, 10, 30, hh, mm, 0, 0, time.UTC) }
	if busy := h.svc.Busy(); len(busy) != 1 || busy[0] != "backup.run backup:nightly" {
		t.Fatalf("busy %v", busy)
	}
	for _, when := range []time.Time{at(3, 0), at(3, 30), at(4, 59)} {
		if ran, err := h.svc.Tick(context.Background(), when); ran || err != nil {
			t.Fatalf("ran while a backup was running: %v %v", ran, err)
		}
	}
	if len(h.docker.log()) != 0 || h.bus.Power() != "" {
		t.Fatal("stopped apps while busy")
	}
	// Two hours past the time: skipped for the day, with a note in the feed.
	if ran, _ := h.svc.Tick(context.Background(), at(5, 1)); ran {
		t.Fatal("ran after giving up")
	}
	if st, _ := h.svc.read(); st.Schedule.LastRun != "2026-10-30" {
		t.Fatalf("lastRun %q", st.Schedule.LastRun)
	}
	recs, _ := h.srv.App.FindAllRecords("events")
	if len(recs) != 1 || !strings.Contains(recs[0].GetString("title"), "skipped") {
		t.Fatalf("activity %d", len(recs))
	}
}

func (h *harness) call(method, path, tok string, body string) (int, string) {
	return doRequest(h.srv, method, path, tok, body)
}

func TestEndpoints(t *testing.T) {
	h := newHarness(t, nil)
	for _, ep := range []struct{ method, path string }{
		{"GET", "/api/yard/host/power"}, {"PUT", "/api/yard/host/power/schedule"},
		{"POST", "/api/yard/host/power/restart"}, {"POST", "/api/yard/host/power/shutdown"},
	} {
		if code, _ := h.call(ep.method, ep.path, "", "{}"); code != http.StatusUnauthorized {
			t.Errorf("%s %s without a token: %d", ep.method, ep.path, code)
		}
		if code, _ := h.call(ep.method, ep.path, h.other, "{}"); code != http.StatusForbidden {
			t.Errorf("%s %s as shares: %d", ep.method, ep.path, code)
		}
	}
	if len(h.docker.log()) != 0 || h.bus.Power() != "" {
		t.Fatal("an unauthorised request reached the host")
	}

	// The schedule is validated and saved.
	for _, bad := range []string{`{"enabled":true,"time":"4am"}`, `{"enabled":true,"time":"25:00"}`, `{"enabled":true,"time":"04:00","days":[7]}`} {
		if code, _ := h.call("PUT", "/api/yard/host/power/schedule", h.admin, bad); code != http.StatusBadRequest {
			t.Errorf("%s: %d", bad, code)
		}
	}
	code, body := h.call("PUT", "/api/yard/host/power/schedule", h.admin, `{"enabled":true,"time":"03:30","days":[3,1,3]}`)
	if code != 200 || !strings.Contains(body, `"days":[1,3]`) || !strings.Contains(body, `"time":"03:30"`) {
		t.Fatalf("schedule %d %s", code, body)
	}
	if code, body = h.call("GET", "/api/yard/host/power", h.admin, ""); code != 200 || !strings.Contains(body, `"busy":[]`) || !strings.Contains(body, `"enabled":true`) {
		t.Fatalf("state %d %s", code, body)
	}

	// A restart needs the typed name.
	for _, bad := range []string{`{}`, `{"confirm":""}`, `{"confirm":"restart"}`, `{"confirm":"someone-else"}`} {
		if code, _ := h.call("POST", "/api/yard/host/power/restart", h.admin, bad); code != http.StatusBadRequest {
			t.Errorf("restart with %s: %d", bad, code)
		}
	}
	if len(h.docker.log()) != 0 || h.bus.Power() != "" {
		t.Fatal("a refused restart stopped apps")
	}
	code, body = h.call("POST", "/api/yard/host/power/restart", h.admin, `{"confirm":"Orchard"}`) // the display name, any case
	if code != http.StatusAccepted || !strings.Contains(body, `"kind":"host.restart"`) {
		t.Fatalf("restart %d %s", code, body)
	}
	id := between(body, `"jobId":"`, `"`)
	select {
	case <-h.runner.Done(id):
	case <-time.After(5 * time.Second):
		t.Fatal("restart job did not finish")
	}
	if h.bus.Power() != "reboot" || len(h.docker.log()) != 6 {
		t.Fatalf("power %q, events %v", h.bus.Power(), h.docker.log())
	}
}

func TestEndpointsRefuseWhileBusyAndShutDown(t *testing.T) {
	h := newHarness(t, nil)
	release := make(chan struct{})
	j, _ := h.runner.Start("system", "app.update", "app:immich", func(context.Context, *jobs.Job) error { <-release; return nil })
	defer func() { close(release); <-h.runner.Done(j.ID) }()
	code, body := h.call("POST", "/api/yard/host/power/restart", h.admin, `{"confirm":"orchard"}`)
	if code != http.StatusConflict || !strings.Contains(body, "app.update app:immich") {
		t.Fatalf("busy restart %d %s", code, body)
	}
	if len(h.docker.log()) != 0 || h.bus.Power() != "" {
		t.Fatal("busy restart reached the host")
	}
}

func TestShutdownEndpoint(t *testing.T) {
	h := newHarness(t, nil)
	code, body := h.call("POST", "/api/yard/host/power/shutdown", h.admin, `{"confirm":"orchard"}`)
	if code != http.StatusAccepted {
		t.Fatalf("shutdown %d %s", code, body)
	}
	<-h.runner.Done(between(body, `"jobId":"`, `"`))
	if h.bus.Power() != "poweroff" {
		t.Fatalf("power %q", h.bus.Power())
	}
}

// A second restart queued behind the first must not overwrite the saved list with the few containers still running, or the other
// apps would never be started after the boot.
func TestASecondRestartNeverOverwritesTheSavedApps(t *testing.T) {
	h := newHarness(t, nil)
	if err := h.svc.RestartCleanly(context.Background(), "user:1", "first"); err != nil {
		t.Fatal(err)
	}
	first, _ := h.svc.read()
	if first.Pending == nil || len(first.Pending.Containers) != 6 {
		t.Fatalf("saved list after the first restart: %+v", first.Pending)
	}
	h.docker.mu.Lock()
	h.docker.events = nil
	h.docker.mu.Unlock()
	h.bus.Power() // the first reboot was accepted

	err := h.svc.RestartCleanly(context.Background(), "user:1", "second")
	if !errors.Is(err, ErrInProgress) {
		t.Fatalf("second restart: %v", err)
	}
	after, _ := h.svc.read()
	if after.Pending == nil || !slices.Equal(after.Pending.Containers, first.Pending.Containers) || after.Pending.Reason != "first" {
		t.Fatalf("the saved list changed: %+v", after.Pending)
	}
	if len(h.docker.log()) != 0 {
		t.Fatalf("the second restart touched containers: %v", h.docker.log())
	}
	// The endpoint says so at once instead of queueing.
	if code, body := h.call("POST", "/api/yard/host/power/restart", h.admin, `{"confirm":"orchard"}`); code != http.StatusConflict || !strings.Contains(body, "already on its way") {
		t.Fatalf("endpoint while a restart is on its way: %d %s", code, body)
	}
	// After the boot, Resume starts every saved app.
	h.svc.opts.ResumeAttempts = 5
	h.svc.Resume(context.Background())
	if n := len(h.docker.log()); n != 6 {
		t.Fatalf("Resume started %d apps, want 6: %v", n, h.docker.log())
	}
}

// The example box's reboot never takes the process down, so a simulated boot starts the saved apps again, in order.
func TestSimulatedBootStartsAppsAgain(t *testing.T) {
	h := newHarness(t, nil)
	h.svc.opts.SimulateBoot = true
	h.svc.opts.BootDelay = time.Millisecond
	booted := make(chan int, 1)
	h.svc.opts.OnBoot = func() { booted <- strings.Count(strings.Join(h.docker.log(), "\n"), "start ") }
	if err := h.svc.RestartCleanly(context.Background(), "system", "test"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	want := []string{"start standalone", "start paperless-db", "start paperless-redis", "start paperless-web", "start immich-db", "start immich-app"}
	for time.Now().Before(deadline) {
		var starts []string
		for _, l := range h.docker.log() {
			if strings.HasPrefix(l, "start ") {
				starts = append(starts, l)
			}
		}
		if slices.Equal(starts, want) {
			if n := <-booted; n != 0 {
				t.Errorf("the box booted after %d starts", n)
			}
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("starts after the simulated boot: %v", h.docker.log())
}
