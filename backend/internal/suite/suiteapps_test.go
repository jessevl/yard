// @file suiteapps_test.go
// @description Tests of the <PREFIX>_SUITE_APPS variables (suiteapps.go, switcher.go): the value and compose line at install with and without other apps, Yard first, the job that brings it up to date after another suite app is installed, has its address edited or is removed (exact .env, compose line, recreate argv, audit), SyncAll at start and after a host name change, the cases that change nothing, and the switcher endpoint.
package suite

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/deploy"
)

const suiteAppsLine = "      LIGHTHOUSE_SUITE_APPS: ${LIGHTHOUSE_SUITE_APPS}\n"

// suiteAppsJobs are the suite.suite-apps jobs so far, oldest first.
func suiteAppsJobs(t *testing.T, h *harness) []*core.Record {
	t.Helper()
	recs, err := h.srv.App.FindRecordsByFilter("jobs", "kind = {:kind}", "created", 0, 0, dbx.Params{"kind": JobSuiteApps})
	if err != nil {
		t.Fatal(err)
	}
	return recs
}

// awaitSuiteApps waits for every suite.suite-apps job and checks that want of them exist and all succeeded.
func awaitSuiteApps(t *testing.T, h *harness, want int) {
	t.Helper()
	recs := suiteAppsJobs(t, h)
	if len(recs) != want {
		t.Fatalf("%d suite-apps jobs, want %d", len(recs), want)
	}
	for _, r := range recs {
		if job := h.await(t, r.Id); job.GetString("status") != "succeeded" {
			t.Fatalf("suite-apps job %s: %s", job.GetString("status"), job.GetString("error"))
		}
	}
}

// installAt installs id with the given public address and waits for both jobs.
func installAt(t *testing.T, h *harness, id, publicURL string) {
	t.Helper()
	body := installBody()
	if publicURL != "" {
		body["publicUrl"] = publicURL
	}
	res := h.do("POST", "/api/yard/suite/"+id+"/install", h.admin, body)
	if res.Code != http.StatusAccepted {
		t.Fatalf("install %s = %d: %s", id, res.Code, res.Body)
	}
	awaitInstall(t, h, id, res.Body.Bytes())
}

// awaitInstall waits for the two jobs an accepted install answers with (deploy, then claim). A test that goes on
// before they end races the install: it would write the app's .env after whatever the test did next.
func awaitInstall(t *testing.T, h *harness, id string, answer []byte) {
	t.Helper()
	var out struct {
		Jobs map[string]string `json:"jobs"`
	}
	if err := json.Unmarshal(answer, &out); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"deploy", "claim"} {
		if job := h.await(t, out.Jobs[k]); job.GetString("status") != "succeeded" {
			t.Fatalf("%s of %s: %s", k, id, job.GetString("error"))
		}
	}
}

// suiteAppsAudits are the audit entries of the job kind, oldest first.
func suiteAppsAudits(t *testing.T, h *harness) []*core.Record {
	t.Helper()
	recs, err := h.srv.App.FindRecordsByFilter("audit", "action = {:a}", "created", 0, 0, dbx.Params{"a": JobSuiteApps})
	if err != nil {
		t.Fatal(err)
	}
	return recs
}

func ports(ids ...string) func(t *testing.T) map[string]int {
	return func(t *testing.T) map[string]int {
		out := map[string]int{}
		for _, id := range ids {
			out[id] = newFakeApp(t, okAnswer).port()
		}
		return out
	}
}

func TestLighthouseAloneHasNoSuiteAppsLine(t *testing.T) {
	h := newHarness(t, ports("lighthouse")(t))
	installAt(t, h, "lighthouse", "")
	text, err := h.dep.ComposeText("lighthouse")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(text, "LIGHTHOUSE_SUITE_APPS:") || strings.Contains(h.envOf(t, "lighthouse"), "LIGHTHOUSE_SUITE_APPS") {
		t.Errorf("a lone Lighthouse was given the variable:\n%s\n%s", text, h.envOf(t, "lighthouse"))
	}
	awaitSuiteApps(t, h, 0)
}

