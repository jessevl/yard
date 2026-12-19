// @file service_test.go
// @description Tests Yard's side of self-update: the release check against a fake GitHub (ok, private repository, token sent, rate limit), the sealed token, the update job that pulls and starts the helper, settling the outcome after a restart, and the endpoints' access check.
package selfupdate

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"

	"yard/internal/auth"
	"yard/internal/docker"
	"yard/internal/jobs"
	"yard/internal/secrets"
	"yard/internal/testutil"
	"yard/internal/updates"
)

type harness struct {
	t      *testing.T
	svc    *Service
	eng    *fakeEngine
	app    core.App
	srv    *testutil.Server
	jobs   *jobs.Runner
	root   string
	github *httptest.Server

	mu       sync.Mutex
	status   int
	gotAuth  string
	release  string
	rateLeft string
}

func newHarness(t *testing.T, version string) *harness {
	t.Helper()
	h := &harness{t: t, eng: newFakeEngine(), root: t.TempDir(), status: 200,
		release: `{"tag_name":"v0.2.0","body":"## What's changed\n* a fix (abc1234)","html_url":"https://github.com/jessevl/yard/releases/tag/v0.2.0","published_at":"2026-10-30T10:00:00Z"}`}
	h.github = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.gotAuth = r.Header.Get("Authorization")
		if r.URL.Path != "/repos/jessevl/yard/releases/latest" {
			w.WriteHeader(404)
			return
		}
		if h.rateLeft != "" {
			w.Header().Set("X-RateLimit-Remaining", h.rateLeft)
		}
		w.WriteHeader(h.status)
		if h.status == 200 {
			_, _ = w.Write([]byte(h.release))
		}
	}))
	t.Cleanup(h.github.Close)
	mountinfo := filepath.Join(h.root, "mountinfo")
	line := "1234 1200 8:1 /var/lib/docker/containers/" + oldCtrID + "/hostname /etc/hostname rw - ext4 /dev/sda1 rw\n"
	if err := os.WriteFile(mountinfo, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	h.srv = testutil.NewServer(t, func(app *tests.TestApp) {
		h.app = app
		var err error
		h.jobs, err = jobs.New(app, jobs.Options{DataRoot: h.root, ProgressEvery: time.Millisecond})
		if err != nil {
			t.Fatal(err)
		}
		h.jobs.ShutdownOnCleanup(t)
		box, err := secrets.New(make([]byte, 32))
		if err != nil {
			t.Fatal(err)
		}
		h.svc = New(Options{App: app, Docker: h.eng, Jobs: h.jobs, Box: box, DataRoot: h.root, Version: version,
			APIBase: h.github.URL, MountInfo: mountinfo,
			// Never the real ghcr.io: a registry that refuses, like a private package asked without a sign-in.
			Registry: registryAt(registryServer(t, http.StatusUnauthorized))})
		app.OnServe().BindFunc(func(se *core.ServeEvent) error {
			h.svc.Routes(se.Router)
			return se.Next()
		})
	})
	return h
}

func (h *harness) wait(j *jobs.Job) {
	h.t.Helper()
	select {
	case <-h.jobs.Done(j.ID):
	case <-time.After(10 * time.Second):
		h.t.Fatal("job did not finish")
	}
}

func (h *harness) jobRecord(id string) *core.Record {
	h.t.Helper()
	rec, err := h.app.FindRecordById(jobs.Collection, id)
	if err != nil {
		h.t.Fatal(err)
	}
	return rec
}

