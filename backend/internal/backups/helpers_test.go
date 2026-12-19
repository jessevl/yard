// @file helpers_test.go
// @description Test doubles for the backups tests: a harness with a temporary PocketBase app, the fake local runner with an in-memory restic, a Docker engine with an immich-like app, a fake exec and a list of backup disks.
package backups

import (
	"bytes"
	"context"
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
	"yard/internal/hostexec"
	"yard/internal/jobs"
	"yard/internal/secrets"
	"yard/internal/testutil"
)

type engine struct {
	docker.Engine
	mu         sync.Mutex
	containers []docker.Container
	details    map[string]docker.ContainerDetails
	images     []docker.Image
}

func (e *engine) Containers(context.Context) ([]docker.Container, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]docker.Container(nil), e.containers...), nil
}

func (e *engine) Images(context.Context) ([]docker.Image, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]docker.Image(nil), e.images...), nil
}

func (e *engine) Inspect(_ context.Context, id string) (docker.ContainerDetails, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if d, ok := e.details[id]; ok {
		return d, nil
	}
	return docker.ContainerDetails{}, docker.ErrNotFound
}

type execCall struct {
	Container string
	Opts      ExecOptions
}

type execFake struct {
	mu sync.Mutex
	// env is what EnvValues answers per container.
	env   map[string]map[string]string
	calls []execCall
	dump  string
	exit  int
	// stdin collects what was sent to the process.
	stdin []string
	// block, when set, runs before each Exec with its context, so a test can hold a run in the middle.
	block func(ctx context.Context) error
}

func (x *execFake) EnvValues(_ context.Context, container string, names ...string) (map[string]string, error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	out := map[string]string{}
	for _, n := range names {
		if v := x.env[container][n]; v != "" {
			out[n] = v
		}
	}
	return out, nil
}

func (x *execFake) Exec(ctx context.Context, container string, o ExecOptions) (ExecResult, error) {
	if x.block != nil {
		if err := x.block(ctx); err != nil {
			return ExecResult{}, err
		}
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	x.calls = append(x.calls, execCall{container, o})
	if o.Stdout != nil {
		_, _ = o.Stdout.Write([]byte(x.dump))
	}
	if o.Stdin != nil {
		var b bytes.Buffer
		_, _ = b.ReadFrom(o.Stdin)
		x.stdin = append(x.stdin, b.String())
	}
	if x.exit != 0 {
		return ExecResult{ExitCode: x.exit, Stderr: "boom"}, nil
	}
	return ExecResult{}, nil
}

type diskList struct {
	mu    sync.Mutex
	disks []Disk
}

func (d *diskList) BackupDisks(context.Context) ([]Disk, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]Disk(nil), d.disks...), nil
}

func (d *diskList) set(disks ...Disk) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.disks = disks
}

const pgDump = "-- PostgreSQL database cluster dump\nCREATE TABLE x();\n-- PostgreSQL database cluster dump complete\n"

type harness struct {
	t     *testing.T
	srv   *testutil.Server
	app   core.App
	svc   *Service
	local *hostexec.Fake
	fr    *FakeRestic
	eng   *engine
	ex    *execFake
	disks *diskList
	hist  *memHistory
	box   *secrets.Box
	jobs  *jobs.Runner
	root  string
	clock time.Time
	mu    sync.Mutex
}

func (h *harness) now() time.Time {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.clock
}

func (h *harness) advance(d time.Duration) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.clock = h.clock.Add(d)
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	root := t.TempDir()
	h := &harness{t: t, root: root, eng: &engine{details: map[string]docker.ContainerDetails{}}, ex: &execFake{dump: pgDump},
		disks: &diskList{}, fr: NewFakeRestic(), clock: time.Now(), hist: &memHistory{pts: map[string][][2]float64{}}}
	h.fr.Now = h.now
	var err error
	h.box, err = secrets.New(bytes.Repeat([]byte{3}, 32))
	if err != nil {
		t.Fatal(err)
	}
	h.local = hostexec.NewFake(hostexec.Options{Allow: hostexec.LocalDefault()})
	h.local.Chain(h.fr.Handle)
	h.local.Chain(func(c hostexec.Cmd) (hostexec.Answer, bool) { return hostexec.Answer{}, c.Name == "docker" })
	h.srv = testutil.NewServer(t, func(app *tests.TestApp) {
		h.app = app
		h.jobs, err = jobs.New(app, jobs.Options{DataRoot: root, ProgressEvery: time.Millisecond})
		if err != nil {
			t.Fatal(err)
		}
		h.jobs.ShutdownOnCleanup(t)
		h.svc = New(Options{App: app, Local: h.local, Docker: h.eng, Exec: h.ex, Box: h.box, Jobs: h.jobs, Disks: h.disks,
			Exists: func(string) bool { return true }, DataRoot: root, HostRoot: "/host", AppsDir: filepath.Join(root, "apps"), Now: h.now, RetryWait: time.Millisecond,
			RecoveryDir: filepath.Join(root, "restore-pending"), History: h.hist})
		app.OnServe().BindFunc(func(se *core.ServeEvent) error {
			(&API{S: h.svc}).Routes(se.Router)
			return se.Next()
		})
	})
	if err := h.svc.EnsureSystemJob(); err != nil {
		t.Fatal(err)
	}
	return h
}

