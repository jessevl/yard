// @file create_test.go
// @description Endpoint tests for analyze, create, edit and remove: the exact compose argv, files and modes, sealed and masked secrets, failures that keep the files, and access checks on every route; the OnDeployed hook and EnvValue.
package deploy

import (
	"context"
	"errors"
	"net/http"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"

	"yard/internal/hostexec"
	"yard/internal/recreate"
)

const driftCompose = `services:
  drift:
    image: ghcr.io/jessevl/drift:1.8.2
    ports:
      - "8090:8090"
    environment:
      DRIFT_ENCRYPTION_KEY: ${DRIFT_ENCRYPTION_KEY:-changeme}
      DRIFT_ADMIN_EMAIL: ${DRIFT_ADMIN_EMAIL}
    volumes:
      - ./data:/pb_data
      - /mnt/data/drift:/uploads
    labels:
      yard.name: Drift
`

func driftRequest() map[string]any {
	return map[string]any{
		"compose": driftCompose,
		"env": []map[string]any{
			{"name": "DRIFT_ENCRYPTION_KEY", "generate": true},
			{"name": "DRIFT_ADMIN_EMAIL", "value": "jelle@example.com"},
		},
		"folders": []string{"/srv/yard/apps/drift/data", "/mnt/data/drift"},
	}
}

func TestEveryEndpointNeedsAnAdmin(t *testing.T) {
	h := newHarness(t)
	for _, c := range []struct{ method, path string }{
		{"POST", "/api/yard/apps/analyze"}, {"POST", "/api/yard/apps"}, {"POST", "/api/yard/apps/adopt"}, {"POST", "/api/yard/apps/settings"},
		{"GET", "/api/yard/apps/x/compose"}, {"PUT", "/api/yard/apps/x/compose"}, {"DELETE", "/api/yard/apps/x"},
	} {
		if res := h.do(c.method, c.path, "", map[string]any{}); res.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without sign-in = %d", c.method, c.path, res.Code)
		}
		if res := h.do(c.method, c.path, h.shares, map[string]any{}); res.Code != http.StatusForbidden {
			t.Errorf("%s %s as a shares account = %d", c.method, c.path, res.Code)
		}
	}
}

func TestAnalyzeEndpoint(t *testing.T) {
	h := newHarness(t)
	h.engine.containers = nil
	out := h.as(t, "POST", "/api/yard/apps/analyze", map[string]any{"compose": driftCompose, "slug": "drift"}, http.StatusOK)
	a := out["analysis"].(map[string]any)
	if a["valid"] != true || a["webPort"].(map[string]any)["container"].(float64) != 8090 {
		t.Errorf("analysis = %v", a)
	}
	vars := a["variables"].([]any)
	if len(vars) != 2 {
		t.Errorf("variables = %v", vars)
	}
	// The single-container form goes through the same analysis.
	out = h.as(t, "POST", "/api/yard/apps/analyze", map[string]any{"container": map[string]any{"name": "Kuma", "image": "louislam/uptime-kuma:1", "ports": []map[string]any{{"host": 3001, "container": 3001}}}}, http.StatusOK)
	if !strings.Contains(out["compose"].(string), "image: louislam/uptime-kuma:1") || out["analysis"].(map[string]any)["valid"] != true {
		t.Errorf("single analysis = %v", out)
	}
	// A bad form is a 422 with words.
	h.as(t, "POST", "/api/yard/apps/analyze", map[string]any{"container": map[string]any{"name": "Kuma", "image": "bad image"}}, http.StatusUnprocessableEntity)
}

