// @file server.go
// @description Setup wires Yard's middleware and routes onto a PocketBase app; cmd/yard calls it once.
// Used by: cmd/yard.
package server

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	kitmw "github.com/jessevl/frameer/go/middleware"

	"yard/internal/activity"
	"yard/internal/alerts"
	"yard/internal/apps"
	"yard/internal/auth"
	"yard/internal/config"
	"yard/internal/disks"
	"yard/internal/firstrun"
	"yard/internal/host"
	"yard/internal/jobs"
	"yard/internal/metrics"
	"yard/internal/network"
	"yard/internal/notify"
	"yard/internal/recreate"
	"yard/internal/secrets"
	"yard/internal/shares"
	"yard/internal/terminal"
	"yard/internal/yearly"
)

// Setup registers Yard's hooks and, on serve, its middleware and routes. frontend is the built UI (web.FS in
// production, an in-memory one in tests).
func Setup(app core.App, cfg config.Config, version string, frontend fs.FS) {
	app.OnServe().BindFunc(func(se *core.ServeEvent) error {
		if err := nameApp(app); err != nil {
			return err
		}
		se.InstallerFunc = logInstallerLink
		if cfg.CompassImageIssue != "" {
			app.Logger().Warn(cfg.CompassImageIssue)
		}
		if cfg.SuiteRegistryIssue != "" {
			app.Logger().Warn(cfg.SuiteRegistryIssue)
		}
		if cfg.SuiteRegistry != "" {
			app.Logger().Warn("Suite apps install from a local registry (testing aid)", "registry", cfg.SuiteRegistry)
		}

		keyFile := cfg.SecretKeyFile
		if keyFile == "" {
			keyFile = filepath.Join(filepath.Dir(app.DataDir()), "secret.key")
		}
		box, err := secrets.LoadOrCreate(keyFile)
		if err != nil {
			return fmt.Errorf("secrets: %w", err)
		}
		signin := auth.New(app, box, time.Now)
		if err := signin.Prepare(); err != nil {
			return fmt.Errorf("sign-in: %w", err)
		}
		announceSetupCode(signin.SetupCode())

		h, err := host.Open(context.Background(), app, cfg, time.Now)
		if err != nil {
			return fmt.Errorf("host: %w", err)
		}
		if h.Fake {
			if err := seedFakeApps(app, h.Docker, h.FS); err != nil {
				return fmt.Errorf("example apps: %w", err)
			}
		}
		runner, err := jobs.New(app, jobs.Options{DataRoot: cfg.DataRoot})
		if err != nil {
			return fmt.Errorf("jobs: %w", err)
		}
		if n, err := runner.Recover(); err != nil {
			return fmt.Errorf("jobs: %w", err)
		} else if n > 0 {
			app.Logger().Warn("Marked jobs interrupted by the last restart as failed", "count", n)
		}
		people := newPeople(app, h, signin)
		signin.SetAccountSync(people)
		if h.Fake {
			if err := seedFakePeople(context.Background(), people); err != nil {
				return fmt.Errorf("example people: %w", err)
			}
		}
		// Routes, the proxy, .local names and Tailscale.
		netw, err := newNetwork(app, cfg, h, runner, signin, box)
		if err != nil {
			return fmt.Errorf("network: %w", err)
		}

		// SMB shares.
		var shareSvc *shares.Service
		shareSvc = newShares(app, h, runner, people, func() {
			if err := shareSvc.Reconcile(context.Background(), "system"); err != nil {
				app.Logger().Warn("shares after samba setup", "error", err)
			}
		})
		// A person made, removed or given a password changes who may open shares: apply it now, not at the next 60 s tick.
		people.OnSambaChange(func() {
			go func() {
				if err := shareSvc.Reconcile(context.Background(), "system"); err != nil {
					app.Logger().Warn("shares after a people change", "error", err)
				}
			}()
		})

		var src metrics.Source = metrics.NewRealSource(metrics.RealPaths{HostRoot: cfg.HostRoot})
		if h.Fake {
			fake := metrics.NewFakeSource(time.Now)
			fake.Extra = func() []metrics.FSUsage {
				var out []metrics.FSUsage
				for _, m := range h.FakeMounts() {
					out = append(out, metrics.FSUsage{Mount: m.Mount, Device: m.Device, FSType: m.FS, Size: m.Size, Used: m.Size / 500})
				}
				return out
			}
			src = fake
		}
		card := wireGraphics(se, app, h, runner)
		collector, err := metrics.New(app, metrics.Options{
			DataRoot: cfg.DataRoot, Source: src, Docker: h.Docker, Bus: h.Bus, Fake: h.Fake, Graphics: card.Usage,
			Devices: func(ctx context.Context) ([]disks.Device, error) { return disks.Inventory(ctx, h.Exec, "system") },
		})
		if err != nil {
			return fmt.Errorf("metrics: %w", err)
		}
		collector.Start()

		// Storage: disks, SMART, folders and usage.
		backupDisksReady := &diskReady{}
		store, err := wireStorage(se, app, cfg, h, runner, collector, backupDisksReady)
		if err != nil {
			return fmt.Errorf("storage: %w", err)
		}

		// Apps: read-only views from Docker, with CPU and memory from the metrics collector, and the events
		// watcher that feeds the activity log.
		appsSvc := apps.New(app, h.Docker, appStats(collector))
		appsSvc.SetDiskGuard(store.Disks.Missing)
		watchCtx, stopWatch := context.WithCancel(context.Background())
		go appsSvc.Watch(watchCtx, 0)
		app.OnTerminate().BindFunc(func(te *core.TerminateEvent) error {
			stopWatch()
			return te.Next()
		})
		regClient, dockerRun, regSvc := wireRegistries(se, app, h, box)
		appsSvc.Routes(se.Router)
		// Start, stop, restart and recreate; recreate drives the bundled compose CLI through the local runner.
		intents := recreate.NewStore(app, h.Docker)
		appActions := apps.NewActions(appsSvc, apps.ActionOptions{Intents: intents, Local: dockerRun, Jobs: runner, Confirm: h.Confirm, DiskGuard: store.Disks.Missing})
		appActions.Routes(se.Router)
		// A disk that comes back starts again the apps it had stopped.
		store.Mounted.set(startAppsOnDisk(appActions, app.Logger().Warn))
		// Host updates: apt, restarts, unattended upgrades and the Docker engine update.
		hostUpd := newHostUpdates(app, h, runner, appsSvc, appActions)
		// Mass data moves: rsync in host units, followed by Yard.
		startMoves := wireMoves(se, app, h, runner, store, appsSvc, appActions, shareSvc)
		// The container shell: a ticket endpoint and a WebSocket. The Vite dev server proxies from another origin.
		termOpts := terminal.Options{Docker: h.Docker, Host: h.Shell, HostUser: hostUserExists(h.FS)}
		if cfg.Dev {
			termOpts.OriginPatterns = []string{"localhost:*", "127.0.0.1:*"}
		}
		terminal.New(app, termOpts).Routes(se.Router)
		var deployRepaired func(string, bool)
		suiteSvc := wireDeploy(se, app, runner, h, box, dockerRun, regClient, netw.Routes, cfg.SuiteRegistry, store, appsSvc, intents, &deployRepaired)
		// Compass, the suite's AI companion: off until the owner switches it on.
		compassSvc := wireCompass(se, app, cfg, h, runner, box, dockerRun, regClient, suiteSvc, collector.Store(), card)
		// People reach the suite apps: a changed name or e-mail and a removed person are pushed.
		if suiteSvc != nil {
			// The gate: forward auth asks the Access matrix, and a changed sign-in name or public route is pushed to the apps.
			netw.Routes.SetAccess(suiteSvc)
			// The home domain's names reach the apps only when the owner applies them.
			suiteSvc.SetHomeDomain(netw.Routes.HomeDomainName)
			netw.Routes.SetHomeApps(suiteSvc)
			netw.Routes.SetOnChange(suiteSvc.ConfigChanged)
			people.OnPersonChanged(suiteSvc.PersonChanged)
			people.OnPersonRemoved(suiteSvc.PersonRemoved)
		}
		activity.Routes(app, se.Router)
		yearly.Routes(app, collector.Store(), se.Router)
		app.OnTerminate().BindFunc(func(te *core.TerminateEvent) error {
			// Before the jobs are cancelled: a recreate cut short by this stop keeps its note for the next start.
			intents.Stopping()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if err := runner.Shutdown(ctx); err != nil {
				app.Logger().Error("jobs shutdown", "error", err)
			}
			if err := collector.Close(); err != nil {
				app.Logger().Error("metrics close", "error", err)
			}
			if err := h.Close(); err != nil {
				app.Logger().Error("host close", "error", err)
			}
			return te.Next()
		})

		// Alerts and notifications, fed by metrics and writing to the activity feed.
		notifier := notify.New(app, box, notify.Options{HostName: hostName(h), FakeMail: h.Fake, BaseURL: notifyBase(app, hostName(h))})
		powerAlerts := &lateUpdates{}
		backupAlerts := &lateBackups{}
		alertEngine := alerts.New(app, alerts.Options{
			Docker: h.Docker, Notifier: notifier, OnChange: alertActivity(app),
			Filesystems: alertMetrics{collector}, Memory: alertMetrics{collector}, Health: diskHealth{store.Disks}, Waiting: waitingApps{appsSvc}, Updates: updateSources{hostUpd.Service, powerAlerts}, Backups: backupAlerts,
		})
		// Evaluate disk and memory rules on every host sample instead of waiting for the next 15 s tick.
		collector.OnHostSample(func(metrics.HostSample) { alertEngine.Poke() })
		backupSvc, backupRuns := wireBackups(se, app, cfg, runner, h, box, notifier, store, backupDisksReady, suiteSvc)
		backupAlerts.set(backupSvc)
		wireStorageMap(se, store, shareSvc, backupSvc, h.Bus)
		runs, repairInterrupted := wireUpdates(se, app, runner, h, notifier, regClient, dockerRun, backupSvc, store.Disks.Missing, intents, appsSvc, func(slug string, ok bool) { deployRepaired(slug, ok) })
		// First-run wizard: server name and time zone, and the wizard's progress. A new host name
		// republishes Yard's own .local name and rebuilds the proxy config.
		identity := firstrun.NewIdentifier(h.Bus, func(ctx context.Context, actor string) error {
			// The new name is also Yard's address in every suite app's switcher (suite.SyncAll).
			defer func() {
				if suiteSvc != nil {
					suiteSvc.SyncAll(actor)
				}
			}()
			return netw.Routes.Reconcile(ctx, actor)
		})
		firstrun.New(app, identity).Routes(se.Router)
		// Host care: settings, hardware, services, journal, interfaces and ports.
		pw := wireHostSys(se, app, cfg, h, identity, runner, func() {
			h.FakeBoot()
			// A real restart starts Yard again, and with it Compass's check of the card.
			compassSvc.Reconcile(context.Background())
		})
		// Host updates restart through power: one clean-restart and resume path.
		hostUpd.Service.SetRestarter(pw)
		powerAlerts.set(pw)
		selfUpdateRuns := wireSelfUpdate(se, app, cfg, runner, h, box, regClient, version, regSvc.AddFromInstall)
		// Tests trigger OnServe without a server: the loops only run when Yard really serves.
		if se.Server != nil {
			ctx, cancel := context.WithCancel(context.Background())
			go notifier.Run(ctx)
			go checkNightly(ctx, people, func(err error) { app.Logger().Warn("people check", "error", err) })
			go alertEngine.Run(ctx)
			// Home includes the IPv6 prefixes on-link on the box's LAN; read them before the first proxy config is built.
			hpw := newHomePrefixWatcher(app, h.Fake, netw.Routes, shareSvc, suiteSvc)
			hpw.refresh(ctx)
			netw.Routes.SetHomeRefresh(func(ctx context.Context) { hpw.refresh(ctx) })
			go hpw.run(ctx, time.Minute)
			netw.start(ctx)
			// Apps installed before they had a list of the others get it once (suite.SyncAll).
			if suiteSvc != nil {
				go suiteSvc.SyncAll("system")
				// Every installed app is brought up to date with its people once, and retried while some are not sent.
				suiteSvc.ReconcileAll()
				go suiteSvc.RunRetry(ctx)
			}
			go compassSvc.Run(ctx, 30*time.Second) // compass.SampleEvery: the loop also samples its history
			store.start(ctx)
			startShares(ctx, app, shareSvc, h.Fake)
			go runs(ctx)
			go repairInterrupted(ctx)
			go hostUpd.Run(ctx)
			startMoves()
			go pw.Run(ctx)
			go pw.Resume(ctx)
			go selfUpdateRuns(ctx)
			go backupRuns(ctx)
			// After a settings backup was restored: people, disks and the Samba config follow the restored database.
			backupSvc.ReportFailedRestore()
			restoredHost{App: app, Source: backupSvc, People: people, Disks: store.Disks, Shares: shareSvc}.start(ctx)
			app.OnTerminate().BindFunc(func(te *core.TerminateEvent) error {
				cancel()
				return te.Next()
			})
		}

		// Security first, so even the health response carries the headers.
		se.Router.BindFunc(securityMiddleware(app, cfg))
		// A request the proxy forwards from a public address never reaches Yard.
		se.Router.BindFunc(network.RefusePublic)
		// /api/health: PocketBase owns that route and a second registration panics, so the kit's middleware answers
		// first; superusers fall through to PocketBase's own response, which its dashboard reads.
		se.Router.BindFunc(kitmw.Health(version, healthInfo(h.Docker.Info)))
		signin.Routes(se.Router)
		people.Routes(se.Router)
		runner.Routes(se.Router)
		alertEngine.Routes(se.Router)
		notifier.Routes(se.Router)
		hostUpd.Routes(se)
		collector.Routes(se.Router)
		netw.Routes.Routes(se.Router)
		netw.Remote.Routes(se.Router)
		shareSvc.Routes(se.Router)
		se.Router.GET("/{path...}", staticHandler(frontend))
		if err := se.Next(); err != nil {
			return err
		}

		// se.Next() built the handler. Tests trigger OnServe without a server, and an empty address turns :7443 off.
		if cfg.HTTPSAddr == "" || se.Server == nil || se.Server.Handler == nil {
			return nil
		}
		if _, err := startHTTPS(app, cfg.HTTPSAddr, filepath.Join(filepath.Dir(app.DataDir()), "tls"), se.Server.Handler); err != nil {
			return fmt.Errorf("https listener: %w", err)
		}
		return nil
	})
}

