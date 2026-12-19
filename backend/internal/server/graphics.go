// @file graphics.go
// @description Wires the graphics card (internal/graphics) into the server: the host's /proc and /sys in production, the example box's card under YARD_HOST=fake, where the toolkit's key comes from no internet.
// Used by: Setup in server.go.
package server

import (
	"context"
	"io/fs"
	"os"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/fakehost"
	"yard/internal/graphics"
	"yard/internal/host"
	"yard/internal/jobs"
)

func wireGraphics(se *core.ServeEvent, app core.App, h *host.Host, runner *jobs.Runner) *graphics.Service {
	o := graphics.Options{App: app, Exec: h.Exec, Bus: h.Bus, FS: h.FS, Jobs: runner}
	if h.Fake {
		var proc, sys fs.FS
		_, proc, sys, _ = fakehost.Tree()
		o.Proc, o.Sys = h.FakeGraphics.Proc(proc), h.FakeGraphics.Sys(sys)
		o.Fetch = func(context.Context, string) ([]byte, error) {
			return []byte("-----BEGIN PGP PUBLIC KEY BLOCK-----\n\nexample\n-----END PGP PUBLIC KEY BLOCK-----\n"), nil
		}
	} else {
		o.Proc, o.Sys = os.DirFS("/proc"), os.DirFS("/sys")
	}
	svc := graphics.New(o)
	svc.Routes(se.Router)
	ctx, stop := context.WithCancel(context.Background())
	app.OnTerminate().BindFunc(func(te *core.TerminateEvent) error {
		stop()
		return te.Next()
	})
	go svc.Watch(ctx)
	return svc
}