func TestLighthouseInstalledAfterTheOthersGetsTheirAddressesInSuiteOrder(t *testing.T) {
	h := newHarness(t, ports("harbour", "drift", "lighthouse")(t))
	// Drift first, Harbour second: the value follows the suite's order, not the order of install.
	installAt(t, h, "drift", "https://drift.example.org/")
	installAt(t, h, "harbour", "")
	installAt(t, h, "lighthouse", "")
	want := "LIGHTHOUSE_SUITE_APPS=Harbour=https://harbour.local,Drift=https://drift.example.org\n"
	if env := h.envOf(t, "lighthouse"); !strings.Contains(env, want) {
		t.Errorf(".env lacks %q:\n%s", want, env)
	}
	if text, _ := h.dep.ComposeText("lighthouse"); !strings.Contains(text, suiteAppsLine) {
		t.Errorf("compose lacks the line:\n%s", text)
	}
	// The first `compose up` of Lighthouse already had it: no second recreate, and no job for Lighthouse. Harbour and Drift,
	// installed before it, each take Lighthouse's address in a job (every app has the variable).
	if ups := h.upsBy["lighthouse"]; len(ups) != 1 || !strings.Contains(ups[0].Env, want) {
		t.Errorf("lighthouse ups: %d", len(ups))
	}
	awaitSuiteApps(t, h, 3)
	recs, err := h.srv.App.FindRecordsByFilter("audit", "action = 'suite.install' && target = 'app:lighthouse'", "", 1, 0)
	if err != nil || len(recs) != 1 || !strings.Contains(recs[0].GetString("detail"), `"suiteApps":"Harbour=https://harbour.local,Drift=https://drift.example.org"`) {
		t.Errorf("install audit: %v %v", recs, err)
	}
}

func TestLighthouseIsKeptCurrentAsOtherAppsComeChangeAndGo(t *testing.T) {
	h := newHarness(t, ports("harbour", "lighthouse")(t))
	installAt(t, h, "lighthouse", "")
	beforeCompose, _ := h.dep.ComposeText("lighthouse")
	beforeEnv := h.envOf(t, "lighthouse")

	// Harbour arrives: one job gives Lighthouse its address and recreates it.
	installAt(t, h, "harbour", "")
	awaitSuiteApps(t, h, 1)
	text, _ := h.dep.ComposeText("lighthouse")
	if text != WithEnvLines(beforeCompose, "LIGHTHOUSE_SUITE_APPS") {
		t.Errorf("compose after install:\n%s", text)
	}
	if env := h.envOf(t, "lighthouse"); env != beforeEnv+"LIGHTHOUSE_SUITE_APPS=Harbour=https://harbour.local\n" {
		t.Errorf(".env after install:\n%s", env)
	}
	calls := h.exec.Calls()
	c := calls[len(calls)-1]
	if want := []string{"compose", "-p", "lighthouse", "--project-directory", "/srv/yard/apps/lighthouse", "up", "-d", "--wait", "--remove-orphans"}; c.Name != "docker" || !slices.Equal(c.Args, want) {
		t.Errorf("recreate = %s %v", c.Name, c.Args)
	}
	audits := suiteAppsAudits(t, h)
	if len(audits) != 1 || audits[0].GetString("target") != "app:lighthouse" || !strings.Contains(audits[0].GetString("detail"), `"after":"harbour"`) {
		t.Errorf("audit: %v", audits)
	}
	job := suiteAppsJobs(t, h)[0]
	if job.GetString("resource") != "app:lighthouse" || job.GetString("actor") == "" {
		t.Errorf("job resource %q actor %q", job.GetString("resource"), job.GetString("actor"))
	}

	// Harbour's address is edited: Lighthouse follows.
	res := h.do("PUT", "/api/yard/apps/harbour/compose", h.admin, map[string]any{
		"compose": mustCompose(t, h, "harbour"),
		"env": []deploy.EnvEntry{
			{Name: "HARBOUR_PUBLIC_URL", Value: "https://mail.example.org"},
			{Name: "HARBOUR_SETUP_TOKEN", Masked: true},
			{Name: "HARBOUR_TRUSTED_PROXY_HEADERS", Value: TrustedProxyHeader},
			{Name: "HARBOUR_SUITE_APPS", Value: "Lighthouse=https://lighthouse.local"},
		},
	})
	if res.Code != http.StatusAccepted {
		t.Fatalf("edit = %d: %s", res.Code, res.Body)
	}
	if job := h.await(t, jobIDOf(t, res.Body.String())); job.GetString("status") != "succeeded" {
		t.Fatalf("edit job: %s", job.GetString("error"))
	}
	awaitSuiteApps(t, h, 2)
	if env := h.envOf(t, "lighthouse"); env != beforeEnv+"LIGHTHOUSE_SUITE_APPS=Harbour=https://mail.example.org\n" {
		t.Errorf(".env after edit:\n%s", env)
	}

	// A deploy that changes nothing for Lighthouse queues nothing.
	h.svc.Sync("system", "harbour")
	awaitSuiteApps(t, h, 2)

	// Harbour goes: the line and the variable go with it.
	res = h.do("DELETE", "/api/yard/apps/harbour", h.admin, map[string]any{"deleteData": false})
	if res.Code != http.StatusAccepted {
		t.Fatalf("remove = %d: %s", res.Code, res.Body)
	}
	if job := h.await(t, jobIDOf(t, res.Body.String())); job.GetString("status") != "succeeded" {
		t.Fatalf("remove job: %s", job.GetString("error"))
	}
	awaitSuiteApps(t, h, 3)
	if text, _ := h.dep.ComposeText("lighthouse"); text != beforeCompose {
		t.Errorf("compose after removal:\n%s", text)
	}
	if env := h.envOf(t, "lighthouse"); env != beforeEnv {
		t.Errorf(".env after removal:\n%s\nwas:\n%s", env, beforeEnv)
	}
	if n := len(suiteAppsAudits(t, h)); n != 3 {
		t.Errorf("%d audit entries, want 3", n)
	}
}

