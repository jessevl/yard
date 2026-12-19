// @file hostsys.go
// @description The host-care API: system settings, hardware, services, the journal, and read-only network interfaces and ports, all under /api/yard/host/. This file is the service and its wiring; each topic has its own file.
// Used by: internal/server (wiring); docs/api/host.md describes the endpoints.
//
// Everything that changes the host goes through the two gateways (sysbus for names, time, language and services; hostexec
// for journalctl, which only reads). Reads of /proc and /sys go through fs.FS values, so tests pass fixture trees and the
// real wiring passes the host's own directories (the container shares /proc and /sys with the host).
package hostsys

import (
	"context"
	"io/fs"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"

	"yard/internal/disks"
	"yard/internal/docker"
	"yard/internal/firstrun"
	"yard/internal/hostexec"
	"yard/internal/sysbus"
)

// Options are what the service needs; the zero value of a field turns its endpoints' data off, not the server.
type Options struct {
	Bus      sysbus.Bus
	Exec     hostexec.Runner
	Identity *firstrun.Identifier
	Docker   docker.Engine
	// Devices lists block devices (disks.Inventory in production).
	Devices func(ctx context.Context) ([]disks.Device, error)
	// Root is the host's root filesystem (/host) for configuration files, read only. Proc, Sys and Dev are the
	// kernel's views; they are the host's own because the container shares its PID namespace and is privileged.
	Root, Proc, Sys, Dev fs.FS
	// Net lists network interfaces with their addresses (stdlib net in production).
	Net func() ([]NetInterface, error)
	// TailEvery is how often the live journal polls; zero means 2 seconds.
	TailEvery time.Duration
	// TailFor bounds one live journal stream; zero means 15 minutes. The client reconnects.
	TailFor time.Duration
}

// Service serves the host endpoints.
type Service struct {
	app  core.App
	opts Options
}

// New returns the service.
func New(app core.App, opts Options) *Service {
	if opts.TailEvery <= 0 {
		opts.TailEvery = 2 * time.Second
	}
	if opts.TailFor <= 0 {
		opts.TailFor = 15 * time.Minute
	}
	return &Service{app: app, opts: opts}
}

// Routes registers the endpoints.
func (s *Service) Routes(rt *router.Router[*core.RequestEvent]) {
	rt.GET("/api/yard/host/system", s.getSystem)
	rt.PUT("/api/yard/host/system", s.putSystem)
	rt.GET("/api/yard/host/hardware", s.getHardware)
	rt.GET("/api/yard/host/services", s.listServices)
	rt.POST("/api/yard/host/services/{unit}/restart", s.restartService)
	rt.GET("/api/yard/host/logs", s.getLogs)
	rt.GET("/api/yard/host/logs/stream", s.streamLogs)
	rt.GET("/api/yard/host/network", s.getNetwork)
	rt.GET("/api/yard/host/ports", s.getPorts)
}