func TestAnalyzeWarnsAboutPortsOfOtherApps(t *testing.T) {
	h := newHarness(t)
	h.engine.containers = append(h.engine.containers, runningWithPort("paperless", "paperless-web-1", 8090))
	out := h.as(t, "POST", "/api/yard/apps/analyze", map[string]any{"compose": driftCompose, "slug": "drift"}, http.StatusOK)
	warnings := out["analysis"].(map[string]any)["warnings"].([]any)
	found := false
	for _, w := range warnings {
		if w.(map[string]any)["code"] == "port-in-use" && strings.Contains(w.(map[string]any)["message"].(string), "paperless") {
			found = true
		}
	}
	if !found {
		t.Errorf("no port-in-use warning in %v", warnings)
	}
}

func TestCreateDeploysWithExactArgv(t *testing.T) {
	h := newHarness(t)
	h.answerOK("drift", "/srv/yard/apps/drift")
	out := h.as(t, "POST", "/api/yard/apps", driftRequest(), http.StatusAccepted)
	job := h.await(t, out)
	if job.GetString("status") != "succeeded" {
		t.Fatalf("job = %s: %s\n%s", job.GetString("status"), job.GetString("error"), h.jobLog(t, job))
	}

	want := [][]string{
		{"docker", "compose", "-p", "drift", "--project-directory", "/srv/yard/apps/drift", "pull"},
		{"docker", "compose", "-p", "drift", "--project-directory", "/srv/yard/apps/drift", "up", "-d", "--wait"},
	}
	got := h.argv()
	if len(got) != len(want) {
		t.Fatalf("commands = %v", got)
	}
	for i := range want {
		if strings.Join(got[i], " ") != strings.Join(want[i], " ") {
			t.Errorf("command %d = %v, want %v", i, got[i], want[i])
		}
	}

	// Files, folders, mode.
	if !strings.Contains(h.readHost(t, "/srv/yard/apps/drift/compose.yml"), "ghcr.io/jessevl/drift:1.8.2") {
		t.Error("compose.yml not written")
	}
	env := h.readHost(t, "/srv/yard/apps/drift/.env")
	if !strings.Contains(env, "DRIFT_ADMIN_EMAIL=jelle@example.com") || !strings.Contains(env, "DRIFT_ENCRYPTION_KEY=") || strings.Contains(env, "changeme") {
		t.Errorf(".env = %q", env)
	}
	if runtime.GOOS != "windows" {
		if fi, _ := os.Stat(h.hostPath("/srv/yard/apps/drift/.env")); fi.Mode().Perm() != 0o600 {
			t.Errorf(".env mode = %v, want 600", fi.Mode().Perm())
		}
	}
	if !strings.Contains(h.readHost(t, "/srv/yard/apps/drift/yard.json"), `"source": "compose"`) {
		t.Error("yard.json not written")
	}
	for _, d := range []string{"/srv/yard/apps/drift/data", "/mnt/data/drift"} {
		if !h.hostExists(d) {
			t.Errorf("folder %s not created", d)
		}
	}

	// The record: sealed secret, no plaintext anywhere the API reads.
	rec, err := h.svc.find("drift")
	if err != nil {
		t.Fatal(err)
	}
	if rec.GetString("state") != StateDeployed || rec.GetString("source") != SourceCompose || rec.GetInt("webPort") != 8090 || rec.GetString("name") != "Drift" {
		t.Errorf("record = %v", rec.PublicExport())
	}
	key := envValue(env, "DRIFT_ENCRYPTION_KEY")
	if len(key) != 32 {
		t.Fatalf("generated key = %q", key)
	}
	if sealed := rec.GetString("secrets"); strings.Contains(sealed, key) || !strings.Contains(sealed, "DRIFT_ENCRYPTION_KEY") {
		t.Errorf("secrets column = %s", sealed)
	}
	if names := out["generated"].([]any); len(names) != 1 || names[0] != "DRIFT_ENCRYPTION_KEY" {
		t.Errorf("generated = %v", names)
	}
	if strings.Contains(h.jobLog(t, job), key) || strings.Contains(job.GetString("error"), key) {
		t.Error("the generated secret is in the job log")
	}

	// The route hook heard about it.
	if len(h.routes.deployed) != 1 || h.routes.deployed[0].Slug != "drift" || h.routes.deployed[0].WebPort != 8090 || h.routes.deployed[0].Published != 8090 {
		t.Errorf("route hook = %+v", h.routes.deployed)
	}

	// Reading it back masks the secret.
	read := h.as(t, "GET", "/api/yard/apps/drift/compose", nil, http.StatusOK)
	for _, v := range read["env"].([]any) {
		ev := v.(map[string]any)
		switch ev["name"] {
		case "DRIFT_ENCRYPTION_KEY":
			if ev["value"] != "" || ev["masked"] != true || ev["secret"] != true {
				t.Errorf("secret env view = %v", ev)
			}
		case "DRIFT_ADMIN_EMAIL":
			if ev["value"] != "jelle@example.com" {
				t.Errorf("plain env view = %v", ev)
			}
		}
	}
	if strings.Contains(string(mustJSON(read)), key) {
		t.Error("the secret is in the compose read")
	}
}

