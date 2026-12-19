// @file alerts_test.go
// @description Tests for the alerts engine: the acceptance case (an unhealthy container e-mails after 2 minutes), resolution, crash loops, disk and memory thresholds, deduplication and re-sending after a restart.
package alerts

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"yard/internal/docker"
)

const vault = "vaultwarden-vaultwarden-1"

// Acceptance case: the alert for a container that stays unhealthy for 2 minutes arrives by e-mail.
func TestUnhealthyContainerIsEmailedAfterTwoMinutes(t *testing.T) {
	h := newHarness(t, harnessOpts{realNotify: true})
	h.enableEmail(t)
	ctx := context.Background()

	h.box.set(vault, "unhealthy")
	h.eval(t)
	h.clock.Add(2*time.Minute - time.Second)
	h.eval(t)
	if a, ok := h.open(t, "container:"+vault); ok {
		t.Fatalf("opened before 2 minutes: %+v", a)
	}
	h.notify.Tick(ctx)
	if n := h.app.TestMailer.TotalSend(); n != 0 {
		t.Fatalf("%d e-mails before 2 minutes", n)
	}

	h.clock.Add(time.Second)
	h.eval(t)
	a, ok := h.open(t, "container:"+vault)
	if !ok {
		t.Fatal("no alert after 2 minutes")
	}
	if a.Level != LevelFailed || a.Rule != RuleContainer || a.Link != "/apps/vaultwarden" || a.Title != vault+" is unhealthy" {
		t.Fatalf("alert %+v", a)
	}
	h.notify.Tick(ctx)
	var found bool
	for _, m := range h.app.TestMailer.Messages() {
		if m.Subject != "[orchard] Failed: "+vault+" is unhealthy" {
			continue
		}
		found = true
		if len(m.To) != 1 || m.To[0].Address != "jelle@example.com" || !strings.Contains(m.Text, "https://yard.local/apps/vaultwarden") ||
			!strings.Contains(m.Text, "Host: orchard") {
			t.Fatalf("e-mail %+v", m)
		}
	}
	if !found {
		t.Fatalf("no e-mail for the alert; sent: %d", h.app.TestMailer.TotalSend())
	}
	if h.get(t, a.ID).Notified.IsZero() {
		t.Fatal("notified is not set")
	}

	// Deduplicated: another evaluation opens nothing new and sends nothing.
	sent := h.app.TestMailer.TotalSend()
	h.clock.Add(15 * time.Second)
	h.eval(t)
	h.notify.Tick(ctx)
	if b, _ := h.open(t, "container:"+vault); b.ID != a.ID || h.app.TestMailer.TotalSend() != sent {
		t.Fatalf("not deduplicated: %s vs %s, %d e-mails", b.ID, a.ID, h.app.TestMailer.TotalSend())
	}

	// Healthy again: resolved at once, and the resolution is mailed.
	h.box.set(vault, "healthy")
	h.clock.Add(15 * time.Second)
	h.eval(t)
	if _, ok := h.open(t, "container:"+vault); ok {
		t.Fatal("still open after the container is healthy")
	}
	if got := h.get(t, a.ID); got.Resolved.IsZero() || !got.Resolved.Equal(h.clock.Now()) {
		t.Fatalf("resolved %v", got.Resolved)
	}
	h.notify.Tick(ctx)
	if last := h.app.TestMailer.LastMessage(); last.Subject != "[orchard] Resolved: "+vault+" is unhealthy" {
		t.Fatalf("last e-mail %q", last.Subject)
	}
}

func TestRestartingContainerAndHealthEvents(t *testing.T) {
	h := newHarness(t, harnessOpts{})
	// The example box's paperless webserver is in a restart loop from the start.
	h.eval(t)
	h.clock.Add(2 * time.Minute)
	h.eval(t)
	a, ok := h.open(t, "container:paperless-webserver-1")
	if !ok || a.Title != "paperless-webserver-1 keeps restarting" || a.Link != "/apps/paperless" {
		t.Fatalf("restart loop: %+v %v", a, ok)
	}

	// A health_status event starts the clock at the event's time, before any poll sees it.
	h.eng.onEvent(docker.Event{Type: "container", Action: "health_status: unhealthy", Time: h.clock.Now().Unix(),
		Actor: docker.EventActor{Attributes: map[string]string{"name": "drift-drift-1", docker.LabelProject: "drift"}}})
	h.box.set("drift-drift-1", "unhealthy")
	h.clock.Add(2 * time.Minute)
	h.eval(t)
	if _, ok := h.open(t, "container:drift-drift-1"); !ok {
		t.Fatal("no alert 2 minutes after the health event")
	}
}

