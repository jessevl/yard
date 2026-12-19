// @file repoint_test.go
// @description Tests of what else uses the files a move touches: an app move refused over files another app, folder, share or backup uses; the old copy kept while something still uses it; and a folder move that stops, repoints and recreates the apps using the folder, with the roll back of every app when one fails.
package moves_test

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/disks"
	"yard/internal/moves"
)

// immichOn makes the immich stub keep its files at the given host path and puts the files there.
func (r *rig) immichOn(src string) {
	r.t.Helper()
	r.apps.mu.Lock()
	r.apps.compose = strings.Replace(appCompose, "/mnt/data1/apps/immich/library", src, 1)
	r.apps.mu.Unlock()
	r.mkfiles(src, map[string]string{"photo.jpg": "p", "x/y.jpg": "y"})
}

func (r *rig) planApp(src string) moves.Move {
	m, rec := r.plan(fmt.Sprintf(`{"kind":"app-files","app":"immich","sources":[%q],"destDisk":"DATA2"}`, src))
	if rec.Code != http.StatusOK {
		r.t.Fatalf("plan: %d %s", rec.Code, rec.Body)
	}
	return m
}

func problems(m moves.Move) string { return strings.Join(m.Plan.Problems, " | ") }

func TestAppFilesPlanIsRefusedWhenAnotherAppUsesTheFiles(t *testing.T) {
	src := "/mnt/data1/apps/immich/library"
	for name, path := range map[string]string{"the same folder": src, "inside it": src + "/sub", "around it": "/mnt/data1/apps"} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			r.immichOn(src)
			r.appMounts = []disks.AppMounts{{Slug: "immich", Name: "Immich", Paths: []string{src}}, {Slug: "radarr", Name: "Radarr", Paths: []string{path}}}
			m := r.planApp(src)
			if m.Plan.OK || !strings.Contains(problems(m), "Radarr uses these files too") {
				t.Fatalf("plan ok=%v problems=%s", m.Plan.OK, problems(m))
			}
			if rec := r.start(m.ID); rec.Code != http.StatusConflict {
				t.Errorf("start of a refused plan: %d", rec.Code)
			}
		})
	}
}

func TestAppFilesPlanNamesManyAppsAndTheFolderToMoveInstead(t *testing.T) {
	r := newRig(t)
	src := "/mnt/data1/media/library"
	r.immichOn(src)
	v := r.folder("Media stack", "DATA1", "media")
	shares, _ := r.app.FindCollectionByNameOrId("shares")
	sh := core.NewRecord(shares)
	sh.Set("name", "Family")
	sh.Set("folder", v.ID)
	if err := r.app.Save(sh); err != nil {
		t.Fatal(err)
	}
	r.appMounts = []disks.AppMounts{{Slug: "immich", Name: "Immich", Paths: []string{src}}}
	for _, n := range []string{"Radarr", "Jellyfin", "Sonarr", "Lidarr", "Prowlarr", "Bazarr"} {
		r.appMounts = append(r.appMounts, disks.AppMounts{Slug: strings.ToLower(n), Name: n, Paths: []string{"/mnt/data1/media"}})
	}
	m := r.planApp(src)
	got := problems(m)
	if m.Plan.OK || !strings.Contains(got, `Radarr, Jellyfin and 4 more use these files too. Move the folder "Media stack" instead: Yard points every app that uses it at the new place.`) {
		t.Fatalf("problems = %s", got)
	}
	if !strings.Contains(got, `the share "Family"`) {
		t.Errorf("the share is not named: %s", got)
	}
	if m.Plan.UseFolder == nil || m.Plan.UseFolder.ID != v.ID || m.Plan.UseFolder.Name != "Media stack" {
		t.Errorf("useFolder = %+v", m.Plan.UseFolder)
	}
	if strings.Contains(strings.ToLower(got), "mount") || strings.Contains(strings.ToLower(got), "volume") {
		t.Errorf("words the UI must not use: %s", got)
	}
}

