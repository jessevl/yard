// @file compass_test.go
// @description Compass's part of a suite app (compass.go): the address, the app's own token and the private network at install and through the suite-apps job, taken out again when Compass or the app's switch goes off, a new token on request, and nothing changed (no recreate) while Compass cannot make a token.
package suite

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"yard/internal/compose"
)

// fakeCompass is Compass as the suite sees it.
type fakeCompass struct {
	mu     sync.Mutex
	on     bool
	off    map[string]bool
	down   bool
	issued map[string]int
	// made counts EnsureNetwork by app; dropped lists DropNetwork's apps.
	made    map[string]int
	dropped []string
}

func (f *fakeCompass) Want(id string) (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return "http://compass:8040", f.on && !f.off[id]
}

func (f *fakeCompass) Ready() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.on && !f.down
}

func (f *fakeCompass) EnsureNetwork(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.made == nil {
		f.made = map[string]int{}
	}
	f.made[id]++
	return nil
}

func (f *fakeCompass) DropNetwork(_ context.Context, id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.dropped = append(f.dropped, id)
}

func (f *fakeCompass) IssueToken(_ context.Context, id string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return "", errors.New("compass is not answering")
	}
	if f.issued == nil {
		f.issued = map[string]int{}
	}
	f.issued[id]++
	return "tok-" + id + "-" + strings.Repeat("x", f.issued[id]), nil
}

func (f *fakeCompass) set(fn func(f *fakeCompass)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(f)
}

func connected(t *testing.T, h *harness, id, prefix string) bool {
	t.Helper()
	text, err := h.dep.ComposeText(id)
	if err != nil {
		t.Fatal(err)
	}
	env := h.envOf(t, id)
	lines := strings.Contains(text, prefix+"_COMPASS_URL: ${"+prefix+"_COMPASS_URL}") && strings.Contains(text, prefix+"_COMPASS_TOKEN: ${"+prefix+"_COMPASS_TOKEN}")
	vars := strings.Contains(env, prefix+"_COMPASS_URL=http://compass:8040\n") && strings.Contains(env, prefix+"_COMPASS_TOKEN=tok-")
	joined := compose.HasNetwork(text, id, CompassNetwork(id))
	if lines != vars || vars != joined {
		t.Fatalf("%s half connected: lines %v vars %v network %v\n%s\n%s", id, lines, vars, joined, text, env)
	}
	return lines
}

func TestCompassAtInstallAndOnOff(t *testing.T) {
	h := newHarness(t, ports("lighthouse", "reel")(t))
	fc := &fakeCompass{on: true}
	h.svc.SetCompass(fc)
	installAt(t, h, "lighthouse", "")
	if !connected(t, h, "lighthouse", "LIGHTHOUSE") {
		t.Fatal("not connected at install")
	}
	// The first compose up already had it: no job, no second recreate.
	awaitSuiteApps(t, h, 0)
	if fc.made["lighthouse"] == 0 {
		t.Error("the app's network was not made before the install")
	}
	// The token never reaches a log, a job or an audit record.
	if all := h.everythingYardKeeps(t); strings.Contains(all, "tok-lighthouse") {
		t.Error("the token leaked")
	}

	// The app's switch goes off: the lines, the variables and the network go.
	fc.set(func(f *fakeCompass) { f.off = map[string]bool{"lighthouse": true} })
	h.svc.SyncCompass("user:x", "", false)
	awaitSuiteApps(t, h, 1)
	if connected(t, h, "lighthouse", "LIGHTHOUSE") {
		t.Fatal("still connected")
	}
	text, _ := h.dep.ComposeText("lighthouse")
	if strings.Contains(text, "networks:") {
		t.Errorf("network lines left:\n%s", text)
	}
	// Once the app no longer names it, its network goes.
	if fc.dropped == nil || fc.dropped[0] != "lighthouse" {
		t.Errorf("dropped %q", fc.dropped)
	}
	// Nothing to do a second time.
	h.svc.SyncCompass("user:x", "", false)
	awaitSuiteApps(t, h, 1)

	// On again: a fresh token.
	fc.set(func(f *fakeCompass) { f.off = nil })
	h.svc.SyncCompass("user:x", "lighthouse", false)
	awaitSuiteApps(t, h, 2)
	if !connected(t, h, "lighthouse", "LIGHTHOUSE") || !strings.Contains(h.envOf(t, "lighthouse"), "tok-lighthouse-xx\n") {
		t.Fatalf("not connected again:\n%s", h.envOf(t, "lighthouse"))
	}
	// renew asks for another token even though the files are current.
	h.svc.SyncCompass("user:x", "lighthouse", true)
	awaitSuiteApps(t, h, 3)
	if !strings.Contains(h.envOf(t, "lighthouse"), "tok-lighthouse-xxx\n") {
		t.Fatalf("not renewed:\n%s", h.envOf(t, "lighthouse"))
	}
	if tok, ok := h.svc.CompassToken("lighthouse"); !ok || tok != "tok-lighthouse-xxx" {
		t.Errorf("CompassToken = %q %v", tok, ok)
	}
	if apps := h.svc.CompassApps(); len(apps) != 1 || !apps[0].Connected {
		t.Errorf("CompassApps = %+v", apps)
	}

	// Compass off: every app loses it.
	fc.set(func(f *fakeCompass) { f.on = false })
	h.svc.SyncCompass("user:x", "", false)
	awaitSuiteApps(t, h, 4)
	if connected(t, h, "lighthouse", "LIGHTHOUSE") {
		t.Fatal("still connected after off")
	}
}

