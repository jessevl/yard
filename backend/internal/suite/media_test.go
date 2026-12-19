// @file media_test.go
// @description Tests of Reel, the suite app that joins the media stack: the compose rewrite (the media tree as a guarded long-syntax /data bind, the SABnzbd lines taken out without SABnzbd) as a pure function, and installs against a fake media stack that check the .env and compose file compose starts it with, the sealed SABnzbd key that never reaches a record or a log, the refusals and the placement.
package suite

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"

	"yard/internal/compose"
	"yard/internal/disks"
)

const sabKey = "0000000000000000000000000sabkey1"

// fakeStack is the media stack as the suite sees it: it answers a fixed join and records the disks it was asked for.
type fakeStack struct {
	mu    sync.Mutex
	join  MediaJoin
	err   error
	root  string
	disks []string
}

func (f *fakeStack) Join(_ context.Context, _, filesDisk string) (MediaJoin, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.disks = append(f.disks, filesDisk)
	return f.join, f.err
}

func (f *fakeStack) Root() string { return f.root }

func reel(t *testing.T) (App, string) {
	t.Helper()
	a, ok := Find("reel")
	if !ok || !a.Media || a.Port != 3014 || a.Prefix != "REEL" || a.Repo != "ghcr.io/jessevl/reel" || !a.SecretKey || !a.DBAdmin || a.EnvReset != "REEL_RESET_ADMIN_PASSWORD" || a.EnvResetEmail != "REEL_RESET_ADMIN_EMAIL" {
		t.Fatalf("reel = %+v", a)
	}
	if v, err := a.Version(); err != nil || v != "0.1.11" {
		t.Fatalf("reel's minimum = %q %v", v, err)
	}
	text, err := a.Compose()
	if err != nil {
		t.Fatal(err)
	}
	return a, text
}

func TestReelComposeGetsTheMediaTreeAndSABnzbd(t *testing.T) {
	a, text := reel(t)
	out, env, err := mediaCompose(a, text, MediaJoin{Root: "/mnt/data/media-stack", UID: 997, GID: 996, SABnzbdURL: "http://sabnzbd:8080", SABnzbdKey: sabKey})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"type: bind", "source: /mnt/data/media-stack", "target: /data", "create_host_path: false", "REEL_SABNZBD_URL: ${REEL_SABNZBD_URL}", "REEL_SABNZBD_API_KEY: ${REEL_SABNZBD_API_KEY}", "- yard-media", "./data:/config"} {
		if !strings.Contains(out, want) {
			t.Errorf("the compose file lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "- ${MEDIA_ROOT}:/data") {
		t.Error("the short ${MEDIA_ROOT} bind is still there: Docker would create the folder when the disk is missing")
	}
	got := map[string]string{}
	for _, e := range env {
		got[e.Name] = e.Value
		if e.Name == "REEL_SABNZBD_API_KEY" && !e.Secret {
			t.Error("SABnzbd's key is not marked secret")
		}
	}
	want := map[string]string{"PUID": "997", "PGID": "996", "REEL_SABNZBD_URL": "http://sabnzbd:8080", "REEL_SABNZBD_API_KEY": sabKey}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
	// With the install's other variables the file analyses with nothing missing.
	vars := []compose.EnvVar{{Name: "REEL_PUBLIC_URL", Value: "https://reel.local"}, {Name: "REEL_SETUP_TOKEN", Value: "t"}, {Name: "REEL_TRUSTED_PROXY_HEADERS", Value: TrustedProxyHeader}, {Name: "SECRET_KEY", Value: "k"}}
	for _, e := range env {
		vars = append(vars, compose.EnvVar{Name: e.Name, Value: e.Value})
	}
	an := compose.Analyze(context.Background(), out, compose.Options{Slug: "reel", Env: vars})
	if !an.Valid {
		t.Fatalf("errors: %+v", an.Errors)
	}
	for _, v := range an.Variables {
		if v.Status == "missing" {
			t.Errorf("variable %s has no value", v.Name)
		}
	}
}

func TestReelWithoutSABnzbdStartsWithTheSettingsUnset(t *testing.T) {
	a, text := reel(t)
	out, env, err := mediaCompose(a, text, MediaJoin{Root: "/mnt/data/media-stack", UID: 997, GID: 996})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "SABNZBD") {
		t.Errorf("the SABnzbd lines are still there:\n%s", out)
	}
	for _, e := range env {
		if strings.Contains(e.Name, "SABNZBD") {
			t.Errorf("%s is set without SABnzbd", e.Name)
		}
	}
	if _, _, err := mediaCompose(a, text, MediaJoin{}); err == nil {
		t.Error("a join without a media folder was accepted")
	}
	if _, _, err := mediaCompose(a, strings.Replace(text, "- ${MEDIA_ROOT}:/data", "- ./media:/data", 1), MediaJoin{Root: "/mnt/data/media-stack"}); err == nil {
		t.Error("a file without the ${MEDIA_ROOT} bind was accepted")
	}
}