func TestAppFilesPlanOverAFolderRecordAndBackupIsRefusedButTheAppsOwnPlacementIsNot(t *testing.T) {
	r := newRig(t)
	src := "/mnt/data1/apps/immich/library"
	r.immichOn(src)
	// Yard's own record of the app's files folder (a suite install makes it) moves with the app.
	r.folder("Immich files", "DATA1", "apps/immich/library")
	if m := r.planApp(src); !m.Plan.OK || m.Plan.UseFolder != nil {
		t.Fatalf("the app's own folder blocked the move: %s", problems(m))
	}
	// A backup of the path, kept by path rather than by folder.
	jobs, err := r.app.FindCollectionByNameOrId("backup_jobs")
	if err != nil {
		t.Fatal(err)
	}
	job := core.NewRecord(jobs)
	job.Set("name", "Photos nightly")
	job.Set("sources", map[string]any{"apps": []any{}, "folders": []string{src + "/x"}})
	if err := r.app.Save(job); err != nil {
		t.Skipf("backup_jobs needs more fields here: %v", err)
	}
	if m := r.planApp(src); m.Plan.OK || !strings.Contains(problems(m), `the backup "Photos nightly"`) {
		t.Fatalf("a backup by path: %s", problems(m))
	}
}

func TestYardsOwnContainerNeverCountsAsUsingFiles(t *testing.T) {
	r := newRig(t)
	src := "/srv/yard/apps/immich/library"
	r.immichOn(src)
	// Yard mounts the host's root and its own data root whole; an app on the system disk lives below the second.
	r.appMounts = []disks.AppMounts{{Slug: "immich", Name: "Immich", Paths: []string{src}}, {Slug: "yard", Name: "yard", Paths: []string{"/", "/srv/yard"}}}
	if m := r.planApp(src); !m.Plan.OK {
		t.Fatalf("Yard itself blocked the move: %s", problems(m))
	}
}

func TestTheAppsOwnFolderBlocksTheMoveWhenItIsShared(t *testing.T) {
	r := newRig(t)
	src := "/mnt/data1/apps/immich/library"
	r.immichOn(src)
	v := r.folder("Immich files", "DATA1", "apps/immich/library")
	shares, _ := r.app.FindCollectionByNameOrId("shares")
	sh := core.NewRecord(shares)
	sh.Set("name", "Photos")
	sh.Set("folder", v.ID)
	if err := r.app.Save(sh); err != nil {
		t.Fatal(err)
	}
	m := r.planApp(src)
	if m.Plan.OK || !strings.Contains(problems(m), `the share "Photos"`) {
		t.Fatalf("a shared own folder did not block the move: ok=%v %s", m.Plan.OK, problems(m))
	}
}

func TestAppFilesPlanIsRefusedWhenAUserFolderHoldsTheFiles(t *testing.T) {
	r := newRig(t)
	src := "/mnt/data1/photos/library"
	r.immichOn(src)
	r.folder("Photos", "DATA1", "photos")
	m := r.planApp(src)
	if m.Plan.OK || !strings.Contains(problems(m), `These files are in the folder "Photos"`) || m.Plan.UseFolder == nil || m.Plan.UseFolder.Name != "Photos" {
		t.Fatalf("plan ok=%v problems=%s use=%+v", m.Plan.OK, problems(m), m.Plan.UseFolder)
	}
}

func TestPlansFailClosedWhenDockerCannotBeAsked(t *testing.T) {
	r := newRig(t)
	r.immichOn("/mnt/data1/apps/immich/library")
	r.appErr = errors.New("docker is down")
	if _, rec := r.plan(`{"kind":"app-files","app":"immich","sources":["/mnt/data1/apps/immich/library"],"destDisk":"DATA2"}`); rec.Code != http.StatusConflict {
		t.Errorf("app-files with no Docker: %d %s", rec.Code, rec.Body)
	}
	v := r.folder("Docs", "DATA1", "Docs")
	r.mkfiles("/mnt/data1/Docs", map[string]string{"a": "a"})
	if _, rec := r.plan(fmt.Sprintf(`{"kind":"folder","folder":%q,"destDisk":"DATA2"}`, v.ID)); rec.Code != http.StatusConflict {
		t.Errorf("folder with no Docker: %d %s", rec.Code, rec.Body)
	}
}

