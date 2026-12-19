// @file reset_test.go
// @description Tests of "Reset the admin password": the value is applied through the environment for one start and then removed again, it is sealed and never logged, audited or returned, and all three apps take it through their own variables, and an app older than its reset release is refused.
package suite

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
)

const resetPassword = "correct-horse-battery"

func resetApp(t *testing.T, h *harness, id, token, password string) (int, string) {
	t.Helper()
	res := h.do("POST", "/api/yard/suite/"+id+"/reset-password", token, map[string]any{"password": password})
	return res.Code, res.Body.String()
}

func TestResetAppliesThePasswordForOneStartAndTakesItOut(t *testing.T) {
	app := newFakeApp(t, okAnswer)
	h := newHarness(t, map[string]int{"lighthouse": app.port()})
	h.installApp(t, "lighthouse")
	h.ups = nil

	code, body := resetApp(t, h, "lighthouse", h.admin, resetPassword)
	if code != http.StatusAccepted {
		t.Fatalf("reset = %d: %s", code, body)
	}
	if strings.Contains(body, resetPassword) {
		t.Error("the answer holds the password")
	}
	h.await(t, jobIDOf(t, body))

	if len(h.ups) != 2 {
		t.Fatalf("compose up ran %d times, want 2 (apply, then take out)", len(h.ups))
	}
	if !strings.Contains(h.ups[0].Env, "LIGHTHOUSE_RESET_ADMIN_PASSWORD="+resetPassword) || !strings.Contains(h.ups[0].Compose, "LIGHTHOUSE_RESET_ADMIN_PASSWORD: ${LIGHTHOUSE_RESET_ADMIN_PASSWORD}") {
		t.Errorf("the first start did not carry the password:\n%s", h.ups[0].Compose)
	}
	if strings.Contains(h.ups[1].Env, "ADMIN_PASSWORD") || strings.Contains(h.ups[1].Compose, "ADMIN_PASSWORD") {
		t.Error("the second start still carries the password")
	}
	env := h.envOf(t, "lighthouse")
	if strings.Contains(env, "ADMIN_PASSWORD") || !strings.Contains(env, "LIGHTHOUSE_SETUP_TOKEN=") || !strings.Contains(env, "SECRET_KEY=") {
		t.Errorf("final .env is wrong:\n%s", env)
	}
	if state, _ := h.dep.State("lighthouse"); state != "deployed" {
		t.Errorf("state %s", state)
	}
	if all := h.everythingYardKeeps(t); strings.Contains(all, resetPassword) {
		t.Error("the password is in a job, log, audit entry or record")
	}
}

func TestResetTakesThePasswordOutWhenTheStartFails(t *testing.T) {
	app := newFakeApp(t, okAnswer)
	h := newHarness(t, map[string]int{"lighthouse": app.port()})
	h.installApp(t, "lighthouse")
	h.upFails = true
	_, body := resetApp(t, h, "lighthouse", h.admin, resetPassword)
	job := h.await(t, jobIDOf(t, body))
	if job.GetString("status") != "failed" {
		t.Errorf("job %s", job.GetString("status"))
	}
	if env := h.envOf(t, "lighthouse"); strings.Contains(env, "ADMIN_PASSWORD") {
		t.Error("a failed reset left the password in .env")
	}
	if strings.Contains(h.everythingYardKeeps(t), resetPassword) {
		t.Error("the password leaked on failure")
	}
}

func TestResetEndpointRules(t *testing.T) {
	app := newFakeApp(t, okAnswer)
	h := newHarness(t, map[string]int{"lighthouse": app.port()})
	if code, _ := resetApp(t, h, "lighthouse", "", resetPassword); code != 401 {
		t.Errorf("no session = %d", code)
	}
	if code, _ := resetApp(t, h, "lighthouse", h.other, resetPassword); code != 403 {
		t.Errorf("shares account = %d", code)
	}
	if code, _ := resetApp(t, h, "nextcloud", h.admin, resetPassword); code != 404 {
		t.Errorf("unknown app = %d", code)
	}
	if code, _ := resetApp(t, h, "lighthouse", h.admin, resetPassword); code != 404 {
		t.Errorf("not installed = %d", code)
	}
	h.installApp(t, "lighthouse")
	for _, bad := range []string{"", "short", strings.Repeat("x", 200), "line\nbreak password"} {
		if code, _ := resetApp(t, h, "lighthouse", h.admin, bad); code != 422 {
			t.Errorf("password %q = %d", bad, code)
		}
	}
}

func TestEnvLineEditsRoundTrip(t *testing.T) {
	text, err := Apps[2].Compose()
	if err != nil {
		t.Fatal(err)
	}
	with := withEnvLine(text, "LIGHTHOUSE_RESET_ADMIN_PASSWORD")
	if !strings.Contains(with, "      LIGHTHOUSE_RESET_ADMIN_PASSWORD: ${LIGHTHOUSE_RESET_ADMIN_PASSWORD}\n      SECRET_KEY") {
		t.Errorf("line not added in place:\n%s", with)
	}
	if withoutEnvLine(with, "LIGHTHOUSE_RESET_ADMIN_PASSWORD") != text {
		t.Error("removing the line does not give back the bundled file")
	}
}