func TestSyncLeavesLighthouseAloneWhenItIsNotThereOrFailed(t *testing.T) {
	h := newHarness(t, ports("harbour", "lighthouse")(t))
	// No Lighthouse: installing Harbour queues nothing.
	installAt(t, h, "harbour", "")
	awaitSuiteApps(t, h, 0)
	// A slug that is not a suite app never recreates Lighthouse.
	installAt(t, h, "lighthouse", "")
	h.writeEnvLine(t, "lighthouse", "LIGHTHOUSE_SUITE_APPS=Old=https://old.local")
	// (Harbour took Lighthouse's address when Lighthouse came: that job is the one.)
	h.svc.Sync("system", "jellyfin")
	awaitSuiteApps(t, h, 1)
	// A Lighthouse whose last deploy failed is left for its own retry.
	rec, err := h.srv.App.FindFirstRecordByFilter(deploy.Collection, "slug = 'lighthouse'")
	if err != nil {
		t.Fatal(err)
	}
	rec.Set("state", deploy.StateFailed)
	if err := h.srv.App.Save(rec); err != nil {
		t.Fatal(err)
	}
	h.svc.Sync("system", "harbour")
	awaitSuiteApps(t, h, 1)
}

func TestSuiteAppsValueSkipsAddressesAnAppCannotUse(t *testing.T) {
	h := newHarness(t, ports("harbour", "drift", "lighthouse")(t))
	installAt(t, h, "harbour", "")
	installAt(t, h, "drift", "")
	installAt(t, h, "lighthouse", "")
	awaitSuiteApps(t, h, 3) // the apps' own updates finish before the files are edited by hand
	h.writeEnvLine(t, "drift", "DRIFT_PUBLIC_URL=ftp://drift.local")
	h.writeEnvLine(t, "lighthouse", "LIGHTHOUSE_PUBLIC_URL=https://a,b.local")
	reel, _ := Find("reel")
	if got := h.svc.suiteAppsValue(reel); got != "Harbour=https://harbour.local" {
		t.Errorf("value = %q", got)
	}
}

// mustCompose is the app's compose file as Yard wrote it.
func mustCompose(t *testing.T, h *harness, id string) string {
	t.Helper()
	text, err := h.dep.ComposeText(id)
	if err != nil {
		t.Fatal(err)
	}
	return text
}