func envValue(env, name string) string {
	for _, l := range strings.Split(env, "\n") {
		if v, ok := strings.CutPrefix(l, name+"="); ok {
			return v
		}
	}
	return ""
}

func TestCreateFailureKeepsFilesAndShowsTheLine(t *testing.T) {
	h := newHarness(t)
	base := []string{"compose", "-p", "drift", "--project-directory", "/srv/yard/apps/drift"}
	h.exec.On(hostexec.Answer{}, "docker", append(append([]string{}, base...), "pull")...)
	h.exec.On(hostexec.Answer{ExitCode: 1, Stderr: "yaml: line 4: mapping values are not allowed in this context\n"}, "docker", append(append([]string{}, base...), "up", "-d", "--wait")...)
	out := h.as(t, "POST", "/api/yard/apps", driftRequest(), http.StatusAccepted)
	job := h.await(t, out)
	if job.GetString("status") != "failed" || !strings.Contains(job.GetString("error"), "line 4") {
		t.Fatalf("job = %s: %s", job.GetString("status"), job.GetString("error"))
	}
	if !h.hostExists("/srv/yard/apps/drift/compose.yml") || !h.hostExists("/srv/yard/apps/drift/.env") {
		t.Error("a failed deploy must leave the files in place")
	}
	rec, _ := h.svc.find("drift")
	if rec.GetString("state") != StateFailed {
		t.Errorf("state = %s", rec.GetString("state"))
	}
	if len(h.routes.deployed) != 0 {
		t.Error("route hook ran for a failed deploy")
	}
	if len(h.routes.hooked) != 0 {
		t.Errorf("OnDeployed ran for a failed deploy: %v", h.routes.hooked)
	}
}

// OnDeployed hears of every successful deploy with who started it, and EnvValue reads a plain value back from .env.
func TestCreateCallsOnDeployedAndEnvValueReadsTheFile(t *testing.T) {
	h := newHarness(t)
	h.answerOK("drift", "/srv/yard/apps/drift")
	job := h.await(t, h.as(t, "POST", "/api/yard/apps", driftRequest(), http.StatusAccepted))
	if job.GetString("status") != "succeeded" {
		t.Fatalf("job = %s: %s", job.GetString("status"), job.GetString("error"))
	}
	h.routes.mu.Lock()
	hooked := append([]string{}, h.routes.hooked...)
	h.routes.mu.Unlock()
	if len(hooked) != 1 || hooked[0] != job.GetString("actor")+" drift" || job.GetString("actor") == "" {
		t.Errorf("OnDeployed calls = %v, actor %q", hooked, job.GetString("actor"))
	}
	if v, ok, err := h.svc.EnvValue("drift", "DRIFT_ADMIN_EMAIL"); err != nil || !ok || v != "jelle@example.com" {
		t.Errorf("EnvValue = %q %v %v", v, ok, err)
	}
	if v, ok, err := h.svc.EnvValue("drift", "NOT_THERE"); err != nil || ok || v != "" {
		t.Errorf("EnvValue of a missing name = %q %v %v", v, ok, err)
	}
	if _, _, err := h.svc.EnvValue("nope", "X"); !errors.Is(err, ErrNoApp) {
		t.Errorf("EnvValue of no app = %v", err)
	}
}