// resetCases are the apps with the variables each is expected to carry for one start.
var resetCases = []struct {
	id, password, email string
}{
	{"harbour", "HARBOUR_RESET_ADMIN_PASSWORD", "HARBOUR_RESET_ADMIN_EMAIL"},
	{"drift", "DRIFT_RESET_ADMIN_PASSWORD", "DRIFT_RESET_ADMIN_EMAIL"},
	{"lighthouse", "LIGHTHOUSE_RESET_ADMIN_PASSWORD", "LIGHTHOUSE_RESET_ADMIN_EMAIL"},
}

func TestResetGivesEveryAppItsOwnVariables(t *testing.T) {
	for _, c := range resetCases {
		t.Run(c.id, func(t *testing.T) {
			app := newFakeApp(t, okAnswer)
			h := newHarnessWith(t, map[string]int{c.id: app.port()}, fakeRegistry(t, 0, "0.9.0"))
			h.installApp(t, c.id)
			h.upsBy = nil

			code, body := resetApp(t, h, c.id, h.admin, resetPassword)
			if code != http.StatusAccepted {
				t.Fatalf("reset = %d: %s", code, body)
			}
			h.await(t, jobIDOf(t, body))
			ups := h.upsBy[c.id]
			if len(ups) != 2 {
				t.Fatalf("compose up ran %d times, want 2 (apply, then take out)", len(ups))
			}
			first, second := ups[0], ups[1]
			if !strings.Contains(first.Env, c.password+"="+resetPassword+"\n") || !strings.Contains(first.Compose, "      "+c.password+": ${"+c.password+"}\n") {
				t.Errorf("the first start did not carry the password:\n%s\n%s", first.Env, first.Compose)
			}
			if c.email != "" {
				if !strings.Contains(first.Env, c.email+"=jelle@example.com") || !strings.Contains(first.Compose, c.email+": ${"+c.email+"}") {
					t.Errorf("the first start did not name the admin:\n%s\n%s", first.Env, first.Compose)
				}
			} else if strings.Contains(first.Env, "jelle@example.com=") || strings.Contains(first.Compose, "RESET_ADMIN_EMAIL") {
				t.Error("Lighthouse was given an e-mail variable")
			}
			for _, gone := range []string{c.password, c.email} {
				if gone != "" && (strings.Contains(second.Env, gone) || strings.Contains(second.Compose, gone)) {
					t.Errorf("the second start still carries %s", gone)
				}
			}
			if env := h.envOf(t, c.id); strings.Contains(env, "RESET_ADMIN") || strings.Contains(env, "ADMIN_PASSWORD") {
				t.Errorf("final .env is wrong:\n%s", env)
			}
			if all := h.everythingYardKeeps(t); strings.Contains(all, resetPassword) {
				t.Error("the password is in a job, log, audit entry or record")
			}
		})
	}
}

func TestResetTakesEveryVariableOutWhenTheStartFails(t *testing.T) {
	for _, c := range resetCases {
		t.Run(c.id, func(t *testing.T) {
			app := newFakeApp(t, okAnswer)
			h := newHarnessWith(t, map[string]int{c.id: app.port()}, fakeRegistry(t, 0, "0.9.0"))
			h.installApp(t, c.id)
			h.upFails = true
			_, body := resetApp(t, h, c.id, h.admin, resetPassword)
			if job := h.await(t, jobIDOf(t, body)); job.GetString("status") != "failed" {
				t.Errorf("job %s", job.GetString("status"))
			}
			if env := h.envOf(t, c.id); strings.Contains(env, "RESET_ADMIN") || strings.Contains(env, "ADMIN_PASSWORD") {
				t.Errorf("a failed reset left a variable in .env:\n%s", env)
			}
			if strings.Contains(h.everythingYardKeeps(t), resetPassword) {
				t.Error("the password leaked on failure")
			}
		})
	}
}

func TestResetRefusesAnAppOlderThanItsResetRelease(t *testing.T) {
	for id, c := range map[string]struct{ old, want string }{
		"harbour":    {"0.1.1", "Update Harbour to 0.1.2 or later first: older versions ignore the reset."},
		"drift":      {"0.1.8", "Update Drift to 0.1.9 or later first: older versions ignore the reset."},
		"lighthouse": {"0.1.105", "Update Lighthouse to 0.2.0 or later first: older versions ignore the reset."},
	} {
		want := c.want
		t.Run(id, func(t *testing.T) {
			app := newFakeApp(t, okAnswer)
			// Its compose file still runs a release that has no reset.
			h := newHarness(t, map[string]int{id: app.port()})
			h.installApp(t, id)
			a, _ := Find(id)
			text, err := h.dep.ComposeText(id)
			if err != nil {
				t.Fatal(err)
			}
			tag, _ := imageTag(text, a.Repo)
			h.writeCompose(t, id, strings.Replace(text, a.Repo+":"+tag, a.Repo+":"+c.old, 1))
			before := len(h.upsBy[id])
			code, body := resetApp(t, h, id, h.admin, resetPassword)
			if code != http.StatusConflict || !strings.Contains(body, want) {
				t.Fatalf("reset = %d: %s", code, body)
			}
			if len(h.upsBy[id]) != before {
				t.Error("the app was restarted")
			}
			if strings.Contains(h.everythingYardKeeps(t), resetPassword) {
				t.Error("the password leaked")
			}
		})
	}
}