// nameApp replaces PocketBase's placeholder application name, which shows in e-mails and the dashboard.
func nameApp(app core.App) error {
	settings := app.Settings()
	if settings.Meta.AppName == "Yard" {
		return nil
	}
	settings.Meta.AppName = "Yard"
	return app.Save(settings)
}

// logInstallerLink replaces PocketBase's installer, which opens a browser to create the first superuser. Yard keeps
// its superuser hidden, so the link is only logged, for development.
func logInstallerLink(app core.App, _ *core.Record, link string) error {
	if app.IsDev() {
		app.Logger().Info("PocketBase dashboard installer (dev only)", "url", link)
	}
	return nil
}

// hostName names the box in notifications: the host name the Docker engine reports (the container's own is a random
// ID), else the container's, looked up once on first use.
func hostName(h *host.Host) func() string {
	return sync.OnceValue(func() string {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if info, err := h.Docker.Info(ctx); err == nil && info.Name != "" {
			return info.Name
		}
		if name, err := os.Hostname(); err == nil && name != "" {
			return name
		}
		return "Yard"
	})
}

// alertActivity writes alert openings and resolutions to the activity feed, so the feed tells the whole story.
func alertActivity(app core.App) func(alerts.Alert, bool) {
	return func(a alerts.Alert, opened bool) {
		e := activity.Event{Kind: "alert.resolved", Level: activity.Info, Title: "Resolved: " + a.Title, Link: a.Link, Actor: "system"}
		if opened {
			e = activity.Event{Kind: "alert.opened", Level: activity.Level(a.Level), Title: a.Title, Detail: a.Detail, Link: a.Link, Actor: "system", Key: "alert:" + a.ID}
		}
		if _, err := activity.Record(app, e); err != nil {
			app.Logger().Error("activity for alert", "alert", a.ID, "error", err)
		}
	}
}