func TestCompassReelKeepsTheMediaNetwork(t *testing.T) {
	h := newHarness(t, ports("reel")(t))
	h.svc.SetMedia(&fakeStack{join: MediaJoin{Root: "/mnt/data/media-stack", UID: 997, GID: 996}})
	fc := &fakeCompass{on: true}
	h.svc.SetCompass(fc)
	installAt(t, h, "reel", "")
	if !connected(t, h, "reel", "REEL") {
		t.Fatal("reel not connected")
	}
	text, _ := h.dep.ComposeText("reel")
	if !compose.HasNetwork(text, "reel", "yard-media") || strings.Contains(text, "- default") {
		t.Fatalf("reel's networks:\n%s", text)
	}
	fc.set(func(f *fakeCompass) { f.on = false })
	h.svc.SyncCompass("system", "", false)
	awaitSuiteApps(t, h, 1)
	text, _ = h.dep.ComposeText("reel")
	if !compose.HasNetwork(text, "reel", "yard-media") || strings.Contains(text, CompassNetwork("reel")) {
		t.Fatalf("reel's networks after off:\n%s", text)
	}
}

func TestCompassDownLeavesTheAppAlone(t *testing.T) {
	h := newHarness(t, ports("lighthouse")(t))
	fc := &fakeCompass{on: true, down: true}
	h.svc.SetCompass(fc)
	installAt(t, h, "lighthouse", "")
	if connected(t, h, "lighthouse", "LIGHTHOUSE") {
		t.Fatal("connected without a token")
	}
	// The install's own sync already found Compass down once.
	before := len(suiteAppsJobs(t, h))
	awaitSuiteApps(t, h, before)
	ups := len(h.upsBy["lighthouse"])
	// Compass cannot answer: no job (nor an audit entry) at all, and no recreate, however often it is asked.
	h.svc.SyncCompass("system", "", false)
	h.svc.Sync("system", "lighthouse")
	awaitSuiteApps(t, h, before)
	if len(h.upsBy["lighthouse"]) != ups {
		t.Error("recreated while Compass was down")
	}
	// Compass up: connected.
	fc.set(func(f *fakeCompass) { f.down = false })
	h.svc.SyncCompass("system", "", false)
	awaitSuiteApps(t, h, before+1)
	if !connected(t, h, "lighthouse", "LIGHTHOUSE") {
		t.Fatal("not connected once Compass answered")
	}
}

