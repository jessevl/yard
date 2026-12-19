// @file linked_test.go
// @description Tests of Drift's linked folders: the exact compose and .env before and after, adding, removing and clearing; the recreate command; the audit entry with both lists; safe unique names; the refusal for a Drift older than DriftLinkedSince; the missing-disk guard; and the endpoint's rules.
package suite

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"yard/internal/folders"
)

func putLinked(h *harness, id, token string, body any) (int, string) {
	res := h.do("PUT", "/api/yard/suite/"+id+"/linked", token, body)
	return res.Code, res.Body.String()
}

var (
	fMedia  = folders.View{ID: "fm", Name: "Media", DiskID: "d1", DiskName: "data1", Path: "Media", Abs: "/mnt/data1/Media", Available: true}
	fPhotos = folders.View{ID: "fp", Name: "Photos 2024/raw", DiskID: "d1", DiskName: "data1", Path: "photos/2024", Abs: "/mnt/data1/photos/2024", Available: true}
	fLower  = folders.View{ID: "fl", Name: "media", DiskID: "d2", DiskName: "data2", Path: "media", Abs: "/mnt/data2/media", Available: true}
)

// driftWith installs Drift on release tag.
func driftWith(t *testing.T, tag string, fs ...folders.View) *harness {
	t.Helper()
	app := newFakeApp(t, okAnswer)
	h := newHarness(t, map[string]int{"drift": app.port()})
	h.installApp(t, "drift")
	h.folders.list = fs
	a, _ := Find("drift")
	text, _ := h.dep.ComposeText("drift")
	old, _ := imageTag(text, a.Repo)
	h.writeCompose(t, "drift", strings.Replace(text, a.Repo+":"+old, a.Repo+":"+tag, 1))
	return h
}