func TestCreateMasksSecretsInFailures(t *testing.T) {
	h := newHarness(t)
	req := driftRequest()
	req["env"] = []map[string]any{{"name": "DRIFT_ENCRYPTION_KEY", "value": "hunter2-hunter2", "secret": true}, {"name": "DRIFT_ADMIN_EMAIL", "value": "a@b.c"}}
	base := []string{"compose", "-p", "drift", "--project-directory", "/srv/yard/apps/drift"}
	h.exec.On(hostexec.Answer{}, "docker", append(append([]string{}, base...), "pull")...)
	h.exec.On(hostexec.Answer{ExitCode: 1, Stderr: "container failed: DRIFT_ENCRYPTION_KEY=hunter2-hunter2 is wrong\n"}, "docker", append(append([]string{}, base...), "up", "-d", "--wait")...)
	job := h.await(t, h.as(t, "POST", "/api/yard/apps", req, http.StatusAccepted))
	if strings.Contains(job.GetString("error"), "hunter2") || strings.Contains(h.jobLog(t, job), "hunter2") {
		t.Errorf("secret leaked: %s", job.GetString("error"))
	}
}

func TestCreateRouteHookErrorDoesNotFailTheDeploy(t *testing.T) {
	h := newHarness(t)
	h.routes.err = errHook
	h.answerOK("drift", "/srv/yard/apps/drift")
	job := h.await(t, h.as(t, "POST", "/api/yard/apps", driftRequest(), http.StatusAccepted))
	if job.GetString("status") != "succeeded" || !strings.Contains(h.jobLog(t, job), "Could not set up the address") {
		t.Errorf("job = %s\n%s", job.GetString("status"), h.jobLog(t, job))
	}
}

func TestCreateRefusals(t *testing.T) {
	h := newHarness(t)
	post := func(mutate func(map[string]any), want int) map[string]any {
		req := driftRequest()
		mutate(req)
		return h.as(t, "POST", "/api/yard/apps", req, want)
	}
	// A file with errors comes back with the analysis and its lines, and nothing is written.
	out := post(func(r map[string]any) {
		r["name"] = "web"
		r["compose"] = "services:\n  web:\n    image: nginx:1\n    prots: [\"1:1\"]\n"
	}, http.StatusUnprocessableEntity)
	errs := out["analysis"].(map[string]any)["errors"].([]any)
	if len(errs) != 1 || errs[0].(map[string]any)["line"].(float64) != 4 {
		t.Errorf("errors = %v", errs)
	}
	// A variable with no value.
	out = post(func(r map[string]any) { r["env"] = []map[string]any{{"name": "DRIFT_ADMIN_EMAIL", "value": ""}} }, http.StatusUnprocessableEntity)
	if !strings.Contains(out["message"].(string), "DRIFT_ADMIN_EMAIL") {
		t.Errorf("message = %v", out["message"])
	}
	// A folder the file does not use, and one that is not a folder.
	post(func(r map[string]any) { r["folders"] = []string{"/etc"} }, http.StatusUnprocessableEntity)
	post(func(r map[string]any) { r["folders"] = []string{"/srv/yard/apps/drift/../../../etc"} }, http.StatusUnprocessableEntity)
	post(func(r map[string]any) { r["slug"] = "yard-proxy" }, http.StatusUnprocessableEntity)
	post(func(r map[string]any) { r["env"] = []map[string]any{{"name": "BAD NAME", "value": "x"}} }, http.StatusUnprocessableEntity)
	if h.hostExists("/etc") && h.hostExists("/srv/yard/apps/drift") {
		t.Error("a refused request wrote files")
	}
	if len(h.exec.Calls()) != 0 {
		t.Errorf("commands ran for refused requests: %v", h.argv())
	}

	// A taken name is a conflict.
	h.answerOK("drift", "/srv/yard/apps/drift")
	h.await(t, post(func(map[string]any) {}, http.StatusAccepted))
	post(func(map[string]any) {}, http.StatusConflict)
}

