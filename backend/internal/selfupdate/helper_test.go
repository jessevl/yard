// @file helper_test.go
// @description Tests the update helper against the fake engine: the happy path with the exact order of engine calls and the recreated definition, and the rollback paths (never healthy, start refused, old start refused, failure before anything is stopped).
package selfupdate

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func newHelper(t *testing.T, f *fakeEngine, health HealthFunc) *Helper {
	t.Helper()
	dir := t.TempDir()
	return &Helper{
		Engine: f, From: oldCtrID, Image: newRef, JobID: "job1",
		LogPath: filepath.Join(dir, "job.log"), OutcomePath: filepath.Join(dir, "outcome.json"),
		HealthURL: "http://127.0.0.1:7080/api/health", Health: health,
		HealthTimeout: 80 * time.Millisecond, PollEvery: 5 * time.Millisecond,
	}
}

// healthyWhenRunning says Yard is up only while a running container named "yard" uses image.
func healthyWhenRunning(f *fakeEngine, image string) HealthFunc {
	return func(context.Context, string) error {
		c := f.named("yard")
		if c != nil && c.running && (c.body["Image"] == image || (image == oldRef && c.body["Image"] == oldImgID)) {
			return nil
		}
		return errors.New("connection refused")
	}
}

func TestHelperHappyPath(t *testing.T) {
	f := newFakeEngine()
	h := newHelper(t, f, healthyWhenRunning(f, newRef))
	out := h.Run(t.Context())
	if out.Status != StatusSucceeded {
		t.Fatalf("outcome = %+v", out)
	}
	want := strings.Join([]string{
		"create yard-next",
		"stop yard",
		"rename yard -> yard-previous",
		"rename yard-next -> yard",
		"start yard (" + newRef + ")",
		"remove yard-previous",
	}, "\n")
	if got := f.opsText(); got != want {
		t.Fatalf("engine calls:\n%s\nwant:\n%s", got, want)
	}
	if len(f.ctrs) != 1 {
		t.Fatalf("containers left = %d", len(f.ctrs))
	}
	c := f.named("yard")
	if !c.running || c.body["Image"] != newRef {
		t.Fatalf("new container = %+v", c)
	}
	// Same flags: HostConfig untouched.
	hc, _ := json.Marshal(c.body["HostConfig"])
	old, _ := json.Marshal(newFakeEngine().ctrs[0].body["HostConfig"])
	if string(hc) != string(old) {
		t.Fatalf("HostConfig changed:\n%s\n%s", hc, old)
	}
	// Image defaults are the new image's; what the person set stays.
	if _, ok := c.body["Cmd"]; ok {
		t.Error("Cmd inherited from the old image was copied")
	}
	if env, _ := json.Marshal(c.body["Env"]); string(env) != `["TZ=Europe/Amsterdam"]` {
		t.Errorf("Env = %s", env)
	}
	labels := c.body["Labels"].(map[string]any)
	if labels["yard.run.image"] != newRef || labels["yard.run.schema"] != "1" {
		t.Errorf("run labels = %v", labels)
	}
	if _, ok := labels["org.opencontainers.image.version"]; ok {
		t.Error("the old image's version label was copied")
	}
	if out.FromVersion != "0.1.0" || out.ToVersion != "0.2.0" || out.FromImage != oldRef {
		t.Errorf("versions = %+v", out)
	}
	stored, err := ReadOutcome(h.OutcomePath)
	if err != nil || stored == nil || stored.Status != StatusSucceeded || len(stored.Steps) < 5 {
		t.Fatalf("stored outcome = %+v, %v", stored, err)
	}
}

func TestHelperRollsBackWhenNeverHealthy(t *testing.T) {
	f := newFakeEngine()
	// Only the old image ever answers.
	h := newHelper(t, f, healthyWhenRunning(f, oldRef))
	out := h.Run(t.Context())
	if out.Status != StatusRolledBack || !strings.Contains(out.Message, "0.1.0") {
		t.Fatalf("outcome = %+v", out)
	}
	want := strings.Join([]string{
		"create yard-next",
		"stop yard",
		"rename yard -> yard-previous",
		"rename yard-next -> yard",
		"start yard (" + newRef + ")",
		"remove yard",                  // the new one
		"rename yard-previous -> yard", // the old one is back under its name
		"start yard (" + oldRef + ")",
	}, "\n")
	if got := f.opsText(); got != want {
		t.Fatalf("engine calls:\n%s\nwant:\n%s", got, want)
	}
	c := f.named("yard")
	if c == nil || c.id != oldCtrID || !c.running || len(f.ctrs) != 1 {
		t.Fatalf("containers = %+v", f.ctrs)
	}
	stored, _ := ReadOutcome(h.OutcomePath)
	if stored == nil || stored.Status != StatusRolledBack {
		t.Fatalf("stored = %+v", stored)
	}
}

func TestHelperRollsBackWhenTheNewContainerWillNotStart(t *testing.T) {
	f := newFakeEngine()
	f.fail["start:"+newRef] = true
	h := newHelper(t, f, healthyWhenRunning(f, oldRef))
	out := h.Run(t.Context())
	if out.Status != StatusRolledBack || !strings.Contains(out.Message, "start the new container") {
		t.Fatalf("outcome = %+v", out)
	}
	if c := f.named("yard"); c == nil || c.id != oldCtrID || !c.running {
		t.Fatalf("the old container is not back: %+v", f.ctrs)
	}
}

