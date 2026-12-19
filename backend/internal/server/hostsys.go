// @file hostsys.go
// @description Wiring for the host-care endpoints: system settings, hardware, services, the journal, interfaces and ports, with real /proc, /sys and /host in production and the example box's trees under YARD_HOST=fake.
// Used by: server.go.
package server

import (
	"context"
	"io/fs"
	"os"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/config"
	"yard/internal/disks"
	"yard/internal/fakehost"
	"yard/internal/firstrun"
	"yard/internal/host"
	"yard/internal/hostsys"
	"yard/internal/jobs"
	"yard/internal/power"
)

// wireHostSys registers /api/yard/host/{system,hardware,services,logs,network,ports}. The identity code is the wizard's.
// onBoot is what the example box does when its restart is over.
func wireHostSys(se *core.ServeEvent, app core.App, cfg config.Config, h *host.Host, identity *firstrun.Identifier, runner *jobs.Runner, onBoot func()) *power.Service {
	opts := hostsys.Options{
		Bus: h.Bus, Exec: h.Exec, Identity: identity, Docker: h.Docker,
		Devices: func(ctx context.Context) ([]disks.Device, error) { return disks.Inventory(ctx, h.Exec, "system") },
		Net:     hostsys.StdNet,
	}
	if h.Fake {
		var root, proc, sys, dev fs.FS
		root, proc, sys, dev = fakehost.Tree()
		opts.Root, opts.Proc, opts.Sys, opts.Dev = root, proc, h.FakeGraphics.Sys(sys), dev
		opts.Net = fakeNet
	} else {
		opts.Root, opts.Proc, opts.Sys, opts.Dev = os.DirFS(cfg.HostRoot), os.DirFS("/proc"), os.DirFS("/sys"), os.DirFS("/dev")
	}
	hostsys.New(app, opts).Routes(se.Router)
	// Restart and shut down, stopping apps first and starting them again after boot.
	pw := power.New(app, power.Options{Docker: h.Docker, Bus: h.Bus, Confirm: h.Confirm, Jobs: runner, Proc: opts.Proc, SimulateBoot: h.Fake, OnBoot: onBoot})
	pw.Routes(se.Router)
	return pw
}

// fakeNet is the example box's network: wired enp1s0 with a static address, and Docker's bridge.
func fakeNet() ([]hostsys.NetInterface, error) {
	return []hostsys.NetInterface{
		{Name: "lo", Loopback: true, Up: true, MTU: 65536, Addresses: []string{"127.0.0.1/8", "::1/128"}},
		{Name: "enp1s0", MAC: "52:54:00:12:34:56", Up: true, MTU: 1500, Addresses: []string{"192.168.1.20/24", "fe80::5054:ff:fe12:3456/64"}},
		{Name: "docker0", MAC: "02:42:6b:1c:0d:11", Up: true, MTU: 1500, Addresses: []string{"172.17.0.1/16"}},
	}, nil
}