func TestCreateFromSingleContainerForm(t *testing.T) {
	h := newHarness(t)
	h.answerOK("uptime-kuma", "/srv/yard/apps/uptime-kuma")
	out := h.as(t, "POST", "/api/yard/apps", map[string]any{"container": map[string]any{
		"name": "Uptime Kuma", "image": "louislam/uptime-kuma:1.23.16",
		"ports":   []map[string]any{{"host": 3001, "container": 3001}},
		"folders": []map[string]any{{"path": "./data", "target": "/app/data"}},
		"env":     []map[string]any{{"name": "ADMIN_TOKEN", "generate": true}, {"name": "TZ", "value": "UTC"}},
	}, "folders": []string{"/srv/yard/apps/uptime-kuma/data"}}, http.StatusAccepted)
	job := h.await(t, out)
	if job.GetString("status") != "succeeded" {
		t.Fatalf("job: %s %s", job.GetString("status"), job.GetString("error"))
	}
	rec, _ := h.svc.find("uptime-kuma")
	if rec.GetString("source") != SourceSingle || rec.GetString("name") != "Uptime Kuma" {
		t.Errorf("record = %v", rec.PublicExport())
	}
	compose := h.readHost(t, "/srv/yard/apps/uptime-kuma/compose.yml")
	env := h.readHost(t, "/srv/yard/apps/uptime-kuma/.env")
	if !strings.Contains(compose, "ADMIN_TOKEN: ${ADMIN_TOKEN}") || strings.Contains(compose, envValue(env, "ADMIN_TOKEN")) || len(envValue(env, "ADMIN_TOKEN")) != 32 {
		t.Errorf("the generated secret must be in .env only:\n%s\n%s", compose, env)
	}
	if !h.hostExists("/srv/yard/apps/uptime-kuma/data") {
		t.Error("folder not created")
	}
}

func TestEditRedeploysAndKeepsMaskedSecrets(t *testing.T) {
	h := newHarness(t)
	h.answerOK("drift", "/srv/yard/apps/drift")
	h.await(t, h.as(t, "POST", "/api/yard/apps", driftRequest(), http.StatusAccepted))
	before := envValue(h.readHost(t, "/srv/yard/apps/drift/.env"), "DRIFT_ENCRYPTION_KEY")
	callsBefore := len(h.exec.Calls())

	edited := strings.Replace(driftCompose, "1.8.2", "1.8.3", 1)
	out := h.as(t, "PUT", "/api/yard/apps/drift/compose", map[string]any{
		"compose": edited,
		"env": []map[string]any{
			{"name": "DRIFT_ENCRYPTION_KEY", "secret": true, "masked": true},
			{"name": "DRIFT_ADMIN_EMAIL", "value": "new@example.com"},
		},
	}, http.StatusAccepted)
	if job := h.await(t, out); job.GetString("status") != "succeeded" {
		t.Fatalf("job: %s %s", job.GetString("status"), job.GetString("error"))
	}
	got := h.argv()[callsBefore:]
	if len(got) != 1 || strings.Join(got[0], " ") != "docker compose -p drift --project-directory /srv/yard/apps/drift up -d --wait --remove-orphans" {
		t.Errorf("redeploy commands = %v", got)
	}
	env := h.readHost(t, "/srv/yard/apps/drift/.env")
	if envValue(env, "DRIFT_ENCRYPTION_KEY") != before || envValue(env, "DRIFT_ADMIN_EMAIL") != "new@example.com" {
		t.Errorf("masked secret was not kept: %q (before %q)", env, before)
	}
	if !strings.Contains(h.readHost(t, "/srv/yard/apps/drift/compose.yml"), "1.8.3") {
		t.Error("compose.yml not updated")
	}
	// A broken edit changes nothing.
	h.as(t, "PUT", "/api/yard/apps/drift/compose", map[string]any{"compose": "services: {}", "env": []map[string]any{}}, http.StatusUnprocessableEntity)
	if !strings.Contains(h.readHost(t, "/srv/yard/apps/drift/compose.yml"), "1.8.3") {
		t.Error("a refused edit changed the file")
	}
	h.as(t, "PUT", "/api/yard/apps/nope/compose", map[string]any{"compose": driftCompose}, http.StatusNotFound)
}

