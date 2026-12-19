// @file real_test.go
// @description Compass on a real Docker engine, run by hand on a development box: YARD_COMPASS_REAL=<image> go test -run TestRealDocker ./internal/compass/. It switches Compass on with the given image in a temporary folder, waits for it to answer and show its loading progress, joins it to an app's own network (yard-compass-lighthouse, with the alias compass) through `docker network connect`, makes and checks an app token through the admin API, switches the app off (the token stops working), takes Compass off the network and removes it, and removes Compass with its models. It creates the yard-compass container and the networks on this machine and removes them again; never run it where a Yard runs Compass.
package compass

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"

	"yard/internal/docker"
	"yard/internal/hostexec"
	"yard/internal/jobs"
	"yard/internal/secrets"
	"yard/internal/suite"
	"yard/internal/testutil"
)

func TestRealDocker(t *testing.T) {
	image := os.Getenv("YARD_COMPASS_REAL")
	if image == "" {
		t.Skip("set YARD_COMPASS_REAL=<image> to run against this machine's Docker")
	}
	bin := os.Getenv("YARD_COMPASS_DOCKER")
	if bin == "" {
		bin = "/usr/bin/docker"
	}
	dir := filepath.Join(t.TempDir(), "compass")
	cli := docker.NewClient(docker.DefaultSocket)
	sealer, _ := secrets.New(make([]byte, 32))
	fs := &fakeSuite{apps: []suite.CompassApp{{ID: "lighthouse", Name: "Lighthouse", UsesNetwork: true}}}
	var (
		svc *Service
		run *jobs.Runner
	)
	ctx := context.Background()
	srv := testutil.NewServer(t, func(app *tests.TestApp) {
		r, err := jobs.New(app, jobs.Options{DataRoot: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		r.ShutdownOnCleanup(t)
		run = r
		svc = New(app, sealer, r, Options{Dir: dir, Image: image, Engine: cli, Exec: cli,
			Run: hostexec.NewLocal(hostexec.Options{Allow: hostexec.Allowlist{"docker": {Path: bin}}}),
			GPU: func(ctx context.Context) GPU {
				info, _ := cli.Info(ctx)
				return DetectGPU(os.DirFS("/sys"), os.DirFS("/proc"), info.Runtimes)
			}})
		svc.SetSuite(fs)
		app.OnServe().BindFunc(func(se *core.ServeEvent) error { return se.Next() })
	})
	_ = srv
	wait := func(id string) {
		t.Helper()
		<-run.Done(id)
		rec, _ := srv.App.FindRecordById("jobs", id)
		log, _ := os.ReadFile(rec.GetString("logPath"))
		t.Logf("%s: %s\n%s", rec.GetString("kind"), rec.GetString("status"), log)
		if rec.GetString("status") != "succeeded" {
			t.Fatalf("job failed: %s", rec.GetString("error"))
		}
	}
	t.Cleanup(func() {
		// Whatever happened, take it all away again.
		_, _ = cli.Exec(ctx, ContainerName, docker.ExecOptions{Cmd: []string{"chown", "-R", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()), "/data"}})
		if id, err := svc.Remove("test", "", true); err == nil {
			<-run.Done(id)
		}
	})
	id, err := svc.SetOn("test", "", true)
	if err != nil {
		t.Fatal(err)
	}
	wait(id)
	st := svc.Status(ctx)
	t.Logf("status: state %s, device %q, gpu %+v, loading %+v, disk %+v", st.State, st.Device, st.GPU, st.Loading, st.Disk)
	if st.State != StateLoading && st.State != StateReady {
		t.Fatalf("state %s", st.State)
	}
	t.Cleanup(func() { _ = cli.RemoveNetwork(ctx, suite.CompassNetwork("lighthouse")) })
	d, err := cli.Inspect(ctx, ContainerName)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := d.NetworkSettings.Networks[suite.CompassNetwork("lighthouse")]; !ok {
		t.Fatalf("not on the app's network: %+v", d.NetworkSettings.Networks)
	}
	if ep, ok := d.NetworkSettings.Networks[OwnNetwork]; !ok || ep.IPAddress == "" {
		t.Fatalf("not on its own network: %+v", d.NetworkSettings.Networks)
	}
	tok, err := svc.IssueToken(ctx, "lighthouse")
	if err != nil {
		t.Fatal(err)
	}
	base, _ := svc.base(ctx)
	if _, err := svc.opts.API.Capabilities(ctx, base, tok); err != nil {
		t.Fatalf("capabilities with the app's token: %v", err)
	}
	if err := svc.SetApp(ctx, "test", "", "lighthouse", false); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.opts.API.Capabilities(ctx, base, tok); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("revoked token still answers: %v", err)
	}
	svc.DropNetwork(ctx, "lighthouse")
	if nets, err := cli.Networks(ctx); err == nil {
		for _, n := range nets {
			if n.Name == suite.CompassNetwork("lighthouse") {
				t.Error("the app's network is left")
			}
		}
	}
	// Compass writes /data as root; Yard is root too, this test is not: hand the files to the test's user first.
	_, _ = cli.Exec(ctx, ContainerName, docker.ExecOptions{Cmd: []string{"chown", "-R", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()), "/data"}})
	id, err = svc.Remove("test", "", true)
	if err != nil {
		t.Fatal(err)
	}
	wait(id)
	if _, err := cli.Inspect(ctx, ContainerName); !errors.Is(err, docker.ErrNotFound) {
		t.Errorf("container left: %v", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("folder left: %v", err)
	}
}