// appStats feeds the apps views from the collector's latest container samples, so listing apps never asks Docker.
func appStats(c *metrics.Collector) apps.StatsSource {
	return apps.StatsFunc(func(id string) (apps.Sample, bool) {
		s, ok := c.ContainerLatest(id)
		return apps.Sample{CPUPercent: s.CPU, MemBytes: s.Mem}, ok
	})
}

// alertMetrics adapts the collector to the alert engine's inputs; the alerts package never imports metrics.
type alertMetrics struct{ c *metrics.Collector }

func (m alertMetrics) Filesystems() []alerts.FSUsage {
	fss := m.c.Filesystems()
	out := make([]alerts.FSUsage, 0, len(fss))
	for _, f := range fss {
		out = append(out, alerts.FSUsage{Mount: f.Mount, Device: f.Device, Size: f.Size, Used: f.Used})
	}
	return out
}

func (m alertMetrics) Memory() alerts.MemSample {
	s := m.c.Latest()
	out := alerts.MemSample{Total: s.Mem.Total, Available: s.Mem.Available}
	if s.MemPSI != nil {
		out.PSISome10 = s.MemPSI.Some.Avg10
	}
	return out
}

// notifyBase is the address a notification's link opens Yard at: https://<host name>.<home domain> while a domain is
// set, else the app URL setting.
func notifyBase(app core.App, name func() string) func() string {
	return func() string {
		if d := network.HomeDomainSetting(app); d != "" {
			return "https://" + network.HomeYardHost(d, strings.ToLower(name())+".local")
		}
		return app.Settings().Meta.AppURL
	}
}
