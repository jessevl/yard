// @file compass.go
// @description Wires Compass, the suite's local AI companion, into the server: its folder under Yard's data root, the compose runner with the registry sign-ins, the engine, the card detection, both directions with the suite, and metrics.db for its history. The example box gets a pretend Compass (compass.FakeBox) with history; its card is the box's (graphics.go) and YARD_FAKE_COMPASS_URL changes what it shows.
// Used by: Setup in server.go.
package server

import (
	"context"
	"path/filepath"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/compass"
	"yard/internal/config"
	"yard/internal/docker"
	"yard/internal/graphics"
	"yard/internal/host"
	"yard/internal/hostexec"
	"yard/internal/jobs"
	"yard/internal/metrics"
	"yard/internal/secrets"
	"yard/internal/suite"
	"yard/internal/updates"
)

func wireCompass(se *core.ServeEvent, app core.App, cfg config.Config, h *host.Host, runner *jobs.Runner, box *secrets.Box, dockerRun hostexec.Runner, reg *updates.Registry, su *suite.Service, history *metrics.Store, card *graphics.Service) *compass.Service {
	root := cfg.DataRoot
	if root == "" {
		root = filepath.Dir(app.DataDir())
	}
	o := compass.Options{Dir: filepath.Join(root, "compass"), Run: dockerRun, Engine: h.Docker, Image: cfg.CompassImage, Registry: reg, History: history}
	o.GPU = func(ctx context.Context) compass.GPU {
		st := card.Status(ctx)
		if st.Card == nil {
			return compass.GPU{}
		}
		return compass.GPU{Present: true, Name: st.Card.Name, Usable: st.State == graphics.Ready}
	}
	o.CardRefused = card.Refused
	if h.Fake {
		fb := compass.NewFakeBox(nil)
		if o.GPU(context.Background()).Usable {
			fb.CardReady()
		}
		if cfg.FakeCompassURL != "" {
			fb.UseCompass(cfg.FakeCompassURL, cfg.FakeCompassToken)
		}
		if history != nil {
			if err := fb.Backfill(context.Background(), history); err != nil {
				app.Logger().Warn("compass: example history", "error", err)
			}
		}
		o.Run, o.Engine, o.Exec, o.API, o.Images, o.Usage, o.Registry = fb.Runner(), fb, fb, fb, fb, fb.Usage, nil
	} else {
		engine := docker.NewClient(docker.DefaultSocket)
		o.Exec, o.Images = engine, engine
	}
	svc := compass.New(app, box, runner, o)
	if su != nil {
		svc.SetSuite(su)
		su.SetCompass(svc)
	}
	svc.Routes(se.Router)
	return svc
}