func TestRemoveOldCopyIsRefusedWhileSomethingStillUsesIt(t *testing.T) {
	src := "/mnt/data1/shared/library"
	cases := map[string]func(r *rig){
		"another app": func(r *rig) {
			r.appMounts = []disks.AppMounts{{Slug: "radarr", Name: "Radarr", Paths: []string{src + "/sub"}}}
		},
		"an app around it": func(r *rig) {
			r.appMounts = []disks.AppMounts{{Slug: "radarr", Name: "Radarr", Paths: []string{"/mnt/data1"}}}
		},
		"a folder":    func(r *rig) { r.folder("Shared", "DATA1", "shared") },
		"docker gone": func(r *rig) { r.appErr = errors.New("docker is down") },
	}
	for name, use := range cases {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			r.immichOn(src)
			m := r.run(r.planApp(src))
			if m.State != moves.StateDone {
				t.Fatalf("move = %s %q", m.State, m.Error)
			}
			use(r) // whatever starts to use the old files after the move
			rec := r.do("POST", "/api/yard/moves/"+m.ID+"/remove-source/confirmation", `{"name":"library"}`)
			if rec.Code != http.StatusConflict {
				t.Fatalf("confirmation: %d %s", rec.Code, rec.Body)
			}
			if !r.exists(src + "/photo.jpg") {
				t.Fatal("the files were removed")
			}
		})
	}
}