func TestCheckFindsANewerRelease(t *testing.T) {
	h := newHarness(t, "0.1.0")
	res := h.svc.CheckNow(t.Context())
	if res.State != StateOK || res.Latest == nil || res.Latest.Version != "0.2.0" || res.Latest.Image != "ghcr.io/jessevl/yard:0.2.0" {
		t.Fatalf("check = %+v", res)
	}
	if !strings.Contains(res.Latest.Notes, "a fix") {
		t.Errorf("notes = %q", res.Latest.Notes)
	}
	st, err := h.svc.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !st.UpdateAvailable || !st.CanUpdate || st.Version != "0.1.0" || st.Image != oldRef {
		t.Fatalf("status = %+v", st)
	}
	// The result survives a restart, and "available" is worked out again against the running version.
	again := New(Options{App: h.app, Docker: h.eng, DataRoot: h.root, Version: "0.2.0", MountInfo: h.svc.o.MountInfo})
	st, _ = again.Status(t.Context())
	if st.Check.State != StateOK || st.UpdateAvailable {
		t.Fatalf("after the update: %+v", st)
	}
}

func TestCheckDegradesWhenThePrivateRepoNeedsAToken(t *testing.T) {
	h := newHarness(t, "0.1.0")
	h.status = 404 // GitHub's answer to an anonymous request for a private repository
	res := h.svc.CheckNow(t.Context())
	if res.State != StateCantCheck || res.Reason != ReasonNeedsToken || !strings.Contains(res.Message, "private") {
		t.Fatalf("check = %+v", res)
	}
	if h.gotAuth != "" {
		t.Errorf("sent an Authorization header without a token: %q", h.gotAuth)
	}
	st, _ := h.svc.Status(t.Context())
	if st.UpdateAvailable || st.TokenSet {
		t.Fatalf("status = %+v", st)
	}
	// With a token the same request is signed, the token is sealed on disk, and nothing returns it.
	if err := h.svc.SetToken("user:1", "", "ghp_secret"); err != nil {
		t.Fatal(err)
	}
	h.status = 200
	if res := h.svc.CheckNow(t.Context()); res.State != StateOK {
		t.Fatalf("check with token = %+v", res)
	}
	if h.gotAuth != "Bearer ghp_secret" {
		t.Errorf("Authorization = %q", h.gotAuth)
	}
	raw, _ := os.ReadFile(h.svc.statePath())
	if strings.Contains(string(raw), "ghp_secret") {
		t.Fatalf("the token is stored in the clear: %s", raw)
	}
	st, _ = h.svc.Status(t.Context())
	if body, _ := json.Marshal(st); !st.TokenSet || strings.Contains(string(body), "ghp_secret") {
		t.Fatalf("status leaks or lacks the token: %s", body)
	}
	if err := h.svc.SetToken("user:1", "", ""); err != nil {
		t.Fatal(err)
	}
	if h.svc.token() != "" {
		t.Error("token not cleared")
	}
}

func TestCheckReportsRateLimitAndOffline(t *testing.T) {
	h := newHarness(t, "0.1.0")
	h.status, h.rateLeft = 403, "0"
	if res := h.svc.CheckNow(t.Context()); res.Reason != ReasonRateLimited {
		t.Fatalf("check = %+v", res)
	}
	h.github.Close()
	if res := h.svc.CheckNow(t.Context()); res.State != StateCantCheck || res.Reason != ReasonOffline {
		t.Fatalf("offline check = %+v", res)
	}
}

func TestAReleaseBuildIsComparedAndADevBuildIsNot(t *testing.T) {
	if isNewer, ok := newer("0.2.0", "0.1.9"); !isNewer || !ok {
		t.Error("0.2.0 should be newer than 0.1.9")
	}
	if isNewer, _ := newer("0.1.9", "0.1.10"); isNewer {
		t.Error("0.1.9 is not newer than 0.1.10")
	}
	if isNewer, ok := newer("0.2.0", "dev"); isNewer || ok {
		t.Error("a dev build cannot be compared")
	}
}