func TestCrashLoopWithoutHealthCheckNeedsToSettle(t *testing.T) {
	var tr tracked
	t0 := time.Date(2026, 10, 22, 14, 0, 0, 0, time.UTC)
	v, r := classify("restarting", "")
	tr.apply(v, r, t0)
	// Running for a few seconds between restarts doesn't reset the clock…
	v, r = classify("running", "")
	tr.apply(v, r, t0.Add(30*time.Second))
	tr.apply(v, r, t0.Add(80*time.Second))
	if !tr.badSince.Equal(t0) {
		t.Fatalf("bad since %v after a short run", tr.badSince)
	}
	// …a minute of running does.
	tr.apply(v, r, t0.Add(91*time.Second))
	if !tr.badSince.IsZero() {
		t.Fatal("still bad after settling")
	}
	// A starting health check changes nothing; a passing one clears at once.
	tr.apply(bad, "unhealthy", t0)
	v, r = classify("running", docker.HealthStarting)
	tr.apply(v, r, t0.Add(time.Hour))
	if tr.badSince.IsZero() {
		t.Fatal("cleared by a starting health check")
	}
	v, r = classify("running", docker.HealthHealthy)
	tr.apply(v, r, t0.Add(time.Hour))
	if !tr.badSince.IsZero() {
		t.Fatal("not cleared by a passing health check")
	}
}

func TestDiskThresholds(t *testing.T) {
	h := newHarness(t, harnessOpts{})
	step := func(pct uint64) (Alert, bool) {
		h.fs.setUsed(pct)
		h.clock.Add(15 * time.Second)
		h.eval(t)
		return h.open(t, "disk:/srv/data")
	}
	if a, ok := step(80); ok {
		t.Fatalf("80%% opened %+v", a)
	}
	watch, ok := step(85)
	if !ok || watch.Level != LevelWatch || watch.Link != "/storage" || watch.Title != "/srv/data is 85% full" ||
		watch.Detail != "850 GB of 1.0 TB used on /dev/sdb1." {
		t.Fatalf("85%%: %+v", watch)
	}
	failed, ok := step(91)
	if !ok || failed.ID != watch.ID || failed.Level != LevelFailed || failed.Title != "/srv/data is 91% full" {
		t.Fatalf("91%%: %+v", failed)
	}
	// Better again, but still over 80: stays open as watch, without a new notification.
	if a, ok := step(88); !ok || a.ID != watch.ID || a.Level != LevelWatch {
		t.Fatalf("88%%: %+v", a)
	}
	if _, ok := step(60); ok {
		t.Fatal("60% still open")
	}
	var kinds []string
	for _, m := range h.rec.all() {
		if strings.HasPrefix(m.Title, "/srv/data") {
			kinds = append(kinds, m.Level+map[bool]string{true: "/resolved"}[m.Resolved])
		}
	}
	if strings.Join(kinds, ",") != "watch,failed,watch/resolved" {
		t.Fatalf("notifications %v", kinds)
	}
}

