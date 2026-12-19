// @file followups_test.go
// @description Tests the self-update rules: only ghcr.io/jessevl/yard images unless YARD_DEV_IMAGES, a temporary rollback tag for a running image that lost its own, and the token install.sh hands over for a private image.
package selfupdate

import (
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/auth"
	"yard/internal/docker"
)

const rollbackRef = "yard:rollback-20261030120000"

func TestOnlyYardsOwnImageIsAccepted(t *testing.T) {
	h := newHarness(t, "0.1.0")
	pull := false
	for _, bad := range []string{
		"yard:b", "nginx:latest", "docker.io/jessevl/yard:1", "ghcr.io/evil/yard:1", "ghcr.io/jessevl/yard-evil:1",
		"localhost:5000/jessevl/yard:1", "evilghcr.io/jessevl/yard:1",
	} {
		_, err := h.svc.StartUpdate(Who{Actor: "u"}, Request{Image: bad, Pull: &pull})
		if err == nil || !strings.Contains(err.Error(), "Yard can only update to images from ghcr.io/jessevl/yard") {
			t.Errorf("%s: err = %v", bad, err)
		}
	}
	for _, ok := range []string{
		"ghcr.io/jessevl/yard:0.3.0", "ghcr.io/jessevl/yard:latest", "ghcr.io/jessevl/yard",
		"ghcr.io/jessevl/yard@sha256:" + strings.Repeat("a", 64),
	} {
		if err := h.svc.checkImageAllowed(ok); err != nil {
			t.Errorf("%s was refused: %v", ok, err)
		}
	}
}

func TestDevImagesLiftsTheRule(t *testing.T) {
	h := newHarness(t, "0.1.0")
	h.svc.o.DevImages = true
	pull := false
	j, err := h.svc.StartUpdate(Who{Actor: "u"}, Request{Image: "yard:b", Pull: &pull})
	if err != nil {
		t.Fatalf("with YARD_DEV_IMAGES: %v", err)
	}
	h.wait(j) // the image is not on the fake box, so the job fails on its own
}