func TestResetSinceIsInclusive(t *testing.T) {
	a, _ := Find("harbour")
	for tag, refused := range map[string]bool{"0.1.1": true, "0.1.2": false, "0.1.10": false, "latest": false} {
		app := newFakeApp(t, okAnswer)
		h := newHarnessWith(t, map[string]int{"harbour": app.port()}, fakeRegistry(t, 0, "0.9.0"))
		h.installApp(t, "harbour")
		text, err := h.dep.ComposeText("harbour")
		if err != nil {
			t.Fatal(err)
		}
		old, _ := imageTag(text, a.Repo)
		h.writeCompose(t, "harbour", strings.Replace(text, a.Repo+":"+old, a.Repo+":"+tag, 1))
		err = h.svc.checkResetSupport(a)
		var tooOld *TooOld
		if got := errors.As(err, &tooOld); got != refused {
			t.Errorf("tag %s: refused %v (err %v), want %v", tag, got, err, refused)
		}
	}
	// Lighthouse 0.1.x is the Bun version, which ignores the variables; the PocketBase port is 0.2.0.
	if l, _ := Find("lighthouse"); l.ResetSince != "0.2.0" {
		t.Errorf("Lighthouse resets since %q, want 0.2.0", l.ResetSince)
	}
}

func TestEnvLinesEditsRoundTrip(t *testing.T) {
	text, err := Apps[0].Compose()
	if err != nil {
		t.Fatal(err)
	}
	names := []string{"HARBOUR_RESET_ADMIN_PASSWORD", "HARBOUR_RESET_ADMIN_EMAIL"}
	with := WithEnvLines(text, names...)
	if !strings.Contains(with, "HARBOUR_RESET_ADMIN_PASSWORD: ${HARBOUR_RESET_ADMIN_PASSWORD}\n      HARBOUR_RESET_ADMIN_EMAIL: ${HARBOUR_RESET_ADMIN_EMAIL}\n") {
		t.Errorf("lines not added in order:\n%s", with)
	}
	if WithEnvLines(with, names...) != with {
		t.Error("adding twice changes the file")
	}
	if withoutEnvLines(with, names...) != text {
		t.Error("removing the lines does not give back the bundled file")
	}
}

func TestImageTag(t *testing.T) {
	for in, want := range map[string]string{
		"    image: ghcr.io/x/app:0.1.2\n":         "0.1.2",
		"    image: \"ghcr.io/x/app:0.1.2\"":       "0.1.2",
		"image: ghcr.io/x/app:0.1.2@sha256:ab # c": "0.1.2",
		"image: ghcr.io/x/other:0.1.2":             "",
		"image: ghcr.io/x/app":                     "",
	} {
		if got, _ := imageTag(in, "ghcr.io/x/app"); got != want {
			t.Errorf("imageTag(%q) = %q, want %q", in, got, want)
		}
	}
}

func jobIDOf(t *testing.T, body string) string {
	t.Helper()
	var out struct {
		Job struct {
			ID string `json:"id"`
		} `json:"job"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil || out.Job.ID == "" {
		t.Fatalf("no job in %s", body)
	}
	return out.Job.ID
}

// Yard checks the app's own password rules before it starts the reset: a password the app refuses at start would only
// show in the app's log. Harbour asks for 10 characters; Harbour and Drift (PocketBase) take at most 71 bytes; Lighthouse hashes the password itself and takes bcrypt's 72.
func TestResetPasswordFollowsEachAppsRules(t *testing.T) {
	harbour, _ := Find("harbour")
	drift, _ := Find("drift")
	lighthouse, _ := Find("lighthouse")
	for _, c := range []struct {
		app  App
		pass string
		ok   bool
	}{
		{harbour, "ninechars", false},
		{harbour, "tencharact", true},
		{harbour, strings.Repeat("x", 71), true},
		{harbour, strings.Repeat("x", 72), false},
		{drift, "eightchr", true},
		{drift, strings.Repeat("x", 71), true},
		{drift, strings.Repeat("x", 72), false}, // PocketBase's limit is 71 bytes
		{drift, strings.Repeat("é", 36), false}, // 72 bytes
		{lighthouse, strings.Repeat("x", 72), true},
		{lighthouse, strings.Repeat("x", 73), false},
		{lighthouse, "seven77", false},
	} {
		if got := validPassword(c.app, c.pass) == nil; got != c.ok {
			t.Errorf("%s, %d bytes: ok = %v, want %v", c.app.ID, len(c.pass), got, c.ok)
		}
	}
}
