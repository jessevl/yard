// @file network.go
// @description Wires routes, the proxy, .local names and Tailscale into the server: one block for server.go to call.
// Used by: server.go.
package server

import (
	"context"
	"net"
	"net/netip"
	"path/filepath"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/auth"
	"yard/internal/config"
	"yard/internal/host"
	"yard/internal/hostexec"
	"yard/internal/jobs"
	"yard/internal/mdns"
	"yard/internal/network"
	"yard/internal/registries"
	"yard/internal/remote"
	"yard/internal/secrets"
	"yard/internal/suite"
)

// networkServices are what server.go registers and starts.
type networkServices struct {
	Routes *network.Service
	Remote *remote.Service
	// start runs the reconcile and certificate loops; call it only when Yard really serves.
	start func(ctx context.Context)
}

// proxyRunner returns the runner that calls `docker compose` for yard-proxy: the local runner for bundled binaries.
// With nil, Yard pushes the proxy config but does not start the container, and reconcile reports it down.
func proxyRunner(h *host.Host) hostexec.Runner { return h.Local }

// yardUpstream is where the proxy reaches Yard: the HTTP listener's address, with a wildcard host turned into loopback.
func yardUpstream(httpAddr string) string {
	hostPart, port, err := net.SplitHostPort(httpAddr)
	if err != nil {
		return config.DefaultHTTPAddr
	}
	if hostPart == "" || hostPart == "0.0.0.0" || hostPart == "::" {
		hostPart = "127.0.0.1"
	}
	return net.JoinHostPort(hostPart, port)
}

func newNetwork(app core.App, cfg config.Config, h *host.Host, runner *jobs.Runner, signin *auth.Service, box *secrets.Box) (*networkServices, error) {
	root := cfg.DataRoot
	if root == "" {
		root = filepath.Dir(app.DataDir())
	}
	proxyDir := filepath.Join(root, "proxy")
	proxyData := filepath.Join(proxyDir, "data")
	var (
		admin network.Admin
		proxy *network.Proxy
		api   remote.LocalAPI
		addrs = network.LANAddresses
	)
	if h.Fake {
		// The fake box has no router and no real interfaces: publish at a fixed LAN address so the page has names.
		admin, api = network.NewFakeAdmin(), remote.NewFakeTailnet()
		addrs = func() []netip.Addr { return []netip.Addr{netip.MustParseAddr("192.168.1.5")} }
	} else {
		a, err := network.NewHTTPAdmin(network.DefaultAdminURL, nil)
		if err != nil {
			return nil, err
		}
		admin, api = a, remote.NewSocketAPI(filepath.Join(cfg.HostRoot, "run/tailscale/tailscaled.sock"))
		if r := proxyRunner(h); r != nil {
			// yard-proxy is Yard's own image: pulled with the registry sign-ins, in case its package is private.
			proxy = network.NewProxy(registries.Runner{Inner: r, Dir: registries.New(app, box, h.FS, nil, "")}, proxyDir)
		}
	}
	var routes *network.Service
	names := mdns.New(h.Bus, addrs).WithSetup(mdns.SetupOptions{
		Exec: h.Exec, Jobs: runner,
		// avahi is up: publish now instead of at the next tick.
		OnReady: func() {
			if err := routes.Reconcile(context.Background(), "system"); err != nil {
				app.Logger().Warn("network reconcile after avahi setup", "error", err)
			}
		},
	})
	ts := remote.New(remote.Options{
		Exec: h.Exec, Bus: h.Bus, Files: h.FS, API: api, Jobs: runner,
		CertDir: filepath.Join(proxyData, "ts"), CertDirInProxy: "/data/ts",
		// A new certificate changes the proxy config: rebuild it now instead of at the next tick.
		OnCertChange: func(actor string) {
			go func() {
				if err := routes.Reconcile(context.Background(), actor); err != nil {
					app.Logger().Warn("network reconcile after certificate", "error", err)
				}
			}()
		},
	})
	routes = network.New(app, network.Options{
		Admin: admin, Proxy: proxy, Docker: h.Docker, Verifier: signin, Tailnet: ts.Source, Secrets: box, Routes: ts, TailscaleIPv4: ts.PublicIPv4,
		Names:         names,
		HostName:      h.Bus.Hostname,
		YardUpstream:  yardUpstream(cfg.HTTPAddr),
		CARoot:        filepath.Join(proxyData, network.CARootFile),
		CertsDir:      filepath.Join(proxyData, network.CertsDir),
		AdminPathApps: suite.DashboardApps(),
		SuiteApps:     suite.IDs(),
		KeyedPaths:    suite.KeyedDoorPaths(),
	})
	return &networkServices{Routes: routes, Remote: ts, start: func(ctx context.Context) {
		go routes.Run(ctx, 30*time.Second)
		go ts.Maintain(ctx, 12*time.Hour, func(err error) {
			app.Logger().Warn("tailscale certificate", "error", err)
		})
	}}, nil
}