func TestUpdateEndpointAnswers400ForAForeignImage(t *testing.T) {
	h := newHarness(t, "0.1.0")
	users, _ := h.app.FindCollectionByNameOrId("users")
	u := core.NewRecord(users)
	u.Set("linuxName", "jelle")
	u.Set("role", auth.RoleAdmin)
	u.SetPassword("a long password for jelle")
	if err := h.app.Save(u); err != nil {
		t.Fatal(err)
	}
	tok, _ := u.NewAuthToken()
	req := httptest.NewRequest("POST", "/api/yard/host/yard/update", strings.NewReader(`{"image":"docker.io/library/nginx:latest"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", tok)
	rec := h.srv.Do(req)
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "Yard can only update to images from ghcr.io/jessevl/yard") {
		t.Fatalf("foreign image = %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(h.eng.opsText(), "pull") {
		t.Error("the refused image was pulled")
	}
}

// movedTag makes the running container's image untagged: its reference now names another image, as after a pull of the same tag.
func movedTag(f *fakeEngine) {
	f.ctrs[0].imgID = oldImgID
	f.images[oldRef] = imageJSON("sha256:cccc", "0.1.5", []string{"PATH=/bin", "YARD_DATA=/srv/yard"}, []string{"serve"})
}

func playHelper(h *harness) {
	h.eng.onStart = func(c *fakeCtr) {
		if cmd, _ := c.body["Cmd"].([]string); len(cmd) > 0 && cmd[0] == "self-update" {
			_ = WriteOutcome(h.svc.outcomePath(), &Outcome{Status: StatusSucceeded, Message: "Updated"})
			_ = h.eng.RemoveContainer(context.Background(), c.id, docker.RemoveOptions{})
		}
	}
}

func TestAnUntaggedRunningImageGetsARollbackTagBeforeThePull(t *testing.T) {
	h := newHarness(t, "0.1.0")
	h.svc.o.Now = func() time.Time { return time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC) }
	movedTag(h.eng)
	playHelper(h)
	h.svc.CheckNow(t.Context())
	j, err := h.svc.StartUpdate(Who{Actor: "u"}, Request{})
	if err != nil {
		t.Fatal(err)
	}
	h.wait(j)
	if rec := h.jobRecord(j.ID); rec.GetString("status") != "succeeded" {
		t.Fatalf("job = %s %s", rec.GetString("status"), rec.GetString("error"))
	}
	ops := h.eng.opsText()
	tag := strings.Index(ops, "tag "+oldImgID+" "+rollbackRef)
	pull := strings.Index(ops, "pull ghcr.io/jessevl/yard:0.2.0")
	if tag < 0 || pull < 0 || tag > pull {
		t.Fatalf("the tag must come before the pull:\n%s", ops)
	}
	if !strings.Contains(ops, "--image ghcr.io/jessevl/yard:0.2.0 --job "+j.ID) || !strings.Contains(ops, "--health-url http://127.0.0.1:7080/api/health --rollback-image "+rollbackRef) {
		t.Fatalf("the helper was not given the tag:\n%s", ops)
	}
}

func TestATaggedRunningImageIsLeftAlone(t *testing.T) {
	h := newHarness(t, "0.1.0")
	playHelper(h)
	pull := false
	j, err := h.svc.StartUpdate(Who{Actor: "u"}, Request{Image: newRef, Pull: &pull})
	if err != nil {
		t.Fatal(err)
	}
	h.wait(j)
	ops := h.eng.opsText()
	if strings.Contains(ops, "tag ") || strings.Contains(ops, "rollback-image") {
		t.Fatalf("a tagged image was tagged again:\n%s", ops)
	}
}

func TestATagFromAnEarlierAttemptIsReused(t *testing.T) {
	h := newHarness(t, "0.1.0")
	movedTag(h.eng)
	h.eng.images[rollbackRef] = h.eng.images[oldImgID]
	playHelper(h)
	pull := false
	j, err := h.svc.StartUpdate(Who{Actor: "u"}, Request{Image: newRef, Pull: &pull})
	if err != nil {
		t.Fatal(err)
	}
	h.wait(j)
	ops := h.eng.opsText()
	if strings.Contains(ops, "tag "+oldImgID) || !strings.Contains(ops, "--rollback-image "+rollbackRef) {
		t.Fatalf("the earlier tag should be reused:\n%s", ops)
	}
}

func TestUpdateGoesOnWhenTheTagCannotBeMade(t *testing.T) {
	h := newHarness(t, "0.1.0")
	movedTag(h.eng)
	h.eng.fail["tag"] = true
	playHelper(h)
	pull := false
	j, err := h.svc.StartUpdate(Who{Actor: "u"}, Request{Image: newRef, Pull: &pull})
	if err != nil {
		t.Fatal(err)
	}
	h.wait(j)
	if strings.Contains(h.eng.opsText(), "rollback-image") {
		t.Fatal("a tag that failed was passed on")
	}
}

// helperOnUntaggedImage is a helper whose old image can only be read through the rollback tag.
func helperOnUntaggedImage(t *testing.T, f *fakeEngine, health HealthFunc) *Helper {
	t.Helper()
	movedTag(f)
	f.images[rollbackRef] = f.images[oldImgID]
	delete(f.images, oldImgID) // the containerd store cannot read an untagged image by ID
	h := newHelper(t, f, health)
	h.RollbackImage = rollbackRef
	return h
}

func TestHelperUsesTheRollbackTagAndRemovesItAfterAGoodUpdate(t *testing.T) {
	f := newFakeEngine()
	h := helperOnUntaggedImage(t, f, healthyWhenRunning(f, newRef))
	out := h.Run(t.Context())
	if out.Status != StatusSucceeded {
		t.Fatalf("outcome = %+v", out)
	}
	want := strings.Join([]string{
		"create yard-next", "stop yard", "rename yard -> yard-previous", "rename yard-next -> yard",
		"start yard (" + newRef + ")", "remove yard-previous", "rmi " + rollbackRef,
	}, "\n")
	if got := f.opsText(); got != want {
		t.Fatalf("engine calls:\n%s\nwant:\n%s", got, want)
	}
	if _, ok := f.images[rollbackRef]; ok {
		t.Error("the rollback tag is still there")
	}
}

func TestHelperWithoutARollbackTagCannotReadAnUntaggedImage(t *testing.T) {
	f := newFakeEngine()
	movedTag(f)
	delete(f.images, oldImgID)
	h := newHelper(t, f, healthyWhenRunning(f, newRef))
	if out := h.Run(t.Context()); out.Status != StatusFailed || !strings.Contains(out.Message, "Update not started") {
		t.Fatalf("outcome = %+v", out)
	}
}

func TestHelperRollsBackToTheOldContainerAndKeepsTheTag(t *testing.T) {
	f := newFakeEngine()
	h := helperOnUntaggedImage(t, f, healthyWhenRunning(f, oldRef))
	out := h.Run(t.Context())
	if out.Status != StatusRolledBack {
		t.Fatalf("outcome = %+v\n%s", out, f.opsText())
	}
	if strings.Contains(f.opsText(), "rmi ") {
		t.Fatalf("the tag was removed although the old Yard runs on it:\n%s", f.opsText())
	}
	if _, ok := f.images[rollbackRef]; !ok {
		t.Fatal("the rollback tag is gone")
	}
	if c := f.named("yard"); c == nil || c.id != oldCtrID || !c.running {
		t.Fatalf("the old container is not back: %+v", f.ctrs)
	}
}

func TestHelperRecreatesTheOldContainerFromTheRollbackTag(t *testing.T) {
	f := newFakeEngine()
	f.fail["start:"+newRef] = true
	h := helperOnUntaggedImage(t, f, healthyWhenRunning(f, rollbackRef))
	calls := 0
	h.Engine = &flakyOldStart{fakeEngine: f, failures: &calls}
	out := h.Run(t.Context())
	if out.Status != StatusRolledBack {
		t.Fatalf("outcome = %+v\n%s", out, f.opsText())
	}
	c := f.named("yard")
	if c == nil || c.id == oldCtrID || !c.running || c.body["Image"] != rollbackRef {
		t.Fatalf("expected a container recreated on %s: %+v", rollbackRef, c)
	}
	if lbl := c.body["Labels"].(map[string]any)["yard.run.image"]; lbl != oldRef {
		t.Errorf("yard.run.image = %v, want %s", lbl, oldRef)
	}
}

func TestPullUsesTheSealedTokenForGhcr(t *testing.T) {
	h := newHarness(t, "0.1.0")
	playHelper(h)
	if err := h.svc.SetToken("u", "", "ghp_secret"); err != nil {
		t.Fatal(err)
	}
	j, err := h.svc.StartUpdate(Who{Actor: "u"}, Request{Image: newRef})
	if err != nil {
		t.Fatal(err)
	}
	h.wait(j)
	if len(h.eng.auths) != 1 || h.eng.auths[0] != "ghcr.io:yard:ghp_secret" {
		t.Fatalf("pull sign-in = %v", h.eng.auths)
	}
}

func TestInstallTokenIsSealedAndTheFileDeleted(t *testing.T) {
	h := newHarness(t, "0.1.0")
	path := InstallTokenFile(h.root)
	if err := h.svc.ImportInstallToken(); err != nil {
		t.Fatalf("no file: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("ghp_fromInstall\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.ImportInstallToken(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("the token file is still there: %v", err)
	}
	if h.svc.token() != "ghp_fromInstall" {
		t.Fatalf("token = %q", h.svc.token())
	}
	state, _ := os.ReadFile(h.svc.statePath())
	if strings.Contains(string(state), "ghp_fromInstall") {
		t.Fatal("the token is stored in plaintext")
	}
	st, err := h.svc.Status(t.Context())
	if err != nil || !st.TokenSet {
		t.Fatalf("status = %+v %v", st, err)
	}
	recs, _ := h.app.FindAllRecords("audit")
	found := false
	for _, r := range recs {
		found = found || (r.GetString("action") == "yard.update.token.set" && r.GetString("actor") == "install")
	}
	if !found {
		t.Error("no audit record for the imported token")
	}
}

func TestAnEmptyOrBadInstallTokenFileIsRemovedAndKeepsTheOldToken(t *testing.T) {
	h := newHarness(t, "0.1.0")
	if err := h.svc.SetToken("u", "", "ghp_keep"); err != nil {
		t.Fatal(err)
	}
	path := InstallTokenFile(h.root)
	for name, content := range map[string]string{"empty": "  \n", "spaces": "not a token"} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		err := h.svc.ImportInstallToken()
		if name == "spaces" && err == nil {
			t.Error("a bad token was accepted")
		}
		if _, serr := os.Stat(path); !os.IsNotExist(serr) {
			t.Errorf("%s: the file stays", name)
		}
		if h.svc.token() != "ghp_keep" {
			t.Errorf("%s: token = %q", name, h.svc.token())
		}
	}
}

func TestInstallTokenHookGetsTheSealedTokenOnceAndAFailureStillDeletesTheFile(t *testing.T) {
	h := newHarness(t, "0.1.0")
	path := InstallTokenFile(h.root)
	var got []string
	var sealedWhenCalled string
	var fail error
	h.svc.o.OnInstallToken = func(token string) error {
		got = append(got, token)
		sealedWhenCalled = h.svc.token()
		return fail
	}
	if err := h.svc.ImportInstallToken(); err != nil || len(got) != 0 {
		t.Fatalf("no file: %v, hook calls %v", err, got)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, content := range []string{"  \n", "not a token"} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		_ = h.svc.ImportInstallToken()
		if len(got) != 0 {
			t.Fatalf("hook called for %q: %v", content, got)
		}
	}
	if err := os.WriteFile(path, []byte("ghp_hooked\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.ImportInstallToken(); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != "ghp_hooked" || sealedWhenCalled != "ghp_hooked" {
		t.Fatalf("hook calls = %v, sealed at the time = %q", got, sealedWhenCalled)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("the file stays after a good import")
	}

	fail = errors.New("registry store is down")
	if err := os.WriteFile(path, []byte("ghp_second\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := h.svc.ImportInstallToken()
	if err == nil || !strings.Contains(err.Error(), "registry store is down") || strings.Contains(err.Error(), "ghp_second") {
		t.Fatalf("hook error = %v", err)
	}
	if _, serr := os.Stat(path); !os.IsNotExist(serr) {
		t.Fatal("the file stays after a failed hook")
	}
	if h.svc.token() != "ghp_second" {
		t.Fatalf("token = %q", h.svc.token())
	}
}

func TestInstallTokenFileThatIsASymlinkIsNeverFollowed(t *testing.T) {
	h := newHarness(t, "0.1.0")
	if err := h.svc.SetToken("u", "", "ghp_keep"); err != nil {
		t.Fatal(err)
	}
	path := InstallTokenFile(h.root)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(target, []byte("ghp_fromElsewhere\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.ImportInstallToken(); err == nil {
		t.Error("a symlink was accepted")
	}
	if h.svc.token() != "ghp_keep" {
		t.Errorf("the symlink's target was read: token = %q", h.svc.token())
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Error("the symlink stays")
	}
	if b, err := os.ReadFile(target); err != nil || string(b) != "ghp_fromElsewhere\n" {
		t.Errorf("the target was touched: %q %v", b, err)
	}
	// A file over the size cap is removed, not read.
	if err := os.WriteFile(path, []byte(strings.Repeat("a", 5000)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.ImportInstallToken(); err == nil {
		t.Error("an oversized file was accepted")
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Error("the oversized file stays")
	}
}