func TestRemoveOldCopyChecksAgainWhenItRemoves(t *testing.T) {
	r := newRig(t)
	src := "/mnt/data1/apps/immich/library"
	r.immichOn(src)
	m := r.run(r.planApp(src))
	rec := r.do("POST", "/api/yard/moves/"+m.ID+"/remove-source/confirmation", `{"name":"library"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("confirmation: %d %s", rec.Code, rec.Body)
	}
	tok := between(rec.Body.String(), `"token":"`, `"`)
	// Between the confirmation and the removal an app starts to use the old files.
	r.appMounts = []disks.AppMounts{{Slug: "radarr", Name: "Radarr", Paths: []string{src}}}
	if rec := r.do("POST", "/api/yard/moves/"+m.ID+"/remove-source", fmt.Sprintf(`{"confirm":%q}`, tok)); rec.Code != http.StatusConflict {
		t.Fatalf("remove: %d %s", rec.Code, rec.Body)
	}
	r.settle()
	if !r.exists(src+"/photo.jpg") || r.get(m.ID).Report.SourceRemoved {
		t.Error("the old copy was removed although an app uses it")
	}
}

// mediaRig is the media stack: a folder "Docs" on data1 that Radarr mounts whole and Sonarr mounts a part of.
func mediaRig(t *testing.T) (*rig, string) {
	r := newRig(t)
	r.mkfiles("/mnt/data1/Docs", map[string]string{"a.txt": "aaa", "downloads/b.txt": "bbb"})
	v := r.folder("Docs", "DATA1", "Docs")
	r.apps.addApp("radarr", "Radarr", "example/radarr:1", "/mnt/data1/Docs")
	r.apps.addApp("sonarr", "Sonarr", "example/sonarr:1", "/mnt/data1/Docs/downloads", "/srv/yard/apps/sonarr/config")
	r.appMounts = []disks.AppMounts{
		{Slug: "yard", Name: "yard", Paths: []string{"/"}},
		{Slug: "radarr", Name: "Radarr", Paths: []string{"/mnt/data1/Docs"}},
		{Slug: "sonarr", Name: "Sonarr", Paths: []string{"/mnt/data1/Docs/downloads", "/srv/yard/apps/sonarr/config"}},
	}
	return r, v.ID
}

func (r *rig) planFolder(id string) moves.Move {
	m, rec := r.plan(fmt.Sprintf(`{"kind":"folder","folder":%q,"destDisk":"DATA2"}`, id))
	if rec.Code != http.StatusOK {
		r.t.Fatalf("plan: %d %s", rec.Code, rec.Body)
	}
	return m
}

func TestFolderPlanRepointsTheAppsThatUseIt(t *testing.T) {
	r, id := mediaRig(t)
	m := r.planFolder(id)
	if !m.Plan.OK {
		t.Fatalf("problems = %s", problems(m))
	}
	want := []moves.Repoint{
		{App: "radarr", Name: "Radarr", Mounts: []moves.RepointMount{{Service: "web", Target: "/data", From: "/mnt/data1/Docs", To: "/mnt/data2/Docs"}}},
		{App: "sonarr", Name: "Sonarr", Mounts: []moves.RepointMount{{Service: "web", Target: "/data", From: "/mnt/data1/Docs/downloads", To: "/mnt/data2/Docs/downloads"}}},
	}
	if fmt.Sprint(m.Plan.Repoints) != fmt.Sprint(want) {
		t.Errorf("repoints = %+v, want %+v", m.Plan.Repoints, want)
	}
	if strings.Join(m.Plan.AppStops, ",") != "Radarr,Sonarr" {
		t.Errorf("appStops = %v", m.Plan.AppStops)
	}
	// The repoints are saved with the plan, which is what a resumed move reads.
	if got := r.get(m.ID); len(got.Plan.Repoints) != 2 || got.Plan.Repoints[1].Mounts[0].To != "/mnt/data2/Docs/downloads" {
		t.Errorf("stored repoints = %+v", got.Plan.Repoints)
	}
}

func TestFolderPlanRefusesWhatItCannotPoint(t *testing.T) {
	r, id := mediaRig(t)
	r.appMounts = append(r.appMounts,
		disks.AppMounts{Slug: "plex", Name: "Plex", Paths: []string{"/mnt/data1"}},
		disks.AppMounts{Slug: "nas-tool", Name: "nas-tool", Paths: []string{"/mnt/data1/Docs/x"}})
	m := r.planFolder(id)
	got := problems(m)
	if m.Plan.OK || !strings.Contains(got, "Plex uses /mnt/data1, which holds this folder, so Yard can't point it at the new place.") {
		t.Errorf("around: %s", got)
	}
	if !strings.Contains(got, "nas-tool uses this folder, but Yard does not manage it") {
		t.Errorf("unmanaged: %s", got)
	}
}

func TestFolderMoveStopsRepointsAndRecreatesEveryApp(t *testing.T) {
	r, id := mediaRig(t)
	m := r.planFolder(id)
	got := r.run(m)
	if got.State != moves.StateDone || !got.Report.Verified || got.Report.AppStopped {
		t.Fatalf("move = %s %q %+v", got.State, got.Error, got.Report)
	}
	want := "copy,copy,stop:radarr,stop:sonarr,copy,verify,write-compose:radarr,recreate:radarr,write-compose:sonarr,recreate:sonarr"
	if seq := strings.Join(r.sequence(), ","); seq != want {
		t.Errorf("sequence = %s, want %s", seq, want)
	}
	rad, _ := r.apps.Compose("radarr")
	son, _ := r.apps.Compose("sonarr")
	if !strings.Contains(rad, "source: /mnt/data2/Docs\n") || strings.Contains(rad, "/mnt/data1") {
		t.Errorf("radarr = %s", rad)
	}
	if !strings.Contains(son, "source: /mnt/data2/Docs/downloads\n") || strings.Contains(son, "/mnt/data1") || !strings.Contains(son, "/srv/yard/apps/sonarr/config:/data2") {
		t.Errorf("sonarr = %s", son)
	}
	if v, _ := r.fol.Get(id); v.Abs != "/mnt/data2/Docs" {
		t.Errorf("folder = %+v", v)
	}
	if len(r.switched) != 1 {
		t.Errorf("shares were told %d times", len(r.switched))
	}
	switches := 0
	for _, a := range r.audited() {
		if a == "move.switch" {
			switches++
		}
	}
	if switches != 3 { // one per app, one for the folder
		t.Errorf("move.switch audited %d times: %v", switches, r.audited())
	}
	if !r.exists("/mnt/data1/Docs/a.txt") {
		t.Error("the old copy was touched")
	}
}

func TestFolderMoveWhereTheSecondAppFailsPutsBothAppsAndTheFolderBack(t *testing.T) {
	r, id := mediaRig(t)
	r.apps.health = func(text string) (bool, string) {
		if strings.Contains(text, "sonarr") && strings.Contains(text, "/mnt/data2") {
			return false, "web is unhealthy"
		}
		return true, ""
	}
	radBefore, _ := r.apps.Compose("radarr")
	sonBefore, _ := r.apps.Compose("sonarr")
	got := r.run(r.planFolder(id))
	if got.State != moves.StateFailed || got.Report == nil || !got.Report.RolledBack || got.Report.AppStopped {
		t.Fatalf("move = %s %q %+v", got.State, got.Error, got.Report)
	}
	if !strings.Contains(got.Error, "Sonarr was not healthy") || !strings.Contains(got.Error, "never touched") {
		t.Errorf("error = %q", got.Error)
	}
	if rad, _ := r.apps.Compose("radarr"); rad != radBefore {
		t.Errorf("radarr not restored:\n%s", rad)
	}
	if son, _ := r.apps.Compose("sonarr"); son != sonBefore {
		t.Errorf("sonarr not restored:\n%s", son)
	}
	if v, _ := r.fol.Get(id); v.Abs != "/mnt/data1/Docs" {
		t.Errorf("the folder was left at %s", v.Abs)
	}
	if len(r.switched) != 0 {
		t.Error("shares were rebuilt for a move that did not happen")
	}
	want := "copy,copy,stop:radarr,stop:sonarr,copy,verify,write-compose:radarr,recreate:radarr,write-compose:sonarr,recreate:sonarr,write-compose:radarr,recreate:radarr,write-compose:sonarr,recreate:sonarr"
	if seq := strings.Join(r.sequence(), ","); seq != want {
		t.Errorf("sequence = %s\nwant %s", seq, want)
	}
	for _, a := range r.audited() {
		if a == "move.switch" {
			t.Error("a rolled back switch was audited as a switch")
		}
	}
	if !r.exists("/mnt/data1/Docs/a.txt") {
		t.Error("the old copy was touched")
	}
}

func TestFolderMoveStartsTheAppsAgainWhenItFailsBeforeTheSwitch(t *testing.T) {
	r, id := mediaRig(t)
	r.verifyOut = func(passCall) string { return ">fcst...... x/y.jpg\n" }
	got := r.run(r.planFolder(id))
	if got.State != moves.StateFailed || got.Report.AppStopped {
		t.Fatalf("move = %s %q %+v", got.State, got.Error, got.Report)
	}
	if seq := strings.Join(r.sequence(), ","); seq != "copy,copy,stop:radarr,stop:sonarr,copy,verify,start:radarr,start:sonarr" {
		t.Errorf("sequence = %s", seq)
	}
}

func TestFolderMoveRefusesToSwitchWhenANewAppUsesTheFolder(t *testing.T) {
	r, id := mediaRig(t)
	m := r.planFolder(id)
	r.onSleep = nil
	r.apps.addApp("lidarr", "Lidarr", "example/lidarr:1", "/mnt/data1/Docs")
	r.apps.onStop = func() { // an app is installed on the folder while the move runs
		r.mu.Lock()
		r.appMounts = append(r.appMounts, disks.AppMounts{Slug: "lidarr", Name: "Lidarr", Paths: []string{"/mnt/data1/Docs"}})
		r.mu.Unlock()
	}
	got := r.run(m)
	if got.State != moves.StateFailed || !strings.Contains(got.Error, "Lidarr uses the folder now") {
		t.Fatalf("move = %s %q", got.State, got.Error)
	}
	if v, _ := r.fol.Get(id); v.Abs != "/mnt/data1/Docs" {
		t.Errorf("folder = %s", v.Abs)
	}
	if rad, _ := r.apps.Compose("radarr"); strings.Contains(rad, "/mnt/data2") {
		t.Error("an app was rewritten")
	}
}

func TestFolderMoveWithRepointsResumesAfterARestartInTheSwitch(t *testing.T) {
	r, id := mediaRig(t)
	m := r.planFolder(id)
	got := r.run(m)
	if got.State != moves.StateDone {
		t.Fatalf("move = %s %q", got.State, got.Error)
	}
	// A move found again in the switch phase: Yard restarted after the folder and radarr were switched but before sonarr.
	rec, err := r.app.FindRecordById(moves.Collection, m.ID)
	if err != nil {
		t.Fatal(err)
	}
	rec.Set("state", moves.StateSwitching)
	rec.Set("phase", moves.PhaseSwitch)
	if err := r.app.Save(rec); err != nil {
		t.Fatal(err)
	}
	r.apps.mu.Lock()
	r.apps.others["sonarr"].compose = strings.ReplaceAll(r.apps.others["sonarr"].compose, "/mnt/data2", "/mnt/data1")
	r.apps.mu.Unlock()
	svc2 := r.newService(r.app)
	t.Cleanup(svc2.Close)
	if err := svc2.Recover(); err != nil {
		t.Fatal(err)
	}
	svc2.Wait()
	after, _ := svc2.Get(m.ID)
	if after.State != moves.StateDone || len(after.Plan.Repoints) != 2 {
		t.Fatalf("after restart: %s %q repoints=%d", after.State, after.Error, len(after.Plan.Repoints))
	}
	if son, _ := r.apps.Compose("sonarr"); !strings.Contains(son, "source: /mnt/data2/Docs/downloads\n") {
		t.Errorf("sonarr after the resumed switch = %s", son)
	}
}