func linkedIDs(t *testing.T, h *harness) []string {
	t.Helper()
	var out struct {
		Folders  []string `json:"folders"`
		Outdated bool     `json:"outdated"`
		Since    string   `json:"since"`
	}
	res := h.do("GET", "/api/yard/suite/drift/linked", h.admin, nil)
	if res.Code != 200 {
		t.Fatalf("GET = %d: %s", res.Code, res.Body)
	}
	if err := json.Unmarshal(res.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Since != DriftLinkedSince {
		t.Errorf("since %q", out.Since)
	}
	return out.Folders
}

func runLinked(t *testing.T, h *harness, ids ...string) {
	t.Helper()
	if ids == nil {
		ids = []string{}
	}
	code, body := putLinked(h, "drift", h.admin, map[string]any{"folders": ids})
	if code != http.StatusAccepted {
		t.Fatalf("PUT = %d: %s", code, body)
	}
	if job := h.await(t, jobIDOf(t, body)); job.GetString("kind") != JobLinked || job.GetString("status") != "succeeded" {
		t.Fatalf("job %s %s: %s", job.GetString("kind"), job.GetString("status"), job.GetString("error"))
	}
}

func TestLinkedFoldersAddRemoveAndClear(t *testing.T) {
	h := driftWith(t, DriftLinkedSince, fMedia, fPhotos)
	beforeCompose, _ := h.dep.ComposeText("drift")
	beforeEnv := h.envOf(t, "drift")
	if got := linkedIDs(t, h); len(got) != 0 {
		t.Fatalf("starts with %v", got)
	}

	runLinked(t, h, "fm", "fp")
	compose, _ := h.dep.ComposeText("drift")
	for _, want := range []string{
		"      DRIFT_LINKED: ${DRIFT_LINKED}\n",
		"      - type: bind\n        source: /mnt/data1/Media\n        target: /linked/Media\n        read_only: true\n        bind:\n          create_host_path: false\n",
		"        source: /mnt/data1/photos/2024\n        target: /linked/Photos-2024-raw\n        read_only: true\n",
	} {
		if !strings.Contains(compose, want) {
			t.Errorf("compose lacks %q:\n%s", want, compose)
		}
	}
	if env := h.envOf(t, "drift"); !strings.Contains(env, "DRIFT_LINKED=Media:/linked/Media,Photos-2024-raw:/linked/Photos-2024-raw\n") {
		t.Errorf(".env:\n%s", env)
	}
	last := h.upsBy["drift"][len(h.upsBy["drift"])-1]
	if !strings.Contains(last.Env, "DRIFT_LINKED=") || !strings.Contains(last.Compose, "/linked/Media") {
		t.Error("the recreate did not carry the folders")
	}
	assertRecreate(t, h, "drift")
	if got := linkedIDs(t, h); strings.Join(got, ",") != "fm,fp" {
		t.Errorf("GET %v", got)
	}
	// The same list again changes nothing.
	runLinked(t, h, "fm", "fp")
	if again, _ := h.dep.ComposeText("drift"); again != compose {
		t.Errorf("a second PUT changed the compose file:\n%s", again)
	}

	runLinked(t, h, "fp")
	compose, _ = h.dep.ComposeText("drift")
	if strings.Contains(compose, "/linked/Media") || !strings.Contains(compose, "/linked/Photos-2024-raw") {
		t.Errorf("after removing Media:\n%s", compose)
	}
	if env := h.envOf(t, "drift"); !strings.Contains(env, "DRIFT_LINKED=Photos-2024-raw:/linked/Photos-2024-raw\n") {
		t.Errorf(".env:\n%s", env)
	}

	runLinked(t, h)
	if got, _ := h.dep.ComposeText("drift"); got != beforeCompose {
		t.Errorf("compose after clearing differs from before:\n%s", got)
	}
	if got := h.envOf(t, "drift"); got != beforeEnv {
		t.Errorf(".env after clearing:\n%s\nwant:\n%s", got, beforeEnv)
	}
	assertRecreate(t, h, "drift")

	recs, err := h.srv.App.FindRecordsByFilter("audit", "action = 'suite.linked'", "created", 0, 0)
	if err != nil || len(recs) != 4 {
		t.Fatalf("audit %v %v", recs, err)
	}
	var detail struct {
		App    string
		Before []string
		After  []string
	}
	if err := json.Unmarshal([]byte(recs[2].GetString("detail")), &detail); err != nil {
		t.Fatal(err)
	}
	if recs[2].GetString("target") != "app:drift" || detail.App != "drift" || strings.Join(detail.Before, ",") != "fm,fp" || strings.Join(detail.After, ",") != "fp" {
		t.Errorf("audit: %s %+v", recs[2].GetString("target"), detail)
	}
}

func TestLinkedNamesAreSafeAndUniqueIgnoringCase(t *testing.T) {
	used := map[string]bool{}
	var got []string
	for _, n := range []string{"Media", "media", "MEDIA", "a/b:c,d", "///", "Café"} {
		got = append(got, linkName(n, used))
	}
	if want := "Media,media-2,MEDIA-3,a-b-c-d,folder,Caf"; strings.Join(got, ",") != want {
		t.Errorf("names %v, want %s", got, want)
	}
	h := driftWith(t, DriftLinkedSince, fMedia, fLower)
	runLinked(t, h, "fm", "fl")
	if env := h.envOf(t, "drift"); !strings.Contains(env, "DRIFT_LINKED=Media:/linked/Media,media-2:/linked/media-2\n") {
		t.Errorf(".env:\n%s", env)
	}
}

func TestLinkedRefusesADriftThatIgnoresIt(t *testing.T) {
	h := driftWith(t, "0.1.9", fMedia)
	before := len(h.upsBy["drift"])
	code, body := putLinked(h, "drift", h.admin, map[string]any{"folders": []string{"fm"}})
	if code != http.StatusConflict || !strings.Contains(body, "Update Drift first") {
		t.Fatalf("PUT = %d: %s", code, body)
	}
	if len(h.upsBy["drift"]) != before {
		t.Error("Drift was restarted")
	}
	if recs, _ := h.srv.App.FindRecordsByFilter("audit", "action = 'suite.linked'", "", 0, 0); len(recs) != 0 {
		t.Error("a refused request was audited")
	}
	var out struct{ Outdated bool }
	_ = json.Unmarshal(h.do("GET", "/api/yard/suite/drift/linked", h.admin, nil).Body.Bytes(), &out)
	if !out.Outdated {
		t.Error("GET does not say the release is too old")
	}
	// Taking everything off is allowed: nothing is added.
	if code, _ := putLinked(h, "drift", h.admin, map[string]any{"folders": []string{}}); code != http.StatusAccepted {
		t.Errorf("empty list = %d", code)
	}
}

func TestLinkedStopsOnAMissingDisk(t *testing.T) {
	gone := fMedia
	gone.Available = false
	h := driftWith(t, DriftLinkedSince, gone, fPhotos)
	before := len(h.upsBy["drift"])
	code, body := putLinked(h, "drift", h.admin, map[string]any{"folders": []string{"fm"}})
	if code != http.StatusConflict || !strings.Contains(body, "data1") {
		t.Fatalf("unavailable folder = %d: %s", code, body)
	}
	// The deploy guard also stops the job when a disk goes missing after the check.
	h.missing = func([]string) []string { return []string{"data1"} }
	code, body = putLinked(h, "drift", h.admin, map[string]any{"folders": []string{"fp"}})
	if code != http.StatusAccepted {
		t.Fatalf("PUT = %d: %s", code, body)
	}
	if job := h.await(t, jobIDOf(t, body)); job.GetString("status") == "succeeded" || !strings.Contains(job.GetString("error"), "data1") {
		t.Errorf("job %s: %s", job.GetString("status"), job.GetString("error"))
	}
	if len(h.upsBy["drift"]) != before {
		t.Error("Drift was restarted onto a missing disk")
	}
}

func TestLinkedEndpointRules(t *testing.T) {
	app := newFakeApp(t, okAnswer)
	h := newHarness(t, map[string]int{"drift": app.port(), "harbour": app.port()})
	h.folders.list = []folders.View{fMedia}
	body := map[string]any{"folders": []string{"fm"}}
	if code, _ := putLinked(h, "drift", "", body); code != 401 {
		t.Errorf("PUT no session = %d", code)
	}
	if code, _ := putLinked(h, "drift", h.other, body); code != 403 {
		t.Errorf("PUT shares account = %d", code)
	}
	if res := h.do("GET", "/api/yard/suite/drift/linked", "", nil); res.Code != 401 {
		t.Errorf("GET no session = %d", res.Code)
	}
	if res := h.do("GET", "/api/yard/suite/drift/linked", h.other, nil); res.Code != 403 {
		t.Errorf("GET shares account = %d", res.Code)
	}
	if code, _ := putLinked(h, "nextcloud", h.admin, body); code != 404 {
		t.Errorf("unknown app = %d", code)
	}
	if code, _ := putLinked(h, "drift", h.admin, body); code != 404 {
		t.Errorf("not installed = %d", code)
	}
	h.installApp(t, "harbour")
	if code, _ := putLinked(h, "harbour", h.admin, body); code != 422 {
		t.Errorf("an app without linked folders = %d", code)
	}
	h.installApp(t, "drift")
	a, _ := Find("drift")
	text, _ := h.dep.ComposeText("drift")
	old, _ := imageTag(text, a.Repo)
	h.writeCompose(t, "drift", strings.Replace(text, a.Repo+":"+old, a.Repo+":"+DriftLinkedSince, 1))
	if code, _ := putLinked(h, "drift", h.admin, map[string]any{}); code != 400 {
		t.Errorf("no folders = %d", code)
	}
	if code, _ := putLinked(h, "drift", h.admin, map[string]any{"folders": []string{"nope"}}); code != 422 {
		t.Errorf("unknown folder = %d", code)
	}
	spaced := fMedia
	spaced.Abs = "/mnt/data1/My Media"
	h.folders.list = []folders.View{spaced}
	if code, b := putLinked(h, "drift", h.admin, body); code != 422 || !strings.Contains(b, "Media") {
		t.Errorf("unwritable path = %d: %s", code, b)
	}
	if recs, _ := h.srv.App.FindRecordsByFilter("audit", "action = 'suite.linked'", "", 0, 0); len(recs) != 0 {
		t.Errorf("refused requests were audited: %d", len(recs))
	}
	if avail := listLinkedAvailable(t, h); avail["drift"] != true || avail["harbour"] != false {
		t.Errorf("linkedAvailable %v", avail)
	}
}

func listLinkedAvailable(t *testing.T, h *harness) map[string]bool {
	t.Helper()
	var out struct {
		Apps []struct {
			ID              string `json:"id"`
			LinkedAvailable bool   `json:"linkedAvailable"`
		} `json:"apps"`
	}
	if err := json.Unmarshal(h.do("GET", "/api/yard/suite", h.admin, nil).Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	m := map[string]bool{}
	for _, a := range out.Apps {
		m[a.ID] = a.LinkedAvailable
	}
	return m
}