func TestHelperRecreatesTheOldContainerWhenItWillNotStart(t *testing.T) {
	f := newFakeEngine()
	f.fail["start:"+newRef] = true
	// The first start of the old image fails once; the recreated container starts.
	calls := 0
	f.onStart = func(c *fakeCtr) {}
	h := newHelper(t, f, healthyWhenRunning(f, oldRef))
	h.Engine = &flakyOldStart{fakeEngine: f, failures: &calls}
	out := h.Run(t.Context())
	if out.Status != StatusRolledBack {
		t.Fatalf("outcome = %+v\n%s", out, f.opsText())
	}
	c := f.named("yard")
	if c == nil || c.id == oldCtrID || !c.running || c.body["Image"] != oldImgID {
		t.Fatalf("expected a recreated container on the old image ID: %+v", c)
	}
	if lbl := c.body["Labels"].(map[string]any)["yard.run.image"]; lbl != oldRef {
		t.Errorf("yard.run.image = %v, want %s", lbl, oldRef)
	}
}

// flakyOldStart refuses the first start of the original container.
type flakyOldStart struct {
	*fakeEngine
	failures *int
}

func (e *flakyOldStart) StartContainer(ctx context.Context, id string) error {
	if id == oldCtrID && *e.failures == 0 && e.named("yard-previous") == nil && e.named("yard") != nil && e.named("yard").id == oldCtrID {
		*e.failures++
		return errors.New("cannot start")
	}
	return e.fakeEngine.StartContainer(ctx, id)
}

func TestHelperLeavesEverythingAloneWhenCreateFails(t *testing.T) {
	f := newFakeEngine()
	f.fail["create"] = true
	h := newHelper(t, f, healthyWhenRunning(f, newRef))
	out := h.Run(t.Context())
	if out.Status != StatusFailed || !strings.Contains(out.Message, "untouched") {
		t.Fatalf("outcome = %+v", out)
	}
	if strings.Contains(f.opsText(), "stop") {
		t.Fatalf("the old container was stopped:\n%s", f.opsText())
	}
	if c := f.named("yard"); c == nil || !c.running {
		t.Fatal("the old container is not running")
	}
}

func TestHelperNeedsTheImageOnTheBox(t *testing.T) {
	f := newFakeEngine()
	delete(f.images, newRef)
	h := newHelper(t, f, healthyWhenRunning(f, newRef))
	out := h.Run(t.Context())
	if out.Status != StatusFailed || !strings.Contains(out.Message, "not on this box") {
		t.Fatalf("outcome = %+v", out)
	}
	if f.opsText() != "" {
		t.Fatalf("calls made: %s", f.opsText())
	}
}

func TestHelperCancelsWhenTheOldContainerWillNotStop(t *testing.T) {
	f := newFakeEngine()
	f.fail["stop"] = true
	h := newHelper(t, f, healthyWhenRunning(f, newRef))
	out := h.Run(t.Context())
	if out.Status != StatusFailed {
		t.Fatalf("outcome = %+v", out)
	}
	if len(f.ctrs) != 1 || f.named("yard") == nil {
		t.Fatalf("the half-made container was not removed: %+v", f.ctrs)
	}
}

func TestCreateBodyKeepsNetworksAndDropsInheritedConfig(t *testing.T) {
	inspect := `{"Id":"abcdef1234567890","Config":{"Hostname":"abcdef123456","Image":"old:1","Cmd":["serve"],"Healthcheck":{"Test":["CMD","yard","healthcheck"]},
	  "Env":["A=1","B=2"],"Labels":{"x":"1","base":"v"},"MacAddress":"02:42"},
	  "HostConfig":{"NetworkMode":"lan","CapAdd":["NET_ADMIN"]},
	  "NetworkSettings":{"Networks":{"lan":{"Aliases":["yard","abcdef123456"]}}}}`
	image := `{"Config":{"Cmd":["serve"],"Healthcheck":{"Test":["CMD","yard","healthcheck"]},"Env":["A=1"],"Labels":{"base":"v"}}}`
	b, err := createBody([]byte(inspect), []byte(image), "new:2", "new:2")
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"Cmd", "Healthcheck", "Hostname", "MacAddress"} {
		if _, ok := got[k]; ok {
			t.Errorf("%s was kept", k)
		}
	}
	if got["Image"] != "new:2" || !reflect.DeepEqual(got["Env"], []any{"B=2"}) || !reflect.DeepEqual(got["Labels"], map[string]any{"x": "1"}) {
		t.Errorf("body = %s", b)
	}
	hc := got["HostConfig"].(map[string]any)
	if hc["NetworkMode"] != "lan" || !reflect.DeepEqual(hc["CapAdd"], []any{"NET_ADMIN"}) {
		t.Errorf("HostConfig = %v", hc)
	}
	eps := got["NetworkingConfig"].(map[string]any)["EndpointsConfig"].(map[string]any)
	if !reflect.DeepEqual(eps["lan"], map[string]any{"Aliases": []any{"yard"}}) {
		t.Errorf("endpoints = %v", eps)
	}
}

func TestHTTPHealth(t *testing.T) {
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"ok","version":"0.2.0"}`))
	}))
	defer ok.Close()
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }))
	defer bad.Close()
	if err := HTTPHealth(t.Context(), ok.URL); err != nil {
		t.Errorf("healthy server: %v", err)
	}
	if err := HTTPHealth(t.Context(), bad.URL); !errors.Is(err, ErrNoHealth) {
		t.Errorf("503: %v", err)
	}
}

func TestRunCLIRequiresItsFlags(t *testing.T) {
	var out, errOut strings.Builder
	if code := RunCLI([]string{"--image", "x"}, &out, &errOut); code != 2 || !strings.Contains(errOut.String(), "--from") {
		t.Fatalf("code=%d stderr=%q", code, errOut.String())
	}
}