func TestRemoveWithoutAndWithData(t *testing.T) {
	h := newHarness(t)
	h.answerOK("drift", "/srv/yard/apps/drift")
	h.await(t, h.as(t, "POST", "/api/yard/apps", driftRequest(), http.StatusAccepted))
	n := len(h.exec.Calls())

	// Without data: containers and Yard's files go, the app's data folder stays.
	job := h.await(t, h.as(t, "DELETE", "/api/yard/apps/drift", map[string]any{}, http.StatusAccepted))
	if job.GetString("status") != "succeeded" {
		t.Fatalf("job: %s %s", job.GetString("status"), job.GetString("error"))
	}
	got := h.argv()[n:]
	if len(got) != 1 || strings.Join(got[0], " ") != "docker compose -p drift --project-directory /srv/yard/apps/drift down --remove-orphans" {
		t.Errorf("down = %v", got)
	}
	if h.hostExists("/srv/yard/apps/drift/compose.yml") || h.hostExists("/srv/yard/apps/drift/.env") || !h.hostExists("/srv/yard/apps/drift/data") {
		t.Error("files after removal without data")
	}
	if _, err := h.svc.find("drift"); err == nil {
		t.Error("record still there")
	}
	if len(h.routes.removed) != 1 || h.routes.removed[0] != "drift" {
		t.Errorf("route hook removed = %v", h.routes.removed)
	}

	// With data: a typed confirmation is required; volumes and the directory go, folders elsewhere stay.
	h.await(t, h.as(t, "POST", "/api/yard/apps", driftRequest(), http.StatusAccepted))
	h.as(t, "DELETE", "/api/yard/apps/drift", map[string]any{"deleteData": true}, http.StatusUnprocessableEntity)
	h.as(t, "DELETE", "/api/yard/apps/drift", map[string]any{"deleteData": true, "confirm": "wrong"}, http.StatusUnprocessableEntity)
	n = len(h.exec.Calls())
	job = h.await(t, h.as(t, "DELETE", "/api/yard/apps/drift", map[string]any{"deleteData": true, "confirm": "drift"}, http.StatusAccepted))
	if job.GetString("status") != "succeeded" {
		t.Fatalf("job: %s %s", job.GetString("status"), job.GetString("error"))
	}
	got = h.argv()[n:]
	if len(got) != 1 || strings.Join(got[0], " ") != "docker compose -p drift --project-directory /srv/yard/apps/drift down --remove-orphans --volumes" {
		t.Errorf("down -v = %v", got)
	}
	if h.hostExists("/srv/yard/apps/drift") {
		t.Error("app directory survived")
	}
	if !h.hostExists("/mnt/data/drift") {
		t.Error("a folder outside the app directory was deleted")
	}
	h.as(t, "DELETE", "/api/yard/apps/drift", nil, http.StatusNotFound)
}

