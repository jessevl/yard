// @file retry_test.go
// @description Try again on a suite app whose install failed (a private image pulled without a registry sign-in): the
// install endpoint deploys the files already written again, with the same setup token and the first install's answers,
// pulls the images, then claims once. Only a failed app can be tried again.
package suite

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"yard/internal/deploy"
)

func TestFailedInstallIsTriedAgainWithTheSameToken(t *testing.T) {
	app := newFakeApp(t, okAnswer)
	h := newHarness(t, map[string]int{"harbour": app.port()})
	h.upFails = true
	if deployJob, _ := h.installApp(t, "harbour"); deployJob.GetString("status") != "failed" {
		t.Fatalf("first deploy = %s", deployJob.GetString("status"))
	}
	envBefore := h.envOf(t, "harbour")
	calls := len(h.exec.Calls())

	// The sign-in is fixed; the person presses Try again, which sends the form once more with other answers.
	h.upFails = false
	body := installBody()
	body["admin"] = map[string]any{"name": "Someone Else", "email": "else@example.com"}
	res := h.do("POST", "/api/yard/suite/harbour/install", h.admin, body)
	if res.Code != http.StatusAccepted {
		t.Fatalf("try again = %d: %s", res.Code, res.Body)
	}
	var out struct {
		Jobs    map[string]string `json:"jobs"`
		Retried bool              `json:"retried"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if !out.Retried {
		t.Error("the answer does not say it was tried again")
	}
	if d := h.await(t, out.Jobs["deploy"]); d.GetString("kind") != deploy.JobDeploy || d.GetString("status") != "succeeded" {
		t.Fatalf("deploy job %s %s: %s", d.GetString("kind"), d.GetString("status"), d.GetString("error"))
	}
	if c := h.await(t, out.Jobs["claim"]); c.GetString("status") != "succeeded" {
		t.Fatalf("claim job %s: %s", c.GetString("status"), c.GetString("error"))
	}
	if state, _ := h.dep.State("harbour"); state != deploy.StateDeployed {
		t.Errorf("state = %q", state)
	}
	// The files written at install are deployed as they are: same token, same .env.
	if h.envOf(t, "harbour") != envBefore {
		t.Error(".env changed on the retry")
	}
	hits := app.hits()
	if len(hits) != 1 {
		t.Fatalf("claim calls = %d", len(hits))
	}
	if !strings.Contains(envBefore, "HARBOUR_SETUP_TOKEN="+hits[0].Token) {
		t.Error("the claim did not use the token written at install")
	}
	// The token belongs to the first answers: those are claimed, not the ones sent with Try again.
	if hits[0].Body.Admin.Email != "jelle@example.com" {
		t.Errorf("claimed for %q", hits[0].Body.Admin.Email)
	}
	// The images are pulled again: the failure is usually the pull.
	pulled := false
	for _, c := range h.exec.Calls()[calls:] {
		if c.Name == "docker" && strings.Contains(strings.Join(c.Args, " "), " pull") {
			pulled = true
		}
	}
	if !pulled {
		t.Error("the retry did not pull the images")
	}
	// Installed now: a second install is refused.
	if res := h.do("POST", "/api/yard/suite/harbour/install", h.admin, installBody()); res.Code != http.StatusConflict {
		t.Errorf("install of a deployed app = %d", res.Code)
	}
}

// Apps > New app after a reload has no answers to send: the first install's are enough.
func TestTryAgainNeedsNoAnswers(t *testing.T) {
	app := newFakeApp(t, okAnswer)
	h := newHarness(t, map[string]int{"harbour": app.port()})
	h.upFails = true
	h.installApp(t, "harbour")
	h.upFails = false
	res := h.do("POST", "/api/yard/suite/harbour/install", h.admin, map[string]any{"household": map[string]any{"name": ""}, "admin": map[string]any{"name": "", "email": ""}})
	if res.Code != http.StatusAccepted {
		t.Fatalf("try again with an empty form = %d: %s", res.Code, res.Body)
	}
	var out struct {
		Jobs map[string]string `json:"jobs"`
	}
	_ = json.Unmarshal(res.Body.Bytes(), &out)
	if c := h.await(t, out.Jobs["claim"]); c.GetString("status") != "succeeded" {
		t.Fatalf("claim %s: %s", c.GetString("status"), c.GetString("error"))
	}
	if hits := app.hits(); len(hits) != 1 || hits[0].Body.Admin.Email != "jelle@example.com" {
		t.Errorf("claim calls %+v", hits)
	}
}

func TestOnlyAFailedAppIsTriedAgain(t *testing.T) {
	app := newFakeApp(t, okAnswer)
	h := newHarness(t, map[string]int{"harbour": app.port()})
	h.installApp(t, "harbour")
	if res := h.do("POST", "/api/yard/suite/harbour/install", h.admin, installBody()); res.Code != http.StatusConflict {
		t.Errorf("install of a running app = %d: %s", res.Code, res.Body)
	}
	if n := len(app.hits()); n != 1 {
		t.Errorf("claim calls = %d, want only the first", n)
	}
}