// addApp makes a postgres-backed app: server and database containers, a bind mount for uploads and the database volume.
func (h *harness) addApp(slug string) {
	h.t.Helper()
	dir := filepath.Join(h.root, "apps", slug)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		h.t.Fatal(err)
	}
	col, _ := h.app.FindCachedCollectionByNameOrId("apps")
	r := core.NewRecord(col)
	r.Set("name", slug)
	r.Set("slug", slug)
	r.Set("source", "compose")
	r.Set("state", "deployed")
	r.Set("project", slug)
	r.Set("dir", dir)
	if err := h.app.Save(r); err != nil {
		h.t.Fatal(err)
	}
	mk := func(service, image string, mounts []docker.Mount) {
		id := slug + "-" + service
		labels := map[string]string{docker.LabelProject: slug, docker.LabelService: service, docker.LabelWorkingDir: dir,
			docker.LabelConfigFiles: filepath.Join(dir, "compose.yml")}
		h.eng.containers = append(h.eng.containers, docker.Container{ID: id, Names: []string{"/" + id}, Image: image, State: "running", Labels: labels})
		d := docker.ContainerDetails{ID: id, Name: "/" + id, Mounts: mounts}
		d.Config.Image, d.Config.Labels = image, labels
		h.eng.details[id] = d
	}
	mk("server", "ghcr.io/immich-app/immich-server:v1", []docker.Mount{
		{Type: "bind", Source: "/mnt/data/photos", Destination: "/usr/src/app/upload"},
		{Type: "bind", Source: "/var/run/docker.sock", Destination: "/var/run/docker.sock"},
	})
	mk("database", "tensorchord/pgvecto-rs:pg16-v0.2.0", []docker.Mount{
		{Type: "volume", Name: "pgdata", Source: "/var/lib/docker/volumes/pgdata/_data", Destination: "/var/lib/postgresql/data"},
	})
}

func (h *harness) call(method, path, token, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", token)
	}
	return h.srv.Do(req)
}

func (h *harness) token(role string) string {
	h.t.Helper()
	users, _ := h.app.FindCollectionByNameOrId("users")
	u := core.NewRecord(users)
	u.Set("linuxName", "u-"+role)
	u.Set("role", role)
	u.SetPassword("a long password for " + role)
	if err := h.app.Save(u); err != nil {
		h.t.Fatal(err)
	}
	tok, err := u.NewAuthToken()
	if err != nil {
		h.t.Fatal(err)
	}
	return tok
}

func (h *harness) admin() string { return h.token(auth.RoleAdmin) }

// wait waits for a job to end and returns its final record.
func (h *harness) wait(j *jobs.Job) *core.Record {
	h.t.Helper()
	select {
	case <-h.jobs.Done(j.ID):
	case <-time.After(20 * time.Second):
		h.t.Fatal("job did not finish")
	}
	rec, err := h.app.FindRecordById(jobs.Collection, j.ID)
	if err != nil {
		h.t.Fatal(err)
	}
	return rec
}

// localDest creates a local destination and returns its id.
func (h *harness) localDest(name, path string) string {
	h.t.Helper()
	d, err := h.svc.CreateDestination(context.Background(), "test", DestinationInput{Name: name, Kind: KindLocal, Config: DestConfig{Path: path}})
	if err != nil {
		h.t.Fatal(err)
	}
	return d.ID
}

// resticCalls returns the restic argv lists the fake saw, with the repository flags removed so tests read as the subcommand.
func (h *harness) resticCalls(sub string) [][]string {
	var out [][]string
	for _, c := range h.local.Calls() {
		if c.Name != "restic" {
			continue
		}
		_, s, rest := parseRestic(c.Args)
		if s == sub {
			out = append(out, rest)
		}
	}
	return out
}

func (h *harness) composeCalls() []string {
	var out []string
	for _, c := range h.local.Calls() {
		if c.Name == "docker" {
			out = append(out, strings.Join(c.Args, " "))
		}
	}
	return out
}

var _ = http.StatusOK

// idle waits until no job is queued or running, so a test never ends while a job still writes to the app.
func (h *harness) idle() {
	h.t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		busy := false
		recs, _ := h.app.FindAllRecords(jobs.Collection)
		for _, r := range recs {
			if s := r.GetString("status"); s == "queued" || s == "running" {
				busy = true
			}
		}
		if !busy {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	h.t.Fatal("jobs did not finish")
}

// memHistory keeps destination sizes in memory.
type memHistory struct {
	mu  sync.Mutex
	pts map[string][][2]float64
}

func (m *memHistory) Record(_ context.Context, id string, at time.Time, b uint64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pts[id] = append(m.pts[id], [2]float64{float64(at.Unix()), float64(b)})
	return nil
}

func (m *memHistory) Points(_ context.Context, id, _ string, _ time.Time) ([][2]float64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([][2]float64(nil), m.pts[id]...), nil
}