func TestCompassRefusedFileCountsAsCurrent(t *testing.T) {
	h := newHarness(t, ports("lighthouse")(t))
	fc := &fakeCompass{on: true}
	h.svc.SetCompass(fc)
	installAt(t, h, "lighthouse", "")
	before := len(suiteAppsJobs(t, h))
	// The person rewrote the networks in flow style: Yard cannot add Compass's network safely.
	text, _ := h.dep.ComposeText("lighthouse")
	text, err := compose.RemoveNetwork(text, "lighthouse", CompassNetwork("lighthouse"))
	if err != nil {
		t.Fatal(err)
	}
	text = strings.Replace(text, "    volumes:\n      - ./data:/data\n", "    networks: [default]\n    volumes:\n      - ./data:/data\n", 1)
	if !strings.Contains(text, "networks: [default]") {
		t.Fatalf("no flow list:\n%s", text)
	}
	h.writeCompose(t, "lighthouse", text)
	// The first run brings what it can (nothing here: the lines and the token are there) and no job follows.
	for range 3 {
		h.svc.SyncCompass("system", "", false)
	}
	awaitSuiteApps(t, h, before)
	apps := h.svc.CompassApps()
	if len(apps) != 1 || apps[0].Connected || !strings.Contains(apps[0].Problem, "cannot change safely") {
		t.Fatalf("CompassApps = %+v", apps)
	}
	// network_mode: the same, with its own words.
	h.writeCompose(t, "lighthouse", strings.Replace(text, "    networks: [default]\n", "    network_mode: host\n", 1))
	h.svc.SyncCompass("system", "", false)
	awaitSuiteApps(t, h, before)
	if apps := h.svc.CompassApps(); !strings.Contains(apps[0].Problem, "network mode of its own") {
		t.Fatalf("CompassApps = %+v", apps)
	}
}

func TestCompassLeavesAStoppedAppStopped(t *testing.T) {
	h := newHarness(t, ports("lighthouse")(t))
	fc := &fakeCompass{on: true}
	h.svc.SetCompass(fc)
	installAt(t, h, "lighthouse", "")
	before := len(suiteAppsJobs(t, h))
	ups := len(h.upsBy["lighthouse"])
	running := false
	h.svc.opts.AppRunning = func(context.Context, string) bool { return running }
	// Compass goes off while the app is stopped: nothing is queued, the app is not started.
	fc.set(func(f *fakeCompass) { f.on = false })
	h.svc.SyncCompass("system", "", false)
	awaitSuiteApps(t, h, before)
	if len(h.upsBy["lighthouse"]) != ups || !connected(t, h, "lighthouse", "LIGHTHOUSE") {
		t.Fatal("a stopped app was changed")
	}
	// It runs again: the next run takes it off Compass.
	running = true
	h.svc.SyncCompass("system", "", false)
	awaitSuiteApps(t, h, before+1)
	if connected(t, h, "lighthouse", "LIGHTHOUSE") {
		t.Fatal("still connected")
	}
}

func TestCompassNetworkMadeBeforeARetry(t *testing.T) {
	h := newHarness(t, ports("lighthouse")(t))
	fc := &fakeCompass{on: true}
	h.svc.SetCompass(fc)
	installAt(t, h, "lighthouse", "")
	// Compass is off now but the file still names the network (a failed app, a restore): the network is made before
	// compose starts the app, so it can start.
	fc.set(func(f *fakeCompass) { f.on = false; f.made = nil })
	h.svc.PrepareUp(context.Background(), "lighthouse")
	if fc.made["lighthouse"] != 1 {
		t.Errorf("made %v", fc.made)
	}
	// Not for an app whose file does not name it, nor for an app that is not the suite's.
	text, _ := h.dep.ComposeText("lighthouse")
	text, _ = compose.RemoveNetwork(text, "lighthouse", CompassNetwork("lighthouse"))
	h.writeCompose(t, "lighthouse", text)
	h.svc.PrepareUp(context.Background(), "lighthouse")
	h.svc.PrepareUp(context.Background(), "nextcloud")
	if fc.made["lighthouse"] != 1 || len(fc.made) != 1 {
		t.Errorf("made %v", fc.made)
	}
}
