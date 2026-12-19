// @file diskreturn_test.go
// @description Tests that a returned disk starts only the containers whose start it had refused: by container id on a scripted engine, never a container a person stopped, one that crashed for another reason, or one on another disk; with the audit entry and its reason.
package apps

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/tests"

	"yard/internal/docker"
	"yard/internal/fakehost"
	"yard/internal/hostexec"
	"yard/internal/jobs"
	"yard/internal/testutil"
)

// scriptedEngine answers Containers and Inspect from a script and records StartContainer calls.
type scriptedEngine struct {
	docker.Engine
	cs      []docker.Container
	details map[string]docker.ContainerDetails
	mu      sync.Mutex
	started []string
}

func (e *scriptedEngine) Containers(context.Context) ([]docker.Container, error) { return e.cs, nil }
func (e *scriptedEngine) Inspect(_ context.Context, id string) (docker.ContainerDetails, error) {
	return e.details[id], nil
}
func (e *scriptedEngine) StartContainer(_ context.Context, id string) error {
	e.mu.Lock()
	e.started = append(e.started, id)
	e.mu.Unlock()
	return nil
}
func (e *scriptedEngine) startedIDs() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := slices.Clone(e.started)
	slices.Sort(s)
	return s
}

func (e *scriptedEngine) add(project, id, state, errText string, exit int, source string) {
	e.cs = append(e.cs, docker.Container{ID: id, Names: []string{"/" + id}, State: state, Status: state,
		Labels: map[string]string{docker.LabelProject: project, docker.LabelService: id, docker.LabelWorkingDir: "/srv/yard/apps/" + project}})
	d := docker.ContainerDetails{ID: id, Mounts: []docker.Mount{{Type: "bind", Source: source, Destination: "/data"}}}
	d.State.Error, d.State.ExitCode, d.State.Status = errText, exit, state
	d.State.Running = state == "running"
	e.details[id] = d
}

const (
	bindCreateErr = `Error response from daemon: invalid mount config for type "bind": bind source path does not exist: /mnt/files/apps/media/jellyfin`
	bootErr       = `failed to create task for container: failed to create shim task: OCI runtime create failed: runc create failed: unable to start container process: error during container init: failed to fulfil mount request: open /mnt/files/apps/media/radarr: no such file or directory`
)

func TestDiskReturnedStartsOnlyWhatTheDiskStopped(t *testing.T) {
	eng := &scriptedEngine{Engine: fakehost.New(func() time.Time { return t0 }, hostexec.Options{}).Docker, details: map[string]docker.ContainerDetails{}}
	eng.add("media", "jellyfin", "created", bindCreateErr, 128, "/mnt/files/apps/media/jellyfin")
	eng.add("media", "radarr", "exited", bootErr, 128, "/mnt/files/apps/media/radarr")
	eng.add("media", "sonarr", "exited", "", 0, "/mnt/files/apps/media/sonarr")                             // stopped by a person
	eng.add("media", "bazarr", "exited", "", 137, "/mnt/files/apps/media/bazarr")                           // stopped, killed after the grace period
	eng.add("media", "prowlarr", "exited", "exec: \"x\": not found", 127, "/mnt/files/apps/media/prowlarr") // another failure
	eng.add("media", "lidarr", "running", "", 0, "/mnt/files/apps/media/lidarr")
	eng.add("paperless", "web", "exited", `bind source path does not exist: /mnt/other/paperless`, 128, "/mnt/other/paperless") // another disk
	// The error names a path on this disk, but the mount is another one: the words alone must not decide.
	eng.add("books", "calibre", "exited", `bind source path does not exist: /mnt/files/apps/gone`, 128, "/mnt/files/apps/books")

	var h *tests.TestApp
	var act *Actions
	testutil.NewServer(t, func(app *tests.TestApp) {
		h = app
		r, err := jobs.New(app, jobs.Options{DataRoot: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		r.ShutdownOnCleanup(t)
		act = NewActions(New(app, eng, nil), ActionOptions{Jobs: r, DiskGuard: func([]string) []string { return nil }})
	})
	if err := act.DiskReturned(context.Background(), "files", "/mnt/files"); err != nil {
		t.Fatal(err)
	}
	want := []string{"jellyfin", "radarr"}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && !slices.Equal(eng.startedIDs(), want) {
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(150 * time.Millisecond) // a wrong start in another app's job would land by now
	if got := eng.startedIDs(); !slices.Equal(got, want) {
		t.Fatalf("started %v, want %v", got, want)
	}
	recs, err := h.FindAllRecords("audit")
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, r := range recs {
		if r.GetString("action") == "app.start" && r.GetString("target") == "app:media" {
			found = true
			if d := r.GetString("detail"); !strings.Contains(d, `"reason":"disk returned"`) {
				t.Errorf("audit detail %s lacks the reason", d)
			}
		}
	}
	if !found {
		t.Error("no app.start audit entry for media")
	}
}

func TestDiskReturnedWaitsWhileAnotherDiskIsAway(t *testing.T) {
	eng := &scriptedEngine{Engine: fakehost.New(func() time.Time { return t0 }, hostexec.Options{}).Docker, details: map[string]docker.ContainerDetails{}}
	eng.add("media", "jellyfin", "created", bindCreateErr, 128, "/mnt/files/apps/media/jellyfin")
	var act *Actions
	testutil.NewServer(t, func(app *tests.TestApp) {
		r, _ := jobs.New(app, jobs.Options{DataRoot: t.TempDir()})
		r.ShutdownOnCleanup(t)
		act = NewActions(New(app, eng, nil), ActionOptions{Jobs: r, DiskGuard: func([]string) []string { return []string{"data2"} }})
	})
	if err := act.DiskReturned(context.Background(), "files", "/mnt/files"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(150 * time.Millisecond)
	if got := eng.startedIDs(); len(got) != 0 {
		t.Fatalf("started %v while data2 is still away", got)
	}
}

func TestBindSourceErrorTexts(t *testing.T) {
	src := []string{"/mnt/files/apps/media/jellyfin"}
	for msg, want := range map[string]bool{
		bindCreateErr: true,
		`failed to fulfil mount request: open /mnt/files/apps/media/jellyfin: no such file or directory`: true,
		`failed to fulfil mount request: open /mnt/files/apps/media/jellyfin: permission denied`:         false,
		`no such file or directory: /mnt/files/apps/media/jellyfin`:                                      false,
		``: false,
	} {
		if got := bindSourceError(msg, src); got != want {
			t.Errorf("bindSourceError(%q) = %v, want %v", msg, got, want)
		}
	}
}
