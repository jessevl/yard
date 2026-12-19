// @file shares.go
// @description Wires the shares service (SMB shares) into the server: one block for server.go to call.
// Used by: server.go.
package server

import (
	"context"
	"sync"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/host"
	"yard/internal/jobs"
	"yard/internal/shares"
)

// newShares builds the service. Folders come from the folders collection (the example box seeds its own, fakestorage.go).
func newShares(app core.App, h *host.Host, runner *jobs.Runner, people shares.PeopleSource, onReady func()) *shares.Service {
	opts := shares.Options{
		Folders: shares.RecordFolders{App: app},
		People:  people,
		Exec:    h.Exec, Bus: h.Bus, Files: h.FS, Jobs: runner, HostName: h.Bus.Hostname,
		Hosts: shares.HomeHosts(), HostsFunc: shares.HomeHosts, OnReady: onReady,
	}
	if h.Fake {
		opts.Interfaces = func() []string { return []string{"enp3s0", "tailscale0"} }
		// The example box's folders have the sizes the Storage page shows, not those of empty directories.
		size := fakeFolderSize(time.Now())
		opts.Sizer = func(ctx context.Context, f shares.Folder) (int64, error) {
			n, err := size(ctx, f.Path)
			return int64(n), err
		}
	}
	return shares.New(app, opts)
}

// startShares seeds the example shares on the fake box and runs the apply loop. Call it only when Yard really serves.
func startShares(ctx context.Context, app core.App, svc *shares.Service, fake bool) {
	if fake {
		if err := svc.SeedExample(ctx); err != nil {
			app.Logger().Warn("example shares", "error", err)
		}
	}
	var mu sync.Mutex
	var last string
	go svc.Run(ctx, time.Minute, func(err error) {
		// The same problem is reported once, not every minute.
		mu.Lock()
		defer mu.Unlock()
		if err.Error() != last {
			last = err.Error()
			app.Logger().Warn("shares", "error", err)
		}
	})
}