func TestUpdateJobPullsAndStartsTheHelper(t *testing.T) {
	h := newHarness(t, "0.1.0")
	h.svc.CheckNow(t.Context())
	// Play the helper: when its container starts it writes a successful outcome and removes itself (AutoRemove).
	h.eng.onStart = func(c *fakeCtr) {
		if cmd, _ := c.body["Cmd"].([]string); len(cmd) > 0 && cmd[0] == "self-update" {
			_ = WriteOutcome(h.svc.outcomePath(), &Outcome{JobID: "x", Status: StatusSucceeded, Message: "Updated to version 0.2.0"})
			_ = h.eng.RemoveContainer(context.Background(), c.id, docker.RemoveOptions{})
		}
	}
	j, err := h.svc.StartUpdate(Who{Actor: "user:1", IP: "192.168.1.5"}, Request{})
	if err != nil {
		t.Fatal(err)
	}
	h.wait(j)
	if rec := h.jobRecord(j.ID); rec.GetString("status") != "succeeded" {
		t.Fatalf("job = %s %s", rec.GetString("status"), rec.GetString("error"))
	}
	ops := h.eng.opsText()
	logPath := h.jobs.LogPath(j.ID)
	for _, want := range []string{
		"pull ghcr.io/jessevl/yard:0.2.0",
		"createspec yard-updater image=ghcr.io/jessevl/yard:0.2.0 cmd=self-update --from " + oldCtrID + " --image ghcr.io/jessevl/yard:0.2.0 --job " + j.ID + " --log " + logPath +
			" --outcome " + h.svc.outcomePath() + " --health-url http://127.0.0.1:7080/api/health" +
			" binds=/var/run/docker.sock:/var/run/docker.sock," + h.root + ":" + h.root + " net=host autoremove=true",
	} {
		if !strings.Contains(ops, want) {
			t.Errorf("missing call %q in:\n%s", want, ops)
		}
	}
	recs, _ := h.app.FindAllRecords("audit")
	var actions []string
	for _, r := range recs {
		actions = append(actions, r.GetString("action"))
	}
	if !strings.Contains(strings.Join(actions, ","), "yard.update.start") {
		t.Errorf("audit = %v", actions)
	}
}

func TestUpdateJobFailsWhenTheHelperReportsFailure(t *testing.T) {
	h := newHarness(t, "0.1.0")
	h.eng.onStart = func(c *fakeCtr) {
		if cmd, _ := c.body["Cmd"].([]string); len(cmd) > 0 && cmd[0] == "self-update" {
			_ = WriteOutcome(h.svc.outcomePath(), &Outcome{Status: StatusFailed, Message: "Update not started, the old container is untouched: boom"})
			_ = h.eng.RemoveContainer(context.Background(), c.id, docker.RemoveOptions{})
		}
	}
	pull := false
	j, err := h.svc.StartUpdate(Who{Actor: "user:1"}, Request{Image: newRef, Pull: &pull})
	if err != nil {
		t.Fatal(err)
	}
	h.wait(j)
	rec := h.jobRecord(j.ID)
	if rec.GetString("status") != "failed" || !strings.Contains(rec.GetString("error"), "boom") {
		t.Fatalf("job = %s %q", rec.GetString("status"), rec.GetString("error"))
	}
	if strings.Contains(h.eng.opsText(), "pull ") {
		t.Error("pull:false still pulled")
	}
}

func TestStartUpdateRefusals(t *testing.T) {
	h := newHarness(t, "0.1.0")
	if _, err := h.svc.StartUpdate(Who{}, Request{}); err == nil || !strings.Contains(err.Error(), "no newer") {
		t.Errorf("without a check: %v", err)
	}
	for _, bad := range []Request{{Version: "x y"}, {Image: "not a ref"}} {
		if _, err := h.svc.StartUpdate(Who{}, bad); err == nil {
			t.Errorf("%+v was accepted", bad)
		}
	}
	// Unknown own container: no mountinfo hit and no labelled container running.
	h.eng.ctrs[0].running = false
	nomount := New(Options{App: h.app, Docker: h.eng, Jobs: h.jobs, DataRoot: h.root, MountInfo: filepath.Join(h.root, "none")})
	if _, err := nomount.StartUpdate(Who{}, Request{Version: "0.2.0"}); err == nil || !strings.Contains(err.Error(), "can't replace itself") {
		t.Errorf("unknown container: %v", err)
	}
}