func TestInstallReelFillsItsVariables(t *testing.T) {
	app := newFakeApp(t, okAnswer)
	h := newHarness(t, map[string]int{"reel": app.port()})
	stack := &fakeStack{join: MediaJoin{Root: "/mnt/data/media-stack", UID: 997, GID: 996, SABnzbdURL: "http://sabnzbd:8080", SABnzbdKey: sabKey}}
	h.svc.SetMedia(stack)

	deployJob, claimJob := h.installApp(t, "reel")
	if deployJob.GetString("status") != "succeeded" || claimJob.GetString("status") != "succeeded" {
		t.Fatalf("deploy %s %q, claim %s %q", deployJob.GetString("status"), deployJob.GetString("error"), claimJob.GetString("status"), claimJob.GetString("error"))
	}
	if len(stack.disks) != 1 || stack.disks[0] != "" {
		t.Errorf("joined with disks %q", stack.disks)
	}
	ups := h.upsBy["reel"]
	if len(ups) == 0 {
		t.Fatal("reel was never started")
	}
	up := ups[0]
	for _, want := range []string{"PUID=997", "PGID=996", "REEL_SABNZBD_URL=http://sabnzbd:8080", "REEL_SABNZBD_API_KEY=" + sabKey, "REEL_PUBLIC_URL=https://reel.local", "REEL_TRUSTED_PROXY_HEADERS=X-Forwarded-For"} {
		if !strings.Contains(up.Env, want) {
			t.Errorf(".env lacks %q", strings.SplitN(want, "=", 2)[0])
		}
	}
	for _, want := range []string{"image: ghcr.io/jessevl/reel:0.1.11", "source: /mnt/data/media-stack", "target: /data", "create_host_path: false"} {
		if !strings.Contains(up.Compose, want) {
			t.Errorf("compose.yml lacks %q", want)
		}
	}
	if strings.Contains(h.everythingYardKeeps(t), sabKey) {
		t.Error("SABnzbd's key is in a record, a log or an answer")
	}
	if recs, _ := h.srv.App.FindRecordsByFilter("audit", "action = 'suite.install'", "", 0, 0); len(recs) != 1 || !strings.Contains(recs[0].GetString("detail"), "/mnt/data/media-stack") {
		t.Errorf("suite.install audit = %v", recs)
	}
}

func TestInstallReelWithoutSABnzbd(t *testing.T) {
	app := newFakeApp(t, okAnswer)
	h := newHarness(t, map[string]int{"reel": app.port()})
	h.svc.SetMedia(&fakeStack{join: MediaJoin{Root: "/mnt/data/media-stack", UID: 997, GID: 996}})
	deployJob, _ := h.installApp(t, "reel")
	if deployJob.GetString("status") != "succeeded" {
		t.Fatalf("deploy %s %q", deployJob.GetString("status"), deployJob.GetString("error"))
	}
	up := h.upsBy["reel"][0]
	if strings.Contains(up.Env, "SABNZBD") || strings.Contains(up.Compose, "SABNZBD") {
		t.Errorf("SABnzbd is named without SABnzbd:\n%s\n%s", up.Env, up.Compose)
	}
	if !strings.Contains(up.Env, "PUID=997") {
		t.Error("PUID is not set")
	}
}

func TestInstallReelRefusals(t *testing.T) {
	h := newHarness(t, nil)
	// No media stack: one sentence, nothing installed.
	if res := h.do("POST", "/api/yard/suite/reel/install", h.admin, installBody()); res.Code != http.StatusUnprocessableEntity || !strings.Contains(res.Body.String(), "media folders") {
		t.Errorf("without a media stack = %d %s", res.Code, res.Body)
	}
	// The media stack's own refusal (no Files disk, a disk that would split the tree) is passed on as it is.
	stack := &fakeStack{err: &Problem{"Yard has no disk for files. Set a disk to Files in Storage first."}}
	h.svc.SetMedia(stack)
	body := installBody()
	body["filesDisk"] = "S9"
	if res := h.do("POST", "/api/yard/suite/reel/install", h.admin, body); res.Code != http.StatusUnprocessableEntity || !strings.Contains(res.Body.String(), "Set a disk to Files") {
		t.Errorf("refused join = %d %s", res.Code, res.Body)
	}
	if len(stack.disks) != 1 || stack.disks[0] != "S9" {
		t.Errorf("the chosen disk did not reach the media stack: %q", stack.disks)
	}
	if _, ok := h.dep.State("reel"); ok {
		t.Error("a refused install left an app behind")
	}
}

func TestReelPlacementIsTheMediaTreeAndNoFolderOfItsOwn(t *testing.T) {
	app := newFakeApp(t, okAnswer)
	h := newHarness(t, map[string]int{"reel": app.port()})
	other := disks.View{ID: "d2", Serial: "DATA2", Name: "data2", Role: disks.RoleData, Use: []string{disks.UseFiles}, Mount: "/mnt/data2", Attached: true, Mounted: true}
	h.svc.opts.Storage = fakeStorage{views: []disks.View{systemDisk(disks.UseApps), dataDisk(disks.UseFiles), other}}
	stack := &fakeStack{join: MediaJoin{Root: "/mnt/data2/media-stack", UID: 997, GID: 996}}
	h.svc.SetMedia(stack)
	// Before any media app: where an install would make the tree, the Files disk.
	if p := h.svc.PlacementOf("reel"); p.Files == nil || p.Files.Serial != "DATA1" {
		t.Errorf("before = %+v", p.Files)
	}
	// With the tree on another disk: that disk, because Reel joins it.
	stack.root = "/mnt/data2/media-stack"
	if p := h.svc.PlacementOf("reel"); p.Files == nil || p.Files.Serial != "DATA2" {
		t.Errorf("with a tree = %+v", p.Files)
	}
	code, out := installPlaced(t, h, "reel", installBody())
	if code != http.StatusAccepted {
		t.Fatalf("install = %d %v", code, out)
	}
	if len(h.folders.made) != 0 {
		t.Errorf("Reel got a files folder of its own: %+v", h.folders.made)
	}
	// Installed: read from its compose file.
	stack.root = ""
	if p := h.svc.PlacementOf("reel"); p.Files == nil || p.Files.Serial != "DATA2" || p.State == nil || p.State.Serial != "SYS" || p.FilesInState {
		t.Errorf("installed = %+v", p)
	}
}