// writeEnvLine sets NAME=value in the app's .env, replacing the line of that name or adding one.
func (h *harness) writeEnvLine(t *testing.T, id, line string) {
	t.Helper()
	name, _, _ := strings.Cut(line, "=")
	var out []string
	found := false
	for _, l := range strings.Split(strings.TrimRight(h.envOf(t, id), "\n"), "\n") {
		if strings.HasPrefix(l, name+"=") {
			l, found = line, true
		}
		out = append(out, l)
	}
	if !found {
		out = append(out, line)
	}
	if err := os.WriteFile(filepath.Join(h.root, "srv", "yard", "apps", id, ".env"), []byte(strings.Join(out, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// withYard gives the harness's service the address Yard answers at; "" is a host name that cannot be read.
func withYard(h *harness, addr string) {
	h.svc.opts.YardAddress = func(context.Context) string { return addr }
}

func TestEveryAppGetsItsVariableWithYardFirst(t *testing.T) {
	h := newHarness(t, ports("harbour", "drift", "lighthouse", "reel")(t))
	withYard(h, "https://orchard.local")
	installAt(t, h, "harbour", "")
	// A lone app is given Yard and nothing else.
	if env := h.envOf(t, "harbour"); !strings.Contains(env, "HARBOUR_SUITE_APPS=Yard=https://orchard.local\n") {
		t.Errorf("harbour .env:\n%s", env)
	}
	if text := mustCompose(t, h, "harbour"); !strings.Contains(text, "      HARBOUR_SUITE_APPS: ${HARBOUR_SUITE_APPS}\n") {
		t.Errorf("harbour compose lacks the line:\n%s", text)
	}
	installAt(t, h, "drift", "https://drift.example.org/")
	if env := h.envOf(t, "drift"); !strings.Contains(env, "DRIFT_SUITE_APPS=Yard=https://orchard.local,Harbour=https://harbour.local\n") {
		t.Errorf("drift .env:\n%s", env)
	}
	installAt(t, h, "lighthouse", "")
	// Harbour (after Drift) and then both again (after Lighthouse) follow, in the suite's order.
	awaitSuiteApps(t, h, 3)
	for _, c := range []struct{ id, name, want string }{
		{"harbour", "HARBOUR_SUITE_APPS", "Yard=https://orchard.local,Drift=https://drift.example.org,Lighthouse=https://lighthouse.local"},
		{"drift", "DRIFT_SUITE_APPS", "Yard=https://orchard.local,Harbour=https://harbour.local,Lighthouse=https://lighthouse.local"},
		{"lighthouse", "LIGHTHOUSE_SUITE_APPS", "Yard=https://orchard.local,Harbour=https://harbour.local,Drift=https://drift.example.org"},
	} {
		if env := h.envOf(t, c.id); !strings.Contains(env, c.name+"="+c.want+"\n") {
			t.Errorf("%s .env lacks %s=%s:\n%s", c.id, c.name, c.want, env)
		}
	}
}

func TestReelHasItsVariable(t *testing.T) {
	a, ok := Find("reel")
	if !ok || a.SuiteAppsVar != "REEL_SUITE_APPS" {
		t.Fatalf("reel: %+v", a)
	}
	for _, a := range Apps {
		if a.SuiteAppsVar != a.Prefix+"_SUITE_APPS" {
			t.Errorf("%s has %q", a.ID, a.SuiteAppsVar)
		}
	}
}

func TestYardIsLeftOutWhenItsAddressIsUnknownOrUnusable(t *testing.T) {
	h := newHarness(t, ports("harbour", "drift")(t))
	installAt(t, h, "harbour", "")
	drift, _ := Find("drift")
	for _, addr := range []string{"", "orchard.local", "ftp://orchard.local", "https://a,b.local"} {
		withYard(h, addr)
		if got := h.svc.suiteAppsValue(drift); got != "Harbour=https://harbour.local" {
			t.Errorf("address %q: value = %q", addr, got)
		}
	}
	h.svc.opts.YardAddress = nil
	if got := h.svc.suiteAppsValue(drift); got != "Harbour=https://harbour.local" {
		t.Errorf("no address func: value = %q", got)
	}
}

func TestSyncAllBringsAppsInstalledEarlierUpToDateOnce(t *testing.T) {
	h := newHarness(t, ports("harbour", "drift", "lighthouse")(t))
	// Installed before Yard handed out its address and the other apps' variables.
	installAt(t, h, "harbour", "")
	installAt(t, h, "drift", "")
	installAt(t, h, "lighthouse", "")
	awaitSuiteApps(t, h, 3) // Harbour after Drift, then Harbour and Drift after Lighthouse
	before := len(suiteAppsJobs(t, h))

	// An address Yard cannot read changes nothing.
	withYard(h, "")
	h.svc.SyncAll("system")
	awaitSuiteApps(t, h, before)

	withYard(h, "https://orchard.local")
	h.svc.SyncAll("system")
	awaitSuiteApps(t, h, before+3)
	for id, name := range map[string]string{"harbour": "HARBOUR_SUITE_APPS", "drift": "DRIFT_SUITE_APPS", "lighthouse": "LIGHTHOUSE_SUITE_APPS"} {
		if env := h.envOf(t, id); !strings.Contains(env, name+"=Yard=https://orchard.local,") {
			t.Errorf("%s .env lacks Yard first:\n%s", id, env)
		}
	}
	for _, a := range suiteAppsAudits(t, h)[before:] {
		if !strings.Contains(a.GetString("detail"), `"after":"start"`) {
			t.Errorf("audit: %s", a.GetString("detail"))
		}
	}
	// A second pass finds everything current.
	h.svc.SyncAll("system")
	awaitSuiteApps(t, h, before+3)

	// The host name changed: the apps follow.
	withYard(h, "https://pear.local")
	h.svc.SyncAll("system")
	awaitSuiteApps(t, h, before+6)
	if env := h.envOf(t, "drift"); !strings.Contains(env, "DRIFT_SUITE_APPS=Yard=https://pear.local,") {
		t.Errorf("drift .env:\n%s", env)
	}
}

func TestSwitcherEndpointListsDeployedAppsForSignedInPeople(t *testing.T) {
	h := newHarness(t, ports("harbour", "drift")(t))
	read := func() []SwitcherApp {
		res := h.do("GET", "/api/yard/suite/apps", h.admin, nil)
		if res.Code != http.StatusOK {
			t.Fatalf("GET = %d: %s", res.Code, res.Body)
		}
		var out struct {
			Apps []SwitcherApp `json:"apps"`
		}
		if err := json.Unmarshal(res.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out.Apps
	}
	if got := read(); len(got) != 0 {
		t.Errorf("nothing installed: %v", got)
	}
	installAt(t, h, "drift", "https://drift.example.org/")
	installAt(t, h, "harbour", "")
	// Harbour's install gives Drift its address in a job that recreates Drift; wait for it, or Drift is read mid-recreate
	// (not deployed) and the job rewrites the .env line written below.
	awaitSuiteApps(t, h, 1)
	want := []SwitcherApp{{ID: "harbour", Name: "Harbour", URL: "https://harbour.local"}, {ID: "drift", Name: "Drift", URL: "https://drift.example.org"}}
	if got := read(); !slices.Equal(got, want) {
		t.Errorf("apps = %v, want %v", got, want)
	}
	// A failed app and a bad address are left out.
	h.writeEnvLine(t, "drift", "DRIFT_PUBLIC_URL=ftp://drift.local")
	if got := read(); !slices.Equal(got, want[:1]) {
		t.Errorf("apps = %v", got)
	}
	if res := h.do("GET", "/api/yard/suite/apps", h.other, nil); res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"harbour"`) {
		t.Errorf("shares person = %d: %s", res.Code, res.Body)
	}
	if res := h.do("GET", "/api/yard/suite/apps", "", nil); res.Code != http.StatusUnauthorized {
		t.Errorf("signed out = %d", res.Code)
	}
}

// An app whose id the suite does not know is an ordinary app: the list, the sync at start and a change elsewhere leave it
// alone and nothing fails.
func TestAnAppOutsideTheSuiteIsLeftAlone(t *testing.T) {
	h := newHarness(t, ports("harbour")(t))
	col, err := h.srv.App.FindCachedCollectionByNameOrId(deploy.Collection)
	if err != nil {
		t.Fatal(err)
	}
	rec := core.NewRecord(col)
	rec.Set("name", "Oldapp")
	rec.Set("slug", "oldapp")
	rec.Set("source", deploy.SourceCompose)
	rec.Set("project", "oldapp")
	rec.Set("state", deploy.StateDeployed)
	if err := h.srv.App.Save(rec); err != nil {
		t.Fatal(err)
	}
	if _, ok := Find("oldapp"); ok {
		t.Fatal("oldapp is a suite app")
	}
	installAt(t, h, "harbour", "")
	h.svc.SyncAll("system")
	h.svc.Sync("system", "oldapp")
	awaitSuiteApps(t, h, 0)
	var list struct {
		Apps []View `json:"apps"`
	}
	res := h.do("GET", "/api/yard/suite", h.admin, nil)
	if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &list) != nil || len(list.Apps) != 4 {
		t.Fatalf("list = %d %s", res.Code, res.Body)
	}
	if env := h.envOf(t, "harbour"); strings.Contains(strings.ToLower(env), "oldapp") {
		t.Errorf("harbour was handed Oldapp:\n%s", env)
	}
}