func TestReconcileSettlesTheJobOnce(t *testing.T) {
	h := newHarness(t, "0.2.0")
	// The job the restart left failed.
	j, err := h.jobs.Start("user:1", Kind, Resource, func(ctx context.Context, j *jobs.Job) error { return context.Canceled })
	if err != nil {
		t.Fatal(err)
	}
	h.wait(j)
	out := &Outcome{JobID: j.ID, Status: StatusRolledBack, Message: "Rolled back to version 0.1.0: not healthy", FromVersion: "0.1.0", ToVersion: "0.2.0",
		Steps: []Step{{At: time.Now(), Text: "Rolling back"}}}
	if err := WriteOutcome(h.svc.outcomePath(), out); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.Reconcile(); err != nil {
		t.Fatal(err)
	}
	rec := h.jobRecord(j.ID)
	if rec.GetString("status") != "failed" || rec.GetString("error") != out.Message {
		t.Fatalf("job = %s %q", rec.GetString("status"), rec.GetString("error"))
	}
	st, _ := h.svc.Status(t.Context())
	if st.LastOutcome == nil || st.LastOutcome.Status != StatusRolledBack || !st.LastOutcome.Reconciled {
		t.Fatalf("last outcome = %+v", st.LastOutcome)
	}
	if err := h.svc.Reconcile(); err != nil { // idempotent
		t.Fatal(err)
	}
	recs, _ := h.app.FindAllRecords("audit")
	n := 0
	for _, r := range recs {
		if r.GetString("action") == "yard.update.rolled_back" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("audit entries = %d, want 1", n)
	}
}