func TestRemoveFailureKeepsTheApp(t *testing.T) {
	h := newHarness(t)
	h.answerOK("drift", "/srv/yard/apps/drift")
	h.await(t, h.as(t, "POST", "/api/yard/apps", driftRequest(), http.StatusAccepted))
	h.exec.On(hostexec.Answer{ExitCode: 1, Stderr: "cannot connect to the Docker daemon"}, "docker", "compose", "-p", "drift", "--project-directory", "/srv/yard/apps/drift", "down", "--remove-orphans")
	job := h.await(t, h.as(t, "DELETE", "/api/yard/apps/drift", nil, http.StatusAccepted))
	if job.GetString("status") != "failed" || !h.hostExists("/srv/yard/apps/drift/compose.yml") {
		t.Errorf("job = %s, files must stay", job.GetString("status"))
	}
	if _, err := h.svc.find("drift"); err != nil {
		t.Error("record must stay when containers could not be removed")
	}
}

// A rollback pin written by the updater applies to redeploys and removals, or they would run the tags again.
func TestRedeployAndRemoveKeepTheRollbackPin(t *testing.T) {
	h := newHarness(t)
	h.answerOK("drift", "/srv/yard/apps/drift")
	h.await(t, h.as(t, "POST", "/api/yard/apps", driftRequest(), http.StatusAccepted))
	if err := os.WriteFile(h.hostPath("/srv/yard/apps/drift/yard.rollback.yml"), []byte("services: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	base := []string{"compose", "-p", "drift", "--project-directory", "/srv/yard/apps/drift", "-f", "/srv/yard/apps/drift/compose.yml", "-f", "/srv/yard/apps/drift/yard.rollback.yml"}
	h.exec.On(hostexec.Answer{Stdout: "ok\n"}, "docker", append(append([]string{}, base...), "up", "-d", "--wait", "--remove-orphans")...)
	h.exec.On(hostexec.Answer{Stdout: "ok\n"}, "docker", append(append([]string{}, base...), "down", "--remove-orphans")...)
	n := len(h.exec.Calls())
	h.await(t, h.as(t, "PUT", "/api/yard/apps/drift/compose", map[string]any{"compose": driftCompose, "env": []map[string]any{{"name": "DRIFT_ENCRYPTION_KEY", "secret": true, "masked": true}, {"name": "DRIFT_ADMIN_EMAIL", "value": "a@example.com"}}}, http.StatusAccepted))
	h.await(t, h.as(t, "DELETE", "/api/yard/apps/drift", map[string]any{}, http.StatusAccepted))
	got := h.argv()[n:]
	if len(got) != 2 || strings.Join(got[0], " ") != "docker "+strings.Join(append(append([]string{}, base...), "up", "-d", "--wait", "--remove-orphans"), " ") ||
		strings.Join(got[1], " ") != "docker "+strings.Join(append(append([]string{}, base...), "down", "--remove-orphans"), " ") {
		t.Errorf("commands = %v", got)
	}
}

func TestInstallWritesAndClearsTheNote(t *testing.T) {
	h := newHarness(t)
	st := recreate.NewStore(h.srv.App, h.engine)
	h.svc.opts.Intents = st
	h.answerOK("drift", "/srv/yard/apps/drift")
	var during []recreate.Intent
	h.svc.exec = upSpy{Runner: h.exec, fn: func() { during, _ = st.Pending() }}
	job := h.await(t, h.as(t, "POST", "/api/yard/apps", driftRequest(), http.StatusAccepted))
	if job.GetString("status") != "succeeded" {
		t.Fatalf("job = %s", job.GetString("error"))
	}
	if len(during) != 1 || during[0].Op != recreate.OpInstall || !during[0].WasRunning || during[0].Slug != "drift" || len(during[0].Files) != 1 {
		t.Fatalf("note during up = %+v", during)
	}
	if p, _ := st.Pending(); len(p) != 0 {
		t.Fatalf("note left: %+v", p)
	}
}

// upSpy runs fn before every `compose up` it passes on.
type upSpy struct {
	hostexec.Runner
	fn func()
}

func (s upSpy) Run(ctx context.Context, c hostexec.Cmd) (hostexec.Result, error) {
	if slices.Contains(c.Args, "up") {
		s.fn()
	}
	return s.Runner.Run(ctx, c)
}