func TestMemoryPressure(t *testing.T) {
	h := newHarness(t, harnessOpts{})
	const gb = 1000 * 1000 * 1000
	h.mem.set(MemSample{Total: 16 * gb, Available: 8 * gb, PSISome10: 35})
	h.eval(t)
	h.clock.Add(5*time.Minute - time.Second)
	h.eval(t)
	if _, ok := h.open(t, "memory"); ok {
		t.Fatal("opened before 5 minutes of pressure")
	}
	h.clock.Add(time.Second)
	h.eval(t)
	if a, ok := h.open(t, "memory"); !ok || a.Level != LevelWatch || a.Link != "/resources" {
		t.Fatalf("after 5 minutes: %+v", a)
	}
	h.mem.set(MemSample{Total: 16 * gb, Available: 8 * gb, PSISome10: 2})
	h.eval(t)
	if _, ok := h.open(t, "memory"); ok {
		t.Fatal("still open without pressure")
	}
	// Nearly out of memory opens at once.
	h.mem.set(MemSample{Total: 16 * gb, Available: gb / 2})
	h.eval(t)
	if a, ok := h.open(t, "memory"); !ok || !strings.Contains(a.Detail, "Only 500 MB of 16 GB") {
		t.Fatalf("low memory: %+v", a)
	}
}

func TestDockerFailureResolvesNothing(t *testing.T) {
	h := newHarness(t, harnessOpts{})
	h.eval(t)
	h.clock.Add(2 * time.Minute)
	h.eval(t)
	if _, ok := h.open(t, "container:paperless-webserver-1"); !ok {
		t.Fatal("no alert")
	}
	h.eng.opts.Docker = failing{h.box}
	h.clock.Add(time.Minute)
	h.eval(t)
	if _, ok := h.open(t, "container:paperless-webserver-1"); !ok {
		t.Fatal("a failed container list resolved the alert")
	}
}

type failing struct{ *box }

func (failing) Containers(context.Context) ([]docker.Container, error) {
	return nil, context.DeadlineExceeded
}

func TestUndeliveredOpeningsAreResent(t *testing.T) {
	h := newHarness(t, harnessOpts{})
	h.fs.setUsed(95)
	h.eval(t)
	a, _ := h.open(t, "disk:/srv/data")
	msgs := h.rec.all()
	if len(msgs) != 1 || msgs[0].Delivered == nil {
		t.Fatalf("messages %+v", msgs)
	}
	// As after a restart: the opening was never delivered, so Run queues it again.
	h.eng.resendUndelivered()
	if msgs = h.rec.all(); len(msgs) != 2 || msgs[1].Group != a.ID {
		t.Fatalf("not re-sent: %+v", msgs)
	}
	msgs[1].Delivered(h.clock.Now())
	h.eng.resendUndelivered()
	if n := len(h.rec.all()); n != 2 {
		t.Fatalf("re-sent after delivery: %d messages", n)
	}
	if h.get(t, a.ID).Notified.IsZero() {
		t.Fatal("notified not set")
	}
}

func TestOnChange(t *testing.T) {
	h := newHarness(t, harnessOpts{})
	var got []string
	h.eng.opts.OnChange = func(a Alert, opened bool) {
		got = append(got, a.Key+map[bool]string{true: " opened", false: " resolved"}[opened])
	}
	h.fs.setUsed(85)
	h.eval(t)
	h.fs.setUsed(10)
	h.eval(t)
	if strings.Join(got, ",") != "disk:/srv/data opened,disk:/srv/data resolved" {
		t.Fatalf("OnChange calls %v", got)
	}
}

func TestSmartHealthAlerts(t *testing.T) {
	h := newHarness(t, harnessOpts{})
	h.health.set(nil, DiskIssue{Key: "smart:ZW6EXAMPLE:reallocated", Level: LevelWatch, Title: "data2: 8 sectors were remapped", Detail: "Check your backups."})
	h.eval(t)
	a, ok := h.open(t, "smart:ZW6EXAMPLE:reallocated")
	if !ok || a.Level != LevelWatch || a.Link != "/storage" || a.Rule != RuleSmart {
		t.Fatalf("not opened: %+v", a)
	}
	// A failed read of disk health must not resolve the alert.
	h.health.set(errors.New("lsblk failed"))
	h.eval(t)
	if _, ok := h.open(t, "smart:ZW6EXAMPLE:reallocated"); !ok {
		t.Fatal("resolved by a failed read")
	}
	h.health.set(nil)
	h.eval(t)
	if _, ok := h.open(t, "smart:ZW6EXAMPLE:reallocated"); ok {
		t.Fatal("still open after the finding cleared")
	}
}