func TestEndpointsNeedAnAdmin(t *testing.T) {
	h := newHarness(t, "0.1.0")
	users, _ := h.app.FindCollectionByNameOrId("users")
	mk := func(name, role string) string {
		u := core.NewRecord(users)
		u.Set("linuxName", name)
		u.Set("role", role)
		u.SetPassword("a long password for " + name)
		if err := h.app.Save(u); err != nil {
			t.Fatal(err)
		}
		tok, _ := u.NewAuthToken()
		return tok
	}
	shares, admin := mk("sam", auth.RoleMember), mk("jelle", auth.RoleAdmin)
	call := func(method, path, token, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", token)
		}
		return h.srv.Do(req)
	}
	routes := []struct{ method, path, body string }{
		{"GET", "/api/yard/host/yard", ""},
		{"POST", "/api/yard/host/yard/check", ""},
		{"POST", "/api/yard/host/yard/update", ""},
		{"PUT", "/api/yard/host/yard/token", `{"token":"x"}`},
		{"DELETE", "/api/yard/host/yard/token", ""},
	}
	for _, r := range routes {
		if got := call(r.method, r.path, "", r.body).Code; got != 401 {
			t.Errorf("%s %s without sign-in = %d", r.method, r.path, got)
		}
		if got := call(r.method, r.path, shares, r.body).Code; got != 403 {
			t.Errorf("%s %s as shares = %d", r.method, r.path, got)
		}
	}
	if strings.Contains(h.eng.opsText(), "pull") || h.svc.token() != "" {
		t.Error("a refused request changed something")
	}

	rec := call("POST", "/api/yard/host/yard/check", admin, "")
	var st Status
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &st) != nil || !st.UpdateAvailable || st.Check.Latest.Version != "0.2.0" {
		t.Fatalf("check = %d %s", rec.Code, rec.Body)
	}
	if rec := call("PUT", "/api/yard/host/yard/token", admin, `{"token":"ghp_x"}`); rec.Code != 200 || strings.Contains(rec.Body.String(), "ghp_x") || !strings.Contains(rec.Body.String(), `"tokenSet":true`) {
		t.Fatalf("put token = %d %s", rec.Code, rec.Body)
	}
	if rec := call("DELETE", "/api/yard/host/yard/token", admin, ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"tokenSet":false`) {
		t.Fatalf("delete token = %d %s", rec.Code, rec.Body)
	}
	if rec := call("POST", "/api/yard/host/yard/update", admin, `{"version":"bad version"}`); rec.Code != 400 {
		t.Fatalf("bad version = %d %s", rec.Code, rec.Body)
	}
	h.eng.onStart = func(c *fakeCtr) {
		if cmd, _ := c.body["Cmd"].([]string); len(cmd) > 0 && cmd[0] == "self-update" {
			_ = WriteOutcome(h.svc.outcomePath(), &Outcome{Status: StatusSucceeded})
			_ = h.eng.RemoveContainer(context.Background(), c.id, docker.RemoveOptions{})
		}
	}
	rec = call("POST", "/api/yard/host/yard/update", admin, "")
	var started struct{ JobID string }
	if rec.Code != 202 || json.Unmarshal(rec.Body.Bytes(), &started) != nil || started.JobID == "" {
		t.Fatalf("update = %d %s", rec.Code, rec.Body)
	}
	<-h.jobs.Done(started.JobID)
}

func TestHealthURLForFollowsTheListener(t *testing.T) {
	cases := map[string]string{
		"127.0.0.1:7080": "http://127.0.0.1:7080/api/health",
		":7080":          "http://127.0.0.1:7080/api/health",
		"0.0.0.0:9000":   "http://127.0.0.1:9000/api/health",
		"nonsense":       DefaultHealth,
	}
	for in, want := range cases {
		if got := HealthURLFor(in); got != want {
			t.Errorf("HealthURLFor(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestContainerIDFromMountInfo(t *testing.T) {
	line := "1 2 8:1 /var/lib/docker/containers/" + oldCtrID + "/resolv.conf /etc/resolv.conf rw - ext4 /dev/sda1 rw\n"
	if got := containerIDFromMountInfo(line); got != oldCtrID {
		t.Errorf("id = %q", got)
	}
	if got := containerIDFromMountInfo("1 2 8:1 / / rw - ext4 /dev/sda1 rw\n"); got != "" {
		t.Errorf("host mountinfo gave %q", got)
	}
}

// The helper writes the outcome after the new Yard has started, so Reconcile at start finds nothing; WatchOutcome settles it
// when it appears.
func TestWatchOutcomeSettlesAnOutcomeThatArrivesLate(t *testing.T) {
	h := newHarness(t, "0.2.0")
	j, err := h.jobs.Start("user:1", Kind, Resource, func(ctx context.Context, j *jobs.Job) error { return context.Canceled })
	if err != nil {
		t.Fatal(err)
	}
	h.wait(j)
	if err := h.svc.Reconcile(); err != nil { // at start: nothing yet
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan struct{})
	go func() {
		h.svc.WatchOutcome(ctx, 10*time.Millisecond, 5*time.Second)
		close(done)
	}()
	out := &Outcome{JobID: j.ID, Status: StatusSucceeded, Message: "Updated to 0.2.0", FromVersion: "0.1.0", ToVersion: "0.2.0",
		Steps: []Step{{At: time.Now(), Text: "Healthy"}}}
	if err := WriteOutcome(h.svc.outcomePath(), out); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for h.jobRecord(j.ID).GetString("status") != "succeeded" {
		if time.Now().After(deadline) {
			t.Fatalf("the job stays %s", h.jobRecord(j.ID).GetString("status"))
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done
	recs, _ := h.app.FindAllRecords("audit")
	n := 0
	for _, r := range recs {
		if r.GetString("action") == "yard.update.succeeded" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("audit entries = %d, want 1 (settled twice?)", n)
	}
}

// An update that fails before the helper (the image is not there) must not remove the outcome of the last real update, or the
// screen would show nothing.
func TestAnUpdateThatFailsEarlyKeepsTheLastOutcome(t *testing.T) {
	h := newHarness(t, "0.1.0")
	last := &Outcome{Status: StatusRolledBack, Message: "Rolled back to version 0.1.0: not healthy", FromVersion: "0.1.0", ToVersion: "0.2.0", Reconciled: true}
	if err := WriteOutcome(h.svc.outcomePath(), last); err != nil {
		t.Fatal(err)
	}
	pull := false
	j, err := h.svc.StartUpdate(Who{Actor: "user:1"}, Request{Image: "ghcr.io/jessevl/yard:not-on-this-box", Pull: &pull})
	if err != nil {
		t.Fatal(err)
	}
	h.wait(j)
	if rec := h.jobRecord(j.ID); rec.GetString("status") != "failed" || !strings.Contains(rec.GetString("error"), "not on this box") {
		t.Fatalf("job = %s %q", rec.GetString("status"), rec.GetString("error"))
	}
	st, err := h.svc.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if st.LastOutcome == nil || st.LastOutcome.Status != StatusRolledBack {
		t.Fatalf("the last outcome was lost: %+v", st.LastOutcome)
	}
}

func TestASavedTokenThatGitHubRefusesIsNotReportedAsMissing(t *testing.T) {
	h := newHarness(t, "0.1.0")
	if err := h.svc.SetToken("user:1", "", "github_pat_nope"); err != nil {
		t.Fatal(err)
	}
	h.status = 404 // a fine-grained token without access to the private repository
	res := h.svc.CheckNow(t.Context())
	if res.State != StateCantCheck || res.Reason != ReasonTokenRejected || !strings.Contains(res.Message, "cannot read the jessevl/yard repository") {
		t.Fatalf("check = %+v", res)
	}
}

func TestAnExpiredTokenIsCalledThat(t *testing.T) {
	h := newHarness(t, "0.1.0")
	if err := h.svc.SetToken("user:1", "", "ghp_expired"); err != nil {
		t.Fatal(err)
	}
	h.status = 401 // GitHub's answer to an expired or deleted token
	res := h.svc.CheckNow(t.Context())
	if res.State != StateCantCheck || res.Reason != ReasonTokenRejected || !strings.Contains(res.Message, "expired") {
		t.Fatalf("check = %+v", res)
	}
}

// registryServer answers every manifest request with status, and with a digest when it is 200.
func registryServer(t *testing.T, status int) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if status == http.StatusOK {
			w.Header().Set("Docker-Content-Digest", "sha256:cccc")
		}
		w.WriteHeader(status)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func registryAt(srv *httptest.Server) *updates.Registry {
	return &updates.Registry{BaseURL: func(string) string { return srv.URL }}
}

func TestCheckTriesTheOtherSignInWhenTheFirstIsRefused(t *testing.T) {
	h := newHarness(t, "0.1.0")
	c := *h.svc.chk
	c.registry = registryAt(registryServer(t, http.StatusForbidden))
	c.alt = registryAt(registryServer(t, http.StatusOK))
	res := c.check(t.Context(), "")
	if res.State != StateOK || res.Latest == nil || res.Latest.Digest != "sha256:cccc" || res.Note != "" {
		t.Fatalf("check = %+v", res)
	}
}

func TestCheckSaysWhenTheImageCannotBeReached(t *testing.T) {
	h := newHarness(t, "0.1.0")
	c := *h.svc.chk
	c.registry = registryAt(registryServer(t, http.StatusForbidden))
	res := c.check(t.Context(), "")
	if res.State != StateOK || res.Latest == nil || res.Latest.Digest != "" || !strings.Contains(res.Note, "classic") {
		t.Fatalf("check = %+v", res)
	}
}

func TestPullHintNamesTheTokenKind(t *testing.T) {
	if h := pullHint("ghcr.io", errors.New("denied: permission_denied")); !strings.Contains(h, "classic") {
		t.Errorf("hint = %q", h)
	}
	if h := pullHint("docker.io", errors.New("denied")); h != "" {
		t.Errorf("hint for another registry = %q", h)
	}
	if h := pullHint("ghcr.io", errors.New("connection reset")); h != "" {
		t.Errorf("hint for a network error = %q", h)
	}
}

func TestSavingATokenChecksAtOnce(t *testing.T) {
	h := newHarness(t, "0.1.0")
	h.status = 404
	if res := h.svc.CheckNow(t.Context()); res.Reason != ReasonNeedsToken {
		t.Fatalf("first check = %+v", res)
	}
	users, _ := h.app.FindCollectionByNameOrId("users")
	u := core.NewRecord(users)
	u.Set("linuxName", "jelle")
	u.Set("role", auth.RoleAdmin)
	u.SetPassword("a long password for jelle")
	if err := h.app.Save(u); err != nil {
		t.Fatal(err)
	}
	tok, _ := u.NewAuthToken()
	h.mu.Lock()
	h.status = 200 // the token works
	h.mu.Unlock()
	req := httptest.NewRequest("PUT", "/api/yard/host/yard/token", strings.NewReader(`{"token":"ghp_good"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", tok)
	rec := h.srv.Do(req)
	if rec.Code != 200 {
		t.Fatalf("PUT token = %d %s", rec.Code, rec.Body)
	}
	var st Status
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if st.Check.State != StateOK || !st.TokenSet || !st.UpdateAvailable {
		t.Fatalf("the answer still shows the old check: %+v", st.Check)
	}
}

// tagRegistry is a fake ghcr.io that lists tags and answers every manifest with a digest.
func tagRegistry(t *testing.T, tags ...string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/tags/list") {
			w.Header().Set("Content-Type", "application/json")
			b, _ := json.Marshal(map[string]any{"tags": tags})
			_, _ = w.Write(b)
			return
		}
		w.Header().Set("Docker-Content-Digest", "sha256:dddd")
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestATokenThatCanReadTheImagesButNotTheRepositoryStillFindsTheRelease(t *testing.T) {
	h := newHarness(t, "0.3.8")
	h.status = 404 // a classic token with read:packages but without repo
	c := *h.svc.chk
	c.registry = registryAt(tagRegistry(t, "latest", "0.3.12", "v0.3.13", "0.3.13", "0.4.0-rc1", "0.10.0-dev", "3f1c2a9d0b7e"))
	res := c.check(t.Context(), "ghp_packagesonly")
	if res.State != StateOK || res.Latest == nil || res.Latest.Version != "0.3.13" || res.Latest.Digest != "sha256:dddd" {
		t.Fatalf("check = %+v (latest %+v)", res, res.Latest)
	}
	if res.Latest.Image != "ghcr.io/jessevl/yard:0.3.13" || !strings.Contains(res.Latest.Notes, "Release notes are on GitHub") {
		t.Fatalf("latest = %+v", res.Latest)
	}
	if isNewer, ok := newer(res.Latest.Version, "0.3.8"); !isNewer || !ok {
		t.Fatal("0.3.13 should be newer than 0.3.8")
	}
}

func TestNoTokenButARegistrySignInFindsTheRelease(t *testing.T) {
	h := newHarness(t, "0.3.8")
	h.status = 404 // the private repository, asked without a token
	c := *h.svc.chk
	c.registry = registryAt(tagRegistry(t, "0.3.13", "latest"))
	if res := c.check(t.Context(), ""); res.State != StateOK || res.Latest == nil || res.Latest.Version != "0.3.13" {
		t.Fatalf("check = %+v", res)
	}
}

func TestAnExpiredTokenIsNotHiddenByTheRegistry(t *testing.T) {
	h := newHarness(t, "0.3.8")
	h.status = 401
	c := *h.svc.chk
	c.registry = registryAt(tagRegistry(t, "0.3.13"))
	if res := c.check(t.Context(), "ghp_expired"); res.State != StateCantCheck || !strings.Contains(res.Message, "expired") {
		t.Fatalf("check = %+v", res)
	}
}

func TestNoVersionTagOnTheRegistryKeepsTheMessage(t *testing.T) {
	h := newHarness(t, "0.3.8")
	h.status = 404
	c := *h.svc.chk
	c.registry = registryAt(tagRegistry(t, "latest", "main"))
	if res := c.check(t.Context(), "ghp_x"); res.State != StateCantCheck || !strings.Contains(res.Message, "cannot read the jessevl/yard repository") {
		t.Fatalf("check = %+v", res)
	}
}
